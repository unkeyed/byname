package results_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/results"
	"github.com/unkeyed/byname/internal/testdb"
)

func TestHistoryReportsLeaveCapacityForInteractiveReads(t *testing.T) {
	base := testdb.New(t)
	cfg := base.Config()
	cfg.MaxConns = 2
	web, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer web.Close()
	pools := db.Lanes{Web: web, Jobs: base, Locks: base}
	synctest.Test(t, func(t *testing.T) {
		lanes := pools.WithReportLimit()
		s := results.New(db.In(lanes, db.Home))
		release, err := db.StartReport(t.Context(), lanes)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		ctx, sc := t.Context(), results.Scope{}
		for name, read := range map[string]func() error{
			"sources": func() error { _, err := s.Sources(ctx, nil, sc); return err },
			"prompts": func() error { _, err := s.Prompts(ctx, nil, sc); return err },
			"engine": func() error {
				_, err := s.Engine(ctx, nil, results.Line{Surface: "claude_code", Endpoint: "test", Fidelity: "model_match"})
				return err
			},
			"rates":       func() error { _, err := s.Rates(ctx, nil, sc, results.ByPair); return err },
			"summary":     func() error { _, err := s.Summary(ctx, nil, sc); return err },
			"share":       func() error { _, err := s.Share(ctx, nil, sc); return err },
			"competitors": func() error { _, err := s.Competitors(ctx, nil, sc, results.BySurface); return err },
			"others":      func() error { _, err := s.OtherBrands(ctx, nil, sc); return err },
		} {
			if err := read(); !errors.Is(err, db.ErrReportBusy) {
				t.Fatalf("%s bypassed the report limit: %v", name, err)
			}
		}
		if n := web.Stat().AcquireCount(); n != 0 {
			t.Fatalf("waiting reports took %d connections", n)
		}
	})
	// Share uses the rates query. It must not queue behind its own slot.
	s := results.New(db.In(pools.WithReportLimit(), db.Home))
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if _, err := s.Share(ctx, nil, results.Scope{}); err != nil {
		t.Fatalf("share with one report slot: %v", err)
	}
}

// Pause only the first report before it reads what checks cited, without
// holding a connection.
type pauseFirstReport struct {
	db.Pool
	started, resume chan struct{}
	reads           atomic.Int32
}

func (p *pauseFirstReport) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if strings.Contains(sql, "run_sources") && p.reads.Add(1) == 1 {
		close(p.started)
		select {
		case <-p.resume:
		case <-ctx.Done():
		}
	}
	return p.Pool.Query(ctx, sql, args...)
}

func TestSourcesShareOnlyMatchingInflightReads(t *testing.T) {
	p := &pauseFirstReport{Pool: testdb.New(t), started: make(chan struct{}), resume: make(chan struct{})}
	s := results.New(p)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	first := make(chan error, 1)
	go func() {
		_, err := s.Sources(ctx, nil, results.Scope{})
		first <- err
	}()
	select {
	case <-p.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// A waiter can leave without aborting the owner or starting new work.
	short, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	if _, err := s.Sources(short, nil, results.Scope{}); !errors.Is(err, context.DeadlineExceeded) || p.reads.Load() != 1 {
		t.Fatalf("duplicate read: %v, %d queries", err, p.reads.Load())
	}
	if _, err := s.Sources(ctx, nil, results.Scope{Model: "other"}); err != nil || p.reads.Load() != 2 {
		t.Fatalf("different model: %v, %d queries", err, p.reads.Load())
	}
	close(p.resume)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if _, err := s.Sources(ctx, nil, results.Scope{}); err != nil || p.reads.Load() != 3 {
		t.Fatalf("after completion: %v, %d queries", err, p.reads.Load())
	}
}

func TestSourcesRetryWhenTheFirstCallerLeaves(t *testing.T) {
	p := &pauseFirstReport{Pool: testdb.New(t), started: make(chan struct{}), resume: make(chan struct{})}
	s := results.New(p)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	owner, leave := context.WithCancel(ctx)
	defer leave()
	first := make(chan error, 1)
	go func() {
		_, err := s.Sources(owner, nil, results.Scope{})
		first <- err
	}()
	select {
	case <-p.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	timer := time.AfterFunc(50*time.Millisecond, leave)
	defer timer.Stop()
	if _, err := s.Sources(ctx, nil, results.Scope{}); err != nil {
		t.Fatalf("live caller inherited the cancellation: %v", err)
	}
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatalf("first caller: %v", err)
	}
}
