package checks_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/checks"
	"github.com/unkeyed/byname/internal/checks/checkstest"
	"github.com/unkeyed/byname/internal/config"
	"github.com/unkeyed/byname/internal/engines/tregtest"
	"github.com/unkeyed/byname/internal/secretbox"
	"github.com/unkeyed/byname/internal/testdb"
)

const (
	claudeLive     = "dataforseo.x.ai-optimization-claude-llm-responses-live"
	perplexityLive = "dataforseo.x.ai-optimization-perplexity-llm-responses-live"
)

type env struct {
	db     *pgxpool.Pool
	config *config.Service
	checks *checks.Service
	treg   *tregtest.Server
	slept  []time.Duration
}

func setup(t *testing.T, mod func(*config.Settings)) *env {
	t.Helper()
	e := &env{db: testdb.New(t), treg: tregtest.New(t)}
	e.config = config.New(e.db, config.Options{Secrets: secretbox.ForTest(), TregBaseURL: e.treg.URL})
	checkstest.Seed(t, e.config, e.treg, mod)
	e.checks = e.restart()
	return e
}

// restart is a new process on the same database.
func (e *env) restart() *checks.Service {
	return checks.New(e.db, e.config, checks.Options{Sleep: func(_ context.Context, d time.Duration) error {
		e.slept = append(e.slept, d)
		return nil
	}})
}

func (e *env) runNow(t *testing.T) int64 {
	t.Helper()
	run, created, err := e.checks.RunNow(context.Background())
	if err != nil || !created || run.Status != checks.Queued {
		t.Fatalf("run now: %+v created %v: %v", run, created, err)
	}
	return run.ID
}

type runRow struct {
	Status       checks.Status
	Spend        float64
	Missing      int
	Error        string
	RefusalCode  string
	Answers      int
	Failed       int
	JobStatus    string
	JobTrigger   string
	FinishedAtOK bool
}

