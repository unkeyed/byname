package results_test

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/checks/checkstest"
	"github.com/unkeyed/byname/internal/engines"
	"github.com/unkeyed/byname/internal/results"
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
		{2, 1, []int64{1, 1, 1, 2}},
		{1, 101, []int64{1, 1, 101, 102}},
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
