package db

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type schemaKey struct{}

const pathKey = "byname.schema"

// Schema locks use the two-integer namespace, separate from job locks.
// DropEntity takes the exclusive side so a sweep on another replica
// cannot remove a schema between checking its path and using it.
const schemaLock = "hashtext('byname.schema'), hashtext($1::text)"

// RouteSchemas binds a connection for the whole checkout, including
// transactions and lock connections. A stale replica may never have
// received Retire, so verify every non-home checkout against Postgres.
func RouteSchemas(cfg *pgxpool.Config) {
	cfg.PrepareConn = func(ctx context.Context, conn *pgx.Conn) (bool, error) {
		want, _ := ctx.Value(schemaKey{}).(*binding)
		if want != nil && want.retired.Load() {
			return true, ErrRetired
		}
		if want == nil || want.schema == Home {
			return true, nil
		}
		name := want.schema.String()
		b := &pgx.Batch{}
		b.Queue("SELECT pg_advisory_lock_shared("+schemaLock+")", name)
		queuePath(b, want.schema, false)
		if err := conn.SendBatch(ctx, b).Close(); err != nil {
			// Destroy the session, which may already own the lock.
			return false, err
		}
		conn.PgConn().CustomData()[pathKey] = name
		return true, nil
	}
	cfg.AfterRelease = func(conn *pgx.Conn) bool {
		data := conn.PgConn().CustomData()
		name, ok := data[pathKey].(string)
		if !ok {
			return true
		}
		delete(data, pathKey)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		b := &pgx.Batch{}
		b.Queue("RESET search_path")
		b.Queue("SELECT pg_advisory_unlock_shared("+schemaLock+")", name)
		return conn.SendBatch(ctx, b).Close() == nil
	}
}

func queuePath(b *pgx.Batch, schema Schema, local bool) {
	var name *string
	if schema != Home {
		name = new(pgx.Identifier{schema.String()}.Sanitize())
	}
	b.Queue(setPath, name, local).QueryRow(func(row pgx.Row) error {
		var first *string
		if err := row.Scan(nil, &first); err != nil {
			return err
		}
		if schema != Home && (first == nil || *first != schema.String()) {
			return fmt.Errorf("db: entity schema %s is missing or not usable", schema)
		}
		return nil
	})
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
			if w.Schema != Home {
				b.Queue("SELECT pg_advisory_xact_lock_shared("+schemaLock+")", w.Schema.String())
			}
			queuePath(b, w.Schema, true)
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
