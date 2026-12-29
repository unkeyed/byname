// Package httpapi serves the REST API, which is also the UI's API: the React
// app calls the same /v1 routes with a session cookie that agents call with
// an API key. Handlers decode, call one service method, encode. Any logic
// beyond that belongs in the service.
package httpapi

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/unkeyed/byname/internal/app"
	"github.com/unkeyed/byname/internal/auth"
	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/encoding"
	"github.com/unkeyed/byname/internal/entities"
)

// access is who may call a route: one of the classes below, or the one
// core.Scope the caller needs, which a session, an API key or (on /mcp) an
// OAuth token can carry. TestEveryRouteHasAnAccessClass fails on anything
// else.
type access string

const (
	public  access = "public"  // no caller check: health, this document, sign-in
	session access = "session" // a signed-in person of any role: their own account
	admin   access = "admin"   // a signed-in admin: keys, apps, the team, credentials
	// anyone is any authenticated caller, scopes or not. Only DELETE
	// /v1/keys/current uses it, so a key that lost every scope can still
	// revoke itself.
	anyone access = "anyone"
)

func needs(s core.Scope) access { return access(s) }

type handlerFunc func(s *server, w http.ResponseWriter, r *http.Request, a core.Actor) error

type route struct {
	pattern string
	access  access
	handle  handlerFunc
}

