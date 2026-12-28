package scheduler_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/checks"
	"github.com/unkeyed/byname/internal/checks/checkstest"
	"github.com/unkeyed/byname/internal/config"
	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/engines/tregtest"
	"github.com/unkeyed/byname/internal/scheduler"
	"github.com/unkeyed/byname/internal/secretbox"
	"github.com/unkeyed/byname/internal/social"
	"github.com/unkeyed/byname/internal/sources"
	"github.com/unkeyed/byname/internal/testdb"
)

var now = time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC)

type env struct {
	db   *pgxpool.Pool
	treg *tregtest.Server
}

func setup(t *testing.T) *env {
	t.Helper()
	e := &env{db: testdb.New(t), treg: tregtest.New(t)}
	checkstest.Seed(t, e.process(nil).cfg, e.treg, nil)
	return e
}

type process struct {
	cfg    *config.Service
	checks *checks.Service
	sched  *scheduler.Scheduler
}

// process is one Byname process on the shared database.
func (e *env) process(ticks <-chan time.Time) process { return e.processIn(e.db, ticks) }

func (e *env) processIn(pool db.Pool, ticks <-chan time.Time) process {
	clock := func() time.Time { return now }
	cfg := config.New(pool, config.Options{Secrets: secretbox.ForTest(), TregBaseURL: e.treg.URL, Now: clock})
	c := checks.New(pool, cfg, checks.Options{Now: clock})
	return process{cfg, c, scheduler.New(c, cfg, scheduler.Options{Ticks: ticks, Now: clock})}
}

func (e *env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.db.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (e *env) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.db.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// settle waits for the jobs a tick started on their own goroutines: Run
// with a done context ticks once more and returns after waiting for them.
func settle(s *scheduler.Scheduler) {
	done, cancel := context.WithCancel(context.Background())
	cancel()
	s.Run(done)
}

func TestConcurrentSchedulersStartOneRun(t *testing.T) {
	e := setup(t)
	e.exec(t, `UPDATE instance_settings SET next_check_at = $1`, now.Add(-time.Minute))
	var wg sync.WaitGroup
	for range 2 {
		p := e.process(nil)
		wg.Go(func() {
			for range 3 {
				p.sched.Tick(context.Background())
			}
		})
	}
	wg.Wait()
	if n := e.count(t, `SELECT count(*) FROM run`); n != 1 {
		t.Fatalf("%d runs, want exactly 1 from two schedulers ticking together", n)
	}
	if n := e.count(t, `SELECT count(*) FROM run WHERE status = 'completed' AND trigger = 'scheduled'`); n != 1 {
		t.Fatal("the scheduled run did not complete")
	}
	if n := e.count(t, `SELECT count(*) FROM answer`); n != 12 || e.treg.Answers() != 12 {
		t.Fatalf("%d answers from %d calls, want 12 of each", n, e.treg.Answers())
	}
	if n := e.count(t, `SELECT count(*) FROM job_run WHERE job = 'ai_check'`); n != 1 {
		t.Fatalf("%d ai_check job rows, want 1", n)
	}
}

func TestMissedChecksCatchUpOnce(t *testing.T) {
	e := setup(t)
	e.exec(t, `UPDATE instance_settings SET last_check_at = $1, next_check_at = $2`, now.AddDate(0, 0, -12), now.AddDate(0, 0, -9))
	p := e.process(nil)
	for range 3 {
		p.sched.Tick(context.Background())
	}
	if n := e.count(t, `SELECT count(*) FROM run`); n != 1 {
		t.Fatalf("%d runs after a 12-day outage, want 1", n)
	}
	s, err := p.cfg.Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 11, 24, 6, 0, 0, 0, time.UTC); s.NextCheckAt == nil || !s.NextCheckAt.Equal(want) || !s.LastCheckAt.Equal(now) {
		t.Fatalf("next %v last %v, want next %v three days after the catch-up", s.NextCheckAt, s.LastCheckAt, want)
	}
}

