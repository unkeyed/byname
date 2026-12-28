package mcpserver

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/unkeyed/byname/internal/app"
	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/entities"
	"github.com/unkeyed/byname/internal/instance"
)

// entityHandler serves the entity whose id is in X-Entity, as the router
// does for /e/<slug>/mcp.
func entityHandler() http.Handler {
	svc := app.Services{Instance: instance.New("v1.2.3", nil, notOnboarded{}, nil, nil)}
	reader := core.Actor{Via: core.ViaOAuth, ID: "1", UserID: 1, Role: core.Admin, Scopes: []core.Scope{core.ResultsRead}}
	h := Handler(svc, noEntities{}, tokens{"reader": reader}, "test")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var id int64
		_ = json.Unmarshal([]byte(r.Header.Get("X-Entity")), &id)
		h.ServeHTTP(w, r.WithContext(entities.NewContext(r.Context(), entities.Live{Entity: db.Entity{ID: id}, Services: svc})))
	})
}

func rpc(h http.Handler, entity, method, params string) string {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+params+`}`))
	r.Header = http.Header{"Authorization": {"Bearer reader"}, "Content-Type": {"application/json"}, "Accept": {"application/json, text/event-stream"}, "X-Entity": {entity}}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	b, _ := io.ReadAll(w.Result().Body)
	return string(b)
}

// Entities share their tools' schemas, so the first calls to several of them
// at once must agree, and no call may change a schema another one reads.
func TestEntitiesShareSchemas(t *testing.T) {
	schemas.Clear()
	encoded.Clear()
	resolved = mcp.NewSchemaCache()
	var start, done sync.WaitGroup
	start.Add(1)
	lists, calls := make([]string, 16), make([]string, 16)
	for i := range lists {
		done.Go(func() {
			start.Wait()
			h := entityHandler() // its own handler, so nothing but the shared schemas orders the first calls
			calls[i] = rpc(h, "7", "tools/call", `{"name":"status","arguments":{"no":1}}`) + rpc(h, "8", "tools/call", `{"name":"status"}`)
			lists[i] = rpc(h, "7", "tools/list", `{}`)
		})
	}
	start.Done()
	done.Wait()
	for i := range lists {
		if lists[i] != lists[0] || calls[i] != calls[0] {
			t.Fatalf("first call %d got another answer than the first", i)
		}
	}
	if !strings.Contains(lists[0], `"list_entities"`) || !strings.Contains(calls[0], "v1.2.3") || !strings.Contains(calls[0], "unexpected additional properties") {
		t.Fatalf("tools/list %.200s, tools/call %s", lists[0], calls[0])
	}

	n := 0
	schemas.Range(func(k, v any) bool {
		n++
		want, err := jsonschema.ForType(k.(reflect.Type), schemaOptions)
		if err != nil {
			t.Fatal(err)
		}
		w, _ := json.Marshal(want)
		if got, _ := json.Marshal(v); string(got) != string(w) {
			t.Errorf("the shared schema of %v changed:\n%s\nwant\n%s", k, got, w)
		}
		if j, ok := encoded.Load(v); ok && string(j.(json.RawMessage)) != string(w) {
			t.Errorf("tools/list sends %s for %v, want %s", j, k, w)
		}
		return true
	})
	if n == 0 {
		t.Fatal("no shared schemas")
	}
	tools := json.RawMessage(lists[0][strings.Index(lists[0], "{"):])
	var sent struct {
		Result struct {
			Tools []struct {
				Name         string
				InputSchema  json.RawMessage
				OutputSchema json.RawMessage
			}
		}
	}
	if err := json.Unmarshal(tools, &sent); err != nil {
		t.Fatal(err)
	}
	if len(sent.Result.Tools) != len(listTools(t)) {
		t.Errorf("tools/list sent %d tools, want %d", len(sent.Result.Tools), len(listTools(t)))
	}
	for _, tool := range sent.Result.Tools {
		if len(tool.InputSchema) < 10 || len(tool.OutputSchema) < 10 {
			t.Errorf("%s: input schema %s, output schema %s", tool.Name, tool.InputSchema, tool.OutputSchema)
		}
	}
	if a, b := schemaOf[noInput](), schemaOf[noInput](); a != b {
		t.Error("one type got two schemas")
	}
}

// An entity's MCP server is a few handlers over the shared schemas. With
// schemas of its own it kept about 5 MB, which ran an install with many
// entities out of memory.
func TestAnEntityAddsLittleMemory(t *testing.T) {
	h := entityHandler()
	live := func() int64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	rpc(h, "1", "tools/list", `{}`)
	before := live()
	const n = 20
	for i := range n {
		id, _ := json.Marshal(i + 2)
		if got := rpc(h, string(id), "ping", `{}`); !strings.Contains(got, `"result"`) {
			t.Fatal(got)
		}
	}
	if per := (live() - before) / n; per > 512<<10 {
		t.Errorf("each entity keeps %d KB for its MCP server, want under 512 KB", per>>10)
	}
	runtime.KeepAlive(h)
}
