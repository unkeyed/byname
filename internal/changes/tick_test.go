package changes_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/changes"
	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/secretbox"
)

type tickPool struct {
	*pgxpool.Pool
	beforeLock func()
}

func (p tickPool) Acquire(ctx context.Context) (*pgxpool.Conn, error) {
	p.beforeLock()
	return p.Pool.Acquire(ctx)
}

func TestTickRechecksAfterAnotherReplicaFinishes(t *testing.T) {
	e := newEnv(t, "UTC")
	e.connect()
	locks := 0
	pool := tickPool{e.db, func() {
		// Another replica finishes just before we take each lock.
		locks++
		if locks > 2 {
			t.Fatal("idle tick tried to acquire a lock")
		}
		if err := e.svc.Tick(e.ctx); err != nil {
			t.Fatal(err)
		}
	}}
	s := changes.New(pool, e.search, changes.Options{Secrets: secretbox.ForTest(), GitHubBaseURL: e.gh.URL, Now: func() time.Time { return e.now }})
	// Race the poll first, then make only the watch due.
	if err := s.Tick(e.ctx); err != nil {
		t.Fatal(err)
	}
	e.syncCompleted()
	for range 2 {
		if err := s.Tick(e.ctx); err != nil {
			t.Fatal(err)
		}
	}
	if locks != 2 {
		t.Fatalf("got %d lock attempts, want 2", locks)
	}
	for _, job := range []string{"site_changes", "recrawl_watch", "verdicts"} {
		if n := e.count("SELECT count(*) FROM job_run WHERE job = $1", job); n != 1 {
			t.Errorf("%s ran %d times, want once", job, n)
		}
	}
}

func TestTickRecoversOnlyUnlockedJobsWhenIdle(t *testing.T) {
	for _, watchJob := range []string{"recrawl_watch", "verdicts"} {
		t.Run(watchJob, func(t *testing.T) {
			e := newEnv(t, "UTC")
			for _, job := range []string{"site_changes", watchJob} {
				if _, err := e.db.Exec(e.ctx, "INSERT INTO job_run (job, trigger, started_at) VALUES ($1, 'scheduled', $2)", job, e.now); err != nil {
					t.Fatal(err)
				}
			}
			unlock, err := db.Lock(e.ctx, e.db, db.EntityLock("byname.changes.watch"))
			if err != nil {
				t.Fatal(err)
			}
			err = e.svc.Tick(e.ctx)
			unlock()
			if err != nil {
				t.Fatal(err)
			}
			if e.count("SELECT count(*) FROM job_run WHERE job = 'site_changes' AND status = 'failed'") != 1 ||
				e.count("SELECT count(*) FROM job_run WHERE status = 'running'") != 1 {
				t.Fatal("expected only the interrupted poll to be recovered")
			}
			if err := e.svc.Tick(e.ctx); err != nil {
				t.Fatal(err)
			}
			if e.count("SELECT count(*) FROM job_run WHERE status = 'failed' AND finished_at IS NOT NULL") != 2 ||
				e.count("SELECT count(*) FROM job_run") != 2 {
				t.Fatal("expected recovery without starting any new jobs")
			}
		})
	}
}
