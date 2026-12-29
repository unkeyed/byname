// Package mcpgradetest is a fake MCP server for grading tests. Behind
// sign-in it is also its own OAuth authorization server, as a real MCP
// server would point to: protected resource and authorization server
// metadata, dynamic client registration, authorization codes with PKCE and
// refresh tokens. The endpoint answers 401 with a Bearer challenge until it
// gets an access token it issued.
package mcpgradetest

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Server is one fake MCP server with one tool, "search".
type Server struct {
	// URL is the MCP endpoint.
	URL string
	// Issuer is the authorization server, on the same origin.
	Issuer string

	signIn bool

	mu         sync.Mutex
	redirects  map[string][]string // client ID to its redirect URIs
	codes      map[string]code
	access     map[string]bool
	refresh    map[string]string // single-use refresh token to access token
	expiresIn  int
	refreshes  int
	outage     bool
	authHeader []string
	agents     []string
}

type code struct {
	client, redirect, challenge string
}

// New starts a server. With signIn it asks for OAuth sign-in; without, it
// answers anyone.
func New(t testing.TB, signIn bool) *Server {
	t.Helper()
	s := &Server{signIn: signIn, redirects: map[string][]string{}, codes: map[string]code{}, access: map[string]bool{}, refresh: map[string]string{}}
	srv := mcp.NewServer(&mcp.Implementation{Name: "northwind", Title: "Northwind", Version: "1.0.0"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "search", Description: "Searches Northwind's documentation and returns the best pages."},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, struct{}, error) {
			t.Error("the grade called a tool")
			return nil, struct{}{}, nil
		})
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{Stateless: true})

	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.authHeader = append(s.authHeader, r.Header.Get("Authorization"))
		s.agents = append(s.agents, r.UserAgent())
		bearer, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		ok := !s.signIn || s.access[bearer]
		s.mu.Unlock()
		if !ok {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer resource_metadata="%s/.well-known/oauth-protected-resource/mcp"`, s.Issuer))
			http.Error(w, "sign in", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"resource": s.URL, "authorization_servers": []string{s.Issuer}, "scopes_supported": []string{"docs:read"}})
	})
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"issuer": s.Issuer, "authorization_endpoint": s.Issuer + "/authorize", "token_endpoint": s.Issuer + "/token",
			"registration_endpoint": s.Issuer + "/register", "response_types_supported": []string{"code"},
			"grant_types_supported": []string{"authorization_code", "refresh_token"}, "code_challenge_methods_supported": []string{"S256"},
			"token_endpoint_auth_methods_supported": []string{"none"}, "scopes_supported": []string{"docs:read", "offline_access"},
		})
	})
	mux.HandleFunc("POST /register", s.register)
	mux.HandleFunc("GET /authorize", s.authorize)
	mux.HandleFunc("POST /token", s.token)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	s.Issuer, s.URL = ts.URL, ts.URL+"/mcp"
	return s
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var meta struct {
		RedirectURIs []string `json:"redirect_uris"`
		AuthMethod   string   `json:"token_endpoint_auth_method"`
	}
	if json.NewDecoder(r.Body).Decode(&meta) != nil || len(meta.RedirectURIs) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_client_metadata"})
		return
	}
	id := rand.Text()
	s.mu.Lock()
	s.redirects[id] = meta.RedirectURIs
	s.mu.Unlock()
	writeJSON(w, http.StatusCreated, map[string]any{"client_id": id, "redirect_uris": meta.RedirectURIs, "token_endpoint_auth_method": "none"})
}

// authorize stands in for the sign-in page: it signs the user in at once
// and sends the browser back with a code.
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	s.mu.Lock()
	defer s.mu.Unlock()
	redirect := q.Get("redirect_uri")
	switch {
	case !slices.Contains(s.redirects[q.Get("client_id")], redirect):
		http.Error(w, "unknown client or redirect_uri", http.StatusBadRequest)
	case q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "":
		http.Error(w, "an authorization code with S256 PKCE only", http.StatusBadRequest)
	case q.Get("resource") != s.URL:
		http.Error(w, "resource must be "+s.URL, http.StatusBadRequest)
	default:
		c := rand.Text()
		s.codes[c] = code{client: q.Get("client_id"), redirect: redirect, challenge: q.Get("code_challenge")}
		back, _ := url.Parse(redirect)
		v := back.Query()
		v.Set("code", c)
		v.Set("state", q.Get("state"))
		back.RawQuery = v.Encode()
		http.Redirect(w, r, back.String(), http.StatusFound)
	}
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	f := r.PostForm
	s.mu.Lock()
	defer s.mu.Unlock()
	refused := func(why string) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant", "error_description": why})
	}
	var access string
	switch f.Get("grant_type") {
	case "authorization_code":
		c, ok := s.codes[f.Get("code")]
		delete(s.codes, f.Get("code"))
		sum := sha256.Sum256([]byte(f.Get("code_verifier")))
		switch {
		case !ok:
			refused("unknown code")
			return
		case c.client != f.Get("client_id") || c.redirect != f.Get("redirect_uri"):
			refused("client_id or redirect_uri differs from the authorization request")
			return
		case base64.RawURLEncoding.EncodeToString(sum[:]) != c.challenge:
			refused("code_verifier does not match the code_challenge")
			return
		case f.Get("resource") != s.URL:
			refused("resource must be " + s.URL)
			return
		}
	access = rand.Text()
	case "refresh_token":
		if s.outage {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "temporarily_unavailable"})
			return
		}
		token := f.Get("refresh_token")
		// Rotate only the refresh token, so comparing access tokens misses the change.
		access = s.refresh[token]
		delete(s.refresh, token)
		if access == "" {
			refused("unknown or revoked refresh token")
			return
		}
		s.refreshes++
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
		return
	}
	refresh := rand.Text()
	s.access[access], s.refresh[refresh] = true, access
	body := map[string]any{"access_token": access, "token_type": "Bearer", "refresh_token": refresh}
	if s.expiresIn > 0 {
		body["expires_in"] = s.expiresIn
	}
	writeJSON(w, http.StatusOK, body)
}

// SignIn plays the browser on authURL, the server's sign-in page, and
// returns where the server sent it back to, with the code and state.
func (s *Server) SignIn(t testing.TB, authURL string) *url.URL {
	t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(authURL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("the sign-in page at %s answered HTTP %d", authURL, resp.StatusCode)
	}
	back, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return back
}

// ShortLived makes the tokens issued from now on expire within a second,
// which a client counts as already expired, so it refreshes before using
// one.
func (s *Server) ShortLived() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expiresIn = 1
}

// RefreshOutage toggles a temporary token endpoint failure.
func (s *Server) RefreshOutage(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.outage = on
}

// RevokeRefresh makes every refresh token issued so far stop working.
func (s *Server) RevokeRefresh() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.refresh)
}

// Refreshes counts the access tokens issued for a refresh token.
func (s *Server) Refreshes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refreshes
}

// SawAccessToken is whether the endpoint got a request with an access
// token it issued.
func (s *Server) SawAccessToken() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.authHeader, func(h string) bool {
		b, ok := strings.CutPrefix(h, "Bearer ")
		return ok && s.access[b]
	})
}

// Agents are the User-Agent headers the endpoint saw.
func (s *Server) Agents() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.agents)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
