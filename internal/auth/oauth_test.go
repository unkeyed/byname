package auth

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/unkeyed/byname/internal/authtest"
	"github.com/unkeyed/byname/internal/core"
)

type discoveryTransport func(*http.Request) (*http.Response, error)

func (f discoveryTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestIssuerOutageDoesNotSerializeSignIns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		old := httpClient
		defer func() { httpClient = old }()
		const issuer = "https://issuer.test"
		calls := 0
		offline := true
		httpClient = &http.Client{Transport: discoveryTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if offline {
				time.Sleep(15 * time.Second)
				return nil, errors.New("issuer unavailable")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"issuer":"https://issuer.test","authorization_endpoint":"https://issuer.test/auth"}`))}, nil
		})}
		p := &oidcProvider{issuer: issuer}
		start := time.Now()
		short, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		done := make(chan error, 8)
		for range cap(done) {
			go func() {
				_, _, err := p.discover(t.Context())
				done <- err
			}()
		}
		synctest.Wait()
		_, _, err := p.discover(short)
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != time.Second {
			t.Errorf("caller could not leave during discovery: %v after %v", err, time.Since(start))
		}
		for range cap(done) {
			if err := <-done; err == nil {
				t.Fatal("failed discovery succeeded")
			}
		}
		if calls != 1 || time.Since(start) != 15*time.Second {
			t.Errorf("a burst made %d requests over %v", calls, time.Since(start))
		}
		offline = false
		for range 2 {
			d, conf, err := p.discover(t.Context())
			if err != nil || d == nil || conf.Endpoint.AuthURL != issuer+"/auth" {
				t.Fatalf("failed to recover: %v", err)
			}
		}
		if calls != 2 {
			t.Errorf("want one recovery request, got %d calls in total", calls)
		}
	})
}

func TestDecideSocial(t *testing.T) {
	verified := func(email string) ExternalIdentity {
		return ExternalIdentity{Provider: "oidc", Subject: "s", Email: email, EmailVerified: true}
	}
	allowed := []string{"acme.com"}
	for _, c := range []struct {
		name  string
		facts socialFacts
		want  socialAction
		err   error
	}{
		{"linked identity signs in even unverified", socialFacts{ident: ExternalIdentity{Provider: "oidc", Subject: "s"}, linkedUser: 7}, socialSignIn, nil},
		{"unverified email is refused", socialFacts{ident: ExternalIdentity{Provider: "oidc", Email: "ada@acme.com"}, emailUser: 3}, 0, errUnverifiedEmail},
		{"verified email of a user links", socialFacts{ident: verified("ada@acme.com"), emailUser: 3}, socialLink, nil},
		{"verified email with an invite", socialFacts{ident: verified("bob@other.com"), invited: true}, socialAcceptInvite, nil},
		{"allowed domain joins", socialFacts{ident: verified("eve@acme.com")}, socialJoinDomain, nil},
		{"github at an allowed domain needs an invite", socialFacts{ident: ExternalIdentity{Provider: "github", Email: "eve@acme.com", EmailVerified: true}}, 0, errStranger},
		{"github at an allowed domain with an invite", socialFacts{ident: ExternalIdentity{Provider: "github", Email: "eve@acme.com", EmailVerified: true}, invited: true}, socialAcceptInvite, nil},
		{"google needs a matching hd", socialFacts{ident: ExternalIdentity{Provider: "google", Email: "eve@acme.com", EmailVerified: true}}, 0, errStranger},
		{"google with hd joins", socialFacts{ident: ExternalIdentity{Provider: "google", Email: "eve@acme.com", EmailVerified: true, HostedDomain: "acme.com"}}, socialJoinDomain, nil},
		{"stranger is refused", socialFacts{ident: verified("mallory@evil.com")}, 0, errStranger},
		{"personal google account with a company address", socialFacts{ident: ExternalIdentity{Provider: "google", Email: "ada@acme.com", EmailVerified: true}, emailUser: 3}, 0, errNotWorkspace},
		{"google workspace account links", socialFacts{ident: ExternalIdentity{Provider: "google", Email: "ada@acme.com", EmailVerified: true, HostedDomain: "acme.com"}, emailUser: 3}, socialLink, nil},
		{"personal google account outside the allowed domains links", socialFacts{ident: ExternalIdentity{Provider: "google", Email: "ada@gmail.com", EmailVerified: true}, emailUser: 3}, socialLink, nil},
	} {
		got, err := decideSocial(c.facts, allowed)
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s: got %v, %v; want %v, %v", c.name, got, err, c.want, c.err)
		}
	}
}

func socialFixture(t *testing.T, iss *authtest.Issuer, domains ...string) *fixture {
	return newFixture(t, func(c *Config) {
		c.AllowedEmailDomains = domains
		c.Providers = []ProviderConfig{
			{ID: "oidc", Name: "Acme SSO", ClientID: "byname", ClientSecret: "s3cret", Issuer: iss.URL},
			{ID: "google", Name: "Google", ClientID: "byname-google", ClientSecret: "s3cret", Issuer: iss.URL},
			{ID: "github", Name: "GitHub", ClientID: "byname-gh", ClientSecret: "s3cret", GitHubURL: iss.URL, GitHubAPIURL: iss.URL + "/api"},
		}
	})
}

// An instance can let people from its allowed domains start as editors.
func TestDomainSignUpsTakeTheConfiguredRole(t *testing.T) {
	t.Parallel()
	iss := authtest.NewIssuer()
	defer iss.Close()
	f := newFixture(t, func(c *Config) {
		c.AllowedEmailDomains = []string{"acme.com"}
		c.DomainRole = core.Editor
		c.Providers = []ProviderConfig{{ID: "oidc", Name: "Acme SSO", ClientID: "byname", ClientSecret: "s3cret", Issuer: iss.URL}}
	})
	f.firstUser("ada@example.com")
	iss.SetNext(authtest.Identity{Subject: "eve", Email: "eve@acme.com", EmailVerified: true, Name: "Eve"})
	res, err := f.oauth("oidc", IntentLogin, "", nil)
	f.must(err)
	if got := f.actor(res.SignIn.Session).Role; got != core.Editor {
		t.Fatalf("a domain sign-up became %s, want editor", got)
	}
}

func TestSocialSignInAgainstFakeIssuer(t *testing.T) {
	t.Parallel()
	iss := authtest.NewIssuer()
	defer iss.Close()
	f := socialFixture(t, iss, "acme.com")
	adminPasskey, adminCookie := f.firstUser("ada@example.com")

	iss.SetNext(authtest.Identity{Subject: "ada-sso", Email: "ADA@example.com", EmailVerified: false})
	if _, err := f.oauth("oidc", IntentLogin, "", nil); !errors.Is(err, errUnverifiedEmail) {
		t.Fatalf("unverified email matching a user: %v, want errUnverifiedEmail", err)
	}

	iss.SetNext(authtest.Identity{Subject: "ada-sso", Email: "ADA@example.com", EmailVerified: true, Name: "Ada"})
	res, err := f.oauth("oidc", IntentLogin, "", nil)
	f.must(err)
	if res.SignIn.Pending == "" || res.Redirect != "/login?second_factor=1&next=%2Fai%2Fquestions" {
		t.Fatalf("verified email of an existing user with a passkey: %+v, want a pending login", res)
	}
	in, err := f.passkeySecondFactor(res.SignIn.Pending, adminPasskey)
	f.must(err)
	if f.actor(in.Session).ID != f.actor(adminCookie).ID {
		t.Fatal("social sign-in signed in someone other than the matching user")
	}

	iss.SetNext(authtest.Identity{Subject: "ada-sso", Email: "ada.new@elsewhere.com", EmailVerified: false})
	if res, err := f.oauth("oidc", IntentLogin, "", nil); err != nil || f.actor(res.SignIn.Session).ID != f.actor(adminCookie).ID {
		t.Fatalf("a linked identity whose email changed: %v; it must still sign in its user", err)
	}

	iss.SetNext(authtest.Identity{Subject: "mallory", Email: "mallory@evil.com", EmailVerified: true})
	if _, err := f.oauth("oidc", IntentLogin, "", nil); !errors.Is(err, errStranger) {
		t.Fatalf("stranger: %v, want errStranger", err)
	}

	iss.SetNext(authtest.Identity{Subject: "eve", Email: "eve@acme.com", EmailVerified: true, Name: "Eve"})
	if res, err := f.oauth("oidc", IntentLogin, "", nil); err != nil || f.actor(res.SignIn.Session).Name != "Eve" || f.actor(res.SignIn.Session).Role != core.Viewer {
		t.Fatalf("allowed domain: %v, want a new viewer Eve", err)
	}

	iss.SetNext(authtest.Identity{Subject: "g-1", Email: "gus@acme.com", EmailVerified: true})
	if _, err := f.oauth("google", IntentLogin, "", nil); !errors.Is(err, errStranger) {
		t.Fatalf("Google account at an allowed domain without hd: %v, want errStranger", err)
	}
	iss.SetNext(authtest.Identity{Subject: "g-1", Email: "gus@acme.com", EmailVerified: true, HostedDomain: "acme.com"})
	if _, err := f.oauth("google", IntentLogin, "", nil); err != nil {
		t.Fatalf("Google Workspace account at an allowed domain: %v", err)
	}

	_, err = f.users.Invite(f.ctx, f.actor(adminCookie), "bob@other.com", core.Viewer)
	f.must(err)
	_, err = f.users.Invite(f.ctx, f.actor(adminCookie), "bob@other.com", core.Editor)
	f.must(err)
	iss.SetNext(authtest.Identity{Subject: "bob", Email: "bob@other.com", EmailVerified: true, Name: "Bob"})
	if res, err := f.oauth("oidc", IntentLogin, "", nil); err != nil || f.actor(res.SignIn.Session).Name != "Bob" || f.actor(res.SignIn.Session).Role != core.Editor {
		t.Fatalf("pending invites for the verified email: %v, want Bob with the newest invite's role", err)
	}
	if n := f.count(`SELECT count(*) FROM invites WHERE email = 'bob@other.com' AND accepted_at IS NULL`); n != 0 {
		t.Fatal("social sign-in left the invite it accepted open")
	}
}

func TestSocialSignInAsksForTheAuthenticatorCode(t *testing.T) {
	t.Parallel()
	iss := authtest.NewIssuer()
	defer iss.Close()
	f := socialFixture(t, iss)
	_, cookie := f.firstUser("ada@example.com")
	_, codes := f.enrolTOTP(cookie)

	iss.SetNext(authtest.Identity{Subject: "ada", Email: "ada@example.com", EmailVerified: true})
	res, err := f.oauth("oidc", IntentLogin, "", nil)
	f.must(err)
	if res.SignIn.Session != "" || res.SignIn.Pending == "" || !strings.HasPrefix(res.Redirect, "/login?second_factor=1") {
		t.Fatalf("social sign-in with an app enrolled: %+v, want a pending login", res)
	}
	if got := strings.Join(res.SignIn.SecondFactors, ","); got != "totp,recovery_code,passkey" {
		t.Fatalf("second factors %q, want totp,recovery_code,passkey", got)
	}
	if n := f.count(`SELECT count(*) FROM user_identities`); n != 0 {
		t.Fatal("the provider login was linked before the second factor passed")
	}
	if _, err := f.users.SecondFactorCode(f.ctx, res.SignIn.Pending, "000000", browser); !errors.Is(err, errBadCode) {
		t.Fatalf("wrong code: %v", err)
	}
	if n := f.count(`SELECT count(*) FROM user_identities`); n != 0 {
		t.Fatal("a failed code left the provider login linked")
	}
	if _, err := f.users.SecondFactorCode(f.ctx, res.SignIn.Pending, codes[0], browser); err != nil {
		t.Fatalf("recovery code: %v", err)
	}
	if n := f.count(`SELECT count(*) FROM user_identities`); n != 1 {
		t.Fatalf("%d provider logins linked after the second factor passed, want 1", n)
	}
}

func TestLinkingByEmailNeedsThePasskey(t *testing.T) {
	t.Parallel()
	iss := authtest.NewIssuer()
	defer iss.Close()
	f := socialFixture(t, iss)
	adaPasskey, adaCookie := f.firstUser("ada@example.com")

	iss.SetNext(authtest.Identity{Subject: "ada-sso", Email: "ada@example.com", EmailVerified: true})
	res, err := f.oauth("oidc", IntentLogin, "", nil)
	f.must(err)
	if res.SignIn.Session != "" || !slices.Equal(res.SignIn.SecondFactors, []string{MethodPasskey}) {
		t.Fatalf("a provider login matched by email to a passkey user: %+v, want a pending login that takes the passkey", res)
	}
	if _, err := f.users.SecondFactorCode(f.ctx, res.SignIn.Pending, "000000", browser); err == nil {
		t.Fatal("a code finished a login that needs the passkey")
	}
	if n := f.count(`SELECT count(*) FROM user_identities`); n != 0 {
		t.Fatalf("%d provider logins linked before Ada's passkey passed, want 0", n)
	}
	in, err := f.passkeySecondFactor(res.SignIn.Pending, adaPasskey)
	f.must(err)
	if f.actor(in.Session).ID != f.actor(adaCookie).ID {
		t.Fatal("the passkey step signed in someone other than Ada")
	}

	res, err = f.oauth("oidc", IntentLogin, "", nil)
	f.must(err)
	if res.SignIn.Session == "" || f.actor(res.SignIn.Session).ID != f.actor(adaCookie).ID {
		t.Fatalf("the linked provider login signing in again: %+v, want a session for Ada at once", res)
	}
}

func TestGitHubNeverJoinsByDomain(t *testing.T) {
	t.Parallel()
	iss := authtest.NewIssuer()
	defer iss.Close()
	f := socialFixture(t, iss, "acme.com")
	_, adminCookie := f.firstUser("ada@acme.com")
	bob := authtest.GitHubUser{ID: 7, Login: "bob", Emails: []authtest.GitHubEmail{{Email: "bob@acme.com", Primary: true, Verified: true}}}

	iss.SetNextGitHub(bob)
	if _, err := f.oauth("github", IntentLogin, "", nil); !errors.Is(err, errStranger) {
		t.Fatalf("a GitHub account with a verified address at an allowed domain: %v, want errStranger", err)
	}
	if n := f.count(`SELECT count(*) FROM users WHERE email = 'bob@acme.com'`); n != 0 {
		t.Fatal("GitHub sign-in created an account through the allowed domain")
	}

	_, err := f.users.Invite(f.ctx, f.actor(adminCookie), "bob@acme.com", core.Editor)
	f.must(err)
	iss.SetNextGitHub(bob)
	res, err := f.oauth("github", IntentLogin, "", nil)
	f.must(err)
	if f.actor(res.SignIn.Session).Name != "bob" {
		t.Fatalf("an invited GitHub account: %+v, want a session for bob", res)
	}

	iss.SetNext(authtest.Identity{Subject: "eve-sso", Email: "eve@acme.com", EmailVerified: true, Name: "Eve"})
	if res, err := f.oauth("oidc", IntentLogin, "", nil); err != nil || f.actor(res.SignIn.Session).Name != "Eve" {
		t.Fatalf("the OIDC issuer at an allowed domain: %v, want a new user Eve", err)
	}
}

func TestSafeNext(t *testing.T) {
	for next, want := range map[string]string{
		"/ai/questions":           "/ai/questions",
		"/ai/questions?q=ada#top": "/ai/questions?q=ada#top",
		"":                        "/",
		"prompts":                 "/",
		"//evil.com":              "/",
		"/\\evil.com":             "/",
		"/\t/evil.com":            "/",
		"/\n/evil.com":            "/",
		"/%09/evil.com":           "/%09/evil.com",
		"https://evil.com":        "/",
		"/ok\\..":                 "/",
	} {
		if got := SafeNext(next); got != want {
			t.Errorf("SafeNext(%q) = %q, want %q", next, got, want)
		}
	}
}

func TestProviderReauthOnlyWithoutStrongerFactors(t *testing.T) {
	t.Parallel()
	iss := authtest.NewIssuer()
	defer iss.Close()
	f := socialFixture(t, iss)
	token, err := f.users.PrepareSetup(f.ctx, "")
	f.must(err)
	iss.SetNext(authtest.Identity{Subject: "ada", Email: "ada@example.com", EmailVerified: true})
	res, err := f.oauth("oidc", IntentSetup, token, nil)
	f.must(err)
	cookie := res.SignIn.Session
	cur := f.current(cookie)
	to, _, err := f.users.StartOAuth(f.ctx, OAuthStart{Provider: "oidc", Intent: IntentReauth}, &cur)
	f.must(err)
	if !strings.Contains(to, "prompt=login") || !strings.Contains(to, "max_age=0") {
		t.Fatalf("reauth URL %q does not ask the provider to check the person again", to)
	}
	f.enrolTOTP(cookie)
	cur = f.current(cookie)
	if _, _, err := f.users.StartOAuth(f.ctx, OAuthStart{Provider: "oidc", Intent: IntentReauth}, &cur); !errors.Is(err, errStrongerReauth) {
		t.Fatalf("provider reauth with an authenticator app enrolled: %v, want errStrongerReauth", err)
	}
}

func TestOAuthStateIsBoundAndSingleUse(t *testing.T) {
	t.Parallel()
	iss := authtest.NewIssuer()
	defer iss.Close()
	f := socialFixture(t, iss)
	f.firstUser("ada@example.com")
	iss.SetNext(authtest.Identity{Subject: "ada", Email: "ada@example.com", EmailVerified: true})

	to, state, err := f.users.StartOAuth(f.ctx, OAuthStart{Provider: "oidc", Intent: IntentLogin}, nil)
	f.must(err)
	cb, err := authtest.CallbackFor(to)
	f.must(err)
	q := cb.Query()
	attempt := OAuthCallback{Provider: "oidc", State: q.Get("state"), CookieState: "another-browser", Code: q.Get("code")}
	if _, err := f.users.FinishOAuth(f.ctx, attempt, nil, browser); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("callback without the starting browser's cookie: %v, want ErrInvalid", err)
	}
	attempt.CookieState = state
	if _, err := f.users.FinishOAuth(f.ctx, attempt, nil, browser); err != nil {
		t.Fatalf("callback in the starting browser: %v", err)
	}
	if _, err := f.users.FinishOAuth(f.ctx, attempt, nil, browser); !errors.Is(err, errChallenge) {
		t.Fatalf("replayed callback: %v, want errChallenge", err)
	}
	if _, _, err := f.users.StartOAuth(f.ctx, OAuthStart{Provider: "gitlab", Intent: IntentLogin}, nil); !errors.Is(err, errNoProvider) {
		t.Fatalf("unconfigured provider: %v", err)
	}
}

func TestGitHubUsesTheVerifiedPrimaryEmail(t *testing.T) {
	t.Parallel()
	iss := authtest.NewIssuer()
	defer iss.Close()
	f := socialFixture(t, iss)
	pk, cookie := f.firstUser("ada@example.com")

	iss.SetNextGitHub(authtest.GitHubUser{ID: 42, Login: "ada", Emails: []authtest.GitHubEmail{
		{Email: "ada@example.com", Primary: false, Verified: true},
		{Email: "ada@personal.dev", Primary: true, Verified: false},
	}})
	if _, err := f.oauth("github", IntentLogin, "", nil); !errors.Is(err, errUnverifiedEmail) {
		t.Fatalf("GitHub with an unverified primary email: %v, want errUnverifiedEmail", err)
	}
	iss.SetNextGitHub(authtest.GitHubUser{ID: 42, Login: "ada", Emails: []authtest.GitHubEmail{
		{Email: "ada@personal.dev", Primary: false, Verified: true},
		{Email: "Ada@Example.com", Primary: true, Verified: true},
	}})
	res, err := f.oauth("github", IntentLogin, "", nil)
	f.must(err)
	in, err := f.passkeySecondFactor(res.SignIn.Pending, pk)
	f.must(err)
	if f.actor(in.Session).ID != f.actor(cookie).ID {
		t.Fatal("GitHub sign-in with the verified primary email did not sign in its user")
	}
}

func TestSocialSetupInviteLinkAndReauth(t *testing.T) {
	t.Parallel()
	iss := authtest.NewIssuer()
	defer iss.Close()
	f := socialFixture(t, iss)

	token, err := f.users.PrepareSetup(f.ctx, "")
	f.must(err)
	iss.SetNext(authtest.Identity{Subject: "ada", Email: "ada@example.com", EmailVerified: true, Name: "Ada"})
	res, err := f.oauth("oidc", IntentSetup, token, nil)
	f.must(err)
	admin := res.SignIn.Session
	if a := f.actor(admin); a.Name != "Ada" || a.Role != core.Admin {
		t.Fatalf("setup through OIDC made %+v, want the first user Ada as admin", a)
	}
	if _, err := f.oauth("oidc", IntentSetup, token, nil); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("setup link after setup: %v, want ErrNotFound", err)
	}

	invite, err := f.users.Invite(f.ctx, f.actor(admin), "bob@example.com", core.Viewer)
	f.must(err)
	iss.SetNext(authtest.Identity{Subject: "bob-x", Email: "bobby@example.com", EmailVerified: true})
	if _, err := f.oauth("oidc", IntentInvite, invite, nil); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("invite accepted by a different verified email: %v, want ErrInvalid", err)
	}
	iss.SetNext(authtest.Identity{Subject: "bob", Email: "bob@example.com", EmailVerified: true, Name: "Bob"})
	res, err = f.oauth("oidc", IntentInvite, invite, nil)
	f.must(err)
	if a := f.actor(res.SignIn.Session); a.Name != "Bob" || a.Role != core.Viewer {
		t.Fatalf("invite through OIDC made %+v, want Bob as the invite's viewer", a)
	}

	cur := f.current(admin)
	iss.SetNextGitHub(authtest.GitHubUser{ID: 7, Login: "ada-gh"})
	res, err = f.oauth("github", IntentLink, "", &cur)
	f.must(err)
	if res.Redirect != "/settings/account?linked=github" {
		t.Fatalf("link redirect %q", res.Redirect)
	}
	if n := f.count(`SELECT count(*) FROM user_identities WHERE user_id = $1`, cur.UserID); n != 2 {
		t.Fatalf("%d identities after linking GitHub, want 2", n)
	}

	f.exec(`UPDATE sessions SET authenticated_at = now() - interval '1 hour'`)
	stale := f.current(admin)
	if _, _, err := f.users.StartOAuth(f.ctx, OAuthStart{Provider: "github", Intent: IntentLink}, &stale); !errors.Is(err, ErrReauth) {
		t.Fatalf("linking on a stale session: %v, want ErrReauth", err)
	}
	iss.SetNext(authtest.Identity{Subject: "bob", Email: "bob@example.com", EmailVerified: true})
	if _, err := f.oauth("oidc", IntentReauth, "", &stale); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("re-verifying with someone else's identity: %v, want ErrInvalid", err)
	}
	iss.SetNext(authtest.Identity{Subject: "ada", Email: "ada@example.com", EmailVerified: true})
	stale = f.current(admin)
	if _, err := f.oauth("oidc", IntentReauth, "", &stale); err != nil {
		t.Fatalf("re-verifying with a linked identity: %v", err)
	}
	if !f.current(admin).Recent {
		t.Fatal("re-verifying did not make the session recent")
	}
}

func TestReauthIdentityPreservesLookupError(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	err := f.users.reauthIdentity(ctx, Current{UserID: 1}, ExternalIdentity{Provider: "oidc", Subject: "ada"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled identity lookup returned %v", err)
	}
}
