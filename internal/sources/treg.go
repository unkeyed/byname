package sources

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/unkeyed/byname/internal/config"
	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/engines"
)

// retryPause is the wait before Treg is asked again when it gave no answer
// and named no wait of its own.
const retryPause = time.Second

const paidAtOnce = 4

// paidReader reads pages through Treg for one round.
type paidReader struct {
	treg     engines.Treg
	job      int64
	monthCap *float64
	loc      *time.Location
	// stopped is set once Treg refuses a call in a way the round's next call
	// would meet too.
	stopped atomic.Bool
	slots   chan struct{}
	// A slot can be waiting for its budget check. Only calls admitted
	// but not yet stored count against the next worker's remaining budget.
	budget  sync.Mutex
	pending int
}

// enter waits for one of the paidAtOnce slots, to be held until the call is
// stored. It reports false when none frees up within wait or before ctx ends;
// the page then stays due.
func (r *paidReader) enter(ctx context.Context, wait time.Duration) bool {
	if wait <= 0 || ctx.Err() != nil {
		return false
	}
	select {
	case r.slots <- struct{}{}:
		return true
	default:
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case r.slots <- struct{}{}:
		return true
	case <-t.C:
	case <-ctx.Done():
	}
	return false
}

func (r *paidReader) leave() {
	if r.monthCap != nil {
		r.budget.Lock()
		r.pending--
		r.budget.Unlock()
	}
	<-r.slots
}

// admit reserves the extraction ceiling until the actual charge is stored.
// Serialize the cheap budget checks, not the HTTP requests to different hosts.
func (s *Service) admit(ctx context.Context, r *paidReader) (bool, error) {
	if r.monthCap == nil {
		return !r.stopped.Load(), nil
	}
	r.budget.Lock()
	defer r.budget.Unlock()
	if r.stopped.Load() {
		return false, nil
	}
	now := s.o.Now().In(r.loc)
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, r.loc)
	var capped bool
	if err := s.db.QueryRow(ctx, `SELECT coalesce(sum(usd), 0) + $2::int * $3::numeric >= $4::numeric
		FROM spend WHERE at >= $1`, start, r.pending, engines.PageExtract.MaxCostUSD, *r.monthCap).Scan(&capped); err != nil {
		return false, err
	}
	if capped {
		return false, nil
	}
	r.pending++
	return true, nil
}

// tregCall is one finished call, as source_call stores it.
type tregCall struct {
	job    int64
	status Status
	cost   *float64
	id     string
	err    string
}

// paidReader is how round job reads through Treg, or nil when nothing paid
// may run: onboarding is not finished or no Treg token is stored. A token
// that cannot be opened is logged, and the free fetches go on.
func (s *Service) paidReader(ctx context.Context, st config.SettingsView, job int64) *paidReader {
	var treg engines.Treg
	ok, err := s.config.Onboarded(ctx)
	if ok {
		treg, ok, err = s.config.Treg(ctx)
	}
	if err != nil {
		s.o.Log.Warn("cited pages are not read through Treg this round", "err", err)
	}
	if err != nil || !ok {
		return nil
	}
	return &paidReader{treg: treg, job: job, slots: make(chan struct{}, paidAtOnce), monthCap: st.SpendCapMonthUSD, loc: st.Schedule().Location}
}

// readThroughTreg reads p, a page its own site did not serve or served
// almost empty, through Treg, and returns what is now known about it with
// the call to record. The call is nil when none was made or, with ctx ended,
// none finished; the next round then repeats it with the same key.
func (s *Service) readThroughTreg(ctx context.Context, f *fetcher, r *paidReader, p page) (page, *tregCall, error) {
	// The key changes only once a call is recorded, so a call whose answer
	// was lost to a crash is replayed, and a later refetch pays for a new one.
	var attempt int
	if err := s.db.QueryRow(ctx, `SELECT count(*) + 1 FROM source_call WHERE url = $1 AND status <> 'refused'`, p.url).Scan(&attempt); err != nil {
		return p, nil, err
	}
	sum := sha256.Sum256([]byte(p.url))
	res, err := s.extract(ctx, r.treg, p.url, fmt.Sprintf("byname/%ssource/%s/%d", db.KeyScope(s.db), hex.EncodeToString(sum[:8]), attempt))
	if err != nil && ctx.Err() != nil {
		return p, nil, ctx.Err()
	}
	call := &tregCall{job: r.job, status: StatusOK, cost: res.CostUSD, id: res.CallID}
	refusal, refused := errors.AsType[*engines.Refusal](err)
	var text string
	switch {
	case refused && !refusal.AnswerLost():
		call.status, call.err = StatusRefused, refusal.Error()
		if stopsRound(refusal) {
			r.stopped.Store(true)
		}
	case err != nil:
		call.status, call.err = StatusFailed, reason(err)
	case res.Status != engines.StatusOK:
		call.status, call.err = StatusFailed, res.Error
	default:
		if text = markdownText(res.Text); text == "" {
			call.status, call.err = StatusFailed, "no text found on the page"
		}
	}
	switch {
	case call.status == StatusOK:
		p = f.read(p, readByTreg, []byte(res.Text), text)
	case p.status == StatusFailed:
		p.err += "; Treg could not read it either: " + call.err
	}
	return p, call, nil
}

// stopsRound reports whether a refusal is about the account rather than the
// page, such as an empty balance, a bad token or a rate limit.
func stopsRound(r *engines.Refusal) bool {
	switch r.StatusCode {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden, http.StatusTooManyRequests:
		return !r.OverMaxCost()
	}
	return false
}

// extract asks Treg for one page, again with the same key while there is no
// answer, until TregTimeout: after a dropped connection Treg may hold one
// that is paid for, or still be reading the page.
func (s *Service) extract(ctx context.Context, treg engines.Treg, url, key string) (engines.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, s.o.TregTimeout)
	defer cancel()
	for {
		res, err := treg.Extract(ctx, url, key)
		refusal, refused := errors.AsType[*engines.Refusal](err)
		if err == nil || (refused && !refusal.InProgress()) {
			return res, err
		}
		wait := retryPause
		if refused && refusal.RetryAfter > 0 {
			wait = refusal.RetryAfter
		}
		if pause(ctx, wait) != nil {
			return res, err
		}
	}
}
