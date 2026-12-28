// Package mcpserver exposes Byname's services as MCP tools over stateless
// Streamable HTTP at /mcp and each entity's /e/<slug>/mcp, authenticated with OAuth access tokens that act
// as the person who approved the client, with the scopes they chose.
// Each tool is an input struct and a few lines that call one service
// method, and names the one scope a caller needs to run it.
package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/unkeyed/byname/internal/app"
	"github.com/unkeyed/byname/internal/auth"
	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/entities"
	"github.com/unkeyed/byname/internal/instance"
)

const actorKey = "actor"

// ScopeMeta is the _meta key on every tool that names the scope it needs,
// so a client can tell which tools its connection may call.
const ScopeMeta = "byname.dev/scope"

const instructions = `Byname tracks how this team's brand shows up in AI answers and in search engines (Google Search Console and Bing Webmaster Tools, each read on its own). It asks a fixed panel of questions in AI apps (the places people ask, such as the ChatGPT app or Claude Code, which the API calls surfaces), each with one or more models; an AI app and model is a line with its own accuracy label (fidelity: app, model_match or approximation), and lines are never averaged together. A check (a run in the API) asks every question in every AI app and model. Start with list_runs, then compare_runs for what was gained or lost, gaps for missed questions, where you were not named, content_brief for a prompt that tells an agent working on your site what content to write to win a missed question, and question_history for one question over time. Naming you (your name in the text, a mention) and linking to your site (a link to your domains, a citation) are separate. Each tool's _meta names the scope it needs ("byname.dev/scope"); a tool your connection lacks the scope for fails, and the person who approved this connection can reconnect it with more.`

// AccessTokens verifies the OAuth access tokens the MCP servers accept:
// auth.OAuthServer in production.
type AccessTokens interface {
	// VerifyAccessToken returns the token's actor and expiry, or an error
	// wrapping auth.ErrInvalidToken. Any other error means it could not decide.
	VerifyAccessToken(ctx context.Context, token string) (core.Actor, time.Time, error)
	// ResourceMetadataURL is the RFC 9728 metadata of the MCP server at
	// /e/<slug>/mcp, or at /mcp when slug is empty.
	ResourceMetadataURL(slug string) string
}

// Handler returns the MCP handler. A request without an entity on its
// context, which is /mcp, gets svc, the default entity's services. One
// that has one, which is /e/<slug>/mcp, gets that entity's. Every
// entity also gets the list of every entity. Stateless, so any
// replica serves any request without sticky sessions.
func Handler(svc app.Services, all Entities, tokens AccessTokens, version string) http.Handler {
	build := func(svc app.Services) *mcp.Server {
		srv := mcp.NewServer(&mcp.Implementation{Name: "byname", Version: version}, &mcp.ServerOptions{Instructions: instructions, SchemaCache: resolved})
		srv.AddReceivingMiddleware(encodedSchemas)
		addTools(srv, svc)
		addEntityTools(srv, all)
		return srv
	}
	unprefixed := build(svc)
	var mu sync.Mutex
	byEntity := map[int64]*mcp.Server{}
	all.OnRemove(func(id int64) {
		mu.Lock()
		defer mu.Unlock()
		delete(byEntity, id)
	})
	server := func(r *http.Request) *mcp.Server {
		e, ok := entities.FromContext(r.Context())
		if !ok {
			return unprefixed
		}
		mu.Lock()
		defer mu.Unlock()
		srv, ok := byEntity[e.Entity.ID]
		if !ok {
			srv = build(e.Services)
			byEntity[e.Entity.ID] = srv
		}
		return srv
	}
	h := mcp.NewStreamableHTTPHandler(server, &mcp.StreamableHTTPOptions{Stateless: true})
	return anyOrigin(requireToken(tokens, h))
}

