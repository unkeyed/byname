package results

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/unkeyed/byname/internal/db"
)

func TestJobAndWebReadsAreIndependent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		web := t.Context()
		job := db.Background(web)
		for _, pair := range [][2]context.Context{{web, job}, {job, web}} {
			var g reads[int, int]
			hold := make(chan struct{})
			go func() {
				_, _ = g.do(pair[0], 1, func(context.Context) (int, error) {
					<-hold
					return 1, nil
				})
			}()
			synctest.Wait()
			value, err := g.do(pair[1], 1, func(context.Context) (int, error) { return 2, nil })
			close(hold)
			if err != nil || value != 2 {
				t.Fatalf("read shared work across pools: %d, %v", value, err)
			}
		}
	})
}

func TestSharedRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var g reads[string, int]
		start := make(chan struct{})
		out := make(chan int, 8)
		for i := range cap(out) {
			go func() {
				n, err := g.do(t.Context(), "same", func(context.Context) (int, error) {
					<-start
					return i, nil
				})
				if err != nil {
					t.Error(err)
				}
				out <- n
			}()
		}
		synctest.Wait()
		close(start)
		first := <-out
		for range cap(out) - 1 {
			if n := <-out; n != first {
				t.Fatalf("overlapping readers ran separate queries: %d and %d", first, n)
			}
		}
		n, err := g.do(t.Context(), "same", func(context.Context) (int, error) { return 9, nil })
		if err != nil || n != 9 {
			t.Fatalf("result was cached after completion: %d, %v", n, err)
		}
	})
}

func TestReadBudgetIncludesTheWaitForAnotherCaller(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var g reads[int, int]
		owner, cancel := context.WithCancel(t.Context())
		slow := func(ctx context.Context) (int, error) {
			<-ctx.Done()
			return 0, ctx.Err()
		}
		go func() {
			if _, err := g.do(owner, 1, slow); !errors.Is(err, context.Canceled) {
				t.Errorf("owner: %v", err)
			}
		}()
		synctest.Wait()
		time.AfterFunc(15*time.Second, cancel)
		start := time.Now()
		_, err := g.do(t.Context(), 1, slow)
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 20*time.Second {
			t.Fatalf("budget reset after handoff: %v after %v", err, time.Since(start))
		}
	})
}
