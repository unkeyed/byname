package db

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/core"
)

// Unavailable recognizes a failed connection or a wait that ran out of
// time, including limits enforced by Postgres itself.
func Unavailable(err error) bool {
	if errors.Is(err, ErrReportBusy) {
		return true
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "53300", "55P03", "57014", "57P01", "57P02", "57P03":
			return true
		}
		return strings.HasPrefix(pg.Code, "08")
	}
	var network net.Error
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.As(err, &network)
}

// Limits bounds time in the pool queue independently of time executing
// SQL. pgx uses the context returned by each Start for that operation.
// This covers Begin, transaction statements and reading rows, without
// putting a short deadline on an entire sync or streaming MCP request.
type Limits struct {
	Lane           string
	Acquire, Query time.Duration
}

type operationKey string
type operation struct {
	start  time.Time
	cancel context.CancelFunc
}

type migrationKey struct{}

func start(ctx context.Context, op operationKey, limit time.Duration) context.Context {
	if limit <= 0 || ctx.Value(migrationKey{}) != nil {
		return ctx
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	return context.WithValue(ctx, op, operation{time.Now(), cancel})
}

func (l Limits) TraceAcquireStart(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireStartData) context.Context {
	return start(ctx, "acquire", l.Acquire)
}

func (l Limits) TraceAcquireEnd(ctx context.Context, pool *pgxpool.Pool, data pgxpool.TraceAcquireEndData) {
	l.end(ctx, "acquire", pool, data.Err)
}

func (l Limits) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return start(ctx, "query", l.Query)
}

func (l Limits) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	l.end(ctx, "query", nil, data.Err)
}

// Checks write answers in batches. pgx gives a batch its own hooks.
func (l Limits) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	return start(ctx, "batch", l.Query)
}

func (l Limits) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}

func (l Limits) TraceBatchEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceBatchEndData) {
	l.end(ctx, "batch", nil, data.Err)
}

func (l Limits) end(ctx context.Context, op operationKey, pool *pgxpool.Pool, err error) {
	o, ok := ctx.Value(op).(operation)
	if !ok {
		return
	}
	defer o.cancel()
	elapsed := time.Since(o.start)
	if elapsed < time.Second && ctx.Err() == nil && (pool == nil || err == nil) {
		return
	}
	// SQL, parameters and database errors can contain private data.
	attrs := []any{"pool", l.Lane, "operation", op, "duration_ms", elapsed.Milliseconds(), "failed", err != nil}
	if id := core.RequestFrom(ctx).ID; id != "" {
		attrs = append(attrs, "request_id", id)
	}
	if ctx.Err() != nil {
		attrs = append(attrs, "cause", ctx.Err())
	}
	if pool != nil {
		stats := pool.Stat()
		attrs = append(attrs, "in_use", stats.AcquiredConns(), "max", stats.MaxConns(), "connecting", stats.ConstructingConns())
	}
	slog.WarnContext(ctx, "slow or interrupted database operation", attrs...)
}