// anyOrigin opens CORS to every origin, as the OAuth endpoints do, so MCP
// clients that run in a browser can call the tools they signed in for. The
// token rides in the Authorization header, never a cookie, so a page can
// only call with a token it already holds. A preflight is answered before
// the token check, since browsers send it without one.
func anyOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Expose-Headers", "WWW-Authenticate, Retry-After, X-Request-ID")
		if r.Method == http.MethodOptions {
			h.Set("Access-Control-Allow-Methods", "GET, POST, DELETE")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, MCP-Protocol-Version")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type verifiedKey struct{}

// requireToken answers a missing or rejected token with 401 and the
// WWW-Authenticate challenge that starts an MCP client's OAuth flow
// (RFC 9728 section 5.1), with error="invalid_token" when a token was sent
// (RFC 6750 section 3.1). The SDK's RequireBearerToken cannot add that
// error, so it only carries the verified token to the tools.
func requireToken(tokens AccessTokens, next http.Handler) http.Handler {
	carry := mcpauth.RequireBearerToken(func(_ context.Context, _ string, r *http.Request) (*mcpauth.TokenInfo, error) {
		return r.Context().Value(verifiedKey{}).(*mcpauth.TokenInfo), nil
	}, nil)(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slug := ""
		if e, ok := entities.FromContext(r.Context()); ok {
			slug = e.Entity.Slug
		}
		challenge := fmt.Sprintf("Bearer resource_metadata=%q", tokens.ResourceMetadataURL(slug))
		scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		token = strings.TrimSpace(token)
		if !strings.EqualFold(scheme, "Bearer") || token == "" {
			w.Header().Set("WWW-Authenticate", challenge)
			http.Error(w, "unauthorized: connect your MCP client to sign in to Byname", http.StatusUnauthorized)
			return
		}
		a, expires, err := tokens.VerifyAccessToken(r.Context(), token)
		if errors.Is(err, auth.ErrInvalidToken) {
			w.Header().Set("WWW-Authenticate", challenge+`, error="invalid_token"`)
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}
		if err != nil {
			if r.Context().Err() == context.Canceled {
				return
			}
			slog.ErrorContext(r.Context(), "verify MCP access token", "request_id", core.RequestFrom(r.Context()).ID, "err", err)
			w.Header().Set("Retry-After", "1")
			http.Error(w, "The database is unavailable. Try again shortly.", http.StatusServiceUnavailable)
			return
		}
		info := &mcpauth.TokenInfo{UserID: a.ID, Expiration: expires, Extra: map[string]any{actorKey: a}}
		ctx := context.WithValue(r.Context(), callerKey{}, r.Context())
		carry.ServeHTTP(w, r.WithContext(context.WithValue(ctx, verifiedKey{}, info)))
	})
}

type callerKey struct{}

// whileCallerWaits ends the returned context when the HTTP request that
// carried the call ends. The SDK detaches a tool's context from its request,
// so without this a report nobody will read keeps its report slot and
// database connection until it finishes.
func whileCallerWaits(ctx context.Context) (context.Context, context.CancelFunc) {
	caller, ok := ctx.Value(callerKey{}).(context.Context)
	ctx, cancel := context.WithCancel(ctx)
	if ok {
		context.AfterFunc(caller, cancel)
	}
	return ctx, cancel
}

// actorOf reads the actor the bearer middleware stored for this request.
func actorOf(req *mcp.CallToolRequest) core.Actor {
	if req.Extra == nil || req.Extra.TokenInfo == nil {
		return core.Actor{}
	}
	a, _ := req.Extra.TokenInfo.Extra[actorKey].(core.Actor)
	return a
}

func readOnly() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)}
}

// addTool registers a tool that callers with scope may run, whose result
// is out as structured content, and as text: the same JSON for clients
// that ignore structured content. Errors reach the agent through
// toolError. Every tool registers here. A tool annotated read-only stops
// when its caller leaves. Any other finishes what it started, so a new tool
// that forgets its annotations is never cut off halfway through a write.
func addTool[In, Out any](srv *mcp.Server, scope core.Scope, t *mcp.Tool, run func(context.Context, core.Actor, In) (Out, error)) {
	t.InputSchema, t.OutputSchema = schemaOf[In](), schemaOf[Out]()
	t.Meta = mcp.Meta{ScopeMeta: string(scope)}
	reads := t.Annotations != nil && t.Annotations.ReadOnlyHint
	mcp.AddTool(srv, t, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		var out Out
		actor := actorOf(req)
		if !actor.Has(scope) {
			return nil, out, fmt.Errorf("%s needs the %s scope, which this connection does not have; the person who approved it can disconnect it under Settings and connect again with %s", t.Name, scope, scope)
		}
		if reads {
			var stop context.CancelFunc
			ctx, stop = whileCallerWaits(ctx)
			defer stop()
		} else {
			// Once the caller has left, the first call of a batch to end
			// makes the SDK cancel the others.
			ctx = context.WithoutCancel(ctx)
		}
		out, err := run(ctx, actor, in)
		if err != nil {
			return nil, out, toolError(ctx, t.Name, err)
		}
		j, err := json.Marshal(out)
		if err != nil {
			return nil, out, toolError(ctx, t.Name, err)
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(j)}}}, out, nil
	})
}

