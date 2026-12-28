package search_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/search"
	"github.com/unkeyed/byname/internal/search/searchtest"
)

// brandAnswers is everything read from the brand split, for both engines
// and over several ranges.
func (e *env) brandAnswers() string {
	e.t.Helper()
	var out []any
	for _, p := range []search.Provider{search.Google, search.Bing} {
		out = append(out, must(e.svc.Summary(e.ctx, p)))
		for _, r := range []search.Range{{}, {From: e.day(480)}, {From: e.day(40), To: e.day(5)}} {
			out = append(out, must(e.svc.Brand(e.ctx, p, r)))
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		e.t.Fatal(err)
	}
	return string(b)
}

// checkBrandAnswers fails unless the answers are the ones the stored
// queries themselves give, and leaves no split stored.
func (e *env) checkBrandAnswers(when string) string {
	e.t.Helper()
	got := e.brandAnswers()
	e.exec(`DELETE FROM search_brand_split`)
	if want := e.brandAnswers(); got != want {
		e.t.Fatalf("%s, the brand answers are\n%s\nwant what the queries add up to:\n%s", when, got, want)
	}
	return got
}

// storeSplits runs the scheduler's tick and fails unless reads then use
// the split it stored, shown by spoiling it for a moment.
func (e *env) storeSplits() {
	e.t.Helper()
	if err := e.svc.SyncIfDue(e.ctx); err != nil {
		e.t.Fatal(err)
	}
	truth := e.brandAnswers()
	const shift = `UPDATE search_brand_split SET brand_clicks = array(SELECT c + $1 FROM unnest(brand_clicks) WITH ORDINALITY u (c, n) ORDER BY n)`
	e.exec(shift, 1000000)
	if e.brandAnswers() == truth {
		e.t.Fatal("the brand answers did not come from the stored split")
	}
	e.exec(shift, -1000000)
}

func newBrandEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	for n := 60; n >= 1; n-- {
		for _, property := range []string{domainProperty, prefixProperty} {
			e.fake.SetRows(property,
				searchtest.Row{Date: e.day(n), Query: "fernhollow pricing", Page: prefixProperty, Clicks: n, Impressions: 100, Position: 1},
				searchtest.Row{Date: e.day(n), Query: "go api hosting", Page: prefixProperty, Clicks: 2*n + len(property), Impressions: 300, Position: 6})
		}
	}
	e.fake.SetFirstIncomplete(e.day(2))
	e.seedBing()
	e.connectServiceAccount(domainProperty)
	e.connectBing()
	return e
}

