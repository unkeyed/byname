package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/unkeyed/byname/internal/auth"
	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/testdb"
)

// With one free slot the former Sources query held it open while reading
// brands and then leaked it on cancellation. All subsequent requests hung,
// including OAuth refresh. Exercise the actual transports on a shared pool.
func TestSharedPoolRecovers(t *testing.T) {
	cfg := testdb.New(t).Config()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cfg.MaxConns = 1
	cfg.ConnConfig.Tracer = db.Limits{Lane: "web", Acquire: 200 * time.Millisecond, Query: 3 * time.Second}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if n := pool.Stat().AcquiredConns(); n != 0 {
			t.Errorf("%d connections still checked out", n)
			return // Close would hang forever. testdb force-drops this database.
		}
		pool.Close()
	})
	anon, person := localServerOn(t, pool)
	agent := anon.withKey(t, person, core.ResultsRead)
	id, tok := connect(t, anon, person, "availability")
	refresh := url.Values{"grant_type": {"refresh_token"}, "client_id": {id}, "refresh_token": {tok.RefreshToken}}
	person.call("GET", "/v1/sources", nil, http.StatusOK, nil)
	if n := pool.Stat().AcquiredConns(); n != 0 {
		t.Fatalf("sources left %d connections in use", n)
	}

	// Simulate another operation occupying the entire request pool.
	held, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	anon.call("GET", "/healthz", nil, http.StatusOK, nil)
	for path, r := range map[string]reply{
		"/readyz":      anon.do("GET", "/readyz", nil),
		"/v1/me":       person.do("GET", "/v1/me", nil),
		"/v1/status":   agent.do("GET", "/v1/status", nil),
		"/oauth/token": anon.raw("POST", "/oauth/token", refresh, nil),
	} {
		var v struct {
			RequestID string `json:"request_id"`
			Error     string `json:"error"`
		}
		if r.code != http.StatusServiceUnavailable || r.header.Get("Retry-After") == "" || json.Unmarshal(r.body, &v) != nil ||
			v.RequestID == "" || v.RequestID != r.header.Get("X-Request-ID") {
			t.Fatalf("%s returned %d, want 503 with a request id and retry delay", path, r.code)
		}
		if path == "/oauth/token" {
			if v.Error != "temporarily_unavailable" {
				t.Errorf("OAuth error = %q", v.Error)
			}
			checkBackoffHeaders(t, r.header)
		}
	}
	if r := mcpStatus(anon, tok.AccessToken); r.code != http.StatusServiceUnavailable || r.header.Get("Retry-After") == "" {
		t.Fatalf("MCP with saturated pool returned %d, want 503 with retry delay", r.code)
	} else {
		checkBackoffHeaders(t, r.header)
	}
	held.Release()

	anon.call("GET", "/readyz", nil, http.StatusOK, nil)
	person.call("GET", "/v1/me", nil, http.StatusOK, nil)
	agent.call("GET", "/v1/status", nil, http.StatusOK, nil)
	rotated, _ := tokenRequest(t, anon, refresh, http.StatusOK)
	cs, err := mcpSession(anon, rotated.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "cited_sources"})
	if err != nil || res.IsError {
		t.Fatalf("MCP cited_sources after refresh: %+v, %v", res, err)
	}
}

func checkBackoffHeaders(t *testing.T, h http.Header) {
	t.Helper()
	for _, header := range []string{"Retry-After", "X-Request-ID"} {
		if h.Get(header) == "" || !strings.Contains(h.Get("Access-Control-Expose-Headers"), header) {
			t.Errorf("browser clients cannot read %s", header)
		}
	}
}

func TestReportOverloadIsRetryable(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/v1/sources", nil)
	(&server{log: slog.New(slog.DiscardHandler)}).writeError(w, r, db.ErrReportBusy)
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" ||
		w.Header().Get("X-Request-ID") == "" || !strings.Contains(w.Body.String(), "reports are running") {
		t.Fatalf("report overload = %d %v %s", w.Code, w.Header(), w.Body)
	}
}

func TestDisconnectedCallerIsNotAServerError(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	ctx, cancel := context.WithCancel(t.Context())
	mux := http.NewServeMux()
	mux.HandleFunc("GET /invite/{token}", func(w http.ResponseWriter, r *http.Request) {
		cancel()
		(&server{log: log}).writeError(w, r, r.Context().Err())
	})
	w := httptest.NewRecorder()
	InEntity(nil, &auth.Authenticator{}, log, mux).ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", "/invite/private?code=private", nil))
	if w.Body.Len() != 0 || !bytes.Contains(logs.Bytes(), []byte("request canceled")) || bytes.Contains(logs.Bytes(), []byte("private")) || bytes.Contains(logs.Bytes(), []byte("status=500")) {
		t.Fatalf("body %q, logs %s", w.Body, &logs)
	}
	if statusOf(context.Canceled) != http.StatusServiceUnavailable {
		t.Error("a downstream cancellation with the caller still connected must return 503")
	}
}
