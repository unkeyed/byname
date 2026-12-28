package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestHandlerServesTheApp(t *testing.T) {
	h := handler(fstest.MapFS{
		"index.html":       {Data: []byte(`<div id="root"></div>`)},
		"assets/app-1.js":  {Data: []byte(`console.log(1)`)},
		"assets/style.css": {Data: []byte(`body{}`)},
	})

	if rec := get(h, "/"); rec.Code != http.StatusOK || rec.Body.String() != `<div id="root"></div>` {
		t.Fatalf("GET / = %d %q, want index.html", rec.Code, rec.Body.String())
	}
	if rec := get(h, "/settings/team"); rec.Code != http.StatusOK || rec.Body.String() != `<div id="root"></div>` {
		t.Fatalf("client-side route = %d %q, want index.html", rec.Code, rec.Body.String())
	}
	rec := get(h, "/assets/app-1.js")
	if rec.Body.String() != `console.log(1)` || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("asset = %q, Cache-Control %q", rec.Body.String(), rec.Header().Get("Cache-Control"))
	}
}

func TestHandlerExplainsAMissingBuild(t *testing.T) {
	rec := get(handler(fstest.MapFS{".gitkeep": {}}), "/")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "not built") {
		t.Fatalf("GET / without a build = %d %q", rec.Code, rec.Body.String())
	}
}

// A missing file is a 404, so a stale hashed chunk or a probe for a source
// map never gets the app's HTML. Paths without an extension are client-side
// routes and still get the app.
func TestHandlerRefusesMissingFiles(t *testing.T) {
	h := handler(fstest.MapFS{
		"index.html":      {Data: []byte(`<div id="root"></div>`)},
		"assets/app-1.js": {Data: []byte(`console.log(1)`)},
	})
	for _, p := range []string{"/assets/app-2.js", "/assets/app-1.js.map", "/assets/nope", "/favicon.ico", "/.env"} {
		if rec := get(h, p); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "root") {
			t.Errorf("GET %s = %d %q, want 404", p, rec.Code, rec.Body.String())
		}
	}
	for _, p := range []string{"/settings/keys", "/setup/abc123", "/invite/AbC-dEf_1"} {
		if rec := get(h, p); rec.Code != http.StatusOK || rec.Body.String() != `<div id="root"></div>` {
			t.Errorf("GET %s = %d, want the app", p, rec.Code)
		}
	}
}

func TestHandlerSendsCompressedCopies(t *testing.T) {
	h := handler(fstest.MapFS{
		"index.html":           {Data: []byte(`<div id="root"></div>`)},
		"assets/app-1.js":      {Data: []byte(`console.log(1)`)},
		"assets/app-1.js.br":   {Data: []byte(`brotli copy`)},
		"assets/app-1.js.gz":   {Data: []byte(`gzip copy`)},
		"assets/font-1.woff2":  {Data: []byte(`font`)},
		"assets/plain-only.js": {Data: []byte(`console.log(2)`)},
	})
	do := func(method, path string, header ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		for i := 0; i < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		rec := httptest.NewRecorder()
		rec.Header().Set("Vary", "Cookie, Authorization") // SecurityHeaders' default
		h.ServeHTTP(rec, req)
		return rec
	}
	const js = "/assets/app-1.js"
	for _, tc := range []struct{ path, accept, body, coding, vary string }{
		{js, "gzip, deflate, br, zstd", "brotli copy", "br", "Accept-Encoding"},
		{js, "gzip, deflate", "gzip copy", "gzip", "Accept-Encoding"},
		{js, "br;q=0, gzip", "gzip copy", "gzip", "Accept-Encoding"},
		{js, "br;q=0, gzip;q=0", "console.log(1)", "", "Accept-Encoding"},
		{js, "identity", "console.log(1)", "", "Accept-Encoding"},
		{js, "", "console.log(1)", "", "Accept-Encoding"},
		{"/assets/font-1.woff2", "gzip, br", "font", "", ""},
		{"/assets/plain-only.js", "gzip, br", "console.log(2)", "", ""},
	} {
		rec := do("GET", tc.path, "Accept-Encoding", tc.accept)
		if rec.Code != http.StatusOK || rec.Body.String() != tc.body || rec.Header().Get("Content-Encoding") != tc.coding || rec.Header().Get("Vary") != tc.vary {
			t.Errorf("GET %s taking %q = %d %q, %v", tc.path, tc.accept, rec.Code, rec.Body.String(), rec.Header())
		}
		if tc.path == js && (!strings.Contains(rec.Header().Get("Content-Type"), "javascript") || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable")) {
			t.Errorf("GET %s taking %q: headers %v", tc.path, tc.accept, rec.Header())
		}
	}
	if rec := do("HEAD", js, "Accept-Encoding", "br"); rec.Code != http.StatusOK || rec.Body.Len() != 0 || rec.Header().Get("Content-Encoding") != "br" {
		t.Errorf("HEAD = %d, %d bytes, %v", rec.Code, rec.Body.Len(), rec.Header())
	}
	// A range is of the bytes that were sent, compressed or not.
	for accept, want := range map[string][2]string{"br": {"rotl", "bytes 1-4/11"}, "identity": {"onso", "bytes 1-4/14"}} {
		rec := do("GET", js, "Accept-Encoding", accept, "Range", "bytes=1-4")
		if rec.Code != http.StatusPartialContent || rec.Body.String() != want[0] || rec.Header().Get("Content-Range") != want[1] || rec.Header().Get("Content-Length") != "4" {
			t.Errorf("range taking %s = %d %q %v", accept, rec.Code, rec.Body.String(), rec.Header())
		}
	}
}
