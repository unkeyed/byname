package results_test

import (
	"cmp"
	"context"
	"log/slog"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/unkeyed/byname/internal/config"
	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/discovery"
	"github.com/unkeyed/byname/internal/panel"
	"github.com/unkeyed/byname/internal/results"
	"github.com/unkeyed/byname/internal/secretbox"
	"github.com/unkeyed/byname/internal/testdb"
)

// storeAll stores every finished run's lines and fails unless each run
// with answers then has them.
func storeAll(t *testing.T, pool db.Pool) {
	t.Helper()
	if err := results.New(pool).StoreAllLines(ctx); err != nil {
		t.Fatal(err)
	}
	if n := uncovered(t, pool); n != 0 {
		t.Fatalf("%d finished runs have no stored lines", n)
	}
}

func uncovered(t *testing.T, pool db.Pool) (n int) {
	t.Helper()
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM run r WHERE status NOT IN ('queued', 'running')
		AND EXISTS (SELECT 1 FROM answer a WHERE a.run_id = r.id) AND NOT EXISTS (SELECT 1 FROM run_line l WHERE l.run_id = r.id)`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// matchAnswers fails when what reports read differs from a fresh count of
// every answer, or a run without stored lines has stored brands.
func matchAnswers(t *testing.T, pool db.Pool) {
	t.Helper()
	for _, v := range []string{"run_line", "run_line_brand"} {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM (
			(SELECT * FROM `+v+`_now EXCEPT ALL SELECT * FROM `+v+`_live) UNION ALL
			(SELECT * FROM `+v+`_live EXCEPT ALL SELECT * FROM `+v+`_now)) x`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%d rows of %s_now differ from the answers", n, v)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM run_line_brand b WHERE NOT EXISTS (SELECT 1 FROM run_line l WHERE l.run_id = b.run_id)`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d stored brand counts (%v) belong to a run without lines", n, err)
	}
}

