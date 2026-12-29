package mcpgrade

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"

	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/db"
)

// Byname signs in to an MCP server the way an MCP client does: it reads
// the server's protected resource metadata and authorization server
// metadata, registers itself, and sends the admin through the server's own
// sign-in with PKCE. The grant it gets back is what Run grades with.

// client is Byname as registered with the server's authorization server.
type client struct {
	ID        string           `json:"id"`
	Secret    string           `json:"secret,omitempty"`
	TokenURL  string           `json:"token_url"`
	AuthStyle oauth2.AuthStyle `json:"auth_style"`
	// Resource is the protected resource metadata's resource, sent as the
	// RFC 8707 resource on authorize and token requests.
	Resource string `json:"resource"`
	Issuer   string `json:"issuer"`
}

// grant is what Byname holds to call the server as the admin who signed
// in. It is stored sealed in instance_settings.mcp_server_auth.
type grant struct {
	Client client        `json:"client"`
	Token  *oauth2.Token `json:"token"`
}

// pendingSignIn is one sign-in in flight, sealed into the OAuth state parameter.
type pendingSignIn struct {
	UserID int64 `json:"u"`
	Entity int64 `json:"w"`
	// URL is the MCP server URL the admin saw; the grant is stored only if
	// it is still the stored URL.
	URL      string `json:"url"`
	Verifier string `json:"v"`
	Expires  int64  `json:"e"`
	Client   client `json:"c"`
	// IssSupported is whether the authorization server says it sends iss
	// on the redirect (RFC 9207), which then must be there.
	IssSupported bool `json:"i,omitempty"`
}

const (
	grantSeal     = "mcpgrade:grant"
	signInSeal    = "mcpgrade:sign-in"
	signInTTL     = 15 * time.Minute
	callbackPath  = "/auth/mcp/callback"
	clientDocPath = "/oauth/mcp-client.json"
)

func (c client) config(redirectURL string) *oauth2.Config {
	return &oauth2.Config{
		ClientID: c.ID, ClientSecret: c.Secret, RedirectURL: redirectURL,
		Endpoint: oauth2.Endpoint{TokenURL: c.TokenURL, AuthStyle: c.AuthStyle},
	}
}

// oauthContext makes x/oauth2's token requests go through the same
// guarded client as every other request to the server.
func (s *Service) oauthContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, s.client)
}

func (s *Service) redirectURL() string { return s.public.JoinPath(callbackPath).String() }

// ClientDocument is Byname's client ID metadata document: what an
// authorization server that accepts such documents fetches from the
// client_id URL to learn Byname's name and where to send the browser back.
type ClientDocument struct {
	ClientID string `json:"client_id"`
	oauthex.ClientRegistrationMetadata
}

func (s *Service) ClientDocument() ClientDocument {
	return ClientDocument{ClientID: s.public.JoinPath(clientDocPath).String(), ClientRegistrationMetadata: s.registration()}
}

func (s *Service) registration() oauthex.ClientRegistrationMetadata {
	kind := "web"
	if loopback(s.public.Hostname()) {
		kind = "native"
	}
	return oauthex.ClientRegistrationMetadata{
		ClientName:              "Byname",
		RedirectURIs:            []string{s.redirectURL()},
		GrantTypes:              []string{"authorization_code", "refresh_token"},
		ResponseTypes:           []string{"code"},
		TokenEndpointAuthMethod: "none",
		ApplicationType:         kind,
	}
}

// checkStored is nil when endpoint is the stored MCP server URL, and
// otherwise says why it is not.
func (s *Service) checkStored(ctx context.Context, endpoint string) error {
	var stored *string
	if err := s.db.QueryRow(ctx, `SELECT mcp_server_url FROM instance_settings`).Scan(&stored); err != nil {
		return err
	}
	switch {
	case stored == nil:
		return fmt.Errorf("%w: set the MCP server URL before signing in to it", core.ErrInvalid)
	case *stored != endpoint:
		return fmt.Errorf("%w: the MCP server URL is now %s, not %s; check it and sign in again", core.ErrConflict, *stored, endpoint)
	}
	return nil
}

