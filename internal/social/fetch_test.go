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

func TestRefetchUpdatesAuthorHandles(t *testing.T) {
	e := newEnv(t, true)
	e.fetch()
	rows, err := e.db.Exec(e.ctx, `UPDATE social_mention SET author_handle = 'stale-handle' WHERE network = 'bluesky'`)
	if err != nil || rows.RowsAffected() == 0 {
		t.Fatalf("seed stale handles: %d rows, %v", rows.RowsAffected(), err)
	}
	e.fetch()
	if n := e.count(`SELECT count(*) FROM social_mention WHERE network = 'bluesky' AND author_handle <> 'stale-handle' AND author_handle <> ''`); n == 0 {
		t.Fatal("refetch did not refresh any Bluesky handles")
	}
}