func (e *env) run(t *testing.T, id int64) runRow {
	t.Helper()
	var r runRow
	err := e.db.QueryRow(context.Background(), `SELECT r.status, r.spend_usd::float8, r.spend_missing_calls, coalesce(r.error, ''),
			coalesce(r.refusal_code, ''), (SELECT count(*) FROM answer WHERE run_id = r.id),
			(SELECT count(*) FROM answer WHERE run_id = r.id AND status = 'failed'), j.status, j.trigger, r.finished_at IS NOT NULL
		FROM run r JOIN job_run j ON j.run_id = r.id WHERE r.id = $1`, id).
		Scan(&r.Status, &r.Spend, &r.Missing, &r.Error, &r.RefusalCode, &r.Answers, &r.Failed, &r.JobStatus, &r.JobTrigger, &r.FinishedAtOK)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func near(a, b float64) bool { return a-b < 1e-9 && b-a < 1e-9 }

func TestRunCheckStoresEveryAnswer(t *testing.T) {
	ctx := context.Background()
	e := setup(t, func(s *config.Settings) { s.Concurrency = 4 })
	e.treg.SetCost(perplexityLive, nil)

	id := e.runNow(t)
	again, created, err := e.checks.RunNow(ctx)
	if err != nil || created || again.ID != id {
		t.Fatalf("second run now = %+v created %v %v, want the queued run back", again, created, err)
	}
	if err := e.checks.Work(ctx); err != nil {
		t.Fatal(err)
	}

	r := e.run(t, id)
	if r.Status != checks.Completed || r.Answers != 12 || r.Failed != 0 || r.JobStatus != "completed" || r.JobTrigger != "run_now" || !r.FinishedAtOK {
		t.Fatalf("run = %+v, want completed with 2 questions x 6 pairs and its job_run completed", r)
	}
	if !near(r.Spend, 0.10) || r.Missing != 2 {
		t.Fatalf("spend %v with %d missing, want $0.10 from 10 priced calls and Perplexity's 2 calls counted missing, not $0", r.Spend, r.Missing)
	}
	if n := e.treg.Answers(); n != 12 {
		t.Fatalf("Treg got %d answer calls, want 12", n)
	}
	for _, c := range e.treg.Calls() {
		if !strings.HasSuffix(c.Tool, "-models") && (!strings.HasPrefix(c.IdempotencyKey, fmt.Sprintf("byname/run-%d/q-", id)) || !strings.HasSuffix(c.IdempotencyKey, "/1")) {
			t.Errorf("idempotency key %q, want byname/run-%d/q-<id>/sm-<id>/1", c.IdempotencyKey, id)
		}
	}

	type answer struct {
		surface, model, endpoint, fidelity, reported string
		mentioned, cited                             bool
		position                                     *int
		cost                                         *float64
		mentions, citations                          string
	}
	rows, err := e.db.Query(ctx, `SELECT m.surface_key, coalesce(m.model, ''), a.endpoint, a.fidelity, a.reported_model,
			a.mentioned, a.cited, a.position, a.cost_usd::float8,
			coalesce((SELECT string_agg(b.name || '@' || coalesce(bm.position::text, '-'), ' ' ORDER BY bm.position NULLS LAST)
				FROM brand_mention bm JOIN brand b ON b.id = bm.brand_id WHERE bm.answer_id = a.id), ''),
			coalesce((SELECT string_agg(c.domain || CASE WHEN c.is_self THEN '(self)' ELSE '' END, ' ' ORDER BY c.ord)
				FROM citation c WHERE c.answer_id = a.id), '')
		FROM answer a JOIN surface_model m ON m.id = a.surface_model_id
		JOIN question q ON q.id = a.question_id
		WHERE a.run_id = $1 AND q.ord = 0`, id)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]answer{}
	for rows.Next() {
		var a answer
		if err := rows.Scan(&a.surface, &a.model, &a.endpoint, &a.fidelity, &a.reported, &a.mentioned, &a.cited, &a.position, &a.cost, &a.mentions, &a.citations); err != nil {
			t.Fatal(err)
		}
		got[a.surface] = a
	}
	claude := got["claude_code"]
	if claude.endpoint != claudeLive || claude.fidelity != "model_match" || claude.model != "claude-sonnet-5-5" || claude.reported != "claude-sonnet-4-5-20250929" {
		t.Errorf("claude code answer = %+v, want its endpoint, fidelity, requested and reported model stored", claude)
	}
	if !claude.mentioned || !claude.cited || claude.position == nil || *claude.position != 1 ||
		claude.mentions != "Northwind@1 Contoso@2 Redis@-" || claude.citations != "docs.example.org northwind.example(self)" {
		t.Errorf("claude code answer = %+v, want Northwind #1 and cited, Contoso #2, Redis without a position", claude)
	}
	if claude.cost == nil || !near(*claude.cost, 0.01) {
		t.Errorf("claude code cost = %v, want 0.01", claude.cost)
	}
	perplexity := got["perplexity_app"]
	if perplexity.cost != nil || perplexity.mentioned || perplexity.fidelity != "approximation" || perplexity.endpoint != perplexityLive {
		t.Errorf("perplexity answer = %+v, want no cost, not mentioned, an approximation", perplexity)
	}
	if ov := got["google_ai_overview"]; !ov.mentioned || !ov.cited || ov.fidelity != "app" || ov.model != "" {
		t.Errorf("AI Overview answer = %+v, want Northwind named and cited, labeled app", ov)
	}
	if bing := got["bing_ai_mode"]; bing.mentioned || bing.position != nil || bing.mentions != "" {
		t.Errorf("Bing AI Mode answer = %+v, want nobody on the brand table named", bing)
	}

	var raw string
	if err := e.db.QueryRow(ctx, `SELECT raw->>'status_code' FROM answer WHERE run_id = $1 AND endpoint = $2 LIMIT 1`, id, claudeLive).Scan(&raw); err != nil || raw != "20000" {
		t.Errorf("raw = %q %v, want the provider body stored as jsonb", raw, err)
	}
}

func TestSpendCapStopsQueueing(t *testing.T) {
	ctx := context.Background()
	e := setup(t, func(s *config.Settings) { s.SpendCapRunUSD = 0.025 })
	id := e.runNow(t)
	if err := e.checks.Work(ctx); err != nil {
		t.Fatal(err)
	}
	r := e.run(t, id)
	if n := e.treg.Answers(); n != 3 || r.Answers != 3 {
		t.Fatalf("%d calls and %d answers, want 3: $0.01 each stops queueing once $0.03 passes the $0.025 cap", n, r.Answers)
	}
	if r.Status != checks.Capped || r.JobStatus != "capped" || r.Error != "stopped asking questions at $0.03; the spend cap for one check is $0.03" {
		t.Fatalf("run = %+v, want capped with the cap named", r)
	}
}