// routes is the only list of HTTP endpoints. TestRoutesMatchOpenAPI fails
// when openapi.yaml and this table disagree.
var routes = []route{
	{"GET /healthz", public, (*server).healthz},
	{"GET /readyz", public, (*server).readyz},
	{"GET /v1/openapi.yaml", public, (*server).openapi},

	{"GET /v1/status", needs(core.ResultsRead), (*server).status},

	{"GET /v1/entities", needs(core.ResultsRead), (*server).listEntities},
	{"POST /v1/entities", admin, (*server).createEntity},
	{"PATCH /v1/entities/{slug}", admin, (*server).renameEntity},
	{"DELETE /v1/entities/{slug}", admin, (*server).deleteEntity},

	{"GET /v1/settings", needs(core.ResultsRead), (*server).getSettings},
	{"PUT /v1/settings", needs(core.ConfigWrite), (*server).putSettings},
	{"GET /v1/brands", needs(core.ResultsRead), (*server).listBrands},
	{"POST /v1/brands", needs(core.ConfigWrite), (*server).upsertBrand},
	{"PUT /v1/brands/{id}", needs(core.ConfigWrite), (*server).updateBrand},
	{"DELETE /v1/brands/{id}", needs(core.ConfigWrite), (*server).deleteBrand},
	{"GET /v1/questions", needs(core.ResultsRead), (*server).getQuestions},
	{"PUT /v1/questions", needs(core.ConfigWrite), (*server).putQuestions},
	{"GET /v1/question-sets", needs(core.ResultsRead), (*server).listQuestionSets},
	{"GET /v1/question-sets/{id}", needs(core.ResultsRead), (*server).getQuestionSet},
	{"GET /v1/surfaces", needs(core.ResultsRead), (*server).listSurfaces},
	{"PUT /v1/surfaces/{key}", needs(core.ConfigWrite), (*server).putSurface},
	{"GET /v1/surfaces/{key}/models", needs(core.ResultsRead), (*server).listSurfaceModels},
	// Onboarding, pair tests and the cost estimate.
	{"GET /v1/onboarding", needs(core.ResultsRead), (*server).getOnboarding},
	{"PUT /v1/onboarding/steps/{step}", needs(core.ConfigWrite), (*server).saveOnboardingStep},
	{"POST /v1/onboarding/finish", needs(core.ConfigWrite), (*server).finishOnboarding},
	{"POST /v1/pairs/{id}/test", needs(core.ConfigWrite), (*server).testPair},
	{"GET /v1/estimate", needs(core.ResultsRead), (*server).estimate},
	// Questions that name your brand, checking names while typing, and
	// what Byname costs.
	{"PUT /v1/questions/{id}/scoring", needs(core.ConfigWrite), (*server).setQuestionScoring},
	{"POST /v1/naming-check", needs(core.ResultsRead), (*server).checkNaming},
	{"GET /v1/costs", needs(core.ResultsRead), (*server).costs},

	{"POST /v1/runs", needs(core.RunsWrite), (*server).runNow},
	{"POST /v1/checks/pause", needs(core.RunsWrite), (*server).pauseChecks},
	{"POST /v1/checks/resume", needs(core.RunsWrite), (*server).resumeChecks},

	{"GET /v1/runs", needs(core.ResultsRead), (*server).listRuns},
	{"GET /v1/runs/{id}", needs(core.ResultsRead), (*server).getRun},
	{"GET /v1/runs/{id}/answers", needs(core.ResultsRead), (*server).listRunAnswers},
	{"GET /v1/runs/{id}/questions", needs(core.ResultsRead), (*server).runQuestions},
	{"GET /v1/answers/{id}", needs(core.ResultsRead), (*server).getAnswer},
	{"GET /v1/compare", needs(core.ResultsRead), (*server).compareRuns},
	{"GET /v1/questions/{id}/history", needs(core.ResultsRead), (*server).questionHistory},
	{"GET /v1/questions/{id}/brief", needs(core.ResultsRead), (*server).questionBrief},
	{"GET /v1/metrics/rates", needs(core.ResultsRead), (*server).mentionRates},
	{"GET /v1/metrics/share", needs(core.ResultsRead), (*server).shareOfMentions},
	{"GET /v1/metrics/summary", needs(core.ResultsRead), (*server).summary},
	{"GET /v1/metrics/competitors", needs(core.ResultsRead), (*server).competitors},
	{"GET /v1/gaps", needs(core.ResultsRead), (*server).listGaps},
	// Handled questions: pages marked as answering a question, and the
	// answers that link to them since.
	{"GET /v1/handled", needs(core.ResultsRead), (*server).listHandled},
	{"POST /v1/questions/{id}/pages", needs(core.ConfigWrite), (*server).markQuestionHandled},
	{"DELETE /v1/question-pages/{id}", needs(core.ConfigWrite), (*server).unmarkQuestionPage},
	{"GET /v1/jobs", needs(core.ResultsRead), (*server).listJobs},
	// Prompts, cited sources and the engine drawer.
	{"GET /v1/prompts", needs(core.ResultsRead), (*server).prompts},
	{"GET /v1/sources", needs(core.ResultsRead), (*server).citedSources},
	{"GET /v1/metrics/engine", needs(core.ResultsRead), (*server).engineView},
	// Notifications: in-app alerts.
	{"GET /v1/alerts", needs(core.ResultsRead), (*server).listAlerts},
	{"POST /v1/alerts/read", needs(core.ResultsRead), (*server).markAlertsRead},

	// Search engines (internal/search). {provider} is google or bing.
	{"GET /v1/search/providers", needs(core.ResultsRead), (*server).searchProviders},
	{"GET /v1/search/{provider}/summary", needs(core.ResultsRead), (*server).searchSummary},
	{"GET /v1/search/{provider}/daily", needs(core.ResultsRead), (*server).searchDaily},
	{"GET /v1/search/{provider}/brand", needs(core.ResultsRead), (*server).searchBrand},
	{"GET /v1/search/{provider}/pages", needs(core.ResultsRead), (*server).searchPages},
	{"GET /v1/search/{provider}/queries", needs(core.ResultsRead), (*server).searchQueries},
	{"GET /v1/goals", needs(core.ResultsRead), (*server).listGoals},
	{"POST /v1/goals", needs(core.ConfigWrite), (*server).upsertGoal},
	{"PUT /v1/goals/{id}", needs(core.ConfigWrite), (*server).updateGoal},
	{"DELETE /v1/goals/{id}", needs(core.ConfigWrite), (*server).deleteGoal},
	{"PUT /v1/settings/branded-terms", needs(core.ConfigWrite), (*server).putBrandedTerms},
	{"GET /v1/search/{provider}/sites", admin, (*server).searchSites},
	{"PUT /v1/search/{provider}/site", admin, (*server).searchSetSite},
	{"PUT /v1/search/{provider}/key", admin, (*server).searchKey},
	{"DELETE /v1/search/{provider}", admin, (*server).searchDisconnect},
	{"POST /v1/search/google/oauth/start", admin, (*server).googleOAuthStart},
	{"GET /auth/gsc/callback", public, (*server).googleOAuthCallback},

	// Site changes (internal/changes).
	{"GET /v1/changes", needs(core.ResultsRead), (*server).listChanges},
	{"POST /v1/changes", needs(core.ConfigWrite), (*server).logChange},
	{"GET /v1/changes/markers", needs(core.ResultsRead), (*server).changeMarkers},
	{"GET /v1/changes/settings", needs(core.ResultsRead), (*server).changeSettings},
	{"PUT /v1/changes/settings", needs(core.ConfigWrite), (*server).putChangeSettings},
	{"GET /v1/changes/{id}", needs(core.ResultsRead), (*server).getChange},
	{"DELETE /v1/changes/{id}", needs(core.ConfigWrite), (*server).deleteChange},
	{"GET /v1/control-pages", needs(core.ResultsRead), (*server).listControlPages},
	{"POST /v1/control-pages", needs(core.ConfigWrite), (*server).upsertControlPage},
	{"DELETE /v1/control-pages/{id}", needs(core.ConfigWrite), (*server).deleteControlPage},
	{"GET /v1/repo", needs(core.ResultsRead), (*server).repoStatus},
	{"PUT /v1/repo/rules", needs(core.ConfigWrite), (*server).putRepoRules},
	{"PUT /v1/repo", admin, (*server).connectRepo},
	{"POST /v1/repo/test", admin, (*server).testRepo},
	{"DELETE /v1/repo", admin, (*server).disconnectRepo},

	// Social mentions (internal/social).
	{"GET /v1/social/mentions", needs(core.ResultsRead), (*server).listMentions},
	{"PUT /v1/social/mentions/review", needs(core.ConfigWrite), (*server).reviewMentions},
	{"POST /v1/social/matching/preview", needs(core.ResultsRead), (*server).previewSocialMatching},
	{"PUT /v1/social/matching", needs(core.ConfigWrite), (*server).putSocialMatching},
	{"GET /v1/social/digest", needs(core.ResultsRead), (*server).socialDigest},
	{"GET /v1/social/settings", needs(core.ResultsRead), (*server).socialSettings},
	{"PUT /v1/social/settings", needs(core.ConfigWrite), (*server).putSocialSettings},
	{"GET /v1/social/left-out", needs(core.ResultsRead), (*server).listLeftOut},
	{"POST /v1/social/left-out", needs(core.ConfigWrite), (*server).leaveOut},
	{"DELETE /v1/social/left-out/{id}", needs(core.ConfigWrite), (*server).removeLeftOut},
	{"GET /v1/social/filters", needs(core.ResultsRead), (*server).listSocialFilters},
	{"POST /v1/social/filters", needs(core.ConfigWrite), (*server).addSocialFilter},
	{"DELETE /v1/social/filters/{id}", needs(core.ConfigWrite), (*server).removeSocialFilter},

	// Other brands: the brands answers name that you don't track, and
	// logos (internal/discovery, internal/logos).
	{"GET /v1/other-brands", needs(core.ResultsRead), (*server).otherBrands},
	{"GET /v1/other-brands/hidden", needs(core.ResultsRead), (*server).hiddenBrands},
	{"POST /v1/other-brands/{id}/track", needs(core.ConfigWrite), (*server).trackBrand},
	{"POST /v1/other-brands/{id}/hide", needs(core.ConfigWrite), (*server).hideBrand},
	{"POST /v1/other-brands/{id}/unhide", needs(core.ConfigWrite), (*server).unhideBrand},
	{"GET /v1/other-brands/settings", needs(core.ResultsRead), (*server).otherBrandsSettings},
	{"PUT /v1/other-brands/settings", needs(core.ConfigWrite), (*server).putOtherBrandsSettings},
	{"GET /v1/other-brands/backfill", needs(core.ResultsRead), (*server).brandBackfill},
	{"POST /v1/other-brands/backfill", needs(core.RunsWrite), (*server).startBrandBackfill},
	{"GET /v1/logos", needs(core.ResultsRead), (*server).listLogos},
	{"GET /v1/brands/{id}/logo", needs(core.ResultsRead), (*server).brandLogo},

	{"GET /v1/mcp-server", needs(core.ResultsRead), (*server).mcpServer},
	{"PUT /v1/mcp-server", needs(core.ConfigWrite), (*server).setMCPServer},
	{"POST /v1/mcp-server/sign-in", admin, (*server).startMCPSignIn},
	{"DELETE /v1/mcp-server/sign-in", admin, (*server).mcpSignOut},
	{"GET /auth/mcp/callback", public, (*server).mcpSignInCallback},
	{"GET /oauth/mcp-client.json", public, (*server).mcpClientDocument},
	{"POST /v1/mcp-server/grade", needs(core.RunsWrite), (*server).gradeMCPServer},
	{"POST /v1/mcp-server/review", needs(core.RunsWrite), (*server).reviewMCPTools},

	// AI crawlers: request logs in, the hits of known AI crawlers out.
	{"POST /ingest/crawlers", public, (*server).ingestCrawlerLogs},
	{"GET /.well-known/fastly/logging/challenge", public, (*server).fastlyChallenge},
	{"GET /v1/crawlers/summary", needs(core.ResultsRead), (*server).crawlerSummary},
	{"GET /v1/crawlers/hits", needs(core.ResultsRead), (*server).crawlerHits},
	{"POST /v1/crawlers/token", admin, (*server).rotateCrawlerToken},

	{"GET /v1/keys", admin, (*server).listKeys},
	{"POST /v1/keys", admin, (*server).createKey},
	{"DELETE /v1/keys/{id}", admin, (*server).revokeKey},
	{"DELETE /v1/keys/current", anyone, (*server).revokeCurrentKey},
	{"GET /v1/apps", admin, (*server).listApps},
	{"DELETE /v1/apps/{id}", admin, (*server).revokeApp},
	{"GET /v1/users", admin, (*server).listUsers},
	{"PATCH /v1/users/{id}", admin, (*server).setUserRole},
	{"DELETE /v1/users/{id}", admin, (*server).removeUser},
	{"POST /v1/invites", admin, (*server).createInvite},
	{"GET /v1/credentials", admin, (*server).listCredentials},
	{"PUT /v1/credentials/{kind}", admin, (*server).setCredential},
	{"POST /v1/credentials/{kind}/test", admin, (*server).testCredential},
	{"DELETE /v1/credentials/{kind}", admin, (*server).deleteCredential},
	// Notifications: channels and the delivery log.
	{"GET /v1/notification-channels", admin, (*server).listChannels},
	{"POST /v1/notification-channels", admin, (*server).createChannel},
	{"PUT /v1/notification-channels/{id}", admin, (*server).updateChannel},
	{"DELETE /v1/notification-channels/{id}", admin, (*server).deleteChannel},
	{"POST /v1/notification-channels/{id}/test", admin, (*server).testChannel},
	{"GET /v1/notification-deliveries", admin, (*server).listDeliveries},

	{"GET /v1/oauth/requests/{id}", session, (*server).consentRequest},
	{"POST /v1/oauth/requests/{id}", session, (*server).decideConsent},
	{"GET /v1/me", session, (*server).me},
	{"GET /v1/account", session, (*server).account},
	{"POST /v1/account/passkeys/begin", session, (*server).addPasskeyBegin},
	{"POST /v1/account/passkeys", session, (*server).addPasskey},
	{"DELETE /v1/account/passkeys/{id}", session, (*server).removePasskey},
	{"DELETE /v1/account/identities/{provider}", session, (*server).unlinkIdentity},
	{"POST /v1/account/totp/begin", session, (*server).totpBegin},
	{"POST /v1/account/totp", session, (*server).totpFinish},
	{"DELETE /v1/account/totp", session, (*server).totpDisable},
	{"POST /v1/account/recovery-codes", session, (*server).regenerateRecoveryCodes},
	{"PUT /v1/account/password", session, (*server).setPassword},
	{"DELETE /v1/account/password", session, (*server).removePassword},
	{"DELETE /v1/account/sessions/{id}", session, (*server).revokeSession},
	{"POST /v1/account/reauth/passkey/begin", session, (*server).reauthPasskeyBegin},
	{"POST /v1/account/reauth/passkey", session, (*server).reauthPasskey},
	{"POST /v1/account/reauth/code", session, (*server).reauthCode},

	{"GET /auth/options", public, (*server).authOptions},
	{"POST /auth/passkey/begin", public, (*server).passkeyBegin},
	{"POST /auth/passkey/finish", public, (*server).passkeyFinish},
	{"POST /auth/password", public, (*server).passwordLogin},
	{"GET /auth/second-factor", public, (*server).secondFactor},
	{"POST /auth/second-factor/code", public, (*server).secondFactorCode},
	{"POST /auth/second-factor/passkey/begin", public, (*server).secondFactorPasskeyBegin},
	{"POST /auth/second-factor/passkey/finish", public, (*server).secondFactorPasskeyFinish},
	{"GET /auth/oauth/{provider}/start", public, (*server).oauthStart},
	{"GET /auth/oauth/{provider}/callback", public, (*server).oauthCallback},
	{"GET /auth/setup/{token}", public, (*server).checkSetup},
	{"GET /auth/invites/{token}", public, (*server).inviteInfo},
	{"POST /auth/signup/passkey/begin", public, (*server).signupPasskeyBegin},
	{"POST /auth/signup/passkey/finish", public, (*server).signupPasskeyFinish},
	{"POST /auth/logout", public, (*server).logout},
}

