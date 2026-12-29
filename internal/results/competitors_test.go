package results_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/engines"
	"github.com/unkeyed/byname/internal/results"
)

// Change the scoring scope on a second connection after the columns have been read.
type changingScope struct{ db.Pool }

func (p changingScope) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := p.Pool.Begin(ctx)
	return &scopeChangeTx{Tx: tx, pool: p.Pool}, err
}

type scopeChangeTx struct {
	pgx.Tx
	pool        db.Pool
	readColumns bool
}

func (tx *scopeChangeTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if tx.readColumns {
		if _, err := tx.pool.Exec(ctx, `UPDATE question SET count_in_scores_override = true`); err != nil {
			return nil, err
		}
	}
	tx.readColumns = true
	return tx.Tx.Query(ctx, sql, args...)
}

func TestCompetitorsUsesOneSnapshot(t *testing.T) {
	e := setup(t)
	e.check(t)
	if _, err := e.db.Exec(ctx, `UPDATE question SET count_in_scores_override = false`); err != nil {
		t.Fatal(err)
	}
	scope := results.Scope{Surface: engines.ClaudeCode}
	report, err := results.New(changingScope{e.db}).Competitors(ctx, nil, scope, results.ByPair)
	if err != nil || len(report.Columns) != 0 || report.Mentions != 0 {
		t.Fatalf("initial report = %+v, %v", report, err)
	}
	next, err := e.results.Competitors(ctx, nil, scope, results.ByPair)
	if err != nil || len(next.Columns) != 1 || next.Mentions != 4 {
		t.Fatalf("next report = %+v, %v", next, err)
	}
}
