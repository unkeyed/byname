package results_test

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/checks/checkstest"
	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/results"
	"github.com/unkeyed/byname/internal/testdb"
)

// seedCited is one finished check of two questions on two pairs. The
// answers share pages, repeat one, cite nothing and fail.
const seedCited = `
	INSERT INTO question_set (version) VALUES (1);
	INSERT INTO question (set_id, ord, group_name, text) VALUES (1, 0, 'g', 'Which is the best one?'), (1, 1, 'g', 'Which is the best two?');
	INSERT INTO surface (key, enabled) VALUES ('claude_code', true) ON CONFLICT DO NOTHING;
	INSERT INTO surface_model (surface_key, model, fidelity) VALUES ('claude_code', 'm1', 'model_match'), ('claude_code', 'm2', 'model_match');
	INSERT INTO run (question_set_id, trigger, status, started_at) VALUES (1, 'run_now', 'completed', now() - interval '2 days');
	INSERT INTO answer (run_id, question_id, surface_model_id, endpoint, fidelity, status, attempts, mentioned, cited)
		VALUES (1, 1, 1, 'e', 'model_match', 'ok', 1, false, true), (1, 2, 1, 'e', 'model_match', 'ok', 1, false, false),
			(1, 1, 2, 'e', 'model_match', 'ok', 1, false, false), (1, 2, 2, 'e', 'model_match', 'failed', 1, false, false);
	INSERT INTO citation (answer_id, ord, url, domain, is_self) VALUES
		(1, 0, 'https://a.test/1', 'a.test', false), (1, 1, 'https://a.test/1', 'a.test', false), (1, 2, 'https://a.test/2', 'a.test', false), (1, 3, 'https://own.test/', 'own.test', true),
		(2, 0, 'https://a.test/1', 'a.test', false), (2, 1, 'https://b.test/', 'b.test', false)`

