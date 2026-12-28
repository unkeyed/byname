package results

import (
	"context"
	"time"

	"github.com/unkeyed/byname/internal/db"
)

type reads[K comparable, V any] struct{ shared db.Reads[K, V] }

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
	return g.shared.Do(ctx, key, load)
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