//go:embed openapi.yaml
var openapiYAML []byte

type server struct {
	svc   app.Services
	reg   *entities.Registry
	authn *auth.Authenticator
	keys  auth.KeyStore
	users *auth.Users
	oauth *auth.OAuthServer
	log   *slog.Logger
}

// NewMux mounts every route and the OAuth endpoints (mountOAuth) on a new
// mux; main adds /mcp and the UI's "/" to the same mux, and serves it
// through InEntity. Unmatched /v1/ paths get a JSON 405 with Allow when
// another method serves the path, else a JSON 404, instead of falling
// through to the UI. Browser-reachable routes are wrapped in
// http.CrossOriginProtection, which rejects cross-site unsafe requests and
// lets non-browser clients (no Sec-Fetch-Site / Origin) through.
func NewMux(reg *entities.Registry, authn *auth.Authenticator, log *slog.Logger) *http.ServeMux {
	s := &server{reg: reg, authn: authn, keys: authn.Keys, users: authn.Users, oauth: authn.OAuth, log: log}
	csrf := http.NewCrossOriginProtection()
	mux := http.NewServeMux()
	for _, rt := range routes {
		mux.Handle(rt.pattern, csrf.Handler(s.wrap(rt)))
	}
	s.mountOAuth(mux)
	mux.HandleFunc("/v1/", func(w http.ResponseWriter, r *http.Request) {
		// Anonymous callers get the same 401 as on a real route, so a path's
		// existence is not an answer to someone without credentials.
		if _, err := s.authn.Caller(r); err != nil {
			s.writeError(w, r, callerErr(err))
			return
		}
		var allow []string
		for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			probe := *r
			probe.Method = m
			if _, pattern := mux.Handler(&probe); pattern != "/v1/" {
				allow = append(allow, m)
			}
		}
		if len(allow) == 0 {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such route; the API is described at GET /v1/openapi.yaml"})
			return
		}
		w.Header().Set("Allow", strings.Join(allow, ", "))
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{
			"error": fmt.Sprintf("%s is not allowed on %s; use %s", r.Method, r.URL.Path, strings.Join(allow, " or ")),
		})
	})
	return mux
}

