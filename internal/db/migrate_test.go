package db_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/testdb"
)

// Start together before the entity migration, then repeat once all
// global and per-entity files have been recorded.
func TestMigrateIsIdempotent(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Through(t, "018_samples.sql")

	var wg sync.WaitGroup
	errs := make(chan error, 3)
	for range 3 {
		wg.Go(func() { errs <- db.Migrate(ctx, pool) })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	files, err := fs.Glob(os.DirFS("migrations"), "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	var recorded int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&recorded); err != nil {
		t.Fatal(err)
	}
	if recorded != len(files) {
		t.Fatalf("schema_migrations has %d rows, want one per file (%d)", recorded, len(files))
	}
}

// A role that can only read and write data, like PlanetScale Postgres's
// read/write role, starts against a database another role already migrated,
// and is refused once a migration is pending.
func TestMigrateNeedsNoDDLWhenUpToDate(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)

	b := make([]byte, 8)
	_, _ = rand.Read(b)
	role := "byname_rw_" + hex.EncodeToString(b)
	if _, err := pool.Exec(ctx, `CREATE ROLE `+role+` NOLOGIN IN ROLE pg_read_all_data, pg_write_all_data`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DROP ROLE IF EXISTS `+role) })
	if _, err := pool.Exec(ctx, `REVOKE CREATE ON SCHEMA public FROM PUBLIC`); err != nil {
		t.Fatal(err)
	}

	cfg := pool.Config().Copy()
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, `SET ROLE `+role)
		return err
	}
	rw, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer rw.Close()

	if err := db.Migrate(ctx, rw); err != nil {
		t.Fatalf("Migrate as a read/write role on an up-to-date database: %v", err)
	}

	// Forget the last migration so it is pending again.
	if _, err := pool.Exec(ctx, `DELETE FROM schema_migrations WHERE name = (SELECT max(name) FROM schema_migrations)`); err != nil {
		t.Fatal(err)
	}
	var pgErr *pgconn.PgError
	if err := db.Migrate(ctx, rw); !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("Migrate as a read/write role with a migration pending: got %v, want permission denied (42501)", err)
	}
}

// Every start asks what is recorded before it asks for the migrate lock,
// so an up-to-date database starts while another replica holds the lock,
// and rows only a newer binary records change nothing.
func TestMigrateTakesNoLockWhenUpToDate(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool := testdb.New(t)
	if _, err := db.CreateEntity(ctx, pool, "Second", "second"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO schema_migrations (name) VALUES ('migrations/999_newer.sql');
		INSERT INTO entity_migration (entity_id, name) SELECT id, '999_newer.sql' FROM entity`); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('byname.migrate'))`); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("Migrate on an up-to-date database while another replica migrates: %v", err)
	}
}

// Replicas booting together on an old release's database all find the same
// files missing. Each file still applies once.
func TestReplicasUpgradeTogether(t *testing.T) {
	for _, last := range []string{"001_init.sql", "016_social_filters.sql", "018_samples.sql"} {
		t.Run(last, func(t *testing.T) {
			t.Parallel()
			pool := testdb.Through(t, last)
			migrateTogether(t, pool)
			requireAllRecorded(t, pool)
		})
	}
}

// An entity that has only some of the files gets the rest, whichever they
// are and however many newer files it records, and its neighbours stay
// as they were.
func TestMigrateFinishesAHalfMigratedEntity(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	var half db.Entity
	for _, slug := range []string{"one", "two", "three"} {
		w, err := db.CreateEntity(ctx, pool, slug, slug)
		if err != nil {
			t.Fatal(err)
		}
		if slug == "two" {
			half = w
		}
	}
	// The newer file makes up the count, so counting rows alone would call
	// this entity done.
	s := half.Schema.String()
	if _, err := pool.Exec(ctx, `DROP TABLE `+s+`.source_call CASCADE;
		ALTER TABLE `+s+`.source_page DROP COLUMN read_by;
		DELETE FROM entity_migration WHERE name = '006_source_call.sql' AND entity_id = (SELECT id FROM entity WHERE slug = 'two');
		INSERT INTO entity_migration (entity_id, name) SELECT id, '999_newer.sql' FROM entity WHERE slug = 'two'`); err != nil {
		t.Fatal(err)
	}
	if done, err := db.MigratedEntities(ctx, pool); err != nil || done[half.ID] || len(done) != 3 {
		t.Fatalf("MigratedEntities = %v %v, want the three others and not %d", done, err, half.ID)
	}
	migrateTogether(t, pool)
	requireAllRecorded(t, pool)
	if _, err := pool.Exec(ctx, `SELECT read_by FROM `+s+`.source_page; SELECT 1 FROM `+s+`.source_call`); err != nil {
		t.Fatalf("the half-migrated entity's tables: %v", err)
	}
}

func migrateTogether(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var wg sync.WaitGroup
	errs := make([]error, 3)
	for i := range errs {
		wg.Go(func() { errs[i] = db.Migrate(context.Background(), pool) })
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

func requireAllRecorded(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	global, err := fs.Glob(os.DirFS("migrations"), "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	entity, err := fs.Glob(os.DirFS("migrations/entity"), "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	var applied, short int
	if err := pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM schema_migrations),
		(SELECT count(*) FROM entity e WHERE (SELECT count(*) FROM entity_migration m WHERE m.entity_id = e.id AND m.name = ANY ($1)) < $2)`,
		entity, len(entity)).Scan(&applied, &short); err != nil {
		t.Fatal(err)
	}
	if applied != len(global) || short != 0 {
		t.Fatalf("%d of %d global files recorded, %d entities lacking a file", applied, len(global), short)
	}
}
