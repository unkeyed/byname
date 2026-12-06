package httpapi

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/unkeyed/byname/internal/core"
)

// send posts a raw log body the way a drain does: no session, no API key.
func send(t *testing.T, c client, path string, body []byte, header map[string]string) reply {
	t.Helper()
	req, err := http.NewRequest("POST", c.base+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return reply{code: res.StatusCode, header: res.Header, body: b}
}

type received struct{ Lines, Crawlers, New int }

func decode[T any](t *testing.T, r reply) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(r.body, &v); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
	return v
}

const nginxLines = `52.167.144.20 - - [06/Dec/2026:10:15:32 +0000] "GET /docs?key=abc HTTP/1.1" 200 5123 "-" "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; GPTBot/1.1; +https://openai.com/gptbot)"
203.0.113.50 - - [06/Dec/2026:10:15:33 +0000] "GET / HTTP/1.1" 200 1024 "-" "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0"
`

func TestAICrawlersOverHTTP(t *testing.T) {
	c := newServer(t)
	person, agent := login(t, c)
	reader := c.withKey(t, person, core.ResultsRead)

	if r := send(t, c, "/ingest/crawlers", []byte(nginxLines), nil); r.code != http.StatusUnauthorized {
		t.Fatalf("ingest before any token = %d %s, want 401", r.code, r.body)
	}
	agent.call("POST", "/v1/crawlers/token", nil, http.StatusForbidden, nil)
	var tok struct{ Token, URL, Hint string }
	person.call("POST", "/v1/crawlers/token", nil, http.StatusCreated, &tok)
	if !strings.HasSuffix(tok.URL, "/e/default/ingest/crawlers?token="+tok.Token) {
		t.Fatalf("ingest URL = %q", tok.URL)
	}

	if r := send(t, c, "/ingest/crawlers", []byte(nginxLines), map[string]string{"Authorization": "Bearer byn_crawl_wrong"}); r.code != http.StatusUnauthorized {
		t.Fatalf("a wrong token = %d %s, want 401", r.code, r.body)
	}
	r := send(t, c, "/ingest/crawlers", []byte(nginxLines), map[string]string{"Authorization": "Bearer " + tok.Token})
	if got := decode[received](t, r); r.code != http.StatusAccepted || got != (received{Lines: 2, Crawlers: 1, New: 1}) {
		t.Fatalf("ingest with a bearer token = %d %s", r.code, r.body)
	}
	// The URL with ?token= is all a drain that takes only a URL needs, and a
	// resent batch adds nothing.
	path := strings.TrimPrefix(tok.URL, testOrigin)
	r = send(t, c, path, []byte(nginxLines), nil)
	if got := decode[received](t, r); r.code != http.StatusAccepted || got != (received{Lines: 2, Crawlers: 1, New: 0}) {
		t.Fatalf("resend through the URL = %d %s", r.code, r.body)
	}
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	w.Write([]byte(`{"ClientRequestUserAgent":"Perplexity-User/1.0","ClientRequestURI":"/pricing?x=1","ClientRequestHost":"example.com","EdgeResponseStatus":200,"EdgeStartTimestamp":1733490000123456789,"ClientIP":"192.0.2.1"}` + "\n"))
	w.Close()
	r = send(t, c, "/ingest/crawlers", gz.Bytes(), map[string]string{"Authorization": "Bearer " + tok.Token, "Content-Encoding": "gzip"})
	if got := decode[received](t, r); r.code != http.StatusAccepted || got != (received{Lines: 1, Crawlers: 1, New: 1}) {
		t.Fatalf("gzip NDJSON = %d %s", r.code, r.body)
	}

	var sum struct {
		Status struct {
			Connected bool   `json:"connected"`
			Hint      string `json:"hint"`
			IngestURL string `json:"ingest_url"`
			Lines     int    `json:"lines"`
		} `json:"status"`
		Known []json.RawMessage `json:"known"`
	}
	got := reader.call("GET", "/v1/crawlers/summary?days=90", nil, http.StatusOK, &sum)
	if !sum.Status.Connected || sum.Status.Hint != tok.Hint || sum.Status.Lines != 5 || strings.Contains(string(got.body), tok.Token) || len(sum.Known) == 0 {
		t.Fatalf("summary = %s; want connected, 5 lines, the hint and never the token", got.body)
	}
	reader.call("GET", "/v1/crawlers/summary?days=91", nil, http.StatusBadRequest, nil)

	var hits struct {
		Hits []struct {
			Crawler, Path string
		} `json:"hits"`
		Next string `json:"next"`
	}
	reader.call("GET", "/v1/crawlers/hits?crawler=gptbot", nil, http.StatusOK, &hits)
	if len(hits.Hits) != 1 || hits.Hits[0].Path != "/docs" || hits.Next != "" {
		t.Fatalf("gptbot hits = %+v", hits)
	}
	reader.call("GET", "/v1/crawlers/hits?limit=500", nil, http.StatusBadRequest, nil)

	// Rotating stops the old token at once.
	person.call("POST", "/v1/crawlers/token", nil, http.StatusCreated, nil)
	if r := send(t, c, path, []byte(nginxLines), nil); r.code != http.StatusUnauthorized {
		t.Fatalf("the token before a rotation = %d, want 401", r.code)
	}
}

func TestFastlyLoggingChallengeAcceptsAnyService(t *testing.T) {
	c := newServer(t)
	r := c.do("GET", "/.well-known/fastly/logging/challenge", nil)
	if r.code != http.StatusOK || string(r.body) != "*\n" {
		t.Fatalf("challenge = %d %q", r.code, r.body)
	}
}
