package engines

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
)

// Treg routes a page to whichever provider can read it and passes the page's
// row on as that provider gave it.
func TestExtractReadsEveryProvidersPage(t *testing.T) {
	for _, tc := range []struct{ name, page, want string }{
		{"a bare string", `"Northwind docs"`, "Northwind docs"},
		{"markdown", `{"url":"https://a.example","markdown":"# Northwind"}`, "# Northwind"},
		{"markdown under data", `{"markdown":{"data":"# Northwind"}}`, "# Northwind"},
		{"markdown_content", `{"markdown_content":"# Northwind","html_content":null}`, "# Northwind"},
		{"full_content", `{"full_content":"Northwind docs","highlights":["docs"]}`, "Northwind docs"},
		{"content", `{"title":"Docs","content":"Northwind docs"}`, "Northwind docs"},
		{"text", `{"text":"Northwind docs"}`, "Northwind docs"},
		{"html after an empty markdown", `{"markdown":"","html":"<p>Northwind</p>"}`, "<p>Northwind</p>"},
		{"excerpts", `{"excerpts":["Northwind","docs"]}`, "Northwind\n\ndocs"},
		{"highlights", `{"full_content":null,"highlights":["Northwind"]}`, "Northwind"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, seen := tregServer(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-Treg-Cost-Micro", "1500")
				w.Header().Set("X-Treg-Call-Id", "call_9")
				io.WriteString(w, `{"output":{"pages":[`+tc.page+`],"count":1},"raw":{"k":1},"_treg":{"endpoint":"x"}}`)
			})
			res, err := Treg{Client: srv.Client(), BaseURL: srv.URL, Token: "t"}.Extract(context.Background(), "https://a.example/docs", "k3")
			if err != nil || res.Status != StatusOK || res.Text != tc.want || res.CostUSD == nil || *res.CostUSD != 0.0015 || res.CallID != "call_9" {
				t.Fatalf("extract = %+v, %v; want %q for $0.0015", res, err, tc.want)
			}
			got := (*seen)[0]
			if got.Method != http.MethodPost || got.Path != "/call/treg.web.extract" || got.Header.Get("Idempotency-Key") != "k3" ||
				got.Header.Get("X-Treg-Route-Max-Cost") != "0.01" || got.Header.Get("Cache-Control") != "" {
				t.Errorf("sent %+v, want the key and the ceiling, and Treg's cache left on", got)
			}
			if body, _ := got.Body.(map[string]any); body["url"] != "https://a.example/docs" || len(body) != 1 {
				t.Errorf("body = %v, want only the url", got.Body)
			}
		})
	}
}

func TestExtractReportsWhatAMissCost(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		want   string
	}{
		"no page":             {200, `{"output":{"pages":[],"count":0}}`, "no text found on the page"},
		"a page with no text": {200, `{"output":{"pages":[{"url":"https://a.example","markdown":" "}],"count":1}}`, "no text found on the page"},
		"provider error":      {502, `{"error":"upstream"}`, "provider HTTP 502"},
	} {
		t.Run(name, func(t *testing.T) {
			srv, _ := tregServer(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-Treg-Cost-Micro", "2000")
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			})
			res, err := Treg{Client: srv.Client(), BaseURL: srv.URL}.Extract(context.Background(), "https://a.example", "k")
			if err != nil || res.Status != StatusFailed || res.Error != tc.want || res.CostUSD == nil || *res.CostUSD != 0.002 {
				t.Errorf("extract = %+v, %v; want failed with %q and its cost", res, err, tc.want)
			}
		})
	}
}

func TestExtractRefusal(t *testing.T) {
	srv, _ := tregServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Treg-Error", "1")
		w.Header().Set("X-Treg-Error-Code", "route_max_cost")
		w.WriteHeader(http.StatusPaymentRequired)
	})
	_, err := Treg{Client: srv.Client(), BaseURL: srv.URL}.Extract(context.Background(), "https://a.example", "k")
	if refusal, ok := errors.AsType[*Refusal](err); !ok || !refusal.OverMaxCost() {
		t.Errorf("extract = %v, want a refusal over the cost ceiling", err)
	}
}
