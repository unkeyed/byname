package db

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type schemaKey struct{}

const pathKey = "byname.schema"

// RouteSchemas points each connection a pool built from cfg hands out at
// the tables of the entity its query is bound to with In, or at the
// first entity's when it is bound to none, as sign-in is. Code that
// queries through such a pool must never SET search_path outside a
// transaction; SET LOCAL is fine.
//
// A connection remembers which binding it last served and skips the
// server for the next query of that binding. Once a deleted entity's
// schema is dropped, its path on such a connection would lead to the
// first entity's tables, so a binding Retire ended fails instead, and
// every new binding checks its schema on each connection it first uses.
func RouteSchemas(cfg *pgxpool.Config) {
	cfg.PrepareConn = func(ctx context.Context, conn *pgx.Conn) (bool, error) {
		want, _ := ctx.Value(schemaKey{}).(*binding)
		if want != nil && want.retired.Load() {
			return true, ErrRetired
		}
		if want != nil && want.schema == Home {
			want = nil
		}
		data := conn.PgConn().CustomData()
		if have, _ := data[pathKey].(*binding); have == want {
			return true, nil
		}
		if want == nil {
			if _, err := conn.Exec(ctx, `RESET search_path`); err != nil {
				return false, err
			}
			delete(data, pathKey)
			return true, nil
		}
		// A schema that is missing, or that the role cannot use, would
		// leave the install's own schema first on the path and hand out
		// the first entity's rows, so that fails here instead.
		var first string
		if err := conn.QueryRow(ctx, setPath, pgx.Identifier{want.schema.String()}.Sanitize(), false).Scan(nil, &first); err != nil {
			return false, err
		}
		if first != want.schema.String() {
			return false, fmt.Errorf("db: entity schema %s is missing or not usable", want.schema)
		}
		data[pathKey] = want
		return true, nil
	}
}

// In is p with every query, transaction and lock connection bound to
// schema's entity. p's pools must come from a config RouteSchemas
// prepared; In panics on a pool that was not, since its queries would
// silently read the first entity's tables.
func In(p Pool, schema Schema) Pool {
	if b, ok := p.(bound); ok {
		p = b.p
	}
	var pools []*pgxpool.Pool
	switch q := p.(type) {
	case *pgxpool.Pool:
		pools = []*pgxpool.Pool{q}
	case Lanes:
		pools = []*pgxpool.Pool{q.Web, q.Jobs, q.Locks}
	}
	for _, q := range pools {
		if q.Config().PrepareConn == nil {
			panic("db.In: the pool's config did not go through db.RouteSchemas")
		}
	}
	return bound{p, &binding{schema: schema}}
}

// ErrRetired is the answer to every query through a pool Retire ended.
var ErrRetired = errors.New("db: this entity was deleted")

// Retire ends p, a pool In bound to a deleted entity: every query through
// it from then on fails with ErrRetired. Pools In made for other entities,
// and other pools bound to the same one, are unaffected.
func Retire(p Pool) {
	if b, ok := p.(bound); ok {
		b.retired.Store(true)
	}
}

type bound struct {
	p Pool
	*binding
}

type binding struct {
	schema  Schema
	retired atomic.Bool
}

func (b bound) bind(ctx context.Context) context.Context {
	return context.WithValue(ctx, schemaKey{}, b.binding)
}

func (b bound) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return b.p.Exec(b.bind(ctx), sql, args...)
}

func (b bound) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return b.p.Query(b.bind(ctx), sql, args...)
}

func (b bound) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return b.p.QueryRow(b.bind(ctx), sql, args...)
}

func (b bound) SendBatch(ctx context.Context, batch *pgx.Batch) pgx.BatchResults {
	return b.p.SendBatch(b.bind(ctx), batch)
}

func (b bound) Begin(ctx context.Context) (pgx.Tx, error) { return b.p.Begin(b.bind(ctx)) }

func (b bound) Acquire(ctx context.Context) (*pgxpool.Conn, error) { return b.p.Acquire(b.bind(ctx)) }

// ReadEach sends the reads queue adds for each entity in one pipelined
// transaction, each entity's against its own tables, so reading n entities
// costs the round trips of one. queue must only add reads whose SQL is the
// same for every entity. An error is any entity's, and leaves what the
// others read incomplete.
func ReadEach(ctx context.Context, pool Pool, all []Entity, queue func(*pgx.Batch, Entity)) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		b := &pgx.Batch{}
		for _, w := range all {
			var schema *string // null leaves the role's own path, Home's
			if w.Schema != Home {
				s := pgx.Identifier{w.Schema.String()}.Sanitize()
				schema = &s
			}
			b.Queue(setPath, schema, true).QueryRow(func(row pgx.Row) error {
				var first *string
				if err := row.Scan(nil, &first); err != nil {
					return err
				}
				// As in RouteSchemas, a missing schema would read the
				// first entity's tables.
				if w.Schema != Home && (first == nil || *first != w.Schema.String()) {
					return fmt.Errorf("db: entity schema %s is missing or not usable", w.Schema)
				}
				return nil
			})
			queue(b, w)
		}
		return tx.SendBatch(ctx, b).Close()
	})
}

// KeyScope keeps keys an entity sends to a service every entity
// shares, such as Treg's idempotency keys, apart from another entity's
// same key: "" for the first entity, whose keys predate entities and
// must not change, and "entity_<id>/" for a pool In bound to any other.
func KeyScope(p Pool) string {
	if b, ok := p.(bound); ok && b.schema != Home {
		return b.schema.String() + "/"
	}
	return ""
}