var (
	errSessionOnly = fmt.Errorf("%w: API keys cannot use this route; sign in to the UI", core.ErrForbidden)
	errAdminOnly   = fmt.Errorf("%w: only an admin can do this; ask an admin under Settings > Team", core.ErrForbidden)
	errUnavailable = errors.New("unavailable")
)

func (s *server) wrap(rt route) http.Handler {
	compresses := rt.compresses()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if compresses {
			w = compressible{w, encoding.Pick(r.Header, "gzip") == "gzip", r.Context().Done()}
		}
		var actor core.Actor
		if rt.access != public {
			a, err := s.authn.Caller(r)
			if err != nil {
				s.writeError(w, r, callerErr(err))
				return
			}
			if err := rt.access.allows(a); err != nil {
				s.writeError(w, r, err)
				return
			}
			actor = a
		}
		in := *s
		in.svc = s.entity(r).Services
		if err := rt.handle(&in, w, r, actor); err != nil {
			s.writeError(w, r, err)
		}
	})
}

func (s *server) entity(r *http.Request) entities.Live {
	if e, ok := entities.FromContext(r.Context()); ok {
		return e
	}
	return s.reg.Default()
}

// InEntity serves a path that starts with /e/<slug> as the same path
// without it, for that entity: /e/kyring/v1/brands is GET /v1/brands in
// Kyring. Paths without the prefix are the default entity's, as every
// path was before there were entities, so existing keys, links and
// bookmarks keep working. /e/kyring/mcp is Kyring's MCP server. Sign-in,
// OAuth and its metadata belong to the instance, not an entity, so they
// answer the same under any prefix, and the metadata only ever names the
// paths without one.
//
// A slug this process does not serve yet answers as a real one would
// anyone without credentials: the instance's own routes answer, a browser
// loading a page gets the app, and every other route is 401, without
// asking the database whether the slug exists. Only a signed-in caller
// makes it look, for an entity another replica made, and gets a JSON
// 404 for a slug no entity has.
func InEntity(reg *entities.Registry, authn *auth.Authenticator, log *slog.Logger, next http.Handler) http.Handler {
	s := &server{reg: reg, authn: authn, keys: authn.Keys, users: authn.Users, oauth: authn.OAuth, log: log}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(core.StartRequest(r.Context()))
		req := core.RequestFrom(r.Context())
		w.Header().Set("X-Request-ID", req.ID)
		defer func() {
			// Log the route template, never credentials in paths or queries.
			elapsed := time.Since(req.Started)
			if r.Context().Err() == context.Canceled {
				log.Info("request canceled", "request_id", req.ID, "method", r.Method, "path", routePath(r), "duration_ms", elapsed.Milliseconds())
			} else if elapsed >= 2*time.Second {
				log.Warn("slow request", "request_id", req.ID, "method", r.Method, "path", routePath(r), "duration_ms", elapsed.Milliseconds())
			}
		}()
		rest, ok := strings.CutPrefix(r.URL.Path, "/e/")
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		slug, path, _ := strings.Cut(rest, "/")
		path = "/" + path
		strip := func(ctx context.Context) *http.Request {
			r2 := r.Clone(ctx)
			r2.URL.Path = path
			if r.URL.RawPath != "" {
				r2.URL.RawPath = strings.TrimPrefix(r.URL.RawPath, "/e/"+slug)
			}
			return r2
		}
		e, ok := reg.Live(slug)
		switch {
		case !ok && instancePath(path):
			r = strip(r.Context())
			next.ServeHTTP(w, r)
			return
		case !ok && pageLoad(r, path):
			// The app, at the path as typed, says nothing is tracked there.
			next.ServeHTTP(w, r)
			return
		}
		if !ok {
			if err := s.signedIn(r); err != nil {
				s.writeError(w, r, err)
				return
			}
			var err error
			if e, err = reg.Lookup(r.Context(), slug); err != nil {
				s.writeError(w, r, err)
				return
			}
		}
		r = strip(entities.NewContext(r.Context(), e))
		next.ServeHTTP(w, r)
	})
}

