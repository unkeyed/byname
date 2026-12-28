package db_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/testdb"
)

func TestPoolLimits(t *testing.T) {
	cfg := testdb.New(t).Config()
	ctx, cancel := context.WithTimeout(core.StartRequest(t.Context()), 10*time.Second)
	defer cancel()
	cfg.MaxConns = 1
	cfg.ConnConfig.Tracer = db.Limits{Lane: "web", Acquire: 250 * time.Millisecond, Query: 150 * time.Millisecond}
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(prev)
	held, err := p.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Exec(ctx, "SELECT 1")
	held.Release()
	if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Fatalf("pool wait = %v, parent = %v", err, ctx.Err())
	}

	// QueryRow reads after Query returns. Its independent deadline must
	// cover Scan, and a failed read must free the slot for the next caller.
	var secret string
	err = p.QueryRow(ctx, "SELECT $1::text FROM pg_sleep(3)", "private").Scan(&secret)
	if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Fatalf("slow query = %v, parent = %v", err, ctx.Err())
	}
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, "SELECT pg_sleep(3)")
	_ = tx.Rollback(ctx)
	if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Fatalf("slow transaction = %v, parent = %v", err, ctx.Err())
	}
	batch := &pgx.Batch{}
	batch.Queue("SELECT pg_sleep(3)")
	if err := p.SendBatch(ctx, batch).Close(); !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Fatalf("slow batch = %v, parent = %v", err, ctx.Err())
	}
	if _, err := p.Exec(ctx, "SELECT 1"); err != nil {
		t.Fatalf("after timeouts: %v", err)
	}

	got := logs.String()
	for _, key := range []string{"request_id=" + core.RequestFrom(ctx).ID, "pool=web", "operation=acquire", "in_use=1", "max=1", "operation=query", "duration_ms="} {
		if !strings.Contains(got, key) {
			t.Errorf("missing %q in %s", key, got)
		}
	}
	if strings.Contains(got, "private") || strings.Contains(got, "SELECT") {
		t.Errorf("logged SQL or parameters: %s", got)
	}
}
