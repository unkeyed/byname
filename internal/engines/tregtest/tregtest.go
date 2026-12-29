// Package tregtest is a fake Treg for tests outside internal/engines. It
// answers /call/<tool id> with the captured or synthetic fixture for that
// tool from internal/engines/testdata, sets X-Treg-Cost-Micro the way Treg
// does, and replays a repeated Idempotency-Key the way Treg does. A call
// that reads an answer for other brands (engines.BrandFinder with a system
// message) gets FindFixture's reply instead of the tool's answer. A page
// Treg is asked to read (engines.PageExtract) has no text unless SetBody or
// Reply gives it some with ExtractBody.
package tregtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/unkeyed/byname/internal/engines"
)

// Fixtures is the body served per tool id, as a file under
// internal/engines/testdata. Synthetic fixtures are chosen where the
// captured one names no brand, so answers have something to score.
var Fixtures = map[string]string{
	"dataforseo.x.ai-optimization-chat-gpt-llm-scraper-live-advanced": "dataforseo/dataforseo.x.ai-optimization-chat-gpt-llm-scraper-live-advanced.json",
	"dataforseo.x.ai-optimization-claude-llm-responses-live":          "dataforseo/dataforseo.x.ai-optimization-claude-llm-responses-live.forced-search.synthetic.json",
	"dataforseo.x.ai-optimization-chat-gpt-llm-responses-live":        "dataforseo/dataforseo.x.ai-optimization-chat-gpt-llm-responses-live.reasoning.synthetic.json",
	"dataforseo.x.ai-optimization-gemini-llm-responses-live":          "dataforseo/dataforseo.x.ai-optimization-gemini-llm-responses-live.reasoning-redirects.synthetic.json",
	"dataforseo.x.ai-optimization-perplexity-llm-responses-live":      "dataforseo/dataforseo.x.ai-optimization-perplexity-llm-responses-live.json",
	"dataforseo.x.ai-optimization-claude-llm-responses-models":        "dataforseo/dataforseo.x.ai-optimization-claude-llm-responses-models.json",
	"dataforseo.x.ai-optimization-chat-gpt-llm-responses-models":      "dataforseo/dataforseo.x.ai-optimization-chat-gpt-llm-responses-models.json",
	"dataforseo.x.ai-optimization-gemini-llm-responses-models":        "dataforseo/dataforseo.x.ai-optimization-gemini-llm-responses-models.json",
	"dataforseo.x.ai-optimization-perplexity-llm-responses-models":    "dataforseo/dataforseo.x.ai-optimization-perplexity-llm-responses-models.json",
	"cloro.ai-search.gemini.scrape":                                   "cloro/cloro.ai-search.gemini.scrape.json",
	"cloro.google.serp.ai_mode":                                       "cloro/cloro.google.serp.ai_mode.json",
	"cloro.google.serp.organic":                                       "cloro/cloro.google.serp.organic.aioverview.synthetic.json",
	"cloro.bing.serp.ai_mode":                                         "cloro/cloro.bing.serp.ai_mode.json",
	"serpapi.x.bing-copilot":                                          "serpapi/serpapi.x.bing-copilot.json",
	"serpapi.x.brave-ai-mode":                                         "serpapi/serpapi.x.brave-ai-mode.json",
}

// FindFixture is the brand finder's reply: it names your brand, a
// competitor by alias, two brands nobody tracks and a technology.
const FindFixture = "dataforseo/dataforseo.x.ai-optimization-claude-llm-responses-live.find-brands.synthetic.json"

// DefaultCostMicro is what every answer call costs unless SetCost says
// otherwise. Model lists are free, as on Treg.
const DefaultCostMicro = 10_000

// Call is one request the fake received.
type Call struct {
	Tool           string
	Token          string
	IdempotencyKey string
	// MaxCost is the X-Treg-Route-Max-Cost sent, and CacheControl the
	// Cache-Control, each "" when the call sent none.
	MaxCost      string
	CacheControl string
	Replay       bool
	Find         bool
	Sent         string
}

// Refusal makes the fake answer as Treg refusing on its own behalf.
type Refusal struct {
	Status int
	Code   string
	// RetryAfterS, when above 0, is how many seconds Treg asks to wait.
	RetryAfterS int
}

type Server struct {
	*httptest.Server

	mu       sync.Mutex
	calls    []Call
	sequence int
	cost     map[string]*int64
	paid     map[string]int64
	bodies   map[string][]byte
	find     []byte
	reply    func(Call) []byte
	// Before runs for each call before it is answered. A non-nil Refusal
	// refuses it.
	before func(Call) *Refusal
	lose   func(Call) bool
}

// New starts a fake Treg that closes when the test ends.
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{cost: map[string]*int64{}, paid: map[string]int64{}, bodies: map[string][]byte{}}
	for tool, file := range Fixtures {
		b, err := os.ReadFile(filepath.Join(testdata(), file))
		if err != nil {
			t.Fatalf("tregtest: %v", err)
		}
		s.bodies[tool] = b
	}
	b, err := os.ReadFile(filepath.Join(testdata(), FindFixture))
	if err != nil {
		t.Fatalf("tregtest: %v", err)
	}
	s.find = b
	s.bodies[engines.PageExtract.ID] = ExtractBody()
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

func testdata() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "testdata")
}

// SetCost sets one tool's X-Treg-Cost-Micro. A nil cost sends no header,
// as for a call that ran on the team's own key.
func (s *Server) SetCost(tool string, micro *int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if micro == nil {
		s.cost[tool] = new(int64(-1))
		return
	}
	s.cost[tool] = micro
}

