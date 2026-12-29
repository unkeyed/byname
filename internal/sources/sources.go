// Package sources fetches the pages AI answers cite and records whether
// each one names you and which other brands it names, for the Cited
// sources tab. Each newly cited URL is fetched once, and every page again
// once its last fetch is older than RefetchAfter.
//
// A page is fetched from its own site first, which is free. One the site
// would not serve, or served with next to no text, is then read through Treg
// for at most a cent, while a Treg token is stored and the month is under its
// spend cap. A page robots.txt keeps Byname from, a private address and a
// file that is not a web page never go to Treg.
//
// Fetching is polite: one request at a time per host, 16 hosts at once,
// a pause between two requests to one host, timeouts, a body size cap,
// robots.txt honoured for the "byname" token, http(s) only, and no private
// or loopback addresses unless AllowPrivate is set for tests. A round runs
// under an advisory lock, so replicas never fetch the same pages together,
// and it writes job_run only when it has pages to fetch.
package sources

import (
	"cmp"
	"context"
	"github.com/unkeyed/byname/internal/db"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/unkeyed/byname/internal/config"
	"github.com/unkeyed/byname/internal/engines"
)

// Status is how a page's last fetch ended.
type Status string

const (
	StatusOK         Status = "ok"
	StatusFailed     Status = "failed"     // network error, timeout, HTTP error, too large or not a web page
	StatusDisallowed Status = "disallowed" // robots.txt says no
	StatusRefused    Status = "refused"    // not http(s), or a private or loopback address
)

// robotsToken is the product token robots.txt groups name Byname by.
const robotsToken = "byname"

// robotsUnread starts the error of a page left unread because its host's
// robots.txt could not be. due finds those pages by it.
const robotsUnread = "robots.txt could not be read: "

var lock = db.EntityLock("byname.sources.fetch")

type Options struct {
	// AllowPrivate lets fetches reach private and loopback addresses. Only
	// for tests and local development against a fake site.
	AllowPrivate bool
	// RefetchAfter is how old a page's last fetch gets before it is fetched
	// again. Default 7 days.
	RefetchAfter time.Duration
	// RetryRobots is how long the pages of a host whose robots.txt could not
	// be read wait instead of RefetchAfter. Default 6 hours: a site down for
	// a moment is read the same day, and one that is gone costs a round one
	// request four times a day.
	RetryRobots time.Duration
	// Timeout bounds each request, robots.txt included. Default 15s.
	Timeout time.Duration
	// MaxBody is the largest page read, in bytes. Default 2 MiB.
	MaxBody int64
	// Hosts is how many hosts are fetched from at once. Default 16.
	Hosts int
	// HostDelay is the pause between two requests to one host. Default 1s.
	HostDelay time.Duration
	// TregTimeout bounds reading one page through Treg, asking again
	// included. Default 45s.
	TregTimeout time.Duration
	// PerRound caps the pages one round fetches; the rest wait for the next
	// round. Default 1000, about what a round has time for, so a host with
	// many pages is read in every round and not only once the others are done.
	PerRound int
	// RoundTime is how long a round keeps starting fetches. Default 45s,
	// so a round never holds up the scheduler's next tick for long.
	RoundTime time.Duration
	// UserAgent names Byname without contact details. Default "Byname".
	UserAgent string
	Now       func() time.Time
	Log       *slog.Logger
}

type Service struct {
	db     db.Pool
	config *config.Service
	fetch  *fetcher
	o      Options
}