func TestPausedChecksDoNotRun(t *testing.T) {
	e := setup(t)
	e.exec(t, `UPDATE instance_settings SET next_check_at = $1, checks_paused = true`, now.Add(-time.Minute))
	e.process(nil).sched.Tick(context.Background())
	if n := e.count(t, `SELECT count(*) FROM run`); n != 0 {
		t.Fatalf("%d runs while paused, want 0", n)
	}
}

func TestRunNowRunsOnTheSchedulerWithoutMovingTheSchedule(t *testing.T) {
	e := setup(t)
	next := now.Add(48 * time.Hour)
	e.exec(t, `UPDATE instance_settings SET next_check_at = $1`, next)
	p := e.process(make(chan time.Time))
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.sched.Run(ctx); close(done) }()
	defer func() { stop(); <-done }()

	run, created, err := p.checks.RunNow(context.Background())
	if err != nil || !created {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for e.count(t, `SELECT count(*) FROM run WHERE id = $1 AND status = 'completed'`, run.ID) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the run now run did not complete on the scheduler")
		}
		time.Sleep(20 * time.Millisecond)
	}
	s, _ := p.cfg.Settings(context.Background())
	if !s.NextCheckAt.Equal(next) || s.LastCheckAt != nil {
		t.Fatalf("next %v last %v, want the schedule untouched by run now", s.NextCheckAt, s.LastCheckAt)
	}
	if l := s.LastCheck; l == nil || l.RunID != run.ID || l.Trigger != "run_now" || l.Status != "completed" {
		t.Fatalf("last check = %+v, want the run now check reported though the schedule did not start it", l)
	}
	if n := s.NextCheck; n == nil || n.LocalDate != "2026-11-23" || n.LocalTime != "09:00" || n.DaysAway != 2 || n.ThenEveryDays != 3 {
		t.Fatalf("next check = %+v, want 2026-11-23 at 09:00, two days away, then every 3 days", n)
	}
	if _, err := p.cfg.SetPaused(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if s, _ := p.cfg.Settings(context.Background()); s.NextCheck != nil {
		t.Fatalf("next check = %+v while paused, want none", s.NextCheck)
	}
}

