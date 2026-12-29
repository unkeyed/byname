package mcpgrade_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/config"
	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/engines/tregtest"
	"github.com/unkeyed/byname/internal/mcpgrade"
	"github.com/unkeyed/byname/internal/mcpgrade/mcpgradetest"
	"github.com/unkeyed/byname/internal/secretbox"
	"github.com/unkeyed/byname/internal/testdb"
)

var (
	admin = core.Actor{Via: core.ViaSession, ID: "1", UserID: 1, Role: core.Admin, Scopes: core.Scopes}
	other = core.Actor{Via: core.ViaSession, ID: "2", UserID: 2, Role: core.Admin, Scopes: core.Scopes}
)

func registry(t *testing.T) string {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"servers":[]}`)
	}))
	t.Cleanup(ts.Close)
	return ts.URL
}

type env struct {
	t      *testing.T
	ctx    context.Context
	db     *pgxpool.Pool
	treg   *tregtest.Server
	config *config.Service
	svc    *mcpgrade.Service
	// skew moves the service's clock forward.
	skew time.Duration
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := testdb.New(t)
	treg := tregtest.New(t)
	cfg := config.New(pool, config.Options{Secrets: secretbox.ForTest(), TregBaseURL: treg.URL})
	e := &env{t: t, ctx: context.Background(), db: pool, treg: treg, config: cfg}
	e.svc = mcpgrade.New(pool, cfg, mcpgrade.Options{
		Secrets: secretbox.ForTest(), AllowPrivate: true, UserAgent: "Byname/test", RegistryURL: registry(t),
		Now: func() time.Time { return time.Now().Add(e.skew) },
	})
	return e
}

func (e *env) sealed() string {
	e.t.Helper()
	var v *string
	if err := e.db.QueryRow(e.ctx, `SELECT mcp_server_auth FROM instance_settings`).Scan(&v); err != nil {
		e.t.Fatal(err)
	}
	if v == nil {
		return ""
	}
	return *v
}

// start begins a sign-in to srv as a and plays the browser through the
// server's sign-in page, returning what the browser brings back.
func (e *env) start(srv *mcpgradetest.Server, a core.Actor) mcpgrade.SignInCallback {
	e.t.Helper()
	u, err := e.svc.StartSignIn(e.ctx, a, srv.URL)
	if err != nil {
		e.t.Fatal(err)
	}
	q := srv.SignIn(e.t, u).Query()
	return mcpgrade.SignInCallback{State: q.Get("state"), Code: q.Get("code"), Iss: q.Get("iss")}
}

func (e *env) signIn(srv *mcpgradetest.Server) {
	e.t.Helper()
	if err := e.svc.FinishSignIn(e.ctx, admin, e.start(srv, admin)); err != nil {
		e.t.Fatal(err)
	}
}

func TestURLMustBeAnEndpointWeMayReach(t *testing.T) {
	e := newEnv(t)
	for _, u := range []string{
		"mcp.example.com/mcp", "ftp://mcp.example.com/mcp", "http://mcp.example.com/mcp", "https://user:pass@mcp.example.com/mcp",
		"https://", "https://mcp.example.com/" + strings.Repeat("a", 2048),
	} {
		if _, err := e.svc.SetURL(e.ctx, u); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("SetURL(%q) = %v, want ErrInvalid", u, err)
		}
	}
	for in, want := range map[string]string{
		"  https://MCP.Example.com/mcp#top ": "https://mcp.example.com/mcp",
		"http://127.0.0.1:8080/mcp":          "http://127.0.0.1:8080/mcp",
		"http://localhost:3000/mcp?x=1":      "http://localhost:3000/mcp?x=1",
	} {
		v, err := e.svc.SetURL(e.ctx, in)
		if err != nil || v.URL != want {
			t.Errorf("SetURL(%q) = %q, %v, want %q", in, v.URL, err, want)
		}
	}
}

func TestSignInIsSealedAndFollowsItsOrigin(t *testing.T) {
	e := newEnv(t)
	srv := mcpgradetest.New(t, true)
	if _, err := e.svc.SetURL(e.ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	cb := e.start(srv, admin)
	if err := e.svc.FinishSignIn(e.ctx, admin, cb); err != nil {
		t.Fatal(err)
	}
	v, err := e.svc.Server(e.ctx)
	if err != nil || !v.SignedIn {
		t.Fatalf("after sign-in, Server = %+v, %v", v, err)
	}
	raw, err := secretbox.ForTest().Open(e.sealed(), "mcpgrade:grant")
	if err != nil || !strings.Contains(raw, `"access_token"`) || strings.Contains(e.sealed(), "access_token") {
		t.Fatalf("the stored sign-in is not sealed: %q opens to %q, %v", e.sealed(), raw, err)
	}
	if err := e.svc.FinishSignIn(e.ctx, admin, cb); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("finishing with a code already used = %v, want ErrInvalid", err)
	}

	if v, _ := e.svc.SetURL(e.ctx, srv.URL+"/v2"); !v.SignedIn {
		t.Error("a new path on the same origin signed out")
	}
	u, _ := url.Parse(srv.URL)
	if v, _ := e.svc.SetURL(e.ctx, "http://localhost:"+u.Port()+"/mcp"); v.SignedIn || e.sealed() != "" {
		t.Error("a URL on another host kept the sign-in, which would send its token to another server")
	}
	if _, err := e.svc.SetURL(e.ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	e.signIn(srv)
	if v, _ := e.svc.SignOut(e.ctx); v.SignedIn || e.sealed() != "" || v.URL != srv.URL {
		t.Errorf("signing out left %+v", v)
	}
	e.signIn(srv)
	before := e.sealed()
	if _, err := e.svc.SetURL(e.ctx, "  "); !errors.Is(err, core.ErrInvalid) || e.sealed() != before {
		t.Fatalf("whitespace should leave the signed-in server in place, got %v", err)
	}
	if v, _ := e.svc.SetURL(e.ctx, ""); v.URL != "" || v.SignedIn || e.sealed() != "" {
		t.Errorf("removing the server left %+v", v)
	}
}

func TestSignInRefusesWhatItShould(t *testing.T) {
	e := newEnv(t)
	srv := mcpgradetest.New(t, true)
	if _, err := e.svc.StartSignIn(e.ctx, admin, srv.URL); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("StartSignIn without a stored URL = %v, want ErrInvalid", err)
	}
	if _, err := e.svc.SetURL(e.ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.StartSignIn(e.ctx, admin, "https://mcp.elsewhere.example/mcp"); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("StartSignIn for a URL that is not the stored one = %v, want ErrConflict", err)
	}

	cb := e.start(srv, admin)
	if err := e.svc.FinishSignIn(e.ctx, other, cb); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("another admin finishing the sign-in = %v, want ErrInvalid", err)
	}
	if err := e.svc.FinishSignIn(e.ctx, admin, mcpgrade.SignInCallback{State: cb.State, Error: "access_denied"}); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("a sign-in the admin declined = %v, want ErrInvalid", err)
	}
	if err := e.svc.FinishSignIn(e.ctx, admin, mcpgrade.SignInCallback{State: cb.State, Code: cb.Code, Iss: "https://evil.example"}); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("a sign-in result from another issuer = %v, want ErrInvalid", err)
	}
	e.skew = 16 * time.Minute
	if err := e.svc.FinishSignIn(e.ctx, admin, cb); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("finishing after 16 minutes = %v, want ErrInvalid", err)
	}
	e.skew = 0

	cb = e.start(srv, admin)
	if _, err := e.svc.SetURL(e.ctx, srv.URL+"/v2"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.FinishSignIn(e.ctx, admin, cb); !errors.Is(err, core.ErrConflict) || e.sealed() != "" {
		t.Errorf("finishing after an editor changed the URL = %v, stored %q, want ErrConflict and nothing stored", err, e.sealed())
	}

	open := mcpgradetest.New(t, false)
	if _, err := e.svc.SetURL(e.ctx, open.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.StartSignIn(e.ctx, admin, open.URL); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("StartSignIn on a server that does not ask for sign-in = %v, want ErrInvalid", err)
	}
}

func TestClientDocumentNamesTheCallback(t *testing.T) {
	pub, _ := url.Parse("https://byname.example.com")
	d := mcpgrade.New(nil, nil, mcpgrade.Options{PublicURL: pub}).ClientDocument()
	if d.ClientID != "https://byname.example.com/oauth/mcp-client.json" || len(d.RedirectURIs) != 1 ||
		d.RedirectURIs[0] != "https://byname.example.com/auth/mcp/callback" || d.TokenEndpointAuthMethod != "none" {
		t.Errorf("ClientDocument = %+v", d)
	}
}

func TestRunGradesAndStores(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.Run(e.ctx); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("Run without a URL = %v, want ErrInvalid", err)
	}
	srv := mcpgradetest.New(t, true)
	if _, err := e.svc.SetURL(e.ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	v, err := e.svc.Run(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if v.Latest == nil || v.Latest.Partial != mcpgrade.NeedsSignIn || v.Latest.Server.SignedIn || v.Latest.URL != srv.URL || len(v.History) != 1 {
		t.Fatalf("a grade behind sign-in, signed out = %+v", v)
	}
	partial := v.Latest.Score

	e.signIn(srv)
	if v, err = e.svc.Run(e.ctx); err != nil {
		t.Fatal(err)
	}
	if v.Latest.Partial != mcpgrade.Complete || !v.Latest.Server.SignedIn || len(v.Latest.Tools) != 1 || v.Latest.Score <= partial {
		t.Fatalf("a grade signed in = partial %q, signed in %v, %d tools, score %d after %d", v.Latest.Partial, v.Latest.Server.SignedIn, len(v.Latest.Tools), v.Latest.Score, partial)
	}
	if !srv.SawAccessToken() {
		t.Error("the server never saw the access token")
	}
	if len(v.History) != 2 || v.History[0].ID != v.Latest.ID || v.History[0].Score != v.Latest.Score || v.History[1].Score != partial {
		t.Errorf("history %+v, want the two grades newest first", v.History)
	}
	for _, a := range srv.Agents() {
		if a != "Byname/test" {
			t.Errorf("a request carried User-Agent %q", a)
		}
	}
	got, err := e.svc.Server(e.ctx)
	if err != nil || got.Latest == nil || got.Latest.ID != v.Latest.ID || got.Latest.Grade != v.Latest.Grade || len(got.Latest.Categories) != 6 {
		t.Fatalf("Server = %+v, %v", got, err)
	}
}

func TestRunPersistsRotatedRefreshTokenWithUnchangedAccessToken(t *testing.T) {
	e := newEnv(t)
	srv := mcpgradetest.New(t, true)
	srv.ShortLived()
	if _, err := e.svc.SetURL(e.ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	e.signIn(srv)
	first := e.sealed()
	v, err := e.svc.Run(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if srv.Refreshes() != 1 || v.Latest.Partial != mcpgrade.Complete || !v.Latest.Server.SignedIn {
		t.Fatalf("a grade with an expired token: %d refreshes, partial %q, signed in %v", srv.Refreshes(), v.Latest.Partial, v.Latest.Server.SignedIn)
	}
	if e.sealed() == first || e.sealed() == "" {
		t.Fatal("the refreshed token was not stored")
	}
	if _, err := e.svc.Run(e.ctx); err != nil || srv.Refreshes() != 2 {
		t.Fatalf("a second grade = %v after %d refreshes, want it to refresh with the stored refresh token", err, srv.Refreshes())
	}
}

func TestRunRetainsGrantDuringRefreshOutage(t *testing.T) {
	e := newEnv(t)
	srv := mcpgradetest.New(t, true)
	srv.ShortLived()
	if _, err := e.svc.SetURL(e.ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	e.signIn(srv)
	first := e.sealed()
	srv.RefreshOutage(true)
	if _, err := e.svc.Run(e.ctx); !errors.Is(err, core.ErrUpstream) || e.sealed() != first {
		t.Fatalf("refresh outage should preserve the grant and return an upstream error, got %v", err)
	}
	srv.RefreshOutage(false)
	if v, err := e.svc.Run(e.ctx); err != nil || !v.Latest.Server.SignedIn {
		t.Fatalf("failed to recover after outage: %v", err)
	}
}

func TestRunSignsOutWhenTheServerRefusesARefresh(t *testing.T) {
	e := newEnv(t)
	srv := mcpgradetest.New(t, true)
	srv.ShortLived()
	if _, err := e.svc.SetURL(e.ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	e.signIn(srv)
	srv.RevokeRefresh()
	v, err := e.svc.Run(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if v.SignedIn || e.sealed() != "" || v.Latest == nil || v.Latest.Partial != mcpgrade.NeedsSignIn || v.Latest.Server.SignedIn {
		t.Fatalf("a grade whose refresh was refused = signed in %v, stored %q, latest %+v; want signed out and a grade that needs sign-in", v.SignedIn, e.sealed(), v.Latest)
	}
}

func TestRunKeepsTheNewest50(t *testing.T) {
	e := newEnv(t)
	srv := mcpgradetest.New(t, false)
	if _, err := e.svc.SetURL(e.ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(e.ctx, `INSERT INTO mcp_grade (graded_at, url, score, grade, rules, report)
		SELECT now() - make_interval(days => 60 - i), 'https://old.example/mcp', i, 'F', '2026-11', '{}' FROM generate_series(1, 55) i`); err != nil {
		t.Fatal(err)
	}
	v, err := e.svc.Run(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var n, oldest int
	if err := e.db.QueryRow(e.ctx, `SELECT count(*), min(score) FILTER (WHERE url = 'https://old.example/mcp') FROM mcp_grade`).Scan(&n, &oldest); err != nil {
		t.Fatal(err)
	}
	if n != 50 || oldest != 7 || len(v.History) != 50 || v.History[0].URL != srv.URL || v.History[1].Score != 55 {
		t.Errorf("after a grade on 55 rows: %d rows, oldest kept score %d, history %d long starting %+v", n, oldest, len(v.History), v.History[:2])
	}
}

func TestOneGradeAtATime(t *testing.T) {
	e := newEnv(t)
	srv := mcpgradetest.New(t, false)
	if _, err := e.svc.SetURL(e.ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	unlock, ok, err := db.TryLock(e.ctx, e.db, db.EntityLock("byname.mcpgrade.grade"))
	if err != nil || !ok {
		t.Fatalf("TryLock = %v, %v", ok, err)
	}
	defer unlock()
	if _, err := e.svc.Run(e.ctx); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("Run while a grade runs = %v, want ErrConflict", err)
	}
}

func TestSealSecretsMovesTheSignInToTheCurrentKey(t *testing.T) {
	e := newEnv(t)
	srv := mcpgradetest.New(t, true)
	if _, err := e.svc.SetURL(e.ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	e.signIn(srv)
	want, err := secretbox.ForTest().Open(e.sealed(), "mcpgrade:grant")
	if err != nil {
		t.Fatal(err)
	}
	next, err := secretbox.New(bytes.Repeat([]byte{7}, 32), []byte("byname test key, 32 bytes long!!"))
	if err != nil {
		t.Fatal(err)
	}
	rotated := mcpgrade.New(e.db, e.config, mcpgrade.Options{Secrets: next})
	if n, err := rotated.SealSecrets(e.ctx); err != nil || n != 1 {
		t.Fatalf("SealSecrets = %d, %v, want 1 resealed", n, err)
	}
	if n, err := rotated.SealSecrets(e.ctx); err != nil || n != 0 {
		t.Fatalf("SealSecrets again = %d, %v, want nothing left to reseal", n, err)
	}
	if got, err := next.Open(e.sealed(), "mcpgrade:grant"); err != nil || !next.Current(e.sealed()) || got != want {
		t.Fatalf("after resealing, the sign-in opens to %q, %v", got, err)
	}
}