func routePath(r *http.Request) string {
	return strings.TrimPrefix(r.Pattern, r.Method+" ")
}

// instancePath is whether path belongs to the instance rather than an
// entity: sign-in, OAuth and its metadata, health and this API's
// description. They answer the same under any /e/<slug>.
func instancePath(path string) bool {
	for _, p := range []string{"/auth/", "/oauth/", "/.well-known/"} {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return path == "/healthz" || path == "/readyz" || path == "/v1/openapi.yaml"
}

// pageLoad is whether r is a browser loading one of the app's pages.
func pageLoad(r *http.Request, path string) bool {
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || !strings.Contains(r.Header.Get("Accept"), "text/html") {
		return false
	}
	return path != "/mcp" && path != "/v1" && !strings.HasPrefix(path, "/v1/") && !strings.HasPrefix(path, "/mcp/") && !instancePath(path)
}

// signedIn is nil for a caller with a session, an API key, or an MCP
// client's OAuth access token, and otherwise the 401 a route would give.
func (s *server) signedIn(r *http.Request) error {
	_, err := s.authn.Caller(r)
	if err == nil {
		return nil
	}
	if scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " "); ok && strings.EqualFold(scheme, "Bearer") {
		if _, _, verr := s.oauth.VerifyAccessToken(r.Context(), strings.TrimSpace(token)); verr == nil {
			return nil
		}
	}
	return callerErr(err)
}

