package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/unkeyed/byname/internal/testdb"
)

func TestShutdownWithBorrowedConnection(t *testing.T) {
	cfg := testdb.New(t).Config()
	cfg.MaxConns = minPoolSize
	lanes, err := openLanes(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer lanes.Close()
	conn, err := lanes.Web.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()

	var logs bytes.Buffer
	done := make(chan struct{})
	go func() {
		closePools(slog.New(slog.NewTextHandler(&logs, nil)), lanes, 50*time.Millisecond)
		close(done)
	}()
	select {
	case <-done:
		if !strings.Contains(logs.String(), "web_in_use=1") {
			t.Fatalf("missing connection count in shutdown log: %s", &logs)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waiting for a borrowed connection blocked process shutdown")
	}
}