// SetBody replaces the body one tool answers with.
func (s *Server) SetBody(tool string, body []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bodies[tool] = body
}

// SetFindBody replaces the brand finder's reply.
func (s *Server) SetFindBody(body []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.find = body
}

// Reply installs a hook that answers a call with the body it returns, or
// leaves it to the fixtures by returning nil.
func (s *Server) Reply(f func(Call) []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reply = f
}

func LLMBody(text string) []byte {
	b, _ := json.Marshal(map[string]any{"status_code": 20000, "tasks": []any{map[string]any{"status_code": 20000,
		"result": []any{map[string]any{"model_name": "claude-haiku-4-5", "items": []any{map[string]any{"type": "message",
			"sections": []any{map[string]any{"type": "text", "text": text}}}}}}}}})
	return b
}

// ExtractBody is what Treg answers when asked to read a page, with one row
// per page as its provider gave it. No row is a page nobody could read.
func ExtractBody(pages ...any) []byte {
	b, _ := json.Marshal(map[string]any{"output": map[string]any{"pages": append([]any{}, pages...), "count": len(pages)},
		"raw": map[string]any{}, "_treg": map[string]any{"attempts": []any{}}})
	return b
}

// Before installs a hook that runs before each call is answered.
func (s *Server) Before(f func(Call) *Refusal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.before = f
}

// Lose installs a hook that, for each call it returns true for, charges the
// call and then cuts the connection partway through the answer, as when
// Treg's answer is lost on its way back. An answer that never started would
// be asked for again by Go's HTTP client itself.
func (s *Server) Lose(f func(Call) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lose = f
}

// Calls returns every call received so far, in order.
func (s *Server) Calls() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Call(nil), s.calls...)
}

// Reset forgets the calls received so far, so a test can count only the
// calls it makes after setting up.
func (s *Server) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = nil
}

// Answers counts the calls that were not model lists, replays or reads
// for other brands.
func (s *Server) Answers() int {
	n := 0
	for _, c := range s.Calls() {
		if !strings.HasSuffix(c.Tool, "-models") && !c.Replay && !c.Find {
			n++
		}
	}
	return n
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	tool, ok := strings.CutPrefix(r.URL.Path, "/call/")
	c := Call{Tool: tool, Token: r.Header.Get("X-Treg-Token"), IdempotencyKey: r.Header.Get("Idempotency-Key"),
		MaxCost: r.Header.Get("X-Treg-Route-Max-Cost"), CacheControl: r.Header.Get("Cache-Control")}
	sent, _ := io.ReadAll(r.Body)
	c.Sent = string(sent)
	c.Find = tool == engines.BrandFinder.ID && bytes.Contains(sent, []byte(`"system_message"`))
	s.mu.Lock()
	body, known := s.bodies[tool]
	if c.Find {
		body = s.find
	}
	reply, before, lose := s.reply, s.before, s.lose
	price, priced := s.cost[tool]
	original, replay := s.paid[c.IdempotencyKey]
	c.Replay = replay && c.IdempotencyKey != ""
	s.sequence++
	id := s.sequence
	s.calls = append(s.calls, c)
	s.mu.Unlock()
	if reply != nil {
		if b := reply(c); b != nil {
			body = b
		}
	}

	if !ok || !known {
		refuse(w, Refusal{Status: http.StatusNotFound, Code: "unknown_tool"})
		return
	}
	if c.Token == "" {
		refuse(w, Refusal{Status: http.StatusUnauthorized, Code: "missing_token"})
		return
	}
	if before != nil {
		if rf := before(c); rf != nil {
			refuse(w, *rf)
			return
		}
	}
	cost := int64(DefaultCostMicro)
	switch {
	case priced:
		cost = *price
	case strings.HasSuffix(tool, "-models"):
		cost = 0
	}
	// Another request can finish while the hooks run. Only accepted calls
	// claim the key, and only the first one is charged.
	if c.IdempotencyKey != "" && !c.Replay {
		s.mu.Lock()
		original, c.Replay = s.paid[c.IdempotencyKey]
		if !c.Replay {
			s.paid[c.IdempotencyKey] = cost
		} else if index := len(s.calls) - 1 - (s.sequence - id); index >= 0 {
			// Reset may have cleared the log during the hooks.
			s.calls[index].Replay = true
		}
		s.mu.Unlock()
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("X-Treg-Call-Id", fmt.Sprintf("call_%d", id))
	switch {
	case c.Replay:
		h.Set("X-Treg-Idempotent-Replay", "true")
		h.Set("X-Treg-Cost-Micro", "0")
		if original >= 0 {
			h.Set("X-Treg-Original-Cost-Micro", fmt.Sprint(original))
		}
	case cost >= 0:
		h.Set("X-Treg-Cost-Micro", fmt.Sprint(cost))
	}
	if lose != nil && lose(c) {
		_, _ = w.Write(body[:len(body)/2])
		_ = http.NewResponseController(w).Flush()
		panic(http.ErrAbortHandler)
	}
	_, _ = w.Write(body)
}

// refuse answers in Treg's own shape: the code in a header and, with the
// reason, under the body's detail.
func refuse(w http.ResponseWriter, r Refusal) {
	h := w.Header()
	h.Set("X-Treg-Error", "1")
	h.Set("X-Treg-Error-Code", r.Code)
	h.Set("Content-Type", "application/json")
	if r.RetryAfterS > 0 {
		h.Set("Retry-After", fmt.Sprint(r.RetryAfterS))
	}
	w.WriteHeader(r.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{"detail": map[string]string{"error": r.Code, "message": "refused by the fake Treg"}})
}
