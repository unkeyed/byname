package auth

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAttemptWaitsBeforeBorrowingAConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var a attempts
		leave, err := a.enter(t.Context(), []string{"ip:shared"})
		if err != nil {
			t.Fatal(err)
		}
		// A blocked attempt must neither touch the pool nor reserve a
		// second key. A nil pool will panic if it tries to begin.
		ctx, cancel := context.WithCancel(t.Context())
		waiter := make(chan error, 1)
		go func() {
			waiter <- a.guarded(ctx, nil, []string{"email:user", "ip:shared"}, nil, nil, nil)
		}()
		synctest.Wait()
		release, err := a.enter(t.Context(), []string{"email:user"})
		if err != nil {
			t.Fatal(err)
		}
		release()
		cancel()
		if err := <-waiter; !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled waiter = %v", err)
		}
		if err := a.guarded(t.Context(), nil, []string{"ip:shared"}, nil, nil, nil); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("stalled waiter = %v", err)
		}
		leave()
	})
}

func TestReplicaContentionReturnsTheConnectionBetweenLockAttempts(t *testing.T) {
	f := newFixture(t)
	cfg := f.pool.Config()
	cfg.MaxConns = 1
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	web, err := pgxpool.NewWithConfig(ctx, cfg)
	f.must(err)
	defer web.Close()

	// A different replica owns only the second key. Waiting for it must
	// release both the first key and the sole request connection.
	holder, err := beginAttempt(ctx, f.pool, []string{"ip:shared"})
	f.must(err)
	defer holder.Rollback(ctx)
	done := make(chan error, 1)
	calls := 0
	go func() {
		done <- f.users.attempts.guarded(ctx, web, []string{"email:user", "ip:shared"}, nil, nil, func(tx pgx.Tx) error {
			calls++
			return nil
		})
	}()
	for web.Stat().AcquireCount() == 0 {
		select {
		case <-ctx.Done():
			t.Fatal("the waiter never started")
		case <-time.After(time.Millisecond):
		}
	}
	probe, stop := context.WithTimeout(ctx, time.Second)
	defer stop()
	other, err := beginAttempt(probe, web, []string{"email:user"})
	f.must(err)
	f.must(other.Rollback(probe))
	select {
	case err := <-done:
		t.Fatalf("attempt ran before the second key was available: %v", err)
	default:
	}
	f.must(holder.Rollback(ctx))
	f.must(<-done)
	if calls != 1 {
		t.Fatalf("checked credentials %d times, want exactly once", calls)
	}
}