// StartSignIn returns the URL of the server's own sign-in page for the
// admin a. serverURL must be the stored URL, so an admin never signs in to
// a server an editor has since swapped in. The browser comes back to
// /auth/mcp/callback.
func (s *Service) StartSignIn(ctx context.Context, a core.Actor, serverURL string) (string, error) {
	serverURL = strings.TrimSpace(serverURL)
	if serverURL == "" {
		return "", fmt.Errorf("%w: url must be the MCP server URL to sign in to", core.ErrInvalid)
	}
	endpoint, _, err := parseURL(serverURL)
	if err != nil {
		return "", err
	}
	if err := s.checkStored(ctx, endpoint); err != nil {
		return "", err
	}
	w, err := db.CurrentEntity(ctx, s.db)
	if err != nil {
		return "", err
	}
	challenges, err := s.challenge(ctx, endpoint)
	if err != nil {
		return "", err
	}
	prm, err := s.resourceMetadata(ctx, endpoint, challenges)
	if err != nil {
		return "", err
	}
	as, err := s.authServer(ctx, prm.AuthorizationServers[0])
	if err != nil {
		return "", err
	}
	c, err := s.register(ctx, as)
	if err != nil {
		return "", err
	}
	c.Resource = prm.Resource

	st := pendingSignIn{UserID: a.UserID, Entity: w.ID, URL: endpoint, Verifier: oauth2.GenerateVerifier(),
		Expires: s.now().Add(signInTTL).Unix(), Client: c, IssSupported: as.AuthorizationResponseIssParameterSupported}
	raw, err := json.Marshal(st)
	if err != nil {
		return "", err
	}
	cfg := c.config(s.redirectURL())
	cfg.Endpoint.AuthURL = as.AuthorizationEndpoint
	cfg.Scopes = scopes(challenges, prm, as)
	return cfg.AuthCodeURL(s.secrets.Seal(string(raw), signInSeal),
		oauth2.S256ChallengeOption(st.Verifier), oauth2.SetAuthURLParam("resource", c.Resource)), nil
}

// challenge posts an initialize without credentials, as a client's first
// request, and returns the Bearer challenge the server must answer with.
func (s *Service) challenge(ctx context.Context, endpoint string) ([]oauthex.Challenge, error) {
	h := firstPost(ctx, s.client, endpoint)
	if h.err != nil {
		return nil, fmt.Errorf("%w: could not reach the MCP server: %s", core.ErrUpstream, errLine(h.err))
	}
	if h.status != http.StatusUnauthorized {
		return nil, fmt.Errorf("%w: this server does not ask for sign-in (it answered HTTP %d); grade it as is", core.ErrInvalid, h.status)
	}
	cs, err := oauthex.ParseWWWAuthenticate(h.header.Values("WWW-Authenticate"))
	if err != nil || !slices.ContainsFunc(cs, func(c oauthex.Challenge) bool { return c.Scheme == "bearer" }) {
		return nil, fmt.Errorf("%w: the server answered 401 without a Bearer challenge in WWW-Authenticate, so a client cannot tell how to sign in", core.ErrInvalid)
	}
	return cs, nil
}

// resourceMetadata finds the server's protected resource metadata where
// a client looks for it: the challenge's resource_metadata, then the
// well-known URL with the endpoint's path, then the one at the root.
func (s *Service) resourceMetadata(ctx context.Context, endpoint string, cs []oauthex.Challenge) (*oauthex.ProtectedResourceMetadata, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	origin := u.Scheme + "://" + u.Host
	type candidate struct{ at, resource string }
	var tries []candidate
	for _, c := range cs {
		if m := c.Params["resource_metadata"]; c.Scheme == "bearer" && m != "" {
			tries = append(tries, candidate{m, endpoint})
			break
		}
	}
	tries = append(tries,
		candidate{origin + "/.well-known/oauth-protected-resource/" + strings.TrimLeft(u.Path, "/"), endpoint},
		candidate{origin + "/.well-known/oauth-protected-resource", origin})
	var last error
	for _, c := range tries {
		prm, err := oauthex.GetProtectedResourceMetadata(ctx, c.at, c.resource, s.client)
		if err != nil {
			last = err
			continue
		}
		if len(prm.AuthorizationServers) == 0 {
			return nil, fmt.Errorf("%w: the server's protected resource metadata at %s names no authorization server, so a client cannot tell where to sign in", core.ErrInvalid, c.at)
		}
		return prm, nil
	}
	return nil, fmt.Errorf("%w: found no usable protected resource metadata for the server, so a client cannot tell where to sign in: %s", core.ErrInvalid, errLine(last))
}

// authServer reads the authorization server's metadata, or, when it
// publishes none, assumes the default endpoints the 2025-03-26 spec gave.
func (s *Service) authServer(ctx context.Context, issuer string) (*oauthex.AuthServerMeta, error) {
	as, err := auth.GetAuthServerMetadata(ctx, issuer, s.client)
	if err != nil {
		return nil, fmt.Errorf("%w: could not use the authorization server's metadata: %s", core.ErrInvalid, errLine(err))
	}
	if as == nil {
		base := strings.TrimSuffix(issuer, "/")
		return &oauthex.AuthServerMeta{Issuer: issuer, AuthorizationEndpoint: base + "/authorize", TokenEndpoint: base + "/token", RegistrationEndpoint: base + "/register"}, nil
	}
	if m := as.CodeChallengeMethodsSupported; len(m) > 0 && !slices.Contains(m, "S256") {
		return nil, fmt.Errorf("%w: the authorization server at %s does not offer S256 PKCE, only %s", core.ErrInvalid, issuer, strings.Join(m, ", "))
	}
	return as, nil
}