// allows refuses an authenticated caller the route is not for.
func (acc access) allows(a core.Actor) error {
	switch acc {
	case anyone:
		return nil
	case session, admin:
		if a.Via != core.ViaSession {
			return errSessionOnly
		}
		if acc == admin && a.Role != core.Admin {
			return errAdminOnly
		}
		return nil
	}
	scope := core.Scope(acc)
	switch {
	case a.Has(scope):
		return nil
	case a.Via == core.ViaAPIKey:
		return fmt.Errorf("%w: this API key does not have the %s scope; create a key with it under Settings > API keys", core.ErrForbidden, scope)
	}
	return fmt.Errorf("%w: the %s role does not include %s; ask an admin to change your role", core.ErrForbidden, a.Role, scope)
}

// callerErr marks a failure to authenticate that is not the caller's fault:
// Caller returns ErrUnauthorized or ErrInvalidKey for bad credentials, and
// anything else means the key store or database could not decide.
func callerErr(err error) error {
	if errors.Is(err, auth.ErrUnauthorized) || errors.Is(err, auth.ErrInvalidKey) {
		return err
	}
	return fmt.Errorf("%w: %w", errUnavailable, err)
}

// keyStoreErr does the same for key management. A KeyStore reports the
// caller's mistakes as core.ErrInvalid, core.ErrNotFound or
// core.ErrForbidden; any other error means Postgres or Unkey could not
// answer.
func keyStoreErr(err error) error {
	if err == nil || errors.Is(err, core.ErrInvalid) || errors.Is(err, core.ErrNotFound) || errors.Is(err, core.ErrForbidden) {
		return err
	}
	return fmt.Errorf("%w: %w", errUnavailable, err)
}

