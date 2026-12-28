package results

import (
	"context"
	"sync"
	"time"

	"github.com/unkeyed/byname/internal/db"
)

// Each Service belongs to one entity. Its reports are read-only and have
// the same output for every authorized caller with the same arguments.
// Share only work in progress, never the result of a completed request.
type reads[K comparable, V any] struct {
	mu     sync.Mutex
	active map[K]*reading[V]
}

type reading[V any] struct {
	done  chan struct{}
	value V
	err   error
	retry bool
}

// history takes one report slot per distinct scan, after sharing work and
// before asking for any connections. Nested queries use the same slot.
func (g *reads[K, V]) history(ctx context.Context, pool db.Pool, key K, load func(context.Context) (V, error)) (V, error) {
	return g.do(ctx, key, func(ctx context.Context) (V, error) {
		done, err := db.StartReport(ctx, pool)
		if err != nil {
			var zero V
			return zero, err
		}
		defer done()
		return load(ctx)
	})
}

func (g *reads[K, V]) do(ctx context.Context, key K, load func(context.Context) (V, error)) (V, error) {
	// A check-completed notification must see the final answers, even
	// if a dashboard read started before the check finished. Jobs use
	// their own pool and deadlines and never hold up a request.
	if db.IsBackground(ctx) {
		return load(ctx)
	}
	// Include queuing, any handoff between callers and every statement
	// in one budget, leaving time for a response before the UI's timeout.
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var zero V
	for {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		g.mu.Lock()
		if r := g.active[key]; r != nil {
			g.mu.Unlock()
			select {
			case <-ctx.Done():
				return zero, ctx.Err()
			case <-r.done:
				if r.retry {
					continue // The owner left. Elect a live caller to take over.
				}
				return r.value, r.err
			}
		}
		if g.active == nil {
			g.active = make(map[K]*reading[V])
		}
		r := &reading[V]{done: make(chan struct{}), retry: true}
		g.active[key] = r
		g.mu.Unlock()

		// Run in the owner's handler. Even a panic must wake the waiters
		// and leave HTTP's normal recovery in control.
		defer func() {
			g.mu.Lock()
			delete(g.active, key)
			close(r.done)
			g.mu.Unlock()
		}()
		r.value, r.err = load(ctx)
		r.retry = ctx.Err() != nil && r.err != nil
		return r.value, r.err
	}
}

type rangeKey struct {
	since string
	scope Scope
	by    Grouping
}

type engineKey struct {
	since string
	line  Line
}

type runKey struct {
	id    int64
	scope Scope
}

func sinceKey(since *time.Time) string {
	if since == nil {
		return ""
	}
	return since.UTC().Format(time.RFC3339Nano)
}