// register makes Byname a client of the authorization server: by its
// client ID metadata document when the server accepts those and this
// instance has a public https URL to serve it from, else by dynamic
// client registration.
func (s *Service) register(ctx context.Context, as *oauthex.AuthServerMeta) (client, error) {
	c := client{TokenURL: as.TokenEndpoint, Issuer: as.Issuer, AuthStyle: oauth2.AuthStyleInParams}
	publicHTTPS := s.public.Scheme == "https" && !loopback(s.public.Hostname())
	switch {
	case as.ClientIDMetadataDocumentSupported && publicHTTPS:
		c.ID = s.public.JoinPath(clientDocPath).String()
		return c, nil
	case as.RegistrationEndpoint != "":
		meta := s.registration()
		r, err := oauthex.RegisterClient(ctx, as.RegistrationEndpoint, &meta, s.client)
		if ue := (*url.Error)(nil); errors.As(err, &ue) {
			return client{}, fmt.Errorf("%w: could not reach the authorization server's registration endpoint: %s", core.ErrUpstream, errLine(err))
		}
		if err != nil {
			return client{}, fmt.Errorf("%w: the authorization server refused to register Byname as a client: %s", core.ErrInvalid, errLine(err))
		}
		c.ID, c.Secret = r.ClientID, r.ClientSecret
		if r.TokenEndpointAuthMethod == "client_secret_basic" || (r.TokenEndpointAuthMethod == "" && r.ClientSecret != "") {
			c.AuthStyle = oauth2.AuthStyleInHeader
		}
		return c, nil
	case as.ClientIDMetadataDocumentSupported:
		return client{}, fmt.Errorf("%w: the authorization server at %s registers clients only by client ID metadata document, which needs Byname's PUBLIC_URL to be https on a public host", core.ErrInvalid, as.Issuer)
	}
	return client{}, fmt.Errorf("%w: the authorization server at %s offers neither dynamic client registration nor client ID metadata documents, so a client it has not met cannot sign in", core.ErrInvalid, as.Issuer)
}

// scopes are the challenge's, else every scope the resource lists, plus
// offline_access when the authorization server offers it, so the grant
// comes with a refresh token.
func scopes(cs []oauthex.Challenge, prm *oauthex.ProtectedResourceMetadata, as *oauthex.AuthServerMeta) []string {
	var out []string
	for _, c := range cs {
		if c.Scheme == "bearer" && c.Params["scope"] != "" {
			out = strings.Fields(c.Params["scope"])
			break
		}
	}
	if len(out) == 0 {
		out = slices.Clone(prm.ScopesSupported)
	}
	if slices.Contains(as.ScopesSupported, "offline_access") && !slices.Contains(out, "offline_access") {
		out = append(out, "offline_access")
	}
	return out
}

func (s *Service) openSignIn(state string) (pendingSignIn, bool) {
	var st pendingSignIn
	raw, err := s.secrets.Open(state, signInSeal)
	return st, err == nil && json.Unmarshal([]byte(raw), &st) == nil
}

// SignInOrigin is the entity the sign-in that state belongs to started
// in, 0 when state is not one this instance sealed.
func (s *Service) SignInOrigin(state string) int64 {
	st, _ := s.openSignIn(state)
	return st.Entity
}

// SignInCallback is what the authorization server sends the browser back
// with.
type SignInCallback struct {
	State string
	Code  string
	Error string // the authorization server's error parameter, such as access_denied
	Iss   string
}