func New(db db.Pool, cfg *config.Service, o Options) *Service {
	if o.RefetchAfter == 0 {
		o.RefetchAfter = 7 * 24 * time.Hour
	}
	if o.RetryRobots == 0 {
		o.RetryRobots = 6 * time.Hour
	}
	if o.Timeout == 0 {
		o.Timeout = 15 * time.Second
	}
	if o.MaxBody == 0 {
		o.MaxBody = 2 << 20
	}
	if o.Hosts == 0 {
		o.Hosts = 16
	}
	if o.HostDelay == 0 {
		o.HostDelay = time.Second
	}
	if o.TregTimeout == 0 {
		o.TregTimeout = 45 * time.Second
	}
	if o.PerRound == 0 {
		o.PerRound = 1000
	}
	if o.RoundTime == 0 {
		o.RoundTime = 45 * time.Second
	}
	if o.UserAgent == "" {
		o.UserAgent = "Byname"
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Service{db: db, config: cfg, o: o,
		fetch: &fetcher{client: PublicClient(o.AllowPrivate), agent: o.UserAgent, timeout: o.Timeout, maxBody: o.MaxBody}}
}

// Run is one round: it fetches the pages cited but never fetched, then
// those due a refresh, and returns how many it fetched. It returns at once
// when another process is fetching. Running it again straight after finds
// nothing due, so it is safe to call on every scheduler tick.
func (s *Service) Run(ctx context.Context) (int, error) {
	unlock, ok, err := db.TryLock(ctx, s.db, lock)
	if err != nil || !ok {
		return 0, err
	}
	defer unlock()

	// Holding the lock, no other round is running: a round still marked
	// running was cut short by a crash or a shutdown.
	if _, err := s.db.Exec(ctx, `UPDATE job_run SET status = 'failed', finished_at = $1, error = 'interrupted before it finished'
		WHERE job = 'source_fetch' AND status = 'running'`, s.o.Now()); err != nil {
		return 0, err
	}
	due, err := s.due(ctx)
	if err != nil || len(due) == 0 {
		return 0, err
	}
	var job int64
	if err := s.db.QueryRow(ctx, `INSERT INTO job_run (job, trigger, status, started_at) VALUES ('source_fetch', 'scheduled', 'running', $1) RETURNING id`,
		s.o.Now()).Scan(&job); err != nil {
		return 0, err
	}
	n, err := s.fetchAll(ctx, job, due)
	status, msg := "completed", ""
	if err != nil {
		status, msg = "failed", err.Error()
	}
	if _, ferr := s.db.Exec(context.WithoutCancel(ctx), `UPDATE job_run SET status = $2, finished_at = $3, error = nullif($4, '') WHERE id = $1`,
		job, status, s.o.Now(), msg); ferr != nil && err == nil {
		err = ferr
	}
	return n, err
}

// due lists the URLs to fetch this round: never fetched first, then those
// due a refresh. Within each, hosts take turns, one page each before any has
// a second, so a host with many pages cannot fill the round while others
// wait. A page no answer cites any more is left alone, since reading it again
// can cost money.
func (s *Service) due(ctx context.Context) ([]string, error) {
	now := s.o.Now()
	rows, err := s.db.Query(ctx, `SELECT url FROM (
			SELECT url, fetched_at, row_number() OVER (PARTITION BY lower(split_part(url, '/', 3)) ORDER BY fetched_at NULLS FIRST, url) AS turn FROM (
				SELECT DISTINCT c.url, NULL::timestamptz AS fetched_at FROM citation c
				WHERE NOT EXISTS (SELECT 1 FROM source_page p WHERE p.url = c.url)
				UNION ALL
				SELECT p.url, p.fetched_at FROM source_page p
				WHERE (p.fetched_at < $1 OR (p.fetched_at < $2 AND p.status = 'failed' AND starts_with(p.error, $3)))
				AND EXISTS (SELECT 1 FROM citation c WHERE c.url = p.url)
			) d
		) t ORDER BY fetched_at IS NOT NULL, turn, fetched_at, url LIMIT $4`,
		now.Add(-s.o.RefetchAfter), now.Add(-s.o.RetryRobots), robotsUnread, s.o.PerRound)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// cited is one URL to fetch: as answers cite it, which source_page is keyed
// by, and parsed. Go can spell a parsed URL another way.
type cited struct {
	url string
	at  *url.URL
}

func (c cited) page() page { return page{url: c.url, domain: hostOf(c.at), brands: []string{}} }

// origin is what a host's robots.txt over one scheme said, or why it could
// not be read.
type origin struct {
	rules robots
	err   error
}

// fetchAll fetches due for round job, each host's pages one after another so
// a host sees one request at a time, and stores each page as it lands.
func (s *Service) fetchAll(ctx context.Context, job int64, due []string) (int, error) {
	settings, err := s.config.Settings(ctx)
	if err != nil {
		return 0, err
	}
	brands, err := s.config.PanelBrands(ctx)
	if err != nil {
		return 0, err
	}
	f := *s.fetch
	f.brands, f.mode = brands, settings.MatchMode
	paid := s.paidReader(ctx, settings, job)

	// A host is one site to be polite to, however its name is cased and
	// whether it is cited over http or https. Hosts go in the order due
	// lists them, so what a round has no time for is what was least due.
	var hosts [][]cited
	at := map[string]int{}
	var refused []page
	for _, raw := range due {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			refused = append(refused, page{url: raw, domain: "", status: StatusRefused, brands: []string{}, err: "not an http(s) URL"})
			continue
		}
		key := strings.ToLower(u.Host)
		i, known := at[key]
		if !known {
			i = len(hosts)
			at[key], hosts = i, append(hosts, nil)
		}
		hosts[i] = append(hosts[i], cited{raw, u})
	}

	var mu sync.Mutex
	var firstErr error
	fetched := 0
	store := func(p page, c *tregCall, err error) {
		err = cmp.Or(s.store(ctx, p, c), err)
		mu.Lock()
		defer mu.Unlock()
		if err != nil && firstErr == nil {
			firstErr = err
		}
		if err == nil {
			fetched++
		}
	}
	for _, p := range refused {
		store(p, nil, nil)
	}

	deadline := s.o.Now().Add(s.o.RoundTime)
	over := func() bool { return ctx.Err() != nil || !s.o.Now().Before(deadline) }
	f.over = over
	// Check every hop, including redirects of robots.txt itself.
	client := *f.client
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if over() {
			return errRoundOver
		}
		return s.fetch.client.CheckRedirect(req, via)
	}
	f.client = &client
	// A host holds a slot while it is asked for a page and gives it up for
	// the pause before the next, so hosts with many pages do not keep the
	// others out. Slots go to whoever has waited longest.
	slots := make(chan struct{}, s.o.Hosts)
	var wg sync.WaitGroup
	for _, h := range hosts {
		slots <- struct{}{}
		if over() {
			<-slots
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			origins := map[string]origin{} // by scheme: each has a robots.txt
			for i, c := range h {
				o, known := origins[c.at.Scheme]
				if i > 0 && o.err == nil {
					<-slots
					_ = pause(ctx, s.o.HostDelay) // over says when ctx has ended
					slots <- struct{}{}
				}
				if over() {
					return
				}
				if !known {
					o.rules, o.err = f.robots(ctx, &url.URL{Scheme: c.at.Scheme, Host: c.at.Host})
					if over() {
						return
					}
					origins[c.at.Scheme] = o
				}
				var p page
				if o.err != nil {
					p = robotsFailure(c.page(), o.err)
				} else {
					p = f.fetch(ctx, c, o.rules)
					if p.status == "" { // deferred redirect
						return
					}
				}
				if ctx.Err() != nil {
					return
				}
				if !p.tryTreg || paid == nil {
					store(p, nil, nil)
					continue
				}
				if !paid.enter(ctx, deadline.Sub(s.o.Now())) {
					return
				}
				if ok, err := s.admit(ctx, paid); !ok {
					<-paid.slots
					if ctx.Err() == nil {
						store(p, nil, err)
					}
					continue
				}
				p, call, err := s.readThroughTreg(ctx, &f, paid, p)
				// Replace the reservation with the stored charge atomically.
				// Otherwise a concurrent admission can count the same page twice.
				if paid.monthCap != nil {
					paid.budget.Lock()
					paid.pending--
				}
				if ctx.Err() == nil || call != nil {
					store(p, call, err)
				}
				if paid.monthCap != nil {
					paid.budget.Unlock()
				}
				<-paid.slots
			}
		})
	}
	wg.Wait()
	if firstErr == nil {
		firstErr = ctx.Err()
	}
	return fetched, firstErr
}