func TestStartResumesARunLeftRunning(t *testing.T) {
	e := setup(t)
	first := e.process(nil)
	run, _, err := first.checks.RunNow(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE run SET status = 'running', started_at = $1 WHERE id = $2`, now, run.ID)

	p := e.process(make(chan time.Time))
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.sched.Run(ctx); close(done) }()
	defer func() { stop(); <-done }()
	deadline := time.Now().Add(10 * time.Second)
	for e.count(t, `SELECT count(*) FROM run WHERE id = $1 AND status = 'completed'`, run.ID) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("start did not resume the running run")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if n := e.count(t, `SELECT count(*) FROM run`); n != 1 {
		t.Fatalf("%d runs, want the one resumed", n)
	}
}

func TestTickFetchesWhatTheCheckCited(t *testing.T) {
	e := setup(t)
	p := e.process(nil)
	clock := func() time.Time { return now }
	src := sources.New(e.db, p.cfg, sources.Options{Now: clock, Timeout: time.Second, HostDelay: time.Nanosecond})
	sched := scheduler.New(p.checks, p.cfg, scheduler.Options{Now: clock, Sources: src})
	if _, _, err := p.checks.RunNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	sched.Tick(context.Background())
	settle(sched)
	cited := e.count(t, `SELECT count(DISTINCT url) FROM citation`)
	if got := e.count(t, `SELECT count(*) FROM source_page`); cited == 0 || got != cited {
		t.Fatalf("source_page has %d rows, want one per cited URL (%d)", got, cited)
	}
	if n := e.count(t, `SELECT count(*) FROM job_run WHERE job = 'source_fetch' AND status = 'completed'`); n != 1 {
		t.Errorf("completed source_fetch jobs = %d, want 1", n)
	}
}

// slowSearch is a Search Console sync that runs until released.
type slowSearch struct {
	started chan struct{}
	release chan struct{}
	mu      sync.Mutex
	calls   int
}

func (s *slowSearch) SyncIfDue(context.Context) error {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	s.started <- struct{}{}
	<-s.release
	return nil
}

// TestSearchSyncDoesNotHoldUpChecks: a long Search Console backfill runs
// beside the checks, and never twice at once.
func TestSearchSyncDoesNotHoldUpChecks(t *testing.T) {
	e := setup(t)
	p := e.process(nil)
	search := &slowSearch{started: make(chan struct{}, 2), release: make(chan struct{})}
	sched := scheduler.New(p.checks, p.cfg, scheduler.Options{Now: func() time.Time { return now }, Search: search})
	ctx := context.Background()
	if _, _, err := p.checks.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { sched.Tick(ctx); sched.Tick(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("ticks waited for the Search Console sync")
	}
	<-search.started
	if n := e.count(t, `SELECT count(*) FROM run WHERE status = 'completed'`); n != 1 {
		t.Fatalf("completed runs while the sync ran = %d, want 1", n)
	}
	close(search.release)
	search.mu.Lock()
	defer search.mu.Unlock()
	if search.calls != 1 {
		t.Fatalf("syncs started = %d, want 1 while one was running", search.calls)
	}
}

type slowReview struct{ *slowSearch }

func (r slowReview) Tick(ctx context.Context) error { return r.SyncIfDue(ctx) }

func TestMCPReviewDoesNotHoldUpChecks(t *testing.T) {
	e := setup(t)
	p := e.process(nil)
	review := slowReview{&slowSearch{started: make(chan struct{}, 2), release: make(chan struct{})}}
	sched := scheduler.New(p.checks, p.cfg, scheduler.Options{Now: func() time.Time { return now }, MCPReview: review})
	ctx := context.Background()
	if _, _, err := p.checks.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	sched.Tick(ctx)
	<-review.started
	sched.Tick(ctx)
	if n := e.count(t, `SELECT count(*) FROM run WHERE status = 'completed'`); n != 1 {
		t.Fatalf("completed runs while the review ran = %d, want 1", n)
	}
	close(review.release)
	review.mu.Lock()
	defer review.mu.Unlock()
	if review.calls != 1 {
		t.Fatalf("reviews started = %d, want 1 while one was running", review.calls)
	}
}

// followed records the order the Search Console sync and site changes run.
type followed struct {
	mu    sync.Mutex
	steps []string
	done  chan struct{}
}

func (f *followed) add(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.steps = append(f.steps, s)
}

func (f *followed) SyncIfDue(context.Context) error {
	f.add("sync")
	return errors.New("Search Console answered 503")
}

func (f *followed) Tick(context.Context) error {
	f.add("changes")
	f.done <- struct{}{}
	return nil
}

// TestSiteChangesFollowTheSearchSync: each tick runs site changes after
// the Search Console sync, even one that failed.
func TestSiteChangesFollowTheSearchSync(t *testing.T) {
	e := setup(t)
	p := e.process(nil)
	f := &followed{done: make(chan struct{}, 1)}
	scheduler.New(p.checks, p.cfg, scheduler.Options{Now: func() time.Time { return now }, Search: f, Changes: f}).Tick(context.Background())
	select {
	case <-f.done:
	case <-time.After(30 * time.Second):
		t.Fatal("site changes never ran")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.Join(f.steps, ",") != "sync,changes" {
		t.Fatalf("steps = %v, want the sync then site changes", f.steps)
	}
}

// TestNothingPaidRunsBeforeOnboarding ticks every job on an instance set
// up all the way but for finishing onboarding, with a Treg token, social
// turned on and even a schedule that is due: no AI check, no social search
// and no other paid call happens until onboarding is finished. Model lists
// are free. Cited pages are fetched directly, for free, and only once a
// check has cited them, so the sources job is left out here: it would
// fetch the fixtures' real sites.
func TestNothingPaidRunsBeforeOnboarding(t *testing.T) {
	e := setup(t)
	p := e.process(nil)
	clock := func() time.Time { return now }
	var bsky atomic.Int32
	bluesky := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		bsky.Add(1)
		_, _ = w.Write([]byte(`{"posts":[]}`))
	}))
	t.Cleanup(bluesky.Close)
	mentions := social.New(e.db, p.cfg, social.Options{Now: clock, BaseURLs: map[social.Network]string{social.Bluesky: bluesky.URL}})
	sched := scheduler.New(p.checks, p.cfg, scheduler.Options{Now: clock, Social: mentions})
	if _, err := mentions.PutSettings(context.Background(), social.SettingsInput{Enabled: new(true), FetchEveryHours: 1, DigestCadence: social.Daily}); err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE instance_settings SET onboarded_at = NULL, next_check_at = $1`, now.Add(-time.Minute))
	e.treg.Reset()

	tick := func() {
		sched.Tick(context.Background())
		settle(sched)
	}
	tick()
	if n := e.treg.Answers(); n != 0 {
		t.Fatalf("%d paid Treg calls before onboarding was finished, want 0: %+v", n, e.treg.Calls())
	}
	if n := e.count(t, `SELECT count(*) FROM run`) + e.count(t, `SELECT count(*) FROM social_call`) + int(bsky.Load()); n != 0 {
		t.Fatalf("%d runs, social calls or Bluesky searches before onboarding was finished, want 0", n)
	}

	e.exec(t, `UPDATE instance_settings SET onboarded_at = $1, next_check_at = $2`, now, now.Add(-time.Minute))
	tick()
	if e.count(t, `SELECT count(*) FROM run`) != 1 || e.count(t, `SELECT count(*) FROM social_call WHERE route = 'treg'`) == 0 || bsky.Load() == 0 {
		t.Fatal("once onboarding was finished the tick ran no check or no social search")
	}
}

