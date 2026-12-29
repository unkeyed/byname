package social_test

import (
	"sync"
	"testing"

	"github.com/unkeyed/byname/internal/checks/checkstest"
	"github.com/unkeyed/byname/internal/engines/tregtest"
)

func TestSocialStopsWhenAnotherJobReachesTheMonthlyCap(t *testing.T) {
	e := newEnv(t, true)
	s := checkstest.Settings()
	s.SpendCapMonthUSD = new(0.05)
	if _, err := e.cfg.PutSettings(e.ctx, s); err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	e.treg.Before(func(tregtest.Call) *tregtest.Refusal {
		once.Do(func() {
			_, err := e.db.Exec(e.ctx, `INSERT INTO source_call (url, tool, status, cost_usd, called_at)
				VALUES ('https://example.org/', 'extract', 'ok', 0.05, $1)`, e.now)
			if err != nil {
				t.Error(err)
			}
		})
		return nil
	})
	if err := e.svc.Fetch(e.ctx); err == nil {
		t.Fatal("expected fetch to stop at cap")
	}
	if status, _ := e.lastJob(); status != "capped" || len(e.treg.Calls()) != 1 || e.bsky.count() != 3 {
		t.Fatalf("job %s after %d paid and %d free calls, want capped after 1 paid and 3 free", status, len(e.treg.Calls()), e.bsky.count())
	}
}
