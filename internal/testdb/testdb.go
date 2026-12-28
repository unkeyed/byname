// Package testdb gives each test its own freshly migrated Postgres database,
// so tests can run in parallel and never see each other's rows.
//
// It connects to TEST_DATABASE_URL, defaulting to the docker compose
// Postgres (`docker compose up -d db`). The role there must be allowed to
// CREATE DATABASE. An unreachable server fails the test instead of skipping
// it, so a missing database can never pass CI by accident.
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/db"
)

// DefaultURL is the docker compose database.
const DefaultURL = "postgres://byname:byname@localhost:5432/byname?sslmode=disable"

// New returns a private, fully migrated database and drops it after the test.
// CI supplies a clean BYNAME_TEST_TEMPLATE migrated once for this run.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	return Through(t, "")
}

// Through is New applying the global migrations through the file named
// last only, such as 016_social_filters.sql, so a test can seed a database
// the way an earlier release left it and then upgrade it with db.Migrate.
// An empty last applies every migration, as New does.
func Through(t testing.TB, last string) *pgxpool.Pool {
	t.Helper()
	return ThroughIn(t, last, "")
}

// ThroughIn is Through on an install whose tables live in schema rather
// than public, as when DATABASE_URL sets search_path or the role has a
// schema of its own. An empty schema is public.
func ThroughIn(t testing.TB, last, schema string) *pgxpool.Pool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	url := adminURL()
	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("testdb: Postgres is unreachable at %s: %v\nStart it with `docker compose up -d db`, or set TEST_DATABASE_URL.", redact(url), err)
	}
	defer admin.Close(context.Background())

	name := "byname_test_" + randomHex(8)
	// test-fast migrates a fresh template once per run. Upgrade and custom
	// schema tests still need to start with an empty database.
	create := "CREATE DATABASE " + name
	template := os.Getenv("BYNAME_TEST_TEMPLATE")
	clone := template != "" && last == "" && schema == ""
	if clone {
		create += " TEMPLATE " + pgx.Identifier{template}.Sanitize()
	}
	if _, err := admin.Exec(ctx, create); err != nil {
		t.Fatalf("testdb: create %s: %v", name, err)
	}
	t.Cleanup(func() { drop(t, url, name) })

	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatalf("testdb: %v", err)
	}
	cfg.ConnConfig.Database = name
	if schema != "" {
		conn, err := pgx.ConnectConfig(ctx, cfg.ConnConfig)
		if err != nil {
			t.Fatalf("testdb: connect %s: %v", name, err)
		}
		_, err = conn.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize())
		conn.Close(ctx)
		if err != nil {
			t.Fatalf("testdb: create schema %s: %v", schema, err)
		}
		cfg.ConnConfig.RuntimeParams["search_path"] = schema
	}
	db.RouteSchemas(cfg)
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("testdb: connect %s: %v", name, err)
	}
	t.Cleanup(pool.Close)
	if clone {
		return pool
	}
	migrate := db.Migrate
	if last != "" {
		migrate = func(ctx context.Context, pool *pgxpool.Pool) error { return db.MigrateThrough(ctx, pool, last) }
	}
	if err := migrate(ctx, pool); err != nil {
		t.Fatalf("testdb: migrate %s: %v", name, err)
	}
	return pool
}

// Entity adds an entity to pool's database and returns pool bound to
// it, for tests that check one entity never sees another's rows.
func Entity(t testing.TB, pool *pgxpool.Pool) db.Pool {
	t.Helper()
	slug := "entity-" + randomHex(4)
	w, err := db.CreateEntity(context.Background(), pool, slug, slug)
	if err != nil {
		t.Fatalf("testdb: create entity: %v", err)
	}
	return db.In(pool, w.Schema)
}

func drop(t testing.TB, url, name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Errorf("testdb: drop %s: %v", name, err)
		return
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)"); err != nil {
		t.Errorf("testdb: drop %s: %v", name, err)
	}
}

func adminURL() string {
	if u := os.Getenv("TEST_DATABASE_URL"); u != "" {
		return u
	}
	return DefaultURL
}

func redact(url string) string {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return "TEST_DATABASE_URL"
	}
	return fmt.Sprintf("%s:%d/%s", cfg.Host, cfg.Port, cfg.Database)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