func TestMonthlyCapStopsARunBeforeItStarts(t *testing.T) {
	ctx := context.Background()
	e := setup(t, func(s *config.Settings) { s.SpendCapMonthUSD = new(0.05) })
	first := e.runNow(t)
	if err := e.checks.Work(ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.run(t, first); r.Status != checks.Capped || r.Answers != 5 || r.Error != "stopped asking questions: checks and social searches have spent $0.05 this month; the monthly spend cap is $0.05" {
		t.Fatalf("first run = %+v, want capped by the month after 5 calls", r)
	}
	second := e.runNow(t)
	if err := e.checks.Work(ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.run(t, second); r.Status != checks.Capped || r.Answers != 0 {
		t.Fatalf("second run = %+v, want capped before asking anything", r)
	}
}

func TestMonthlyCapCountsSocialSearches(t *testing.T) {
	ctx := context.Background()
	e := setup(t, func(s *config.Settings) { s.SpendCapMonthUSD = new(0.05) })
	if _, err := e.db.Exec(ctx, `INSERT INTO social_call (network, route, term, tool, status, cost_usd, called_at)
		VALUES ('x', 'treg', 'northwind', 'anyapi.x.search.posts', 'ok', 0.05, now())`); err != nil {
		t.Fatal(err)
	}
	id := e.runNow(t)
	if err := e.checks.Work(ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.run(t, id); r.Status != checks.Capped || r.Answers != 0 || !strings.Contains(r.Error, "social searches") {
		t.Fatalf("run = %+v, want capped before asking anything, since social searches spent the month's cap", r)
	}
}

func TestMonthlyCapCountsSocialSearchesDuringACheck(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.SpendCapMonthUSD = new(0.05) })
	id := e.runNow(t)
	var once sync.Once
	e.treg.Before(func(c tregtest.Call) *tregtest.Refusal {
		once.Do(func() {
			if _, err := e.db.Exec(t.Context(), `INSERT INTO social_call (network, route, term, tool, status, cost_usd, called_at)
				VALUES ('x', 'treg', 'northwind', 'anyapi.x.search.posts', 'ok', 0.04, now())`); err != nil {
				t.Error(err)
			}
		})
		return nil
	})
	if err := e.checks.Work(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r := e.run(t, id); r.Status != checks.Capped || r.Answers != 1 {
		t.Fatalf("run = %+v, want only the answer in flight when social spent four cents", r)
	}
}

func TestTregRefusalStopsTheRun(t *testing.T) {
	ctx := context.Background()
	e := setup(t, nil)
	var mu sync.Mutex
	answers := 0
	e.treg.Before(func(c tregtest.Call) *tregtest.Refusal {
		if strings.HasSuffix(c.Tool, "-models") {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		if answers++; answers > 2 {
			return &tregtest.Refusal{Status: 402, Code: "insufficient_balance"}
		}
		return nil
	})
	id := e.runNow(t)
	if err := e.checks.Work(ctx); err != nil {
		t.Fatal(err)
	}
	r := e.run(t, id)
	if r.Status != checks.Refused || r.RefusalCode != "insufficient_balance" || r.JobStatus != "refused" {
		t.Fatalf("run = %+v, want refused with Treg's code", r)
	}
	if r.Answers != 2 || r.Failed != 0 || e.treg.Answers() != 3 {
		t.Fatalf("%d answers, %d failed, %d calls; want the 2 before the refusal, no failed answer, and no call after it", r.Answers, r.Failed, e.treg.Answers())
	}
}

func TestRateLimitBacksOff(t *testing.T) {
	ctx := context.Background()
	e := setup(t, nil)
	refused := false
	e.treg.Before(func(c tregtest.Call) *tregtest.Refusal {
		if c.Tool == claudeLive && !refused {
			refused = true
			return &tregtest.Refusal{Status: 429, Code: "org_rate_limit"}
		}
		return nil
	})
	id := e.runNow(t)
	if err := e.checks.Work(ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.run(t, id); r.Status != checks.Completed || r.Answers != 12 || r.Failed != 0 || len(e.slept) != 1 {
		t.Fatalf("run = %+v after %d waits, want completed after waiting once", r, len(e.slept))
	}
}

// claudeCell is one question's answer on the Claude pair, with the
// idempotency keys Treg was asked with, in order.
type claudeCell struct {
	status, err string
	attempts    int
	cost        *float64
	keys        []string
}

// claudeCells reads the seeded questions' answers on the Claude pair in run
// id, in question order.
func (e *env) claudeCells(t *testing.T, id int64) []claudeCell {
	t.Helper()
	rows, err := e.db.Query(context.Background(), `SELECT question_id, surface_model_id, status, error, attempts, cost_usd::float8
		FROM answer WHERE run_id = $1 AND endpoint = $2 ORDER BY question_id`, id, claudeLive)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []claudeCell
	for rows.Next() {
		var q, sm int64
		var c claudeCell
		if err := rows.Scan(&q, &sm, &c.status, &c.err, &c.attempts, &c.cost); err != nil {
			t.Fatal(err)
		}
		cell := fmt.Sprintf("byname/run-%d/q-%d/sm-%d/", id, q, sm)
		for _, call := range e.treg.Calls() {
			if n, ok := strings.CutPrefix(call.IdempotencyKey, cell); ok {
				c.keys = append(c.keys, n)
			}
		}
		out = append(out, c)
	}
	if rows.Err() != nil || len(out) != 2 {
		t.Fatalf("%d Claude answers, %v; want one per question", len(out), rows.Err())
	}
	return out
}

func TestALostAnswerIsReplayedAndPaidOnce(t *testing.T) {
	e := setup(t, nil)
	lost, busy := false, 0
	e.treg.Lose(func(c tregtest.Call) bool {
		first := c.Tool == claudeLive && !lost
		lost = lost || first
		return first
	})
	e.treg.Before(func(c tregtest.Call) *tregtest.Refusal {
		if c.Replay && busy < 2 {
			busy++
			return &tregtest.Refusal{Status: 409, Code: "idempotency_in_progress", RetryAfterS: 5}
		}
		return nil
	})
	id := e.runNow(t)
	if err := e.checks.Work(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := e.run(t, id); r.Status != checks.Completed || r.Answers != 12 || r.Failed != 0 || !near(r.Spend, 0.12) {
		t.Fatalf("run = %+v, want completed with 12 answers for $0.12", r)
	}
	// The hooks refuse the replay twice, as Treg does while the first call
	// still runs, before it hands over the answer.
	got := e.claudeCells(t, id)[0]
	if !slices.Equal(got.keys, []string{"1", "1", "1", "1"}) || got.status != "ok" || got.attempts != 2 || got.cost == nil || !near(*got.cost, 0.01) {
		t.Errorf("the lost answer = %+v, want it replayed with its first key and its $0.01 stored", got)
	}
	if paid := e.treg.Answers(); paid != 12 {
		t.Errorf("%d paid calls, want 12: the lost answer is not bought again", paid)
	}
	if !slices.Equal(e.slept, []time.Duration{5 * time.Second, 5 * time.Second}) {
		t.Errorf("slept %v, want Treg's Retry-After each time", e.slept)
	}
}

func TestAFailedAnswerIsAskedAgainWithANewKey(t *testing.T) {
	e := setup(t, nil)
	failed := false
	e.treg.Reply(func(c tregtest.Call) []byte {
		if c.Tool == claudeLive && !failed {
			failed = true
			return []byte(`{"status_code":50000,"status_message":"Internal Error."}`)
		}
		return nil
	})
	id := e.runNow(t)
	if err := e.checks.Work(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := e.claudeCells(t, id)[0]; !slices.Equal(got.keys, []string{"1", "2"}) || got.status != "ok" || got.attempts != 2 {
		t.Errorf("after a provider failure = %+v, want a second call under a new key", got)
	}
}

// Treg keeps an answer under its key for a day, but not every answer: one
// that was too large or lost leaves a key that only ever says so.
func TestAnAnswerTregNoLongerHasIsAskedAgainWithANewKey(t *testing.T) {
	e := setup(t, nil)
	codes := []string{"idempotency_response_lost", "idempotency_response_too_large", "idempotency_response_not_retained", "idempotency_outcome_unknown"}
	refused := map[string]string{}
	e.treg.Before(func(c tregtest.Call) *tregtest.Refusal {
		cell, first := strings.CutSuffix(c.IdempotencyKey, "/1")
		if !first || len(refused) == len(codes) {
			return nil
		}
		refused[cell] = codes[len(refused)]
		return &tregtest.Refusal{Status: 410, Code: refused[cell]}
	})
	id := e.runNow(t)
	if err := e.checks.Work(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := e.run(t, id); r.Status != checks.Completed || r.Answers != 12 || r.Failed != 0 {
		t.Fatalf("run = %+v, want completed with every answer", r)
	}
	keys := map[string]int{}
	for _, c := range e.treg.Calls() {
		keys[c.IdempotencyKey]++
	}
	if len(refused) != len(codes) {
		t.Fatalf("exercised %d of %d lost-answer refusals", len(refused), len(codes))
	}
	for cell, code := range refused {
		if keys[cell+"/1"] != 1 || keys[cell+"/2"] != 1 {
			t.Errorf("%s: %d calls with the first key and %d with a second, want one each", code, keys[cell+"/1"], keys[cell+"/2"])
		}
	}
}

// A refusal about one call leaves that answer failed. The others are asked.
func TestARefusalOfOneCallDoesNotStopTheRun(t *testing.T) {
	for _, tc := range []struct {
		code  string
		http  int
		waits time.Duration
		calls int
	}{
		{"idempotency_in_progress", 409, 30 * time.Second, 7},
		{"route_max_cost", 402, 0, 1},
	} {
		t.Run(tc.code, func(t *testing.T) {
			e := setup(t, nil)
			e.treg.Before(func(c tregtest.Call) *tregtest.Refusal {
				if c.Tool != claudeLive {
					return nil
				}
				return &tregtest.Refusal{Status: tc.http, Code: tc.code}
			})
			id := e.runNow(t)
			if err := e.checks.Work(context.Background()); err != nil {
				t.Fatal(err)
			}
			if r := e.run(t, id); r.Status != checks.Completed || r.Answers != 12 || r.Failed != 2 {
				t.Fatalf("run = %+v, want completed with only the 2 Claude answers failed", r)
			}
			for _, got := range e.claudeCells(t, id) {
				if got.status != "failed" || !strings.Contains(got.err, tc.code) || got.attempts != 1 || len(got.keys) != tc.calls || slices.Max(got.keys) != "1" {
					t.Errorf("answer = %+v, want failed with Treg's reason after %d calls with one key and no retry", got, tc.calls)
				}
			}
			var slept time.Duration
			for _, d := range e.slept {
				slept += d
			}
			if slept != 2*tc.waits {
				t.Errorf("waited %v over 2 answers, want %v each, the timeout of one call", slept, tc.waits)
			}
		})
	}
}

func TestKilledRunResumes(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Concurrency = 1 })
	e.treg.SetCost(perplexityLive, nil)
	ctx, kill := context.WithCancel(context.Background())
	var mu sync.Mutex
	calls := 0
	e.treg.Before(func(c tregtest.Call) *tregtest.Refusal {
		mu.Lock()
		defer mu.Unlock()
		if !strings.HasSuffix(c.Tool, "-models") {
			if calls++; calls == 5 {
				kill()
			}
		}
		return nil
	})
	id := e.runNow(t)
	if err := e.checks.Work(ctx); err != context.Canceled {
		t.Fatalf("work = %v, want context.Canceled", err)
	}
	if r := e.run(t, id); r.Status != checks.Running || r.Answers != 4 {
		t.Fatalf("after the kill: %+v, want running with the 4 answers stored before it", r)
	}

	after := e.restart()
	if err := after.Work(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := e.run(t, id)
	if r.Status != checks.Completed || r.Answers != 12 || r.Failed != 0 || !near(r.Spend, 0.10) || r.Missing != 2 {
		t.Fatalf("after resuming: %+v, want completed with 12 answers, $0.10 and 2 missing", r)
	}
	replays := 0
	for _, c := range e.treg.Calls() {
		if c.Replay {
			replays++
		}
	}
	if fresh := e.treg.Answers(); fresh != 12 || replays != 1 {
		t.Fatalf("%d paid calls and %d replays, want 12 and 1: the killed call is replayed by its idempotency key, not paid twice", fresh, replays)
	}
	var runs int
	if err := e.db.QueryRow(context.Background(), `SELECT count(*) FROM run`).Scan(&runs); err != nil || runs != 1 {
		t.Fatalf("%d runs, want 1", runs)
	}
}

func TestRunCompletesWhenTheDatabaseDropsItsConnections(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Concurrency = 4 })
	var mu sync.Mutex
	calls := 0
	e.treg.Before(func(c tregtest.Call) *tregtest.Refusal {
		mu.Lock()
		defer mu.Unlock()
		if strings.HasSuffix(c.Tool, "-models") {
			return nil
		}
		if calls++; calls == 5 {
			if _, err := e.db.Exec(context.Background(), `SELECT pg_terminate_backend(pid) FROM pg_stat_activity
				WHERE datname = current_database() AND pid <> pg_backend_pid()`); err != nil {
				t.Error(err)
			}
		}
		return nil
	})
	id := e.runNow(t)
	for pass := 0; pass < 3; pass++ {
		if err := e.checks.Work(context.Background()); err == nil {
			break
		}
	}
	if r := e.run(t, id); r.Status != checks.Completed || r.Answers != 12 || r.Failed != 0 {
		t.Fatalf("after the database dropped every connection mid-check: %+v, want completed with all 12 answers", r)
	}
}

type idlePool struct{ *pgxpool.Pool }

func (idlePool) Begin(context.Context) (pgx.Tx, error) {
	return nil, fmt.Errorf("idle worker opened a transaction")
}

func TestIdleWorkerSkipsLeaseTransaction(t *testing.T) {
	e := setup(t, nil)
	idle := checks.New(idlePool{e.db}, e.config, checks.Options{})
	if err := idle.Work(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.runNow(t)
	if err := e.checks.Work(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := idle.Work(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestAHungProcessHoldsACheckOnlyUntilItsLeasePasses(t *testing.T) {
	e := setup(t, nil)
	ctx := context.Background()
	id := e.runNow(t)
	if _, err := e.db.Exec(ctx, `UPDATE run SET lease_owner = 'hung', lease_until = now() + interval '1 hour' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := e.checks.Work(ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.run(t, id); r.Status != checks.Queued || e.treg.Answers() != 0 {
		t.Fatalf("while another process's lease is live: %+v and %d calls, want it left queued and untouched", r, e.treg.Answers())
	}
	if _, err := e.db.Exec(ctx, `UPDATE run SET lease_until = now() - interval '1 second' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := e.checks.Work(ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.run(t, id); r.Status != checks.Completed || r.Answers != 12 {
		t.Fatalf("after the hung process's lease passed: %+v, want completed with 12 answers", r)
	}
	var owner *string
	if err := e.db.QueryRow(ctx, `SELECT lease_owner FROM run WHERE id = $1`, id).Scan(&owner); err != nil || owner != nil {
		t.Fatalf("lease owner after the check = %v (%v), want it given back", owner, err)
	}
}

func TestAProcessThatLosesItsLeaseStopsAndTheNextResumes(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Concurrency = 1 })
	ctx := context.Background()
	short := func() *checks.Service {
		return checks.New(e.db, e.config, checks.Options{Lease: 300 * time.Millisecond, Sleep: func(context.Context, time.Duration) error { return nil }})
	}
	var id int64
	var mu sync.Mutex
	calls := 0
	e.treg.Before(func(c tregtest.Call) *tregtest.Refusal {
		if strings.HasSuffix(c.Tool, "-models") {
			return nil
		}
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 3 {
			if _, err := e.db.Exec(ctx, `UPDATE run SET lease_owner = 'other' WHERE id = $1`, id); err != nil {
				t.Error(err)
			}
		}
		time.Sleep(60 * time.Millisecond)
		return nil
	})
	id = e.runNow(t)
	err := short().Work(ctx)
	if err == nil || !strings.Contains(err.Error(), "another process took over") {
		t.Fatalf("work after losing the lease = %v, want it to stop because another process took over", err)
	}
	if r := e.run(t, id); r.Status != checks.Running || r.Answers >= 12 {
		t.Fatalf("after losing the lease: %+v, want it still running, unfinished", r)
	}
	if _, err := e.db.Exec(ctx, `UPDATE run SET lease_until = now() - interval '1 second' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := short().Work(ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.run(t, id); r.Status != checks.Completed || r.Answers != 12 || r.Failed != 0 {
		t.Fatalf("after the next process resumed it: %+v, want completed with 12 answers", r)
	}
}

// cells counts a run's answers by sample: how many question and pair
// cells hold each sample.
func (e *env) cells(t *testing.T, id int64) map[int]int {
	t.Helper()
	rows, err := e.db.Query(context.Background(), `SELECT sample, count(*) FROM answer WHERE run_id = $1 GROUP BY sample`, id)
	if err != nil {
		t.Fatal(err)
	}
	out := map[int]int{}
	for rows.Next() {
		var sample, n int
		if err := rows.Scan(&sample, &n); err != nil {
			t.Fatal(err)
		}
		out[sample] = n
	}
	return out
}

func TestEachQuestionIsAskedSamplesTimesAndResumesWithoutAskingTwice(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Concurrency = 1; s.Samples = 3 })
	ctx, kill := context.WithCancel(context.Background())
	var mu sync.Mutex
	calls := 0
	e.treg.Before(func(c tregtest.Call) *tregtest.Refusal {
		mu.Lock()
		defer mu.Unlock()
		if !strings.HasSuffix(c.Tool, "-models") {
			if calls++; calls == 20 {
				kill()
			}
		}
		return nil
	})
	id := e.runNow(t)
	if err := e.checks.Work(ctx); err != context.Canceled {
		t.Fatalf("work = %v, want context.Canceled", err)
	}
	if got := e.cells(t, id); got[1] != 12 || got[2] != 7 || got[3] != 0 {
		t.Fatalf("after the kill: cells per sample %v, want all 12 cells' first sample and 7 second samples", got)
	}
	if err := e.restart().Work(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := e.run(t, id)
	if got := e.cells(t, id); r.Status != checks.Completed || r.Answers != 36 || got[1] != 12 || got[2] != 12 || got[3] != 12 {
		t.Fatalf("after resuming: %+v with cells per sample %v, want completed with every one of 12 cells asked 3 times", r, got)
	}
	keys := map[string]int{}
	replays := 0
	for _, c := range e.treg.Calls() {
		if strings.HasSuffix(c.Tool, "-models") {
			continue
		}
		keys[c.IdempotencyKey]++
		if c.Replay {
			replays++
		}
	}
	if fresh := e.treg.Answers(); fresh != 36 || replays != 1 || len(keys) != 36 {
		t.Fatalf("%d paid calls, %d replays, %d distinct keys; want 36 paid, the killed call replayed once, and one key per question, pair and sample", fresh, replays, len(keys))
	}
	named := 0
	for k := range keys {
		if !strings.HasPrefix(k, fmt.Sprintf("byname/run-%d/q-", id)) || !strings.HasSuffix(k, "/1") {
			t.Errorf("idempotency key %q, want byname/run-%d/q-<id>/sm-<id>[/s-<sample>]/1", k, id)
		}
		if strings.Contains(k, "/s-") {
			named++
		}
	}
	if named != 24 {
		t.Errorf("%d keys name a sample, want the 24 of samples 2 and 3; sample 1 keeps the key from before samples", named)
	}
}

func TestSpendCapStopsWithEveryCellAskedOnceFirst(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.SpendCapRunUSD = 0.145; s.Samples = 3 })
	id := e.runNow(t)
	if err := e.checks.Work(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := e.run(t, id)
	if got := e.cells(t, id); r.Status != checks.Capped || r.Answers != 15 || got[1] != 12 || got[2] != 3 || got[3] != 0 {
		t.Fatalf("run = %+v with cells per sample %v; want capped after 15 calls at $0.01, every cell's first sample before any second", r, got)
	}
}

// Queuing a due check never holds a connection while it waits for another:
// on a pool of one, as a small database's background lane can be, it
// still queues the check.
func TestClaimingADueCheckNeedsOneConnectionAtATime(t *testing.T) {
	e := setup(t, nil)
	if _, err := e.db.Exec(context.Background(), `UPDATE instance_settings SET checks_paused = false, next_check_at = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	cfg := e.db.Config().Copy()
	cfg.MaxConns = 1
	one, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(one.Close)
	settings := config.New(one, config.Options{Secrets: secretbox.ForTest(), TregBaseURL: e.treg.URL})
	bounded, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	id, err := checks.New(one, settings, checks.Options{}).ClaimDue(bounded)
	if err != nil || id == 0 {
		t.Fatalf("claim due = %d, %v; want a queued check within 10s on one connection", id, err)
	}
}

func TestClaimDueIdleReadsOnlyTheSchedule(t *testing.T) {
	e := setup(t, nil)
	ctx := context.Background()
	now := time.Now()
	for _, tc := range []struct {
		name   string
		paused bool
		next   any
	}{
		{"paused", true, now.Add(-time.Hour)},
		{"unscheduled", false, nil},
		{"future", false, now.Add(time.Hour)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := e.db.Exec(ctx, `UPDATE instance_settings SET checks_paused = $1, next_check_at = $2`, tc.paused, tc.next); err != nil {
				t.Fatal(err)
			}
			before := e.db.Stat().AcquireCount()
			if id, err := e.checks.ClaimDue(ctx); err != nil || id != 0 {
				t.Fatalf("claim due = %d, %v; want no run", id, err)
			}
			if got := e.db.Stat().AcquireCount() - before; got != 1 {
				t.Fatalf("pool acquisitions = %d, want one schedule read", got)
			}
		})
	}
}

// hung is a Treg whose first calls on the Claude pair outlast the timeout.
// Treg still finishes and charges for them, and says a call is in progress
// when its key is used again before that.
type hung struct {
	mu    sync.Mutex
	hangs int
	// open holds the keys of calls still running, and paid counts the
	// charges per key.
	open map[string]bool
	paid map[string]int
}

// hangClaude makes the first n calls on the Claude pair hang, in a service
// that waits as long as Treg asks and gives each call one second, less than
// settings allow. before runs ahead of each call.
func (e *env) hangClaude(t *testing.T, n int, before func()) *hung {
	t.Helper()
	for _, q := range []string{`ALTER TABLE instance_settings DROP CONSTRAINT instance_settings_timeout_s_check`, `UPDATE instance_settings SET timeout_s = 1`} {
		if _, err := e.db.Exec(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	e.checks = checks.New(e.db, e.config, checks.Options{})
	h := &hung{hangs: n, open: map[string]bool{}, paid: map[string]int{}}
	e.treg.Before(func(c tregtest.Call) *tregtest.Refusal {
		if before != nil {
			before()
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.open[c.IdempotencyKey] {
			return &tregtest.Refusal{Status: 409, Code: "idempotency_in_progress", RetryAfterS: 1}
		}
		if c.Tool == claudeLive && h.hangs > 0 {
			h.hangs--
			h.open[c.IdempotencyKey] = true
			h.mu.Unlock()
			time.Sleep(1300 * time.Millisecond)
			h.mu.Lock()
			h.open[c.IdempotencyKey] = false
		}
		if !c.Replay {
			h.paid[c.IdempotencyKey]++
		}
		return nil
	})
	return h
}

// paidOnce checks that want calls were charged, each of them once.
func (h *hung) paidOnce(t *testing.T, want int) {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.paid) != want {
		t.Errorf("%d calls were paid for, want %d", len(h.paid), want)
	}
	for key, n := range h.paid {
		if n != 1 {
			t.Errorf("%s was paid for %d times", key, n)
		}
	}
}

func TestAHungAppIsAskedAfterTheOthers(t *testing.T) {
	e := setup(t, nil)
	e.hangClaude(t, 100, nil)
	id := e.runNow(t)
	if err := e.checks.Work(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := e.run(t, id); r.Status != checks.Completed || r.Answers != 12 || r.Failed != 2 {
		t.Fatalf("run = %+v, want completed with only the 2 Claude answers failed", r)
	}
	for _, got := range e.claudeCells(t, id) {
		if slices.Max(got.keys) != "1" || got.status != "failed" || got.attempts != 2 {
			t.Errorf("answer = %+v, want failed after 2 attempts with one key", got)
		}
	}
	// With one slot, the first timeout puts Claude's other calls last.
	first, others := 0, 0
	for _, c := range e.treg.Calls() {
		switch {
		case c.Tool != claudeLive:
			others++
		case others < 10:
			first++
		}
	}
	if others != 10 || first != 1 {
		t.Errorf("Claude was called %d times before the other apps' %d calls were done, want 1 and 10", first, others)
	}
}

func TestAnAppThatAnswersAgainLosesNothingAndIsPaidOnce(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Concurrency = 4; s.Samples = 2 })
	h := e.hangClaude(t, 2, nil)
	id := e.runNow(t)
	if err := e.checks.Work(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := e.run(t, id); r.Status != checks.Completed || r.Answers != 24 || r.Failed != 0 || !near(r.Spend, 0.24) {
		t.Fatalf("run = %+v, want completed with all 24 answers for $0.24", r)
	}
	h.paidOnce(t, 24)
}

// The call that ran out of time may have been paid for, so its answer is
// collected even though the cap was reached before its retry.
func TestACappedRunStillCollectsACallThatRanOutOfTime(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.SpendCapRunUSD = 0.025 })
	h := e.hangClaude(t, 1, nil)
	id := e.runNow(t)
	if err := e.checks.Work(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := e.run(t, id); r.Status != checks.Capped || r.Answers != 4 || r.Failed != 0 || !near(r.Spend, 0.04) {
		t.Fatalf("run = %+v, want capped with the 3 answers that reached the cap and the late one", r)
	}
	h.paidOnce(t, 4)
}

func TestARunKilledWhileARetryWaitsReplaysIt(t *testing.T) {
	e := setup(t, nil)
	ctx, kill := context.WithCancel(context.Background())
	var calls atomic.Int32
	h := e.hangClaude(t, 1, func() {
		if calls.Add(1) == 8 {
			kill()
		}
	})
	id := e.runNow(t)
	if err := e.checks.Work(ctx); err != context.Canceled {
		t.Fatalf("work = %v, want context.Canceled", err)
	}
	if r := e.run(t, id); r.Status != checks.Running || r.Answers != 6 || r.Failed != 0 {
		t.Fatalf("after the kill: %+v, want running with 6 answers and none yet for the call that ran out of time", r)
	}
	if err := checks.New(e.db, e.config, checks.Options{}).Work(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := e.run(t, id); r.Status != checks.Completed || r.Answers != 12 || r.Failed != 0 || !near(r.Spend, 0.12) {
		t.Fatalf("after resuming: %+v, want completed with 12 answers for $0.12", r)
	}
	h.paidOnce(t, 12)
}
