package results

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/testdb"
)

// Postgres only uses the run_started statistics for the exact expression
// they cover, so this fails when scopedWhere and the migration drift apart.
// Without them it expects 100 of these 300 checks instead of 2.
func TestRangeFilterHasStatistics(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	for name, p := range map[string]db.Pool{"first entity": pool, "later entity": testdb.Entity(t, pool)} {
		// Put the entity back to how an earlier release left it, with checks.
		if _, err := p.Exec(ctx, `WITH s AS (INSERT INTO question_set (version) VALUES (1) RETURNING id)
			INSERT INTO run (question_set_id, trigger, status, started_at)
			SELECT s.id, 'scheduled', 'completed', now() - make_interval(days => i) FROM s, generate_series(0, 299) i`); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Exec(ctx, `DROP STATISTICS run_started`); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Exec(ctx, `DELETE FROM entity_migration m USING entity e WHERE e.id = m.entity_id
			AND e.schema_name = current_schema() AND m.name = '010_run_started_stats.sql'`); err != nil {
			t.Fatal(err)
		}
		if err := db.Migrate(ctx, pool); err != nil {
			t.Fatal(err)
		}

		var plan []byte
		if err := p.QueryRow(ctx, `EXPLAIN (FORMAT JSON) SELECT 1 FROM run r CROSS JOIN surface_model m`+scopedWhere,
			time.Now().Add(-36*time.Hour), "", "").Scan(&plan); err != nil {
			t.Fatal(err)
		}
		type node struct {
			Relation string  `json:"Relation Name"`
			Rows     float64 `json:"Plan Rows"`
			Plans    []node
		}
		var out []struct{ Plan node }
		if err := json.Unmarshal(plan, &out); err != nil {
			t.Fatal(err)
		}
		rows := -1.0
		for next := []node{out[0].Plan}; len(next) > 0; next = next[1:] {
			if next[0].Relation == "run" {
				rows = next[0].Rows
			}
			next = append(next, next[0].Plans...)
		}
		if rows < 1 || rows > 10 {
			t.Errorf("%s: Postgres expects %v of 300 checks in the last 36 hours, want about 2\n%s", name, rows, plan)
		}
	}
}