// Each entity's scheduler runs that entity's due check and no
// other's, and an entity that has not finished onboarding never queues
// one.
func TestEachEntityRunsItsOwnChecks(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	second, fresh := testdb.Entity(t, e.db), testdb.Entity(t, e.db)
	checkstest.Seed(t, e.processIn(second, nil).cfg, e.treg, nil)
	count := func(pool db.Pool, sql string) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(fresh, `SELECT count(*) FROM instance_settings WHERE next_check_at IS NULL AND onboarded_at IS NULL`); n != 1 {
		t.Fatal("a new entity has a check scheduled before its onboarding is finished")
	}
	for _, pool := range []db.Pool{e.db, second} {
		if _, err := pool.Exec(ctx, `UPDATE instance_settings SET next_check_at = $1`, now.Add(-time.Minute)); err != nil {
			t.Fatal(err)
		}
	}

	var wg sync.WaitGroup
	for _, pool := range []db.Pool{e.db, second, fresh} {
		p := e.processIn(pool, nil)
		wg.Go(func() {
			for range 3 {
				p.sched.Tick(ctx)
			}
		})
	}
	wg.Wait()
	for _, c := range []struct {
		name       string
		pool       db.Pool
		runs, asks int
	}{{"first", e.db, 1, 12}, {"second", second, 1, 12}, {"not onboarded", fresh, 0, 0}} {
		if n := count(c.pool, `SELECT count(*) FROM run WHERE status = 'completed' AND trigger = 'scheduled'`); n != c.runs {
			t.Errorf("%s entity: %d completed scheduled runs, want %d", c.name, n, c.runs)
		}
		if n := count(c.pool, `SELECT count(*) FROM answer`); n != c.asks {
			t.Errorf("%s entity: %d answers, want %d", c.name, n, c.asks)
		}
	}
	if n := count(fresh, `SELECT count(*) FROM instance_settings WHERE next_check_at IS NULL`); n != 1 {
		t.Error("ticking an entity that has not finished onboarding scheduled a check")
	}
	if e.treg.Answers() != 24 {
		t.Fatalf("Treg answered %d calls, want 12 for each onboarded entity", e.treg.Answers())
	}
}