func TestStoredBrandSplitNeverGoesStale(t *testing.T) {
	const insert = `INSERT INTO search_query_stats (provider, site, first_day, last_day, query, clicks, impressions, position, is_final)
		VALUES ('google', $1, $2, $2, 'fernhollow login', 77, 80, 1, true)`
	for _, c := range []struct {
		name   string
		change func(e *env)
		same   bool // the change leaves the answers as they were
	}{
		{name: "nothing", same: true, change: func(*env) {}},
		{name: "terms set", change: func(e *env) { must(e.cfg.SetBrandedTerms(e.ctx, []string{"API Hosting"})) }},
		{name: "brand renamed, which the default terms follow", change: func(e *env) {
			e.exec(`UPDATE brand SET name = 'Go API', aliases = '{}' WHERE kind = 'self'`)
		}},
		{name: "site changed", change: func(e *env) {
			must(e.svc.SetSite(e.ctx, search.Google, search.SiteInput{Site: prefixProperty}))
			e.sync()
		}},
		{name: "site changed and not synced yet", change: func(e *env) {
			must(e.svc.SetSite(e.ctx, search.Google, search.SiteInput{Site: prefixProperty}))
		}},
		{name: "disconnected", same: true, change: func(e *env) {
			if err := e.svc.Disconnect(e.ctx, search.Google); err != nil {
				e.t.Fatal(err)
			}
		}},
		{name: "partial days rewritten by a sync", change: func(e *env) {
			for n := 2; n >= 1; n-- {
				e.fake.SetRows(domainProperty, searchtest.Row{Date: e.day(n), Query: "fernhollow outage", Page: prefixProperty, Clicks: 900, Impressions: 5000, Position: 1})
			}
			e.fake.SetFirstIncomplete(e.day(0))
			e.sync()
		}},
		{name: "a row inserted by a release without the split", change: func(e *env) { e.exec(insert, domainProperty, e.day(9)) }},
		{name: "rows updated", change: func(e *env) { e.exec(`UPDATE search_query_stats SET clicks = clicks + 1`) }},
		{name: "rows deleted", change: func(e *env) { e.exec(`DELETE FROM search_query_stats WHERE first_day > $1`, e.day(20)) }},
		{name: "rows truncated", change: func(e *env) { e.exec(`TRUNCATE search_query_stats`) }},
		{name: "a write rolled back", same: true, change: func(e *env) {
			tx := must(e.db.Begin(e.ctx))
			if _, err := tx.Exec(e.ctx, insert, domainProperty, e.day(9)); err != nil {
				e.t.Fatal(err)
			}
			if err := tx.Rollback(e.ctx); err != nil {
				e.t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newBrandEnv(t)
			e.storeSplits()
			before := e.brandAnswers()
			c.change(e)
			if after := e.checkBrandAnswers("right after the change"); (after == before) != c.same {
				t.Fatalf("answers unchanged = %v, want %v", after == before, c.same)
			}
			if err := e.svc.SyncIfDue(e.ctx); err != nil {
				t.Fatal(err)
			}
			if n := e.count(`SELECT count(*) FROM search_brand_split`); n != 2 {
				t.Fatalf("splits stored by the next tick = %d, want one per engine", n)
			}
			e.checkBrandAnswers("once the next tick stored the split")
		})
	}
}

// A tick with every split stored and no sync due only looks: one
// connection for the schedule, one for the terms and one for each engine's
// split, and none for the lock.
func TestIdleTickWithSplitsStoredTakesNoLock(t *testing.T) {
	e := newBrandEnv(t)
	e.storeSplits()
	before := e.db.Stat().AcquireCount()
	if err := e.svc.SyncIfDue(e.ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.db.Stat().AcquireCount() - before; got != 4 {
		t.Fatalf("idle tick acquired %d connections, want 4", got)
	}
}

// A sync that has written but not committed must not leave behind a split
// added up without its rows.
func TestBrandSplitWaitsForAWriteUnderWay(t *testing.T) {
	e := newBrandEnv(t)
	e.storeSplits()
	e.exec(`DELETE FROM search_brand_split`)
	tx := must(e.db.Begin(e.ctx))
	defer tx.Rollback(e.ctx)
	if _, err := tx.Exec(e.ctx, `UPDATE search_query_stats SET clicks = clicks + 5`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- e.svc.SyncIfDue(e.ctx) }()
	waiting := func() bool {
		return e.count(`SELECT count(*) FROM pg_locks WHERE NOT granted AND mode = 'ShareLock' AND relation = 'search_query_stats'::regclass
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`) > 0
	}
	for deadline := time.Now().Add(10 * time.Second); !waiting(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the split was not held back by the uncommitted write")
		}
	}
	e.brandAnswers() // reads do not wait
	if err := tx.Commit(e.ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM search_brand_split`); n != 2 {
		t.Fatalf("splits stored = %d, want one per engine", n)
	}
	e.checkBrandAnswers("after the write committed")
}

// A write drops the split of the entity whose table it wrote to, whatever
// the writer's search_path.
func TestBrandSplitIsDroppedPerEntity(t *testing.T) {
	e := newEnv(t)
	schemas := []string{"public", must(db.CreateEntity(e.ctx, e.db, "Second", "second")).Schema.String()}
	for i, written := range schemas {
		for _, s := range schemas {
			e.exec(fmt.Sprintf(`INSERT INTO %s.search_brand_split VALUES ('google', 'x', '{}', '{}', '{}', '{}', '{}') ON CONFLICT DO NOTHING`, s))
		}
		e.exec(fmt.Sprintf(`INSERT INTO %s.search_query_stats (provider, site, first_day, last_day, query, clicks, impressions, position, is_final)
			VALUES ('google', 'x', '2026-01-01', '2026-01-01', 'q', 1, 1, 1, true)`, written))
		for j, s := range schemas {
			if n := e.count(fmt.Sprintf(`SELECT count(*) FROM %s.search_brand_split`, s)); (n == 0) != (i == j) {
				t.Errorf("after a write to %s, %s has %d splits", written, s, n)
			}
		}
	}
}
