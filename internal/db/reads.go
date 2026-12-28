package db

import (
	"context"
	"sync"
	"time"
)

// Reads shares a read among the callers asking for it at the same time.
// Keep one per kind of read in a service, which belongs to one entity: the
// read must have no effects and have the same output for every authorized
// caller with the same key. Only work in progress is shared, never the
// result of a completed request.
type Reads[K comparable, V any] struct {
	mu     sync.Mutex
	active map[K]*reading[V]
}

type reading[V any] struct {
	done  chan struct{}
	value V
	err   error
	retry bool
}

// Do runs load, or waits for the result of the same load already running.
func (g *Reads[K, V]) Do(ctx context.Context, key K, load func(context.Context) (V, error)) (V, error) {
	// A check-completed notification must see the final answers, even
	// if a dashboard read started before the check finished. Jobs use
	// their own pool and deadlines and never hold up a request.
	if IsBackground(ctx) {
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