type pruner struct {
	calls int
	err   error
}

// Prune counts prunes that had a live context, which leaves out the tick
// settle makes.
func (p *pruner) Prune(ctx context.Context) (int64, error) {
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	p.calls++
	return 0, p.err
}

func TestCrawlerHitsArePrunedDaily(t *testing.T) {
	e := setup(t)
	p := e.process(nil)
	hits := &pruner{err: errors.New("Postgres went away")}
	clock := now
	sched := scheduler.New(p.checks, p.cfg, scheduler.Options{Now: func() time.Time { return clock }, Crawlers: hits})
	tick := func() {
		sched.Tick(context.Background())
		settle(sched)
	}
	tick()
	hits.err = nil
	tick()
	tick()
	if hits.calls != 2 {
		t.Fatalf("prunes = %d, want the failed one and its retry", hits.calls)
	}
	clock = clock.Add(24 * time.Hour)
	tick()
	if hits.calls != 3 {
		t.Fatalf("prunes = %d, want one more a day later", hits.calls)
	}
}

// rounds is a sources job whose rounds each run do.
type rounds struct {
	running, peak, calls atomic.Int32
	do                   func(ctx context.Context, call int32)
}

func (r *rounds) Run(ctx context.Context) (int, error) {
	defer r.running.Add(-1)
	if n := r.running.Add(1); n > r.peak.Load() {
		r.peak.Store(n)
	}
	r.do(ctx, r.calls.Add(1))
	return 0, ctx.Err()
}

func within(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal(what)
	}
}

// A slow fetch round holds up no check, no second round runs beside it, and
// what a check cites meanwhile is fetched as soon as the round ends. A tick
// that ran no check adds no round of its own.
func TestCitedSourcesDoNotHoldUpChecks(t *testing.T) {
	for _, trigger := range []string{"run_now", "scheduled"} {
		t.Run(trigger, func(t *testing.T) {
			e := setup(t)
			ticks := make(chan time.Time)
			p := e.process(nil)
			release, fetched := make(chan struct{}), make(chan int, 8)
			started := make(chan struct{})
			src := &rounds{do: func(ctx context.Context, call int32) {
				if call == 1 {
					close(started)
					<-release
				}
				var cited int
				_ = e.db.QueryRow(ctx, `SELECT count(*) FROM citation`).Scan(&cited)
				fetched <- cited
			}}
			sched := scheduler.New(p.checks, p.cfg, scheduler.Options{Ticks: ticks, Now: func() time.Time { return now }, Sources: src})
			ctx, stop := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { defer close(done); sched.Run(ctx) }()
			defer func() { stop(); <-done }()
			<-started
			if trigger == "run_now" {
				if _, _, err := p.checks.RunNow(ctx); err != nil {
					t.Fatal(err)
				}
			} else {
				e.exec(t, `UPDATE instance_settings SET next_check_at = $1`, now.Add(-time.Minute))
				ticks <- now
			}
			within(t, "the check waited for the fetch round", func() {
				for e.count(t, `SELECT count(*) FROM run WHERE status = 'completed' AND trigger = $1`, trigger) == 0 {
					time.Sleep(20 * time.Millisecond)
				}
			})
			// Taken only once the check's own tick is over.
			ticks <- now
			close(release)
			within(t, "no round followed for what the check cited", func() {
				<-fetched
				if cited := <-fetched; cited == 0 {
					t.Error("the round after the check began before its citations were stored")
				}
			})
			if src.peak.Load() != 1 {
				t.Fatalf("%d fetch rounds ran at once, want 1", src.peak.Load())
			}
		})
	}
}

