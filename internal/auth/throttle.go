package auth

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/db"
)

// Throttling counts failed attempts per key in login_failures, so every
// replica sees the same count. Keys are "email:<address>" for passwords,
// "user:<id>" for second-factor and re-verification codes, and "ip:<addr>"
// for both. A key's row exists for unknown emails too, so throttling never
// reveals whether an account exists. The OAuth server counts refused token
// requests under "token:<addr>".

// freeAttempts is how many failures a key gets before backoff starts. An IP
// gets more, because an office or a carrier NAT puts many people behind one.
var freeAttempts = map[string]int{"email": 5, "user": 5, "ip": 30, "token": 30}

const (
	maxLoginBackoff    = 15 * time.Minute
	loginFailureWindow = time.Hour
)

func loginWait(free, failures int, sinceLast time.Duration) time.Duration {
	if sinceLast >= loginFailureWindow || failures < free {
		return 0
	}
	backoff := min(time.Second<<min(failures-free, 20), maxLoginBackoff)
	return max(backoff-sinceLast, 0)
}

func freeFor(key string) int {
	kind, _, _ := strings.Cut(key, ":")
	return freeAttempts[kind]
}

// A burst of requests sharing one address or account must not borrow a
// connection per waiter just to queue for the same Postgres advisory lock.
// Admit one per key locally. The database still serializes all replicas.
type attempts struct {
	mu   sync.Mutex
	busy map[string]chan struct{}
}

func (a *attempts) enter(ctx context.Context, keys []string) (func(), error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		a.mu.Lock()
		var wait chan struct{}
		for _, key := range keys {
			if wait = a.busy[key]; wait != nil {
				break
			}
		}
		if wait != nil {
			a.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-wait:
				continue
			}
		}
		// Take all keys together. A waiter never ties up a second key.
		if a.busy == nil {
			a.busy = make(map[string]chan struct{})
		}
		done := make(chan struct{})
		for _, key := range keys {
			a.busy[key] = done
		}
		a.mu.Unlock()
		return func() {
			a.mu.Lock()
			for _, key := range keys {
				delete(a.busy, key)
			}
			close(done)
			a.mu.Unlock()
		}, nil
	}
}

// guarded runs check as one attempt. Each caller checks its own credentials
// in a separate transaction. A check error that failed reports true counts
// against every key. Success clears onSuccess.
func (a *attempts) guarded(ctx context.Context, db db.Pool, keys, onSuccess []string, failed func(error) bool, check func(tx pgx.Tx) error) error {
	start := time.Now()
	wait, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	leave, err := a.enter(wait, keys)
	if err != nil {
		return err
	}
	defer leave()
	tx, err := beginAttempt(wait, db, keys)
	if elapsed := time.Since(start); elapsed >= time.Second {
		slog.WarnContext(ctx, "slow sign-in lock", "request_id", core.RequestFrom(ctx).ID, "duration_ms", elapsed.Milliseconds())
	}
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := throttled(ctx, tx, keys); err != nil {
		return err
	}
	checkErr := check(tx)
	switch {
	case checkErr == nil:
		err = clearKeys(ctx, tx, onSuccess)
	case failed(checkErr):
		err = fail(ctx, tx, keys)
	default:
		return checkErr
	}
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return checkErr
}

// Another replica may be checking the same keys. Release the connection
// and any partial locks before waiting. Only lock acquisition is retried,
// never the credential check, token rotation or commit.
func beginAttempt(ctx context.Context, pool db.Pool, keys []string) (pgx.Tx, error) {
	for delay := 25 * time.Millisecond; ; delay = min(delay*2, 250*time.Millisecond) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			return nil, err
		}
		var locked bool
		err = tx.QueryRow(ctx, `SELECT bool_and(pg_try_advisory_xact_lock(hashtext('byname.throttle:' || k)))
			FROM (SELECT unnest($1::text[]) AS k ORDER BY 1) s`, keys).Scan(&locked)
		if err != nil {
			_ = tx.Rollback(ctx)
			return nil, err
		}
		if locked {
			return tx, nil
		}
		if err := tx.Rollback(ctx); err != nil {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
	}
}

func throttled(ctx context.Context, db dbtx, keys []string) error {
	// Now() is frozen at transaction start. Measure from the actual
	// failure to the statement that checks the backoff.
	rows, err := db.Query(ctx, `
		SELECT key, failures, extract(epoch FROM statement_timestamp() - last_failed_at)::float8
		FROM login_failures WHERE key = ANY($1)`, keys)
	if err != nil {
		return err
	}
	defer rows.Close()
	var wait time.Duration
	for rows.Next() {
		var key string
		var failures int
		var since float64
		if err := rows.Scan(&key, &failures, &since); err != nil {
			return err
		}
		wait = max(wait, loginWait(freeFor(key), failures, time.Duration(since*float64(time.Second))))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if wait > 0 {
		return &ThrottledError{RetryAfter: wait.Truncate(time.Second) + time.Second}
	}
	return nil
}

func fail(ctx context.Context, db dbtx, keys []string) error {
	if _, err := db.Exec(ctx, `
		INSERT INTO login_failures (key, failures, last_failed_at) SELECT k, 1, statement_timestamp() FROM unnest($1::text[]) k
		ON CONFLICT (key) DO UPDATE SET
			failures = CASE WHEN login_failures.last_failed_at < excluded.last_failed_at - make_interval(secs => $2)
			           THEN 1 ELSE login_failures.failures + 1 END,
			last_failed_at = excluded.last_failed_at`, keys, loginFailureWindow.Seconds()); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `DELETE FROM login_failures WHERE last_failed_at < now() - interval '1 day'`)
	return err
}

// clearKeys forgets keys after a success. Callers never clear an IP key, so
// one valid account cannot reset the count for guesses against others.
func clearKeys(ctx context.Context, db dbtx, keys []string) error {
	_, err := db.Exec(ctx, `DELETE FROM login_failures WHERE key = ANY($1)`, keys)
	return err
}

// requestLimits caps the requests per address in each requestWindow for
// endpoints that write a row whether or not they succeed: client
// registration and authorization requests. Connecting an MCP client takes
// one of each, and a team behind one NAT shares the cap.
var requestLimits = map[string]int{"register": 20, "authorize": 30}

const requestWindow = 10 * time.Minute

// countRequest counts one request from addr against kind's limit, and
// refuses it until the window ends once the limit is reached.
func countRequest(ctx context.Context, db dbtx, kind, addr string) error {
	var requests int
	var left float64
	if err := db.QueryRow(ctx, `
		INSERT INTO request_counts AS c (key, window_start, requests) VALUES ($1, now(), 1)
		ON CONFLICT (key) DO UPDATE SET
			window_start = CASE WHEN c.window_start <= now() - make_interval(secs => $2) THEN now() ELSE c.window_start END,
			requests = CASE WHEN c.window_start <= now() - make_interval(secs => $2) THEN 1 ELSE c.requests + 1 END
		RETURNING requests, extract(epoch FROM window_start + make_interval(secs => $2) - now())::float8`,
		kind+":"+addr, requestWindow.Seconds()).Scan(&requests, &left); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `DELETE FROM request_counts WHERE window_start < now() - interval '1 day'`); err != nil {
		return err
	}
	if requests > requestLimits[kind] {
		return &ThrottledError{RetryAfter: time.Duration(left*float64(time.Second)).Truncate(time.Second) + time.Second}
	}
	return nil
}