// toolError is the error text an agent sees, which is all MCP gives it. The
// caller's mistakes keep the service's message. Anything else is logged
// under a request id and reported by that id only, as REST does, so SQL and
// network details never reach the agent.
func toolError(ctx context.Context, tool string, err error) error {
	if errors.Is(err, core.ErrInvalid) || errors.Is(err, core.ErrNotFound) || errors.Is(err, core.ErrConflict) || errors.Is(err, core.ErrForbidden) || errors.Is(err, core.ErrUpstream) {
		return err
	}
	if ctx.Err() == context.Canceled && errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	id := core.RequestFrom(ctx).ID
	if id == "" {
		id = core.NewRequest().ID
	}
	slog.ErrorContext(ctx, "mcp tool failed", "request_id", id, "tool", tool, "err", err)
	if errors.Is(err, db.ErrReportBusy) {
		return fmt.Errorf("too many reports are running, try again shortly (request_id %s)", id)
	}
	if db.Unavailable(err) {
		return fmt.Errorf("Byname's database is unavailable, try again shortly (request_id %s)", id)
	}
	return fmt.Errorf("internal error (request_id %s); retrying will not help, the Byname admin can find the cause in the server log", id)
}

type noInput struct{}

// schemaOptions lets a raw provider response, kept as json.RawMessage, be
// any JSON value rather than the array of bytes its Go type suggests.
var schemaOptions = &jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
	reflect.TypeFor[json.RawMessage](): {},
}}

// Every entity has its own server with the same tools, so their schemas are
// built once per process and shared: schemas by Go type, and in resolved the
// form the SDK validates with, which it finds by the schema's pointer.
// Nothing may change a schema once it is here.
var (
	schemas  sync.Map // reflect.Type -> *jsonschema.Schema
	resolved = mcp.NewSchemaCache()
)

func schemaOf[T any]() *jsonschema.Schema {
	t := reflect.TypeFor[T]()
	if s, ok := schemas.Load(t); ok {
		return s.(*jsonschema.Schema)
	}
	s, err := jsonschema.For[T](schemaOptions)
	if err != nil {
		panic(err)
	}
	// When two first calls race, both take the one stored first.
	first, _ := schemas.LoadOrStore(t, s)
	return first.(*jsonschema.Schema)
}

// encoded is each shared schema's JSON, made the first time it is listed.
var encoded sync.Map // *jsonschema.Schema -> json.RawMessage

// encodedSchemas has tools/list send the encoded schemas. Encoding all of
// them again took most of every call.
func encodedSchemas(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		res, err := next(ctx, method, req)
		list, ok := res.(*mcp.ListToolsResult)
		if err != nil || !ok {
			return res, err
		}
		for i, t := range list.Tools {
			// The server still uses t, to check calls against its schemas.
			c := *t
			if c.InputSchema, err = encode(t.InputSchema); err != nil {
				return nil, err
			}
			if c.OutputSchema, err = encode(t.OutputSchema); err != nil {
				return nil, err
			}
			list.Tools[i] = &c
		}
		return list, nil
	}
}

func encode(schema any) (any, error) {
	if j, ok := encoded.Load(schema); ok {
		return j, nil
	}
	j, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	encoded.Store(schema, json.RawMessage(j))
	return json.RawMessage(j), nil
}

// mutates marks a tool that changes Byname's configuration or starts work.
func mutates(destructive, idempotent bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{DestructiveHint: new(destructive), IdempotentHint: idempotent, OpenWorldHint: new(false)}
}

func addTools(srv *mcp.Server, svc app.Services) {
	addTool(srv, core.ResultsRead, &mcp.Tool{Name: "status", Annotations: readOnly(), Description: "Byname's version and whether onboarding is done. GET /v1/status returns the same."},
		func(ctx context.Context, _ core.Actor, _ noInput) (instance.Status, error) {
			return svc.Instance.Status(ctx)
		})
	addTool(srv, core.ResultsRead, &mcp.Tool{Name: "get_costs", Annotations: readOnly(),
		Description: "What Byname costs, in US dollars: the estimated cost of one answer in each AI app, of one check, of a month of checks at the schedule and of social searches at their settings (Treg networks, and Bluesky, which is free), and what this month has spent against the monthly spend cap. GET /v1/costs."},
		func(ctx context.Context, _ core.Actor, _ noInput) (instance.Costs, error) {
			return svc.Instance.Costs(ctx)
		})
	addConfigTools(srv, svc)
	addResultTools(srv, svc)
	addPageTools(srv, svc)
	addNotifyTools(srv, svc)
	addSearchTools(srv, svc)
	addChangeTools(srv, svc)
	addSocialTools(srv, svc)
	addOtherBrandsTools(srv, svc)
	addMCPGradeTools(srv, svc)
	addCrawlerTools(srv, svc)
}
