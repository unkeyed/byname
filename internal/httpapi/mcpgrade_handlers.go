package httpapi

import (
	"fmt"
	"net/http"
	"net/url"

	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/mcpgrade"
)

func (s *server) mcpServer(w http.ResponseWriter, r *http.Request, _ core.Actor) error {
	v, err := s.svc.MCPGrade.Server(r.Context())
	return respond(w, http.StatusOK, v, err)
}

func (s *server) setMCPServer(w http.ResponseWriter, r *http.Request, _ core.Actor) error {
	var b struct {
		URL *string `json:"url"`
	}
	if err := readJSON(r, &b); err != nil {
		return err
	}
	if b.URL == nil {
		return fmt.Errorf("%w: url is required", core.ErrInvalid)
	}
	v, err := s.svc.MCPGrade.SetURL(r.Context(), *b.URL)
	return respond(w, http.StatusOK, v, err)
}

func (s *server) startMCPSignIn(w http.ResponseWriter, r *http.Request, a core.Actor) error {
	var b struct {
		URL string `json:"url"`
	}
	if err := readJSON(r, &b); err != nil {
		return err
	}
	return s.recentOnly(r, func() error {
		u, err := s.svc.MCPGrade.StartSignIn(r.Context(), a, b.URL)
		return respond(w, http.StatusOK, map[string]string{"url": u}, err)
	})
}

func (s *server) mcpSignOut(w http.ResponseWriter, r *http.Request, _ core.Actor) error {
	v, err := s.svc.MCPGrade.SignOut(r.Context())
	return respond(w, http.StatusOK, v, err)
}

// mcpSignInCallback is where an MCP server's sign-in sends the browser
// back, for every entity: the state names the entity the sign-in started
// in. Like googleOAuthCallback it is public so that it can always redirect
// to Settings > MCP server, with ?error= when signing in failed, including
// when the admin's Byname session ended meanwhile; it checks that session
// itself.
func (s *server) mcpSignInCallback(w http.ResponseWriter, r *http.Request, _ core.Actor) error {
	q := r.URL.Query()
	e := s.reg.Default()
	var err error
	if id := s.svc.MCPGrade.SignInOrigin(q.Get("state")); id != 0 {
		if found, ferr := s.reg.ByID(r.Context(), id); ferr != nil {
			err = ferr
		} else {
			e = found
		}
	}
	back := "/e/" + e.Entity.Slug + "/settings/mcp-server"
	a, aerr := s.authn.Caller(r)
	switch {
	case err != nil:
	case aerr != nil && statusOf(callerErr(aerr)) >= 500:
		err = callerErr(aerr)
	case aerr != nil || admin.allows(a) != nil:
		err = fmt.Errorf("%w: sign in to Byname as an admin, then sign in to the MCP server again", core.ErrForbidden)
	default:
		err = e.Services.MCPGrade.FinishSignIn(r.Context(), a, mcpgrade.SignInCallback{
			State: q.Get("state"), Code: q.Get("code"), Error: q.Get("error"), Iss: q.Get("iss"),
		})
	}
	if err == nil {
		http.Redirect(w, r, back+"?signed_in=1", http.StatusSeeOther)
		return nil
	}
	msg := err.Error()
	if code := statusOf(err); code >= 500 && code != http.StatusBadGateway {
		s.log.Error("MCP server sign-in failed", "err", err)
		msg = "signing in to the MCP server failed on the server; try again"
	}
	http.Redirect(w, r, back+"?error="+url.QueryEscape(msg), http.StatusSeeOther)
	return nil
}

// mcpClientDocument is Byname's client ID metadata document, which an
// MCP server's authorization server fetches when Byname signs in with
// this URL as its client_id.
func (s *server) mcpClientDocument(w http.ResponseWriter, _ *http.Request, _ core.Actor) error {
	return respond(w, http.StatusOK, s.svc.MCPGrade.ClientDocument(), nil)
}

func (s *server) gradeMCPServer(w http.ResponseWriter, r *http.Request, _ core.Actor) error {
	v, err := s.svc.MCPGrade.Run(r.Context())
	return respond(w, http.StatusOK, v, err)
}

func (s *server) reviewMCPTools(w http.ResponseWriter, r *http.Request, _ core.Actor) error {
	v, err := s.svc.MCPGrade.StartReview(r.Context())
	return respond(w, http.StatusOK, v, err)
}