func TestATickWithoutACheckQueuesNoRoundBehindARunningOne(t *testing.T) {
	e := setup(t)
	p := e.process(nil)
	started, release := make(chan struct{}), make(chan struct{})
	src := &rounds{do: func(_ context.Context, call int32) {
		if call == 1 {
			close(started)
			<-release
		}
	}}
	sched := scheduler.New(p.checks, p.cfg, scheduler.Options{Now: func() time.Time { return now }, Sources: src})
	sched.Tick(context.Background())
	<-started
	sched.Tick(context.Background())
	close(release)
	time.Sleep(200 * time.Millisecond)
	if n := src.calls.Load(); n != 1 {
		t.Fatalf("%d rounds, want the running one alone until the next tick", n)
	}
	sched.Tick(context.Background())
	settle(sched)
	if src.calls.Load() < 2 {
		t.Fatal("no round ran on the next tick")
	}
}

func TestAPanicWhileFetchingSourcesStopsNoLaterRound(t *testing.T) {
	e := setup(t)
	p := e.process(nil)
	src := &rounds{do: func(_ context.Context, call int32) {
		if call == 1 {
			panic("a page nobody expected")
		}
	}}
	sched := scheduler.New(p.checks, p.cfg, scheduler.Options{Now: func() time.Time { return now }, Sources: src})
	sched.Tick(context.Background())
	settle(sched)
	if _, _, err := p.checks.RunNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	sched.Tick(context.Background())
	settle(sched)
	if src.calls.Load() < 2 || e.count(t, `SELECT count(*) FROM run WHERE status = 'completed'`) != 1 {
		t.Fatalf("after a panic: %d rounds, want more than one and the check completed", src.calls.Load())
	}
}

// Shutdown ends a round and waits for it, and starts no other, even one a
// check asked for.
func TestShutdownStopsAndWaitsForTheFetchRound(t *testing.T) {
	e := setup(t)
	p := e.process(nil)
	started := make(chan struct{})
	var once sync.Once
	var ended atomic.Bool
	src := &rounds{do: func(ctx context.Context, _ int32) {
		once.Do(func() { close(started) })
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond)
		ended.Store(true)
	}}
	ticks := make(chan time.Time)
	sched := scheduler.New(p.checks, p.cfg, scheduler.Options{Ticks: ticks, Now: func() time.Time { return now }, Sources: src})
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() {
		<-started
		_, _, _ = p.checks.RunNow(ctx)
		for e.count(t, `SELECT count(*) FROM run WHERE status = 'completed'`) == 0 {
			time.Sleep(20 * time.Millisecond)
		}
		ticks <- now // taken once the check's own tick is over
		stop()
	}()
	within(t, "Run did not return once its context ended", func() { sched.Run(ctx) })
	if !ended.Load() || src.running.Load() != 0 {
		t.Fatal("Run returned while a fetch round was still going")
	}
	if n := src.calls.Load(); n != 1 {
		t.Fatalf("%d rounds, want none started once shutdown began", n)
	}
}