func must(t *testing.T, q interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, sql string, args ...any) {
	t.Helper()
	if _, err := q.Exec(ctx, sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func stale(t *testing.T, p db.Pool) (runs []int64) {
	t.Helper()
	rows, err := p.Query(ctx, `SELECT r.id FROM run r LEFT JOIN run_sources_state s ON s.run_id = r.id WHERE s.current IS NOT TRUE ORDER BY 1`)
	if err == nil {
		runs, err = pgx.CollectRows(rows, pgx.RowTo[int64])
	}
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

// checkSources compares Sources, over all time and per model, with what
// the answers say now.
func checkSources(t *testing.T, p db.Pool, when string) {
	t.Helper()
	for _, model := range []string{"", "m1", "m2"} {
		got, err := results.New(p).Sources(ctx, nil, results.Scope{Model: model})
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		want := results.Sources{}
		const from = ` FROM answer a JOIN surface_model m ON m.id = a.surface_model_id AND ($1 = '' OR m.model = $1) `
		if err := p.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status <> 'failed'), count(*) FILTER (WHERE EXISTS (SELECT 1 FROM citation WHERE answer_id = a.id))`+from, model).
			Scan(&want.Answered, &want.Citing); err != nil {
			t.Fatal(err)
		}
		rows, err := p.Query(ctx, `SELECT c.url, c.domain, bool_or(c.is_self), count(*), count(DISTINCT a.id)`+from+`JOIN citation c ON c.answer_id = a.id
			GROUP BY 1, 2 ORDER BY 4 DESC, 5 DESC, 1`, model)
		if err != nil {
			t.Fatal(err)
		}
		pages, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (results.SourcePage, error) {
			var p results.SourcePage
			return p, r.Scan(&p.URL, &p.Domain, &p.IsSelf, &p.Citations, &p.Answers)
		})
		if err != nil {
			t.Fatal(err)
		}
		rows, err = p.Query(ctx, `SELECT c.domain, bool_or(c.is_self), count(*), count(DISTINCT a.id), count(DISTINCT c.url)`+from+`JOIN citation c ON c.answer_id = a.id
			GROUP BY 1 ORDER BY 3 DESC, 4 DESC, c.domain COLLATE "C"`, model)
		if err != nil {
			t.Fatal(err)
		}
		domains, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (results.SourceDomain, error) {
			var d results.SourceDomain
			return d, r.Scan(&d.Domain, &d.IsSelf, &d.Citations, &d.Answers, &d.Pages)
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range pages {
			want.Citations += p.Citations
		}
		want.PageCount, want.DomainCount = len(pages), len(domains)
		if got.Answered != want.Answered || got.Citing != want.Citing || got.Citations != want.Citations || got.PageCount != want.PageCount || got.DomainCount != want.DomainCount {
			t.Errorf("%s, model %q: totals = %+v, want %+v", when, model, got, want)
		}
		// What a page says about you is not counted from answers.
		for i := range got.Pages {
			got.Pages[i].Check, got.Pages[i].Outreach = nil, false
		}
		for i := range got.Domains {
			got.Domains[i].Outreach = 0
		}
		if want := pages[:min(len(pages), 100)]; !slices.Equal(got.Pages, want) {
			t.Errorf("%s, model %q: pages = %+v, want %+v", when, model, got.Pages, want)
		}
		if want := domains[:min(len(domains), 50)]; !slices.Equal(got.Domains, want) {
			t.Errorf("%s, model %q: domains = %+v, want %+v", when, model, got.Domains, want)
		}
	}
}

func fill(t *testing.T, p db.Pool, want int) {
	t.Helper()
	if n, err := results.New(p).FillSources(ctx); err != nil || n != want {
		t.Fatalf("wrote the sources of %d checks, %v; want %d", n, err, want)
	}
}

// Every way an answer can change marks its check's stored sources out of
// date, whoever writes it. The report reads the answers until they are
// written again.
func TestStoredSourcesFollowTheAnswers(t *testing.T) {
	p := testdb.New(t)
	must(t, p, seedCited)
	// A second check, which none of the changes touch.
	must(t, p, `INSERT INTO run (question_set_id, trigger, status) VALUES (1, 'run_now', 'completed');
		INSERT INTO answer (run_id, question_id, surface_model_id, endpoint, fidelity, status, attempts, mentioned, cited) VALUES (2, 1, 1, 'e', 'model_match', 'ok', 1, false, false);
		INSERT INTO citation VALUES (5, 0, 'https://a.test/2', 'a.test', false)`)
	checkSources(t, p, "before the first fill")
	fill(t, p, 2)
	checkSources(t, p, "filled")
	fill(t, p, 0)

	for _, c := range []struct{ name, sql string }{
		{"an answer added", `INSERT INTO answer (run_id, question_id, surface_model_id, sample, endpoint, fidelity, status, attempts, mentioned, cited) VALUES (1, 1, 1, 2, 'e', 'model_match', 'ok', 1, false, false)`},
		{"its links added", `INSERT INTO citation SELECT max(id), 0, 'https://new.test/', 'new.test', false FROM answer`},
		{"an answer stored again", `
			INSERT INTO answer (run_id, question_id, surface_model_id, endpoint, fidelity, status, attempts, mentioned, cited) VALUES (1, 1, 1, 'e', 'model_match', 'ok', 1, false, false)
				ON CONFLICT (run_id, question_id, surface_model_id, sample) DO UPDATE SET attempts = 2;
			DELETE FROM citation WHERE answer_id = 1;
			INSERT INTO citation VALUES (1, 0, 'https://c.test/', 'c.test', false)`},
		{"an answer that failed after all", `UPDATE answer SET status = 'failed' WHERE id = 3`},
		{"links that became yours", `UPDATE citation SET is_self = true WHERE domain = 'b.test'`},
		{"links that stopped being yours", `UPDATE citation SET is_self = false WHERE domain = 'b.test'`},
		{"an answer deleted", `DELETE FROM answer WHERE id = 2`},
		{"links deleted", `DELETE FROM citation WHERE answer_id = 1`},
	} {
		must(t, p, c.sql)
		if got := stale(t, p); !slices.Equal(got, []int64{1}) {
			t.Errorf("%s: checks %v are out of date, want 1", c.name, got)
		}
		checkSources(t, p, c.name)
		fill(t, p, 1)
		checkSources(t, p, c.name+", written again")
	}

	must(t, p, `UPDATE answer SET raw = NULL, text = 'other', cost_usd = 1, mentioned = true`)
	must(t, p, `UPDATE question SET count_in_scores_override = false`)
	if got := stale(t, p); len(got) != 0 {
		t.Errorf("a change that cites nothing else made checks %v out of date", got)
	}
	must(t, p, `DELETE FROM run WHERE id = 1`)
	if got := stale(t, p); len(got) != 0 {
		t.Errorf("deleting a check made checks %v out of date", got)
	}
	checkSources(t, p, "a check deleted")
}

// What a page says, which brands are competitors and which site is yours
// all count at once, with every check's sources stored.
func TestStoredSourcesReadPagesAndBrandsAsTheyAre(t *testing.T) {
	e := setup(t)
	e.check(t)
	fill(t, e.db, 1)
	var url, domain string
	if err := e.db.QueryRow(ctx, `SELECT url, domain FROM citation WHERE NOT is_self ORDER BY url LIMIT 1`).Scan(&url, &domain); err != nil {
		t.Fatal(err)
	}
	read := func() (page results.SourcePage, site results.SourceDomain) {
		t.Helper()
		got, err := e.results.Sources(ctx, nil, results.Scope{})
		if err != nil {
			t.Fatal(err)
		}
		return got.Pages[slices.IndexFunc(got.Pages, func(p results.SourcePage) bool { return p.URL == url })],
			got.Domains[slices.IndexFunc(got.Domains, func(d results.SourceDomain) bool { return d.Domain == domain })]
	}
	if p, d := read(); p.Check != nil || p.Outreach || d.Outreach != 0 {
		t.Errorf("before it was fetched: %+v on %+v", p, d)
	}
	must(t, e.db, `INSERT INTO source_page (url, domain, status, fetched_at, self_present, brands_present) VALUES ($1, $2, 'ok', now(), false, '{Contoso}')`, url, domain)
	if p, d := read(); p.Check == nil || !p.Outreach || d.Outreach != 1 {
		t.Errorf("naming only a competitor: %+v on %+v, want outreach", p, d)
	}
	must(t, e.db, `UPDATE source_page SET self_present = true`)
	if p, d := read(); p.Check == nil || p.Outreach || d.Outreach != 0 {
		t.Errorf("fetched again and naming you: %+v on %+v, want no outreach", p, d)
	}
	if got := stale(t, e.db); len(got) != 0 {
		t.Errorf("fetching a page made checks %v out of date", got)
	}
	// The cited site becomes yours: every answer is scored again.
	s := checkstest.Settings()
	s.Brand.Domains = append(s.Brand.Domains, domain)
	if _, err := e.config.PutSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	if got := stale(t, e.db); len(got) != 1 {
		t.Errorf("a rescore made checks %v out of date, want the one", got)
	}
	if p, d := read(); !p.IsSelf || !d.IsSelf {
		t.Errorf("once yours, before the next fill: %+v on %+v", p, d)
	}
	fill(t, e.db, 1)
	if p, d := read(); !p.IsSelf || !d.IsSelf {
		t.Errorf("once yours: %+v on %+v", p, d)
	}
}

// A check in progress is read from its answers, among stored checks, with
// pages no stored check cites.
func TestSourcesOfACheckInProgress(t *testing.T) {
	p := testdb.New(t)
	must(t, p, seedCited)
	fill(t, p, 1)
	must(t, p, `INSERT INTO run (question_set_id, trigger, status, started_at) VALUES (1, 'run_now', 'running', now());
		INSERT INTO answer (run_id, question_id, surface_model_id, endpoint, fidelity, status, attempts, mentioned, cited) VALUES (2, 1, 1, 'e', 'model_match', 'ok', 1, false, false);
		INSERT INTO citation VALUES (5, 0, 'https://a.test/1', 'a.test', false), (5, 1, 'https://a.test/new', 'a.test', false), (5, 2, 'https://new.test/', 'new.test', true)`)
	fill(t, p, 0)
	checkSources(t, p, "in progress")
	since := time.Now().Add(-24 * time.Hour)
	got, err := results.New(p).Sources(ctx, &since, results.Scope{})
	if err != nil || got.Citations != 3 || got.PageCount != 3 || got.Answered != 1 {
		t.Errorf("sources since yesterday = %+v, %v; want only the check in progress", got, err)
	}
	must(t, p, `UPDATE run SET status = 'completed' WHERE id = 2`)
	fill(t, p, 1)
	checkSources(t, p, "finished")
}

// Pages that tie at the end of the list are the first by URL, whether
// their numbers are stored or not.
func TestSourcesBreakTiesByURL(t *testing.T) {
	p := testdb.New(t)
	must(t, p, seedCited)
	must(t, p, `INSERT INTO citation SELECT 3, i, 'https://site' || i % 70 || '.test/' || chr(65 + i % 58) || i, 'site' || i % 70 || '.test', false FROM generate_series(1, 300) i`)
	checkSources(t, p, "unfilled")
	fill(t, p, 1)
	checkSources(t, p, "filled")
}

// Two replicas write stored sources while a third, which may be on an
// older release, stores answers. No check may end up marked current with
// other sources than its answers have.
func TestFillingSourcesWhileAnswersAreStored(t *testing.T) {
	p := testdb.New(t)
	must(t, p, seedCited)
	stop, done := make(chan struct{}), make(chan error, 2)
	for range 2 {
		go func() {
			s := results.New(p)
			for {
				select {
				case <-stop:
					done <- nil
					return
				default:
				}
				if _, err := s.FillSources(ctx); err != nil {
					done <- err
					return
				}
			}
		}()
	}
	for i := range 60 {
		if err := pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
			for _, sql := range []string{
				`SELECT 1 FROM run WHERE id = 1 FOR UPDATE`,
				`UPDATE answer SET answered_at = now() WHERE id = 3`,
				`DELETE FROM citation WHERE answer_id = 3`,
				fmt.Sprintf(`INSERT INTO citation VALUES (3, 0, 'https://n%d.test/', 'n%[1]d.test', false)`, i),
				`UPDATE run SET spend_usd = spend_usd + 0.01 WHERE id = 1`,
			} {
				if _, err := tx.Exec(ctx, sql); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		checkSources(t, p, fmt.Sprintf("after write %d", i))
	}
	close(stop)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := results.New(p).FillSources(ctx); err != nil {
		t.Fatal(err)
	}
	if got := stale(t, p); len(got) != 0 {
		t.Errorf("checks %v are still out of date", got)
	}
	checkSources(t, p, "settled")
}

// A fill waits for a change to the check that has not committed, and then
// sees it.
func TestAFillWaitsForAChangeInProgress(t *testing.T) {
	p := testdb.New(t)
	must(t, p, seedCited)
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE citation SET is_self = true WHERE domain = 'b.test'`); err != nil {
		t.Fatal(err)
	}
	filled := make(chan error, 1)
	go func() {
		_, err := results.New(p).FillSources(ctx)
		filled <- err
	}()
	select {
	case err := <-filled:
		t.Fatalf("the fill did not wait: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-filled; err != nil {
		t.Fatal(err)
	}
	checkSources(t, p, "after the change")
}

// A fill cut off part way leaves the check as it was, and the next one
// writes it.
func TestAFillCutOffStartsAgain(t *testing.T) {
	p := testdb.New(t)
	must(t, p, seedCited)
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `LOCK TABLE cited_name IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	filled := make(chan error, 1)
	go func() {
		_, err := results.New(p).FillSources(ctx)
		filled <- err
	}()
	for waiting := false; !waiting; time.Sleep(10 * time.Millisecond) {
		if err := p.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks WHERE NOT granted AND relation = 'cited_name'::regclass)`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	must(t, p, `SELECT pg_terminate_backend(pid) FROM pg_locks WHERE NOT granted AND relation = 'cited_name'::regclass`)
	if err := <-filled; err == nil {
		t.Fatal("the fill lost its connection and reported no error")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if got := stale(t, p); !slices.Equal(got, []int64{1}) {
		t.Fatalf("checks %v are out of date after the cut, want 1", got)
	}
	checkSources(t, p, "cut off")
	fill(t, p, 1)
	checkSources(t, p, "started again")
}

// Each entity's answers mark its own checks, even through a connection
// that is on another entity's tables.
func TestStoredSourcesStayInTheirEntity(t *testing.T) {
	base := testdb.New(t)
	must(t, base, seedCited)
	w, err := db.CreateEntity(ctx, base, "Second", "second")
	if err != nil {
		t.Fatal(err)
	}
	second := db.In(base, w.Schema)
	must(t, second, seedCited)
	fill(t, base, 1)
	fill(t, second, 1)
	must(t, base, `DELETE FROM `+w.Schema.String()+`.citation WHERE ord = 0`)
	if a, b := stale(t, base), stale(t, second); len(a) != 0 || !slices.Equal(b, []int64{1}) {
		t.Errorf("out of date: %v in the first entity and %v in the second, want none and 1", a, b)
	}
	checkSources(t, base, "first entity")
	checkSources(t, second, "second entity")
	fill(t, second, 1)
	checkSources(t, second, "second entity, written again")
}

// Checks from before the upgrade read the same before and after their
// sources are written.
func TestUpgradeFillsSourcesOfPastChecks(t *testing.T) {
	p := testdb.Through(t, "019_entities.sql")
	must(t, p, seedCited)
	if err := db.Migrate(ctx, p); err != nil {
		t.Fatal(err)
	}
	read := func(p *pgxpool.Pool) results.Sources {
		t.Helper()
		s, err := results.New(p).Sources(ctx, nil, results.Scope{})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	checkSources(t, p, "upgraded")
	before := read(p)
	fill(t, p, 1)
	if after := read(p); !reflect.DeepEqual(before, after) {
		t.Errorf("sources = %+v once written, want %+v", after, before)
	}
}
