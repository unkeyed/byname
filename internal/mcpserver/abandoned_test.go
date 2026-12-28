package mcpserver

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/testdb"
)

// slowTools serves one read-only tool, read, that waits in Postgres for the
// seconds it is given, and three tools that wait and then write their name:
// one marked as changing things, one that calls out, and one whose author
// forgot the annotations.
func slowTools(t *testing.T, pool *pgxpool.Pool) *httptest.Server {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `CREATE TABLE finished (tool text PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	type wait struct {
		Seconds float64 `json:"seconds"`
	}
	type done struct {
		Done bool `json:"done"`
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "byname", Version: "test"}, nil)
	addTool(srv, core.ResultsRead, &mcp.Tool{Name: "read", Annotations: readOnly()},
		func(ctx context.Context, _ core.Actor, in wait) (done, error) {
			_, err := pool.Exec(ctx, `SELECT pg_sleep($1) /* abandoned read */`, in.Seconds)
			return done{err == nil}, err
		})
	for name, a := range map[string]*mcp.ToolAnnotations{
		"change":   mutates(false, true),
		"paid":     {DestructiveHint: new(false), IdempotentHint: true, OpenWorldHint: new(true)},
		"unmarked": nil,
	} {
		addTool(srv, core.ResultsRead, &mcp.Tool{Name: name, Annotations: a},
			func(ctx context.Context, _ core.Actor, in wait) (done, error) {
				_, err := pool.Exec(ctx, `SELECT pg_sleep($1)`, in.Seconds)
				if err == nil {
					_, err = pool.Exec(ctx, `INSERT INTO finished VALUES ($1)`, name)
				}
				return done{err == nil}, err
			})
	}
	reader := core.Actor{Via: core.ViaOAuth, ID: "1", UserID: 1, Role: core.Admin, Scopes: []core.Scope{core.ResultsRead}}
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{Stateless: true})
	ts := httptest.NewUnstartedServer(requireToken(tokens{"byn_at_reader": reader}, h))
	// Shorter than the slowest answer below: reading the request may time
	// out, waiting for the answer may not.
	ts.Config.ReadTimeout = 200 * time.Millisecond
	ts.Start()
	t.Cleanup(ts.Close)
	return ts
}

func send(t *testing.T, ts *httptest.Server, body string) *net.TCPConn {
	t.Helper()
	c, err := net.Dial("tcp", ts.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_, err = fmt.Fprintf(c, "POST / HTTP/1.1\r\nHost: localhost\r\nAuthorization: Bearer byn_at_reader\r\nContent-Type: application/json\r\nAccept: application/json, text/event-stream\r\nConnection: close\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
	if err != nil {
		t.Fatal(err)
	}
	return c.(*net.TCPConn)
}

func call(id int, tool string, seconds float64) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":{"seconds":%g}}}`, id, tool, seconds)
}

// When the caller leaves, a read stops in Postgres and everything else
// finishes, alone or in a batch with a read that has just stopped.
func TestOnlyReadsStopWhenTheCallerLeaves(t *testing.T) {
	const reading = `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()
		AND state = 'active' AND pid <> pg_backend_pid() AND query LIKE '%/* abandoned read */'`
	const finished = `SELECT count(*) FROM finished`
	for name, leave := range map[string]func(*net.TCPConn) error{
		"close": (*net.TCPConn).Close,
		"reset": func(c *net.TCPConn) error { _ = c.SetLinger(0); return c.Close() },
		// net/http cannot tell a half-close from a close, and the SDK
		// drops the answer in both cases.
		"half-close": (*net.TCPConn).CloseWrite,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool := testdb.New(t)
			ts := slowTools(t, pool)
			until := func(what, sql string, want int) {
				t.Helper()
				for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
					var got int
					if err := pool.QueryRow(t.Context(), sql).Scan(&got); err != nil {
						t.Fatal(err)
					}
					if got == want {
						return
					}
					if time.Now().After(end) {
						t.Fatalf("%s: got %d, want %d", what, got, want)
					}
				}
			}
			for _, body := range []string{
				call(1, "read", 60),
				"[" + strings.Join([]string{call(1, "read", 60), call(2, "change", 1), call(3, "paid", 1.2), call(4, "unmarked", 1.4)}, ",") + "]",
			} {
				c := send(t, ts, body)
				until("reads running", reading, 1)
				if err := leave(c); err != nil {
					t.Fatal(err)
				}
				until("reads running after the caller left", reading, 0)
			}
			until("writes finished after the caller left", finished, 3)
		})
	}
}

// A caller that waits gets its answer, however long the call takes. In
// stateless HTTP a cancelled notification comes on its own request, which
// must not reach another request's call.
func TestAWaitingCallerGetsItsAnswer(t *testing.T) {
	t.Parallel()
	ts := slowTools(t, testdb.New(t))
	c := send(t, ts, call(1, "read", 1))
	cancelled, err := io.ReadAll(send(t, ts, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`))
	if err != nil || !strings.HasPrefix(string(cancelled), "HTTP/1.1 202") {
		t.Fatalf("cancelled notification: %s, %v", cancelled, err)
	}
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	got, err := io.ReadAll(c)
	if err != nil || !strings.Contains(string(got), `"structuredContent":{"done":true}`) {
		t.Fatalf("answer = %s, %v", got, err)
	}
}
