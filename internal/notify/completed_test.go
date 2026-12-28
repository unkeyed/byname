package notify

import (
	"testing"

	"github.com/unkeyed/byname/internal/results"
	"github.com/unkeyed/byname/internal/testdb"
)

func TestCompletedIncludesPreviousOnlyCells(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	if _, err := db.Exec(ctx, `
		INSERT INTO question_set(version) VALUES (1);
		INSERT INTO question(set_id,ord,group_name,text) VALUES
			(1,1,'Hosting','Which hosting provider is fastest?'),
			(1,2,'Hosting','Which hosting provider is cheapest?');
		INSERT INTO surface(key,enabled) VALUES ('claude_code',true) ON CONFLICT DO NOTHING;
		INSERT INTO surface_model(surface_key,model,fidelity) VALUES ('claude_code','model','model_match');
		INSERT INTO run(question_set_id,trigger,status,started_at)
			SELECT 1,'scheduled','completed',now() FROM generate_series(1,2);
		INSERT INTO answer(run_id,question_id,surface_model_id,endpoint,fidelity,status,attempts,mentioned,cited,cost_usd)
			SELECT r.id,q.id,m.id,'claude','model_match','ok',1,r.id=2,false,0
			FROM run r CROSS JOIN question q CROSS JOIN surface_model m WHERE r.id=1 OR q.ord=1;`); err != nil {
		t.Fatal(err)
	}
	s := &Service{results: results.New(db)}
	got, err := s.checkCompleted(ctx, results.Run{ID: 2, Mentioned: 1, Scored: 1})
	if err != nil {
		t.Fatal(err)
	}
	p := got.(CheckCompletedPayload)
	if p.PreviousRunID != 1 || p.Gained != 1 || p.NotComparable != 1 || p.Net != 1 || p.Move == nil || p.Move.Cells != 1 {
		t.Fatalf("unexpected comparison: %+v", p)
	}
	if len(p.Top) != 1 || p.Top[0].Question != "Which hosting provider is fastest?" || p.Top[0].Gained != 1 {
		t.Fatalf("unexpected top questions: %+v", p.Top)
	}
}