// Two replicas of two entities tick together over the same pages: each
// entity fetches each of its pages once.
func TestReplicasAndEntitiesFetchEachPageOnce(t *testing.T) {
	e := setup(t)
	second := testdb.Entity(t, e.db)
	checkstest.Seed(t, e.processIn(second, nil).cfg, e.treg, nil)
	var mu sync.Mutex
	hits := map[string]int{}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body>" + strings.Repeat("Northwind hosts Go APIs well. ", 40) + "</body></html>"))
	}))
	t.Cleanup(site.Close)
	ctx := context.Background()
	const pages = 10
	clock := func() time.Time { return now }
	var wg sync.WaitGroup
	for i, pool := range []db.Pool{e.db, second} {
		first := e.processIn(pool, nil)
		if _, _, err := first.checks.RunNow(ctx); err != nil {
			t.Fatal(err)
		}
		if err := first.checks.Work(ctx); err != nil {
			t.Fatal(err)
		}
		// The fixtures cite real sites, which a test must not reach.
		if _, err := pool.Exec(ctx, `DELETE FROM citation`); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO citation (answer_id, ord, url, domain, is_self)
			SELECT (SELECT min(id) FROM answer), n, $1 || n, 'site', false FROM generate_series(1, $2::int) n`, site.URL+"/"+string(rune('a'+i)), pages); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			p := e.processIn(pool, nil)
			src := sources.New(pool, p.cfg, sources.Options{AllowPrivate: true, HostDelay: time.Nanosecond, Now: clock})
			sched := scheduler.New(p.checks, p.cfg, scheduler.Options{Now: clock, Sources: src})
			wg.Go(func() {
				for range 3 {
					sched.Tick(ctx)
				}
				settle(sched)
			})
		}
	}
	wg.Wait()
	for path, n := range hits {
		if n != 1 {
			t.Errorf("%s fetched %d times, want once", path, n)
		}
	}
	if len(hits) != 2*pages {
		t.Fatalf("%d pages fetched, want %d", len(hits), 2*pages)
	}
}

// hangLists makes the fake Treg accept a model list request and not answer.
func (e *env) hangLists(t *testing.T) (asked chan struct{}, answer func()) {
	t.Helper()
	asked, release := make(chan struct{}, 8), make(chan struct{})
	answer = sync.OnceFunc(func() { close(release) })
	t.Cleanup(answer)
	e.treg.Before(func(c tregtest.Call) *tregtest.Refusal {
		if strings.HasSuffix(c.Tool, "-models") {
			asked <- struct{}{}
			<-release
		}
		return nil
	})
	return asked, answer
}

func TestAHungModelListDoesNotHoldUpChecks(t *testing.T) {
	scheduler.WaitForModels(t, 10*time.Millisecond)
	e := setup(t)
	p := e.process(nil)
	asked, answer := e.hangLists(t)
	ctx := context.Background()
	if _, _, err := p.checks.RunNow(ctx); err != nil {
		t.Fatal(err)
	}
	within(t, "the check waited for the model lists", func() { p.sched.Tick(ctx); p.sched.Tick(ctx) })
	<-asked
	if n := e.count(t, `SELECT count(*) FROM run WHERE status = 'completed'`); n != 1 {
		t.Fatalf("completed runs while the model list hung = %d, want 1", n)
	}
	answer()
	settle(p.sched)
	if n := e.count(t, `SELECT count(*) FROM job_run WHERE job = 'model_refresh'`); n != 1 {
		t.Fatalf("%d model list refreshes, want the one that was slow", n)
	}
}

// A model that left the list is paused before the check the same tick
// starts, so the check does not ask it.
func TestACheckSkipsAModelTheSameTickFindsGone(t *testing.T) {
	e := setup(t)
	e.exec(t, `UPDATE surface_model SET model = 'gemini-3-retired' WHERE model = $1`, checkstest.Pairs["gemini_cli"])
	p := e.process(nil)
	if _, _, err := p.checks.RunNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	p.sched.Tick(context.Background())
	if n := e.count(t, `SELECT count(*) FROM answer a JOIN surface_model m ON m.id = a.surface_model_id WHERE m.model = 'gemini-3-retired'`); n != 0 {
		t.Fatalf("%d answers asked of a model that has left, want none", n)
	}
	if n := e.count(t, `SELECT count(*) FROM answer`); n != 10 {
		t.Fatalf("%d answers, want 10 from the five models left", n)
	}
}

type stuckPruner struct{ release chan struct{} }

func (p stuckPruner) Prune(context.Context) (int64, error) { <-p.release; return 0, nil }

func TestPruningDoesNotHoldUpChecks(t *testing.T) {
	e := setup(t)
	p := e.process(nil)
	hits := stuckPruner{make(chan struct{})}
	sched := scheduler.New(p.checks, p.cfg, scheduler.Options{Now: func() time.Time { return now }, Crawlers: hits})
	if _, _, err := p.checks.RunNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	within(t, "the check waited for pruning", func() { sched.Tick(context.Background()) })
	if n := e.count(t, `SELECT count(*) FROM run WHERE status = 'completed'`); n != 1 {
		t.Fatalf("completed runs while pruning = %d, want 1", n)
	}
	close(hits.release)
	settle(sched)
}