// store writes one page and, when it was read through Treg, the call that
// was paid for, together: a page stored without its call would have the next
// refetch replay an old answer. A paid call is stored even once ctx has
// ended.
func (s *Service) store(ctx context.Context, p page, c *tregCall) error {
	if c != nil {
		ctx = context.WithoutCancel(ctx)
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if c != nil {
			if _, err := tx.Exec(ctx, `INSERT INTO source_call (url, job_run_id, tool, status, cost_usd, treg_call_id, error, called_at)
				VALUES ($1, $2, $3, $4, $5, $6, nullif($7, ''), $8)`,
				p.url, c.job, engines.PageExtract.ID, c.status, c.cost, c.id, c.err, s.o.Now()); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO source_page (url, domain, status, fetched_at, http_status, content_hash, self_present, brands_present, error, read_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, nullif($9, ''), nullif($10, ''))
			ON CONFLICT (url) DO UPDATE SET domain = $2, status = $3, fetched_at = $4, http_status = $5, content_hash = $6,
				self_present = $7, brands_present = $8, error = nullif($9, ''), read_by = nullif($10, '')`,
			p.url, p.domain, p.status, s.o.Now(), p.httpStatus, p.hash, p.self, p.brands, p.err, p.readBy)
		return err
	})
}

func pause(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
