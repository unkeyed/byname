package httpapi

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/testdb"
)

var gzipOnly = map[string]string{"Accept-Encoding": "gzip"}

func (c client) as(header map[string]string) map[string]string {
	h := map[string]string{"Authorization": "Bearer " + c.key}
	if c.session != "" {
		h = map[string]string{"Cookie": "byname_session=" + c.session}
	}
	for k, v := range header {
		h[k] = v
	}
	return h
}

func gunzip(t *testing.T, b []byte) []byte {
	t.Helper()
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestReportsAreGzipped(t *testing.T) {
	c := newServer(t)
	_, agent := login(t, c)
	const path = "/v1/surfaces"
	// Asking for identity by name keeps Go's client from decoding gzip itself.
	plain := agent.raw("GET", path, nil, agent.as(map[string]string{"Accept-Encoding": "identity"}))
	if plain.code != http.StatusOK || len(plain.body) < compressMin || plain.header.Get("Content-Encoding") != "" {
		t.Fatalf("plain = %d, %d bytes, Content-Encoding %q", plain.code, len(plain.body), plain.header.Get("Content-Encoding"))
	}
	r := agent.raw("GET", path, nil, agent.as(gzipOnly))
	if r.header.Get("Content-Encoding") != "gzip" || r.header.Get("Content-Length") != strconv.Itoa(len(r.body)) {
		t.Fatalf("gzip: %d bytes, headers %v", len(r.body), r.header)
	}
	if !bytes.Equal(gunzip(t, r.body), plain.body) {
		t.Fatal("the gzipped body differs from the plain one")
	}
	head := agent.raw("HEAD", path, nil, agent.as(gzipOnly))
	if len(head.body) != 0 || head.header.Get("Content-Encoding") != "gzip" || head.header.Get("Content-Length") != r.header.Get("Content-Length") {
		t.Errorf("HEAD: %d bytes, headers %v, want GET's headers", len(head.body), head.header)
	}
	for what, r := range map[string]reply{"plain": plain, "gzip": r, "HEAD": head} {
		if !strings.Contains(strings.Join(r.header.Values("Vary"), ", "), "Accept-Encoding") {
			t.Errorf("%s: Vary %q, want Accept-Encoding in it", what, r.header.Values("Vary"))
		}
	}
	if r := agent.raw("GET", path, nil, agent.as(map[string]string{"Accept-Encoding": "gzip;q=0"})); !bytes.Equal(r.body, plain.body) {
		t.Error("gzip;q=0 did not get the plain body")
	}
	if r := agent.raw("GET", "/v1/runs/999999", nil, agent.as(gzipOnly)); r.code != http.StatusNotFound || r.header.Get("Content-Encoding") != "" || r.body[0] != '{' {
		t.Errorf("small error = %d %q, headers %v", r.code, r.body, r.header)
	}
}

// Compressing a body that holds a secret can leak it (BREACH), so a new route
// is compressed only as a results:read GET.
func TestOnlyReportsAreCompressed(t *testing.T) {
	for _, rt := range routes {
		want := strings.HasPrefix(rt.pattern, "GET /v1/") && rt.access == needs(core.ResultsRead)
		if rt.compresses() != want {
			t.Errorf("%s compresses = %v, want %v", rt.pattern, rt.compresses(), want)
		}
	}

	c := newServer(t)
	person, _ := login(t, c)
	for range 15 {
		person.call("POST", "/v1/keys", map[string]any{"name": strings.Repeat("k", 60), "scopes": core.Scopes}, http.StatusCreated, nil)
	}
	keys := person.raw("GET", "/v1/keys", nil, person.as(gzipOnly))
	spec := person.raw("GET", "/v1/openapi.yaml", nil, person.as(gzipOnly))
	for what, r := range map[string]reply{"keys": keys, "openapi.yaml": spec} {
		if r.code != http.StatusOK || len(r.body) < compressMin || r.header.Get("Content-Encoding") != "" {
			t.Errorf("%s = %d, %d bytes, Content-Encoding %q, want over 1 KB of plain", what, r.code, len(r.body), r.header.Get("Content-Encoding"))
		}
	}
}

// MCP answers with an event stream, which must reach the client as it is
// written.
func TestMCPIsNotCompressed(t *testing.T) {
	anon, person := localServerOn(t, testdb.New(t))
	_, tok := connect(t, anon, person, "stream")
	req, err := http.NewRequest("POST", anon.base+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"Content-Type": "application/json", "Accept": "application/json, text/event-stream",
		"MCP-Protocol-Version": "2025-06-18", "Authorization": "Bearer " + tok.AccessToken, "Accept-Encoding": "gzip, br"} {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK || res.Header.Get("Content-Encoding") != "" ||
		!strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") || !bytes.Contains(body, []byte("data: ")) {
		t.Fatalf("tools/list = %d %v %.80q %v, want a plain event stream", res.StatusCode, res.Header, body, err)
	}
}

// failingWriter is a client that went away.
type failingWriter struct{ http.ResponseWriter }

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

// Writers are shared, so one left dirty by a dropped client, or two requests
// at once, must not mix bodies.
func TestGzipWritersAreReusedClean(t *testing.T) {
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			want := strings.Repeat(strconv.Itoa(i)+"-", 40_000)
			for range 5 {
				writeJSON(compressible{failingWriter{httptest.NewRecorder()}, true, nil}, http.StatusOK, want)
				rec := httptest.NewRecorder()
				writeJSON(compressible{rec, true, nil}, http.StatusTeapot, want)
				if got := gunzip(t, rec.Body.Bytes()); rec.Code != http.StatusTeapot || string(got) != `"`+want+"\"\n" {
					t.Errorf("body %d came back as %d, %d bytes", i, rec.Code, len(got))
				}
			}
		})
	}
	wg.Wait()
}

// panics stands in for a value whose encoding fails outright.
type panics struct{}

func (panics) MarshalJSON() ([]byte, error) { panic("boom") }

// A slot that is never given back would hang every later report.
func TestEncodingSlotsAreGivenBack(t *testing.T) {
	for range cap(encodingSlots) + 1 {
		func() {
			defer func() { _ = recover() }()
			writeJSON(compressible{httptest.NewRecorder(), true, nil}, http.StatusOK, panics{})
		}()
	}
	if n := len(encodingSlots); n != 0 {
		t.Fatalf("%d slots still taken", n)
	}

	// A client that leaves while waiting for a slot stops waiting.
	for range cap(encodingSlots) {
		encodingSlots <- struct{}{}
	}
	left := make(chan struct{})
	close(left)
	rec := httptest.NewRecorder()
	writeJSON(compressible{rec, true, left}, http.StatusOK, "x")
	for range cap(encodingSlots) {
		<-encodingSlots
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("wrote %q to a client that left", rec.Body)
	}
}
