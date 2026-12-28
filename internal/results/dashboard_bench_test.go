package results_test

import (
	"testing"

	"github.com/unkeyed/byname/internal/results"
	"github.com/unkeyed/byname/internal/testdb"
)

// Run these against Postgres with -run '^$' -bench Dashboard -benchmem.
// Populate 250 checks, 60 questions, 4 pairs and 5 links per answer.
func BenchmarkDashboard(b *testing.B) {
	p := testdb.New(b)
	if _, err := p.Exec(ctx, `
		INSERT INTO brand(name, kind) VALUES ('Northwind', 'self'), ('Contoso', 'competitor');
		INSERT INTO question_set(version) VALUES (1);
		INSERT INTO question(set_id,ord,group_name,text)
			SELECT 1,i,'Hosting','Which provider for service '||i||'?' FROM generate_series(1,60) i;
		INSERT INTO surface(key,enabled) VALUES ('claude_code',true) ON CONFLICT DO NOTHING;
		INSERT INTO surface_model(surface_key,model,fidelity)
			SELECT 'claude_code','model-'||i,'model_match' FROM generate_series(1,4) i;
		INSERT INTO run(question_set_id,trigger,status,started_at)
			SELECT 1,'scheduled','completed',now()-make_interval(days=>250-i) FROM generate_series(1,250) i;
		INSERT INTO answer(run_id,question_id,surface_model_id,endpoint,fidelity,status,attempts,mentioned,cited,position,cost_usd)
			SELECT r.id,q.id,m.id,'claude','model_match','ok',1,q.ord%2=0,false,case when q.ord%2=0 then 1 end,0.01
			FROM run r CROSS JOIN question q CROSS JOIN surface_model m ORDER BY r.id;
		INSERT INTO brand_mention(answer_id,brand_id,position)
			SELECT a.id,b.id,case when b.kind='self' then 1 else 2 end
			FROM answer a JOIN brand b ON b.kind='competitor' OR a.mentioned;
		INSERT INTO citation(answer_id,ord,url,domain,is_self)
			SELECT id,i,'https://news'||(id%500)||'.test/post/'||((id+i*1000)%50000),'news'||(id%500)||'.test',false
			FROM answer CROSS JOIN generate_series(1,5) i;
		INSERT INTO source_page(url,domain,status,fetched_at,self_present,brands_present)
			SELECT DISTINCT url,domain,'ok',now(),false,'{Contoso}'::text[] FROM citation;
		ANALYZE`); err != nil {
		b.Fatal(err)
	}
	s := results.New(p)
	for _, r := range []struct {
		name string
		read func() error
	}{
		{"sources", func() error { _, err := s.Sources(ctx, nil, results.Scope{}); return err }},
		{"summary", func() error { _, err := s.Summary(ctx, nil, results.Scope{}); return err }},
		{"runs", func() error { _, err := s.Runs(ctx, results.RunsQuery{Limit: 100}); return err }},
		{"questions", func() error { _, err := s.RunQuestions(ctx, 250, results.Scope{}); return err }},
		{"gaps", func() error { _, err := s.Gaps(ctx, 250, results.Scope{}); return err }},
		{"prompts", func() error { _, err := s.Prompts(ctx, nil, results.Scope{}); return err }},
		{"engine", func() error {
			_, err := s.Engine(ctx, nil, results.Line{Surface: "claude_code", Endpoint: "claude", Fidelity: "model_match"})
			return err
		}},
		{"rates", func() error { _, err := s.Rates(ctx, nil, results.Scope{}, results.BySurface); return err }},
		{"competitors", func() error { _, err := s.Competitors(ctx, nil, results.Scope{}, results.BySurface); return err }},
		{"share", func() error { _, err := s.Share(ctx, nil, results.Scope{}); return err }},
	} {
		b.Run(r.name, func(b *testing.B) {
			before := p.Stat().AcquireCount()
			for b.Loop() {
				if err := r.read(); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(p.Stat().AcquireCount()-before)/float64(b.N), "acquires/op")
		})
	}
}