// writeError is the single error-to-status mapping for REST.
// Body: {"error": "<message>"}, plus "code": "reauth_required" when the
// person must sign in again, and "request_id" on 500 or 503, whose cause is
// logged under the same id.
func (s *server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	// InEntity records a caller that already left. There is no client
	// left to receive an error and no server fault to count as a 500.
	if r.Context().Err() == context.Canceled && errors.Is(err, context.Canceled) {
		return
	}
	code := statusOf(err)
	var throttled *auth.ThrottledError
	if errors.As(err, &throttled) {
		w.Header().Set("Retry-After", strconv.Itoa(int(throttled.RetryAfter.Seconds())))
	}
	switch {
	case errors.Is(err, auth.ErrReauth):
		writeJSON(w, code, map[string]string{"error": err.Error(), "code": "reauth_required"})
		return
	case code < 500, code == http.StatusBadGateway:
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return
	}
	req := core.RequestFrom(r.Context())
	if req.ID == "" { // NewMux served directly, outside InEntity.
		req = core.NewRequest()
		w.Header().Set("X-Request-ID", req.ID)
	}
	s.log.Error("request failed", "request_id", req.ID, "status", code, "method", r.Method, "path", routePath(r), "duration_ms", time.Since(req.Started).Milliseconds(), "err", err)
	msg := "internal error"
	if code == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "1")
		msg = "The database or key store is unavailable. Try again shortly."
		if errors.Is(err, db.ErrReportBusy) {
			msg = "Too many reports are running. Try again shortly."
		}
		if strings.HasPrefix(r.URL.Path, "/oauth/") {
			writeJSON(w, code, map[string]string{"error": "temporarily_unavailable", "error_description": msg, "request_id": req.ID})
			return
		}
	}
	writeJSON(w, code, map[string]string{"error": msg, "request_id": req.ID})
}

