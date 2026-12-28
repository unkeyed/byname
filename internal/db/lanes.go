package db

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/core"
)

// Pool is what the services query through. A *pgxpool.Pool is one, and so
// is Lanes, which keeps background work off the connections requests need.
// Acquire is only for TryLock and Lock, which hold a session advisory lock
// on the connection: the work done under the lock goes through the other
// methods.
type Pool interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	// SendBatch runs every statement in b in one round trip, on one
	// connection, which is back in the pool once the results are closed.
	SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults
	Begin(ctx context.Context) (pgx.Tx, error)
	Acquire(ctx context.Context) (*pgxpool.Conn, error)
}

// Lanes sends each query to one of two pools by its context: work started
// under Background (checks, syncs, deliveries) to Jobs, everything else,
// which is requests, to Web. A check that fills Jobs never makes a page
// wait for a connection.
//
// Connections that hold a session lock come from Locks, never from the
// pools that do the work. A job holding a lock and waiting for a Jobs
// connection then never blocks another job holding a Jobs connection, so
// no number of jobs can wedge the pools, however small they are.
type Lanes struct {
	Web, Jobs, Locks *pgxpool.Pool
	reports          chan struct{}
}

// WebWait bounds the time a request waits for a database connection.
const WebWait = 3 * time.Second

// Reports can wait longer for their turn because no connection is held.
// Leave most of their 20-second budget for the report itself.
const reportWait = 6 * time.Second

// ErrReportBusy means only the report slots are full. Other reads can proceed.
var ErrReportBusy = errors.New("too many reports are running")

// WithReportLimit shares a single allowance across all entities. Expensive
// history scans can use up to half the request pool, leaving capacity for
// sign-in, token refresh and interactive reads without opening more sockets.
func (l Lanes) WithReportLimit() Lanes {
	l.reports = make(chan struct{}, max(1, l.Web.Config().MaxConns/2))
	return l
}

// StartReport takes a slot before the first query, never while holding a
// connection. Call the returned function when the report is complete.
func StartReport(ctx context.Context, pool Pool) (func(), error) {
	if b, ok := pool.(bound); ok {
		pool = b.p
	}
	l, ok := pool.(Lanes)
	if !ok || l.reports == nil || l.pick(ctx) != l.Web {
		return func() {}, nil
	}
	wait, cancel := context.WithTimeout(ctx, reportWait)
	defer cancel()
	select {
	case l.reports <- struct{}{}:
		return func() { <-l.reports }, nil
	case <-wait.Done():
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		slog.WarnContext(ctx, "report queue full", "request_id", core.RequestFrom(ctx).ID, "limit", cap(l.reports))
		return nil, ErrReportBusy
	}
}

type backgroundKey struct{}

// Background marks ctx, and every context derived from it, as background
// work, so Lanes sends its queries to the Jobs pool.
func Background(ctx context.Context) context.Context {
	return context.WithValue(ctx, backgroundKey{}, true)
}

// IsBackground identifies work that must stay independent of web requests.
func IsBackground(ctx context.Context) bool {
	bg, _ := ctx.Value(backgroundKey{}).(bool)
	return bg
}

func (l Lanes) pick(ctx context.Context) *pgxpool.Pool {
	if IsBackground(ctx) {
		return l.Jobs
	}
	return l.Web
}

func (l Lanes) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return l.pick(ctx).Exec(ctx, sql, args...)
}

func (l Lanes) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return l.pick(ctx).Query(ctx, sql, args...)
}

func (l Lanes) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return l.pick(ctx).QueryRow(ctx, sql, args...)
}

func (l Lanes) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	return l.pick(ctx).SendBatch(ctx, b)
}

func (l Lanes) Begin(ctx context.Context) (pgx.Tx, error) { return l.pick(ctx).Begin(ctx) }

func (l Lanes) Acquire(ctx context.Context) (*pgxpool.Conn, error) { return l.Locks.Acquire(ctx) }

// Close closes every pool that is open.
func (l Lanes) Close() {
	for _, p := range []*pgxpool.Pool{l.Web, l.Jobs, l.Locks} {
		if p != nil {
			p.Close()
		}
	}
}
