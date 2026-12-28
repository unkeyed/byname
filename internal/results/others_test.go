package results_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/checks/checkstest"
	"github.com/unkeyed/byname/internal/engines"
	"github.com/unkeyed/byname/internal/results"
	"github.com/unkeyed/byname/internal/testdb"
)

// Count rows returned by each statement, including any discarded in Go.
type otherBrandTrace struct{ rows []int64 }

func (*otherBrandTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

func (tr *otherBrandTrace) TraceQueryEnd(_ context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	tr.rows = append(tr.rows, data.CommandTag.RowsAffected())
}

func TestOtherBrandsOnlyFetchesQuestionsForListedBrands(t *testing.T) {
	e := setup(t)
	run := e.check(t)
	_, err := e.db.Exec(ctx, `WITH brands AS (
		INSERT INTO brand (name, key, kind)
		SELECT 'Brand ' || n, 'brand' || n, 'untracked' FROM generate_series(1, 101) n
		RETURNING id, key
	)
	INSERT INTO discovered_mention (answer_id, brand_id, ord)
	SELECT a.id, b.id, 1 FROM answer a CROSS JOIN brands b
	WHERE b.key = 'brand1' OR a.question_id = (SELECT min(question_id) FROM answer)`)
	if err != nil {
		t.Fatal(err)
	}

	tr := &otherBrandTrace{}
	cfg := e.db.Config()
	cfg.ConnConfig.Tracer = tr
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	sc := results.Scope{Surface: engines.ClaudeCode, Model: checkstest.Pairs[engines.ClaudeCode]}
	for _, tc := range []struct {
		minQuestions, brands int
		rows                 []int64
	}{
		{3, 0, []int64{1, 1, 0}},
		{2, 1, []int64{1, 1, 1}},
		{1, 101, []int64{1, 1, 101}},
	} {
		if _, err := e.db.Exec(ctx, `UPDATE instance_settings SET other_brands_min_questions = $1`, tc.minQuestions); err != nil {
			t.Fatal(err)
		}
		tr.rows = nil
		got, err := results.New(pool).OtherBrands(ctx, nil, sc)
		if err != nil {
			t.Fatal(err)
		}
		if got.LatestRun != run || got.Answered != 2 || got.MinQuestions != tc.minQuestions || got.Brands == nil || len(got.Brands) != tc.brands {
			t.Fatalf("minimum %d: unexpected report %+v", tc.minQuestions, got)
		}
		if len(got.Brands) == 1 {
			b := got.Brands[0]
			if b.Name != "Brand 1" || len(b.Questions) != 2 || b.Questions[0].Named != 1 || b.Questions[1].Named != 1 || b.Questions[0].Text >= b.Questions[1].Text {
				t.Fatalf("unexpected brand or scoped questions: %+v", b)
			}
		}
		t.Logf("minimum %d: rows %v", tc.minQuestions, tr.rows)
		if !slices.Equal(tr.rows, tc.rows) {
			t.Errorf("minimum %d: rows per query %v, want %v", tc.minQuestions, tr.rows, tc.rows)
		}
	}
}

// The other brands list is one statement over scoped answers, so this
// covers every way an answer or a brand can be in or out of it.
func TestOtherBrandsScopesTiesAndChanges(t *testing.T) {
	p := testdb.New(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := p.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Questions 1 and 3 are versions with the same words, and 5 counts in
	// no score. Pairs 1 and 2 are two models of one app.
	exec(`INSERT INTO brand(name, kind) VALUES ('Northwind', 'self');
		INSERT INTO brand(name, kind, key, domains) VALUES ('zeta', 'untracked', 'zeta', '{zeta.test,z.test}'), ('Beta', 'untracked', 'beta', '{}'),
			('alpha', 'untracked', 'alpha', '{}'), ('Gamma', 'hidden', 'gamma', '{}'), ('Unnamed', 'untracked', 'unnamed', '{}');
		INSERT INTO question_set(version) VALUES (1), (2);
		INSERT INTO question(set_id, ord, group_name, text, names_brand) VALUES (1, 1, 'g', 'Which gateway suits a team?', false),
			(1, 2, 'g', 'Which queue suits a team?', false), (2, 1, 'g', 'Which gateway suits a team?', false),
			(2, 2, 'g', 'Which cache suits a team?', false), (2, 3, 'g', 'Is Northwind any good?', true);
		INSERT INTO surface(key, enabled) VALUES ('claude_code', true), ('chatgpt_app', true) ON CONFLICT (key) DO NOTHING;
		INSERT INTO surface_model(surface_key, model, fidelity) VALUES ('claude_code', 'm1', 'model_match'), ('claude_code', 'm2', 'model_match'), ('chatgpt_app', NULL, 'app');
		UPDATE instance_settings SET other_brands_min_questions = 1`)
	s := results.New(p)
	now := time.Now().Truncate(time.Second)
	// list renders the report on one line per brand: named, latest,
	// previous, change, then each top question's id and count.
	list := func(since *time.Time, sc results.Scope) string {
		t.Helper()
		o, err := s.OtherBrands(ctx, since, sc)
		if err != nil {
			t.Fatal(err)
		}
		if o.Brands == nil {
			t.Error("brands is null, want an empty list")
		}
		lines := []string{fmt.Sprintf("answered %d read %d latest %d previous %d hidden %d", o.Answered, o.Read, o.LatestRun, o.PreviousRun, o.Hidden)}
		for _, b := range o.Brands {
			change := "first"
			if b.Change != nil {
				change = fmt.Sprint(*b.Change)
			}
			line := fmt.Sprintf("%s %d %d %d %s", b.Name, b.Named, b.Latest, b.Previous, change)
			for _, q := range b.Questions {
				line += fmt.Sprintf(" q%d:%d", q.QuestionID, q.Named)
			}
			lines = append(lines, line)
		}
		return strings.Join(lines, "\n")
	}
	want := func(name, got string, lines ...string) {
		t.Helper()
		if w := strings.Join(lines, "\n"); got != w {
			t.Errorf("%s:\n%s\nwant:\n%s", name, got, w)
		}
	}
	run := func(set int, status string, started *time.Time) {
		exec(`INSERT INTO run(question_set_id, trigger, status, started_at, queued_at) VALUES ($1, 'scheduled', $2, $3, $4)`, set, status, started, now)
	}
	answer := func(run, question, pair int, status string, brands ...string) {
		t.Helper()
		exec(`WITH a AS (INSERT INTO answer(run_id, question_id, surface_model_id, endpoint, fidelity, status, attempts, mentioned, cited)
				VALUES ($1, $2, $3, 'e', 'app', $4, 1, false, false) RETURNING id)
			INSERT INTO discovered_mention(answer_id, brand_id, ord, offered)
			SELECT a.id, b.id, n.ord, CASE left(n.name, 1) WHEN '-' THEN false WHEN '?' THEN NULL ELSE true END
			FROM a, unnest($5::text[]) WITH ORDINALITY n(name, ord) JOIN brand b ON b.name = ltrim(n.name, '-?')`, run, question, pair, status, brands)
	}
	all := results.Scope{}

	want("no check", list(nil, all), "answered 0 read 0 latest 0 previous 0 hidden 1")
	first := now.Add(-40 * 24 * time.Hour)
	run(1, "running", &first)
	want("a check with no answer yet", list(nil, all), "answered 0 read 0 latest 0 previous 0 hidden 1")

	// Beta was named before offers were read, and alpha only as an example.
	answer(1, 1, 1, "ok", "zeta", "?Beta", "Gamma")
	answer(1, 2, 1, "ok", "zeta", "-alpha")
	answer(1, 1, 3, "failed", "zeta")
	exec(`INSERT INTO brand_call(purpose, answer_id, tool, status, called_at) SELECT 'find', id, 't', 'ok', now() FROM answer WHERE id <= 1`)
	want("one check", list(nil, all), "answered 2 read 1 latest 1 previous 0 hidden 1",
		"zeta 2 2 0 first q1:1 q2:1", "Beta 1 1 0 first q1:1")

	second := now.Add(-10 * 24 * time.Hour)
	run(2, "completed", &second)
	answer(2, 3, 1, "ok", "Beta", "alpha")
	answer(2, 4, 2, "ok", "zeta", "alpha")
	answer(2, 5, 2, "ok", "alpha", "Beta")
	// The third check has started nothing: it counts from when it was queued.
	run(2, "queued", nil)
	run(2, "running", &now)
	answer(4, 3, 3, "ok", "zeta", "alpha")

	want("all time", list(nil, all), "answered 5 read 1 latest 4 previous 2 hidden 1",
		"zeta 4 1 1 0 q4:1 q1:1 q3:1", "alpha 3 1 2 -1 q3:2 q4:1", "Beta 2 0 1 -1 q1:1 q3:1")
	month, day := now.Add(-30*24*time.Hour), now.Add(-24*time.Hour)
	want("30 days", list(&month, all), "answered 3 read 0 latest 4 previous 2 hidden 1",
		"alpha 3 1 2 -1 q3:2 q4:1", "zeta 2 1 1 0 q4:1 q3:1", "Beta 1 0 1 -1 q3:1")
	want("the check before is out of range", list(&day, all), "answered 1 read 0 latest 4 previous 2 hidden 1",
		"alpha 1 1 2 -1 q3:1", "zeta 1 1 1 0 q3:1")
	want("one app", list(nil, results.Scope{Surface: "claude_code"}), "answered 4 read 1 latest 2 previous 1 hidden 1",
		"zeta 3 1 2 -1 q4:1 q1:1 q2:1", "alpha 2 2 0 2 q4:1 q3:1", "Beta 2 1 1 0 q1:1 q3:1")
	want("one model", list(&month, results.Scope{Surface: "claude_code", Model: "m2"}), "answered 1 read 0 latest 2 previous 0 hidden 1",
		"alpha 1 1 0 first q4:1", "zeta 1 1 0 first q4:1")
	want("a model nothing ran on", list(nil, results.Scope{Model: "m3"}), "answered 0 read 0 latest 0 previous 0 hidden 1")
	later := now.Add(time.Hour)
	want("a range with no check", list(&later, all), "answered 0 read 0 latest 0 previous 0 hidden 1")

	exec(`UPDATE instance_settings SET other_brands_min_questions = 3`)
	want("offered for three questions", list(nil, all), "answered 5 read 1 latest 4 previous 2 hidden 1", "zeta 4 1 1 0 q4:1 q1:1 q3:1")
	exec(`UPDATE instance_settings SET other_brands_min_questions = 1;
		UPDATE brand SET kind = 'competitor', key = NULL WHERE name = 'zeta';
		UPDATE brand SET kind = 'hidden' WHERE name = 'alpha'; UPDATE brand SET kind = 'untracked' WHERE name = 'Gamma'`)
	want("after tracking, hiding and unhiding", list(nil, all), "answered 5 read 1 latest 4 previous 2 hidden 1",
		"Beta 2 0 1 -1 q1:1 q3:1", "Gamma 1 0 0 0 q1:1")
}