// Every write that changes what an answer counts for leaves reports equal
// to a fresh count, before and after the lines are stored again.
func TestStoredLinesFollowEveryWrite(t *testing.T) {
	e := setup(t)
	e.check(t)
	e.treg.SetBody(claudeLive, []byte(claudeLoses))
	e.check(t)
	exec := func(sql string, args ...any) func(*testing.T) {
		return func(t *testing.T) {
			t.Helper()
			if tag, err := e.db.Exec(ctx, sql, args...); err != nil || tag.RowsAffected() == 0 {
				t.Fatalf("%s: %d rows, %v", sql, tag.RowsAffected(), err)
			}
		}
	}
	settings := func(mod func(*config.Settings)) func(*testing.T) {
		return func(t *testing.T) {
			t.Helper()
			st, err := e.config.Settings(ctx)
			if err != nil {
				t.Fatal(err)
			}
			mod(&st.Settings)
			if _, err := e.config.PutSettings(ctx, st.Settings); err != nil {
				t.Fatal(err)
			}
		}
	}
	brand := func(in config.BrandInput) func(*testing.T) {
		return func(t *testing.T) {
			t.Helper()
			if _, err := e.config.UpsertBrand(ctx, in); err != nil {
				t.Fatal(err)
			}
		}
	}
	scoring := func(count *bool) func(*testing.T) {
		return func(t *testing.T) {
			t.Helper()
			set, err := e.config.CurrentQuestions(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.config.SetQuestionScoring(ctx, set.Questions[0].ID, config.QuestionScoringInput{CountInScores: count}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, w := range []struct {
		name  string
		write func(*testing.T)
		// clears says whether some run's count has to change.
		clears bool
	}{
		{"track a brand", brand(config.BrandInput{Name: "usual choice", Kind: panel.KindCompetitor}), true},
		{"make it a technology", brand(config.BrandInput{Name: "usual choice", Kind: panel.KindTechnology}), true},
		{"delete it", func(t *testing.T) {
			var id int64
			if err := e.db.QueryRow(ctx, `SELECT id FROM brand WHERE name = 'usual choice'`).Scan(&id); err != nil {
				t.Fatal(err)
			}
			if err := e.config.DeleteBrand(ctx, id); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"track a found brand", func(t *testing.T) {
			var id int64
			if err := e.db.QueryRow(ctx, `INSERT INTO brand (name, kind, key) VALUES ('the usual', 'untracked', 'the usual') RETURNING id`).Scan(&id); err != nil {
				t.Fatal(err)
			}
			if _, err := discovery.New(e.db, e.config, discovery.Options{}).Track(ctx, id); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"rename your brand", settings(func(s *config.Settings) { s.Brand.Name, s.Brand.Aliases = "Contoso Gateways", nil }), true},
		{"name it back", settings(func(s *config.Settings) { s.Brand.Name = "Northwind" }), true},
		{"change your domains", settings(func(s *config.Settings) { s.Brand.Domains = []string{"elsewhere.example"} }), true},
		{"match your brand anywhere", settings(func(s *config.Settings) { s.Brand.Name, s.MatchMode = "ontos", panel.MatchSelfAnywhere }), true},
		{"leave a question out of scores", scoring(new(false)), true},
		{"back to the default", scoring(nil), true},
		{"a question that names your brand", settings(func(s *config.Settings) { s.Brand.Aliases = []string{"Go API"} }), true},
		{"start again", func(t *testing.T) {
			if err := e.config.MarkBrandQuestions(ctx); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"questions that no longer do", settings(func(s *config.Settings) {
			s.Brand.Name, s.Brand.Aliases, s.MatchMode = "Northwind", nil, panel.MatchWholeWord
		}), true},
		{"another check", func(t *testing.T) { e.check(t) }, true},
		{"drop raw responses", exec(`UPDATE answer SET raw = NULL WHERE raw IS NOT NULL`), false},
		// What an old replica, a repair by hand or a later release may do.
		{"fail an answer that named and cited you", exec(`UPDATE answer SET status = 'failed', mentioned = true, cited = true
			WHERE id = (SELECT min(a.id) FROM answer a JOIN brand_mention m ON m.answer_id = a.id JOIN question q ON q.id = a.question_id WHERE q.counts_in_scores)`), true},
		{"correct a cost", exec(`UPDATE answer SET cost_usd = 0.123456 WHERE id = (SELECT max(id) FROM answer)`), true},
		{"move an answer to another endpoint", exec(`UPDATE answer SET endpoint = 'other' WHERE id = (SELECT max(id) FROM answer)`), true},
		{"move a mention to another answer", exec(`UPDATE brand_mention SET answer_id = (SELECT max(id) FROM answer a WHERE NOT EXISTS (SELECT 1 FROM brand_mention m WHERE m.answer_id = a.id))
			WHERE (answer_id, brand_id) = (SELECT answer_id, brand_id FROM brand_mention ORDER BY 1, 2 LIMIT 1)`), true},
		{"delete a mention", exec(`DELETE FROM brand_mention WHERE answer_id = (SELECT min(answer_id) FROM brand_mention)`), true},
		{"add an answer to a finished run", exec(`INSERT INTO answer (run_id, question_id, surface_model_id, endpoint, fidelity, status, attempts, mentioned, cited, sample)
			SELECT run_id, question_id, surface_model_id, endpoint, fidelity, status, 1, mentioned, cited, 9 FROM answer WHERE id = (SELECT min(id) FROM answer)`), true},
		{"delete an answer", exec(`DELETE FROM answer WHERE id = (SELECT min(id) FROM answer)`), true},
		{"delete a run", exec(`DELETE FROM run WHERE id = (SELECT min(id) FROM run)`), false},
		{"delete every answer of a run", exec(`DELETE FROM answer WHERE run_id = (SELECT max(id) FROM run)`), false},
	} {
		if !t.Run(w.name, func(t *testing.T) {
			storeAll(t, e.db)
			matchAnswers(t, e.db)
			w.write(t)
			matchAnswers(t, e.db)
			if n := uncovered(t, e.db); (n > 0) != w.clears {
				t.Errorf("%d runs need counting after the write, want some: %v", n, w.clears)
			}
			storeAll(t, e.db)
			matchAnswers(t, e.db)
		}) {
			return
		}
	}
}

// Reports read the same from stored lines as from the answers, over
// answers of every status and questions that count in no score.
func TestReportsReadTheSameWithoutStoredLines(t *testing.T) {
	e := setup(t)
	e.check(t)
	e.treg.SetBody(claudeLive, []byte(claudeLoses))
	e.check(t)
	if _, err := e.db.Exec(ctx, `
		UPDATE question SET count_in_scores_override = false WHERE ord = 0;
		UPDATE answer SET status = 'failed', cost_usd = NULL WHERE id % 5 = 0;
		UPDATE answer SET status = 'no_answer', cost_usd = 0.000001 WHERE id % 7 = 0;
		INSERT INTO run (question_set_id, trigger, status) SELECT id, 'run_now', 'failed' FROM question_set`); err != nil {
		t.Fatal(err)
	}
	read := func() map[string]any {
		out := map[string]any{}
		add := func(name string, v any, err error) {
			t.Helper()
			if err != nil {
				t.Fatal(name, err)
			}
			out[name] = v
		}
		runs, err := e.results.Runs(ctx, results.RunsQuery{})
		add("runs", runs, err)
		sum, err := e.results.Summary(ctx, nil, results.Scope{})
		add("summary", sum, err)
		since, err := e.results.Summary(ctx, runs[1].StartedAt, results.Scope{Surface: "claude_code"})
		add("summary in scope", since, err)
		share, err := e.results.Share(ctx, nil, results.Scope{})
		add("share", share, err)
		for _, by := range []results.Grouping{results.ByPair, results.BySurface} {
			rates, err := e.results.Rates(ctx, nil, results.Scope{}, by)
			add("rates by "+string(by), rates, err)
			comp, err := e.results.Competitors(ctx, nil, results.Scope{}, by)
			for _, c := range comp.Columns {
				sortCells(c.Cells)
			}
			add("competitors by "+string(by), comp, err)
		}
		costs, err := e.config.Costs(ctx)
		add("costs", costs.AnswerCosts(), err)
		return out
	}
	live := read()
	if n := uncovered(t, e.db); n != 2 {
		t.Fatalf("%d runs without lines, want both", n)
	}
	storeAll(t, e.db)
	stored := read()
	for name, want := range live {
		if !reflect.DeepEqual(stored[name], want) {
			t.Errorf("%s from stored lines = %+v\nfrom the answers = %+v", name, stored[name], want)
		}
	}
	if runs := live["runs"].([]results.Run); len(runs) != 3 || runs[0].Calls != 0 || runs[1].Calls != 12 || runs[1].Scored >= runs[1].Succeeded {
		t.Errorf("runs = %+v, want one without answers and two with 12, some in no score", runs)
	}
}

// Lines are never stored from a count an uncommitted write is about to
// change, and a write that finds lines another transaction is storing
// waits for them and clears them. Each entity has its own.
func TestStoringLinesAndWritingAnswersKeepApart(t *testing.T) {
	home := testdb.New(t)
	for name, pool := range map[string]db.Pool{"first entity": home, "later entity": testdb.Entity(t, home)} {
		t.Run(name, func(t *testing.T) {
			if _, err := pool.Exec(ctx, `
				INSERT INTO question_set (version) VALUES (1);
				INSERT INTO question (set_id, ord, group_name, text) SELECT id, 0, 'Deploying', 'How do I deploy a Go API?' FROM question_set;
				INSERT INTO surface (key, enabled) VALUES ('claude_code', true) ON CONFLICT DO NOTHING;
				INSERT INTO surface_model (surface_key, model, fidelity) VALUES ('claude_code', 'claude-sonnet-5-5', 'model_match');
				INSERT INTO run (question_set_id, trigger, status) SELECT id, 'run_now', 'completed' FROM question_set, generate_series(1, 30);
				INSERT INTO answer (run_id, question_id, surface_model_id, endpoint, fidelity, status, attempts, mentioned, cited)
					SELECT r.id, q.id, m.id, 'claude', 'model_match', 'ok', 1, false, false FROM run r, question q, surface_model m`); err != nil {
				t.Fatal(err)
			}
			svc := results.New(pool)
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if _, err := tx.Exec(ctx, `UPDATE answer SET mentioned = true WHERE run_id = (SELECT max(id) FROM run)`); err != nil {
				t.Fatal(err)
			}
			if _, ok, err := svc.StoreLines(ctx); err != nil || ok {
				t.Fatalf("stored lines (%v) while a write was open, want it to wait", err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			storeAll(t, pool)
			matchAnswers(t, pool)

			// A clear undone at a savepoint happens again for the next write.
			if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
				for _, sql := range []string{`SAVEPOINT s`, `UPDATE answer SET cited = true`, `ROLLBACK TO s`, `UPDATE answer SET mentioned = true`} {
					if _, err := tx.Exec(ctx, sql); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			matchAnswers(t, pool)

			// The other way round, with StoreLines held just before it commits.
			if _, err := pool.Exec(ctx, `DELETE FROM run_line; DELETE FROM run_line_brand`); err != nil {
				t.Fatal(err)
			}
			storing, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer storing.Rollback(ctx)
			if n, ok, err := results.New(held{pool, storing}).StoreLines(ctx); err != nil || !ok || n != 20 {
				t.Fatalf("stored %d runs, %v %v, want a batch of 20", n, ok, err)
			}
			wrote := make(chan error, 1)
			go func() {
				_, err := pool.Exec(ctx, `UPDATE answer SET cited = true`)
				wrote <- err
			}()
			select {
			case err := <-wrote:
				t.Fatalf("a write finished (%v) while lines were being stored, want it to wait", err)
			case <-time.After(200 * time.Millisecond):
			}
			if err := storing.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if err := <-wrote; err != nil {
				t.Fatal(err)
			}
			if n := uncovered(t, pool); n != 30 {
				t.Fatalf("%d runs without lines after a write to all 30", n)
			}
			matchAnswers(t, pool)

			// Several replicas storing while answers change.
			var wg sync.WaitGroup
			for i := range 4 {
				wg.Go(func() {
					for j := range 25 {
						if _, err := pool.Exec(ctx, `UPDATE answer SET mentioned = NOT mentioned WHERE run_id % 25 = $1`, (i*7+j)%25); err != nil {
							t.Error(err)
						}
						if _, _, err := svc.StoreLines(ctx); err != nil {
							t.Error(err)
						}
					}
				})
			}
			wg.Wait()
			matchAnswers(t, pool)
			storeAll(t, pool)
			matchAnswers(t, pool)
		})
	}
}

// KeepLines counts again as soon as an edit commits, not at its next tick.
func TestAnEditStartsCountingAgain(t *testing.T) {
	e := setup(t)
	e.check(t)
	cfg := config.New(e.db, config.Options{Secrets: secretbox.ForTest(), TregBaseURL: e.treg.URL, Rescored: e.results.Rescored})
	run, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.results.KeepLines(run, slog.New(slog.DiscardHandler))
	}()
	defer func() { stop(); <-done }()
	counted := func(when string, brands int) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			var n int
			if err := e.db.QueryRow(ctx, `SELECT count(DISTINCT brand_id) FROM run_line_brand`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n == brands && uncovered(t, e.db) == 0 {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: lines name %d brands, want %d", when, n, brands)
			}
		}
	}
	counted("at start", 3)
	var id int64
	if err := e.db.QueryRow(ctx, `SELECT id FROM brand WHERE name = 'Contoso'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := cfg.DeleteBrand(ctx, id); err != nil {
		t.Fatal(err)
	}
	counted("after a brand edit", 2)
	matchAnswers(t, e.db)
}

// A brand edit clears runs one by one and the scoring toggle all at once.
// The toggle waits for the edit instead of deadlocking with it.
func TestAScoringToggleWaitsForABrandEdit(t *testing.T) {
	e := setup(t)
	first, last := e.check(t), e.check(t)
	storeAll(t, e.db)
	set, err := e.config.CurrentQuestions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	toggled := make(chan error, 1)
	if err := e.config.BrandChange(ctx, func(tx pgx.Tx) error {
		change := `UPDATE answer SET cost_usd = 0.5 WHERE run_id = $1`
		if _, err := tx.Exec(ctx, change, last); err != nil {
			return err
		}
		go func() {
			_, err := e.config.SetQuestionScoring(ctx, set.Questions[0].ID, config.QuestionScoringInput{CountInScores: new(false)})
			toggled <- err
		}()
		time.Sleep(300 * time.Millisecond)
		_, err := tx.Exec(ctx, change, first)
		return err
	}); err != nil {
		t.Errorf("brand edit: %v", err)
	}
	if err := <-toggled; err != nil {
		t.Errorf("toggle: %v", err)
	}
	matchAnswers(t, e.db)
}

// held is a pool whose transactions run inside tx, so they commit only
// when the test commits it.
type held struct {
	db.Pool
	tx pgx.Tx
}

func (h held) Begin(ctx context.Context) (pgx.Tx, error) { return h.tx.Begin(ctx) }

func sortCells(cells []results.HeatCell) {
	slices.SortFunc(cells, func(a, b results.HeatCell) int { return cmp.Compare(a.BrandID, b.BrandID) })
}