// FinishSignIn exchanges the code for tokens and stores the grant sealed,
// if the server URL is still the one the sign-in started for. Only the
// admin who started the sign-in can finish it.
func (s *Service) FinishSignIn(ctx context.Context, a core.Actor, cb SignInCallback) error {
	st, ok := s.openSignIn(cb.State)
	if !ok || st.UserID != a.UserID {
		return fmt.Errorf("%w: this MCP server sign-in was not started here by you; start it again from Settings > MCP server", core.ErrInvalid)
	}
	if s.now().Unix() > st.Expires {
		return fmt.Errorf("%w: the MCP server sign-in took longer than 15 minutes; start it again", core.ErrInvalid)
	}
	if cb.Error != "" {
		return fmt.Errorf("%w: the MCP server's sign-in ended with %q; try again", core.ErrInvalid, cb.Error)
	}
	if err := checkIssuer(cb.Iss, st.Client.Issuer, st.IssSupported); err != nil {
		return fmt.Errorf("%w: %v; start the sign-in again", core.ErrInvalid, err)
	}
	if cb.Code == "" {
		return fmt.Errorf("%w: the authorization server sent no authorization code; start the sign-in again", core.ErrInvalid)
	}
	tok, err := st.Client.config(s.redirectURL()).Exchange(s.oauthContext(ctx), cb.Code,
		oauth2.VerifierOption(st.Verifier), oauth2.SetAuthURLParam("resource", st.Client.Resource))
	if re := (*oauth2.RetrieveError)(nil); errors.As(err, &re) {
		return fmt.Errorf("%w: the authorization server refused the sign-in code: %s", core.ErrInvalid, cmp.Or(strings.TrimSpace(re.ErrorCode+" "+re.ErrorDescription), errLine(re)))
	}
	if err != nil {
		return fmt.Errorf("%w: the authorization server's token endpoint did not answer: %s", core.ErrUpstream, errLine(err))
	}
	sealed, err := s.sealGrant(grant{Client: st.Client, Token: tok})
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `UPDATE instance_settings SET mcp_server_auth = $1, updated_at = now() WHERE mcp_server_url = $2`, sealed, st.URL)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return cmp.Or(s.checkStored(ctx, st.URL), fmt.Errorf("%w: the MCP server URL changed during sign-in; sign in again", core.ErrConflict))
	}
	return nil
}

// checkIssuer checks the redirect's iss per RFC 9207 as the MCP Go SDK
// does: required and equal when the server advertises it, else absent.
func checkIssuer(iss, issuer string, advertised bool) error {
	switch {
	case advertised && iss == "":
		return errors.New("the authorization server says it sends iss with the sign-in result, but sent none")
	case iss != "" && iss != issuer:
		return fmt.Errorf("the sign-in result came from issuer %q, not %q", iss, issuer)
	case iss != "" && !advertised:
		return errors.New("the sign-in result carries iss, which the authorization server does not say it sends")
	}
	return nil
}

// SignOut deletes the stored grant. It does not revoke it at the server.
func (s *Service) SignOut(ctx context.Context) (Server, error) {
	if _, err := s.db.Exec(ctx, `UPDATE instance_settings SET mcp_server_auth = NULL, updated_at = now()`); err != nil {
		return Server{}, err
	}
	return s.Server(ctx)
}

func (s *Service) sealGrant(g grant) (string, error) {
	raw, err := json.Marshal(g)
	if err != nil {
		return "", err
	}
	return s.secrets.Seal(string(raw), grantSeal), nil
}

// accessToken opens the stored grant and returns an access token that has
// not expired, refreshing it when it has. Only discard an expired grant
// when there is no refresh token or the server rejects the grant itself.
func (s *Service) accessToken(ctx context.Context, sealed string) (string, error) {
	raw, err := s.secrets.Open(sealed, grantSeal)
	var g grant
	if err == nil {
		err = json.Unmarshal([]byte(raw), &g)
	}
	if err != nil || g.Token == nil {
		return "", fmt.Errorf("open the MCP server sign-in: %v; an admin can sign in again under Settings > MCP server", cmp.Or(err, errors.New("no token")))
	}
	tok, err := g.Client.config("").TokenSource(s.oauthContext(ctx), g.Token).Token()
	re := (*oauth2.RetrieveError)(nil)
	switch {
	case errors.As(err, &re) && re.ErrorCode == "invalid_grant" && re.Response.StatusCode == http.StatusBadRequest, err != nil && g.Token.RefreshToken == "":
		_, err := s.db.Exec(ctx, `UPDATE instance_settings SET mcp_server_auth = NULL, updated_at = now() WHERE mcp_server_auth = $1`, sealed)
		return "", err
	case err != nil:
		return "", fmt.Errorf("%w: could not refresh the MCP server sign-in: %s", core.ErrUpstream, errLine(err))
	case tok.AccessToken != g.Token.AccessToken:
		// Compare-and-set, so a sign-in that lands meanwhile wins.
		next, err := s.sealGrant(grant{Client: g.Client, Token: tok})
		if err != nil {
			return "", err
		}
		if _, err := s.db.Exec(ctx, `UPDATE instance_settings SET mcp_server_auth = $1 WHERE mcp_server_auth = $2`, next, sealed); err != nil {
			return "", err
		}
	}
	return tok.AccessToken, nil
}