func statusOf(err error) int {
	var throttled *auth.ThrottledError
	switch {
	case errors.Is(err, core.ErrInvalid):
		return http.StatusBadRequest
	case errors.Is(err, auth.ErrUnauthorized), errors.Is(err, auth.ErrInvalidKey):
		return http.StatusUnauthorized
	case errors.Is(err, core.ErrForbidden), errors.Is(err, auth.ErrReauth):
		return http.StatusForbidden
	case errors.Is(err, core.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, core.ErrConflict):
		return http.StatusConflict
	case errors.Is(err, core.ErrUpstream):
		return http.StatusBadGateway
	case errors.As(err, &throttled):
		return http.StatusTooManyRequests
	case errors.Is(err, errUnavailable), db.Unavailable(err):
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}

// respond writes v with code, or returns err for writeError.
func respond(w http.ResponseWriter, code int, v any, err error) error {
	if err != nil {
		return err
	}
	writeJSON(w, code, v)
	return nil
}

func noContent(w http.ResponseWriter, err error) error {
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	if c, ok := w.(compressible); ok {
		c.writeJSON(code, v)
		return
	}
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// readJSON decodes a body of at most 1 MiB, rejecting unknown fields, and
// wraps failures in core.ErrInvalid.
func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("%w: request body is empty, want a JSON object", core.ErrInvalid)
		}
		return fmt.Errorf("%w: bad JSON body: %v", core.ErrInvalid, err)
	}
	if err := dec.Decode(new(json.RawMessage)); err != io.EOF {
		if err != nil {
			return fmt.Errorf("%w: bad JSON body: %v", core.ErrInvalid, err)
		}
		return fmt.Errorf("%w: request body holds more than one JSON value", core.ErrInvalid)
	}
	return nil
}
