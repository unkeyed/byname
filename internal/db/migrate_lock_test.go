package db_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/testdb"
)

// before006 returns a database with entity/006 undone and forgotten, and
// every other migration applied, so 006 is the only file pending.
func before006(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	pool := testdb.New(t)
	if _, err := pool.Exec(ctx, `DROP VIEW spend; DROP TABLE source_call; ALTER TABLE source_page DROP COLUMN read_by`); err != nil {
		t.Fatal(err)
	}
	tag, err := pool.Exec(ctx, `DELETE FROM entity_migration WHERE name = '006_source_call.sql'`)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("forget entity/006: %d rows, %v", tag.RowsAffected(), err)
	}
	return pool
}

// logged collects the default logger's output until the test ends.
func logged(t *testing.T) *logBuffer {
	t.Helper()
	var logs logBuffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &logs
}

type logBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// hold opens a transaction that reads table, as pg_dump or a forgotten psql
// session does, and returns what ends it.
func hold(t *testing.T, pool *pgxpool.Pool, table string) (release func()) {
	t.Helper()
	tx, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	release = sync.OnceFunc(func() { _ = tx.Rollback(context.Background()) })
	t.Cleanup(release)
	if _, err := tx.Exec(context.Background(), `SELECT 1 FROM `+table+` LIMIT 1`); err != nil {
		t.Fatal(err)
	}
	return release
}

// While a transaction holds a table a migration alters, other reads of the
// table and other replicas' migrations get through, and the migration
// finishes once the transaction ends. Both tracks.
func TestBlockedMigrationLetsReadsThrough(t *testing.T) {
	for _, tc := range []struct {
		name, table string
		open        func(*testing.T) *pgxpool.Pool
	}{
		{"entity", "source_page", before006},
		{"global", "instance_settings", func(t *testing.T) *pgxpool.Pool { return testdb.Through(t, "017_search.sql") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			pool := tc.open(t)
			logs := logged(t)
			release := hold(t, pool, tc.table)
			done := make(chan error, 1)
			go func() { done <- db.Migrate(ctx, pool) }()

			var worst time.Duration
			free := false
			for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
				start := time.Now()
				if _, err := pool.Exec(ctx, `SELECT 1 FROM `+tc.table+` LIMIT 1`); err != nil {
					t.Fatal(err)
				}
				worst = max(worst, time.Since(start))
				var got bool
				if err := pool.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtext('byname.migrate'))`).Scan(&got); err != nil {
					t.Fatal(err)
				}
				free = free || got && logs.String() != ""
			}
			if worst > time.Second {
				t.Errorf("a read waited %s behind the blocked migration", worst)
			}
			if !free {
				t.Error("the blocked migration kept the migrate lock between tries")
			}
			if out := logs.String(); strings.Count(out, "waiting for other transactions") != 1 || !strings.Contains(out, "): "+tc.table) {
				t.Errorf("want one log line naming who holds %s, got %q", tc.table, out)
			}
			select {
			case err := <-done:
				t.Fatalf("Migrate returned %v while its table was held", err)
			default:
			}
			release()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(15 * time.Second):
				t.Fatal("Migrate did not finish after the table was released")
			}
			if ok, err := db.EntityMigrated(ctx, pool, 1); err != nil || !ok {
				t.Fatalf("EntityMigrated = %v, %v", ok, err)
			}
		})
	}
}

// Transactions that overlap never leave the short wait a gap, though no one
// of them stays. The migration then waits longer now and again.
func TestMigrationOutlastsOverlappingReads(t *testing.T) {
	pool := before006(t)
	logged(t)
	db.SetLockReportEvery(t, time.Second)
	stop := make(chan struct{})
	var readers sync.WaitGroup
	for i := range 2 {
		readers.Go(func() {
			time.Sleep(time.Duration(i) * 600 * time.Millisecond)
			for {
				select {
				case <-stop:
					return
				default:
				}
				_, _ = pool.Exec(context.Background(), `SELECT pg_sleep(1.2) FROM (SELECT count(*) FROM source_page) s`)
			}
		})
	}
	defer readers.Wait()
	defer close(stop)
	time.Sleep(700 * time.Millisecond)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("Migrate behind overlapping reads: %v", err)
	}
}

// The limit on table locks does not cover the wait for another replica's
// migration, which can take minutes.
func TestMigrateWaitsForAnotherReplica(t *testing.T) {
	ctx := t.Context()
	pool := before006(t)
	logs := logged(t)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('byname.migrate'))`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- db.Migrate(ctx, pool) }()
	time.Sleep(time.Second)
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if out := logs.String(); out != "" {
		t.Fatalf("waiting for the migrate lock timed out: %q", out)
	}
}

// Stopping the process ends the wait. A running replica catching up one
// entity never waits in a loop: its next refresh tries again.
func TestBlockedMigrationStops(t *testing.T) {
	pool := before006(t)
	logged(t)
	hold(t, pool, "source_page")
	ctx, cancel := context.WithTimeout(t.Context(), 800*time.Millisecond)
	defer cancel()
	if err := db.Migrate(ctx, pool); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Migrate with its context ended = %v", err)
	}
	all, err := db.Entities(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	var pgErr *pgconn.PgError
	if err := db.MigrateEntity(t.Context(), pool, all[0]); !errors.As(err, &pgErr) || pgErr.Code != "55P03" || time.Since(start) > 3*time.Second {
		t.Fatalf("MigrateEntity = %v after %s, want lock_not_available from one try", err, time.Since(start))
	}
}
