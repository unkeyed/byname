package search_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/config"
	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/search"
	"github.com/unkeyed/byname/internal/search/searchtest"
	"github.com/unkeyed/byname/internal/secretbox"
	"github.com/unkeyed/byname/internal/testdb"
)

const (
	domainProperty = "sc-domain:fernhollow.dev"
	prefixProperty = "https://www.fernhollow.dev/"
	saEmail        = "byname@fernhollow-search.iam.gserviceaccount.com"
	bingSite       = "https://www.fernhollow.dev/"
	bingKey        = "0f1e2d3c4b5a69788796a5b4c3d2e1f0"
)

var admin = core.Actor{Via: core.ViaSession, ID: "1", UserID: 1, Name: "admin@fernhollow.dev", Role: core.Admin, Scopes: core.Scopes}

type env struct {
	t    *testing.T
	ctx  context.Context
	db   *pgxpool.Pool
	svc  *search.Service
	cfg  *config.Service
	fake *searchtest.Google
	bing *searchtest.Bing
	now  time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvOn(t, testdb.New(t))
}

// newEnvOn is newEnv on pool, which may hold an earlier release's schema:
// it writes nothing but your brand, in SQL every release's schema takes,
// and leaves every other setting at its default.
func newEnvOn(t *testing.T, pool *pgxpool.Pool) *env {
	t.Helper()
	fake := searchtest.NewGoogle(t)
	fake.AddSite(domainProperty, "siteOwner")
	fake.AddSite(prefixProperty, "siteFullUser")
	fake.AddSite("https://blog.otherproject.io/", "siteRestrictedUser")
	fake.AddSite("https://unverified.example/", "siteUnverifiedUser")
	bing := searchtest.NewBing(t, bingKey)
	bing.AddSite(bingSite, true)
	bing.AddSite("https://blog.otherproject.io/", true)
	bing.AddSite("https://staging.fernhollow.dev/", false)
	cfg := config.New(pool, config.Options{Secrets: secretbox.ForTest()})
	e := &env{t: t, ctx: context.Background(), db: pool, cfg: cfg, fake: fake, bing: bing,
		now: time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC)}
	_, err := pool.Exec(e.ctx, `INSERT INTO brand (name, aliases, domains, kind) VALUES ('Fernhollow', '{Fern Hollow}', '{fernhollow.dev}', 'self')`)
	if err != nil {
		t.Fatal(err)
	}
	e.svc = e.service(nil)
	return e
}

// service is a search service on e's fakes, raising events into alerts
// when it is set.
func (e *env) service(alerts search.Alerts) *search.Service {
	u, _ := url.Parse("http://localhost:8080")
	return search.New(e.db, search.Options{
		Secrets: secretbox.ForTest(), BaseURLs: map[search.Provider]string{search.Google: e.fake.URL, search.Bing: e.bing.URL},
		GoogleClient: search.OAuthClient{ID: "test-client", Secret: "test-secret"}, PublicURL: u,
		Terms: e.cfg, Alerts: alerts, Now: func() time.Time { return e.now },
	})
}

// day is today (Nov 21 in Pacific Time at e.now) minus n days.
func (e *env) day(n int) string { return e.now.AddDate(0, 0, -n).Format(time.DateOnly) }

func (e *env) connectServiceAccount(property string) {
	e.t.Helper()
	if _, err := e.svc.ConnectKey(e.ctx, search.Google, e.fake.ServiceAccountKey(e.t, saEmail)); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.svc.SetSite(e.ctx, search.Google, search.SiteInput{Site: property}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) sync() {
	e.t.Helper()
	if err := e.svc.Sync(e.ctx, search.Google); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) status() search.Status {
	e.t.Helper()
	st, err := e.svc.Status(e.ctx, search.Google)
	if err != nil {
		e.t.Fatal(err)
	}
	return st
}

// site is one day of site numbers spread over one page and one query.
func site(date string, clicks, impressions int) searchtest.Row {
	return searchtest.Row{Date: date, Query: "go api hosting", Page: prefixProperty + "docs", Clicks: clicks, Impressions: impressions, Position: 7.5}
}

func (e *env) count(sql string, args ...any) int64 {
	e.t.Helper()
	var n int64
	if err := e.db.QueryRow(e.ctx, sql, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// followConsent opens Google's consent URL and returns where the fake sends
// the browser back to, without following it.
func followConsent(t *testing.T, consent string) *url.URL {
	t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Get(consent)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	back, err := url.Parse(res.Header.Get("Location"))
	if res.StatusCode != http.StatusFound || err != nil {
		t.Fatalf("consent page answered %d to %q", res.StatusCode, res.Header.Get("Location"))
	}
	return back
}

func TestOAuthStoresTheRefreshTokenSealed(t *testing.T) {
	e := newEnv(t)
	consent, err := e.svc.StartGoogleOAuth(e.ctx, admin, search.ReturnSettings)
	if err != nil {
		t.Fatal(err)
	}
	q := must(url.Parse(consent)).Query()
	for k, want := range map[string]string{"scope": search.GoogleScope, "access_type": "offline", "prompt": "consent", "code_challenge_method": "S256",
		"redirect_uri": "http://localhost:8080/auth/gsc/callback", "client_id": "test-client"} {
		if q.Get(k) != want {
			t.Errorf("consent URL %s = %q, want %q", k, q.Get(k), want)
		}
	}
	back := followConsent(t, consent)
	if back.Path != "/auth/gsc/callback" {
		t.Fatalf("Google sent the browser to %s", back)
	}
	cb := search.OAuthCallback{State: back.Query().Get("state"), Code: back.Query().Get("code")}

	other := admin
	other.UserID = 2
	if err := e.svc.FinishGoogleOAuth(e.ctx, other, cb); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("another admin finishing the sign-in: %v, want ErrInvalid", err)
	}
	if err := e.svc.FinishGoogleOAuth(e.ctx, admin, cb); err != nil {
		t.Fatal(err)
	}
	var sealed string
	if err := e.db.QueryRow(e.ctx, `SELECT ciphertext FROM search_connection WHERE method = 'oauth'`).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	refresh, err := secretbox.ForTest().Open(sealed, "gsc:oauth")
	if err != nil || !strings.HasPrefix(refresh, "1//") {
		t.Fatalf("stored credential opens to %q, %v; want the refresh token Google issued", refresh, err)
	}
	if strings.Contains(sealed, refresh) {
		t.Fatal("the refresh token is stored in the clear")
	}
	st := e.status()
	if !st.Connected || st.Method != search.MethodOAuth || st.Site != "" {
		t.Fatalf("status after sign-in = %+v", st)
	}
	if strings.Contains(fmt.Sprintf("%+v", st), refresh) {
		t.Fatal("the status carries the refresh token")
	}

	props, err := e.svc.Sites(e.ctx, search.Google)
	if err != nil {
		t.Fatal(err)
	}
	var urls []string
	var suggested string
	for _, p := range props {
		urls = append(urls, p.URL)
		if p.Suggested {
			suggested = p.URL
		}
	}
	if !slices.Equal(urls, []string{domainProperty, prefixProperty, "https://blog.otherproject.io/"}) || suggested != domainProperty {
		t.Fatalf("properties %v suggested %q; want the readable ones with the domain property suggested", urls, suggested)
	}
	e.fake.SetRows(prefixProperty, site(e.day(5), 3, 30))
	if _, err := e.svc.SetSite(e.ctx, search.Google, search.SiteInput{Site: prefixProperty}); err != nil {
		t.Fatal(err)
	}
	e.sync()
	if st := e.status(); st.SiteKind != search.URLPrefix || st.LatestFinal != e.day(5) {
		t.Fatalf("after syncing the URL-prefix property: %+v", st)
	}
	var refreshed bool
	for _, form := range e.fake.TokenCalls() {
		refreshed = refreshed || (form.Get("grant_type") == "refresh_token" && form.Get("refresh_token") == refresh)
	}
	if !refreshed {
		t.Fatal("the sync did not get its access token with the stored refresh token")
	}
}

func TestOAuthRefusals(t *testing.T) {
	e := newEnv(t)
	e.fake.DenyConsent = true
	back := followConsent(t, must(e.svc.StartGoogleOAuth(e.ctx, admin, search.ReturnSettings)))
	err := e.svc.FinishGoogleOAuth(e.ctx, admin, search.OAuthCallback{State: back.Query().Get("state"), Error: back.Query().Get("error")})
	if !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), "access_denied") {
		t.Fatalf("denied consent: %v", err)
	}
	e.fake.DenyConsent = false
	e.fake.OmitRefreshToken = true
	back = followConsent(t, must(e.svc.StartGoogleOAuth(e.ctx, admin, search.ReturnSettings)))
	if err := e.svc.FinishGoogleOAuth(e.ctx, admin, search.OAuthCallback{State: back.Query().Get("state"), Code: back.Query().Get("code")}); err == nil {
		t.Fatal("a sign-in without a refresh token was accepted")
	}
	if e.status().Connected {
		t.Fatal("a refused sign-in left a connection")
	}
	forged := search.OAuthCallback{State: "sb1:forged", Code: "4/abc"}
	if err := e.svc.FinishGoogleOAuth(e.ctx, admin, forged); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("forged state: %v", err)
	}
	noClient := search.New(e.db, search.Options{Secrets: secretbox.ForTest(), Terms: e.cfg})
	if _, err := noClient.StartGoogleOAuth(e.ctx, admin, search.ReturnSettings); !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), "GSC_GOOGLE_CLIENT_ID") {
		t.Fatalf("Sign in with Google without a client: %v", err)
	}
}

func TestServiceAccount(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.ConnectKey(e.ctx, search.Google, `{"type":"authorized_user"}`); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("not a service account key: %v", err)
	}
	stranger := searchtest.NewGoogle(t).ServiceAccountKey(t, "stranger@elsewhere.iam.gserviceaccount.com")
	if _, err := e.svc.ConnectKey(e.ctx, search.Google, stranger); !errors.Is(err, core.ErrUpstream) {
		t.Fatalf("a key Google does not know: %v, want ErrUpstream", err)
	}
	st, err := e.svc.ConnectKey(e.ctx, search.Google, e.fake.ServiceAccountKey(t, saEmail))
	if err != nil {
		t.Fatal(err)
	}
	if st.Method != search.MethodServiceAccount || st.Account != saEmail {
		t.Fatalf("status = %+v", st)
	}
	if _, err := e.svc.SetSite(e.ctx, search.Google, search.SiteInput{Site: "https://unverified.example/"}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a property the account cannot read: %v", err)
	}
	if _, err := e.svc.SetSite(e.ctx, search.Google, search.SiteInput{Site: "fernhollow.dev"}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a bare domain: %v", err)
	}
	st, err = e.svc.SetSite(e.ctx, search.Google, search.SiteInput{Site: domainProperty})
	if err != nil || st.SiteKind != search.Domain || !st.Backfill {
		t.Fatalf("pick the domain property: %+v, %v", st, err)
	}
	var grants []string
	for _, form := range e.fake.TokenCalls() {
		grants = append(grants, form.Get("grant_type"))
	}
	if !slices.Contains(grants, "urn:ietf:params:oauth:grant-type:jwt-bearer") {
		t.Fatalf("token grants %v, want the JWT bearer grant", grants)
	}
	if err := e.svc.Disconnect(e.ctx, search.Google); err != nil || e.status().Connected {
		t.Fatalf("disconnect: %v", err)
	}
}

func TestSummarySiteSelection(t *testing.T) {
	e := newEnv(t)
	_, err := e.db.Exec(e.ctx, `INSERT INTO search_site_daily
		(provider, site, day, clicks, impressions, position, is_final) VALUES
		('google', 'older', '2026-11-16', 1, 10, 1, true),
		('google', $1, '2026-11-15', 4, 40, 1, true),
		('google', $1, '2026-11-18', 2, 20, 1, false),
		('bing', $1, '2026-11-19', 3, 30, 1, true)`, prefixProperty)
	if err != nil {
		t.Fatal(err)
	}

	e.connectServiceAccount(domainProperty)
	sum, err := e.svc.Summary(e.ctx, search.Google)
	if err != nil || sum.Site != domainProperty || sum.Current != nil {
		t.Fatalf("before first sync: %+v, %v", sum, err)
	}

	if err := e.svc.Disconnect(e.ctx, search.Google); err != nil {
		t.Fatal(err)
	}
	sum, err = e.svc.Summary(e.ctx, search.Google)
	if err != nil || sum.Site != prefixProperty || sum.Current == nil || sum.Current.To != "2026-11-15" || sum.Current.Clicks != 4 {
		t.Fatalf("after disconnect: site %q, current %+v, %v", sum.Site, sum.Current, err)
	}
}

func TestInclusiveSearchRange(t *testing.T) {
	e := newEnv(t)
	e.fake.SetRows(domainProperty, site(e.day(1), 10, 100))
	e.connectServiceAccount(domainProperty)
	e.sync()
	if _, err := e.svc.Daily(e.ctx, search.Google, search.Range{From: e.day(500)}); err != nil {
		t.Fatalf("500 days: %v", err)
	}
	if _, err := e.svc.Daily(e.ctx, search.Google, search.Range{From: e.day(501)}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("501 days: %v, want invalid range", err)
	}
}

func TestGoogleUsesEarliestPartialBoundaryAcrossReports(t *testing.T) {
	e := newEnv(t)
	e.fake.SetRows(domainProperty, site(e.day(2), 10, 100))
	e.fake.SetFirstIncomplete(e.day(1))
	e.fake.SetPageIncomplete(e.day(2))
	e.connectServiceAccount(domainProperty)
	e.sync()
	for _, table := range []string{"search_site_daily", "search_query_stats", "search_page_stats"} {
		if n := e.count("SELECT count(*) FROM " + table + " WHERE NOT is_final"); n != 1 {
			t.Errorf("%s has %d partial rows, want 1", table, n)
		}
	}
}

func TestPartialOnlyTrafficHasNoFinalWindows(t *testing.T) {
	e := newEnv(t)
	e.fake.SetRows(domainProperty, site(e.day(1), 10, 100))
	e.fake.SetFirstIncomplete(e.day(1))
	e.connectServiceAccount(domainProperty)
	e.sync()
	daily := must(e.svc.Daily(e.ctx, search.Google, search.Range{}))
	if daily.LatestFinal != "" || len(daily.Days) != 1 || daily.Days[0].Final || daily.Days[0].Clicks != 10 {
		t.Fatalf("partial day missing or finalized: %+v", daily)
	}
	sum := must(e.svc.Summary(e.ctx, search.Google))
	if sum.Current != nil || sum.Previous != nil || sum.Site != domainProperty {
		t.Fatalf("unexpected partial summary: %+v", sum)
	}
	pages := must(e.svc.TopPages(e.ctx, search.Google, search.Top{}))
	queries := must(e.svc.TopQueries(e.ctx, search.Google, search.Top{}))
	brand := must(e.svc.Brand(e.ctx, search.Google, search.Range{}))
	if pages.To != "" || queries.To != "" || len(brand.Points) != 0 {
		t.Fatalf("unexpected partial windows: %+v %+v %+v", pages, queries, brand)
	}
	goal := must(e.svc.UpsertGoal(e.ctx, search.GoalInput{Provider: search.Google, Metric: search.MetricClicks, WindowDays: 28, Target: 5, DueOn: "2028-03-15"}))
	if goal.Progress != nil {
		t.Fatalf("partial clicks counted toward goal: %+v", goal.Progress)
	}
}

func TestFinalAndPartialDays(t *testing.T) {
	e := newEnv(t)
	for n := 6; n >= 1; n-- {
		e.fake.SetRows(domainProperty, site(e.day(n), 10, 100))
	}
	e.fake.SetRows(domainProperty, site(e.day(2), 4, 40), searchtest.Row{Date: e.day(2), Query: "fernhollow outage", Page: prefixProperty, Clicks: 2, Impressions: 5, Position: 1})
	e.fake.SetFirstIncomplete(e.day(2))
	e.connectServiceAccount(domainProperty)
	e.sync()

	st := e.status()
	if st.LatestFinal != e.day(3) || !slices.Equal(st.PartialDays, []string{e.day(2), e.day(1)}) || st.LastSyncAt == nil {
		t.Fatalf("after the first sync: latest final %s, partial %v; want %s and the last two days", st.LatestFinal, st.PartialDays, e.day(3))
	}
	if n := e.count(`SELECT count(*) FROM search_query_stats WHERE query = 'fernhollow outage'`); n != 1 {
		t.Fatalf("partial query rows = %d", n)
	}

	// A day later Google has finalized day 2 with other numbers and dropped
	// a query it had counted.
	e.fake.SetRows(domainProperty, site(e.day(2), 9, 90))
	e.fake.SetRows(domainProperty, site(e.day(1), 11, 110))
	e.fake.SetFirstIncomplete(e.day(1))
	e.now = e.now.Add(25 * time.Hour)
	if err := e.svc.SyncIfDue(e.ctx); err != nil {
		t.Fatal(err)
	}
	var clicks int64
	var final bool
	if err := e.db.QueryRow(e.ctx, `SELECT clicks, is_final FROM search_site_daily WHERE day = $1`, e.day(3)).Scan(&clicks, &final); err != nil {
		t.Fatal(err)
	}
	if clicks != 9 || !final {
		t.Fatalf("the once partial day: %d clicks final %v, want 9 and final", clicks, final)
	}
	if n := e.count(`SELECT count(*) FROM search_query_stats WHERE query = 'fernhollow outage'`); n != 0 {
		t.Fatal("a partial day's row that Google dropped survived the next sync")
	}
	if st := e.status(); st.LatestFinal != e.day(3) || !slices.Equal(st.PartialDays, []string{e.day(2)}) {
		t.Fatalf("after the second sync: latest final %s partial %v", st.LatestFinal, st.PartialDays)
	}
	if n := e.count(`SELECT count(*) FROM job_run WHERE job = 'search_sync' AND status = 'completed'`); n != 2 {
		t.Fatalf("completed search_sync jobs = %d, want 2", n)
	}
}

func TestResyncIsIdempotent(t *testing.T) {
	e := newEnv(t)
	for n := 40; n >= 1; n-- {
		e.fake.SetRows(domainProperty, site(e.day(n), n, 10*n),
			searchtest.Row{Date: e.day(n), Query: "fernhollow docs", Page: prefixProperty + "docs", Clicks: 2, Impressions: 9, Position: 1.2},
			searchtest.Row{Date: e.day(n), Page: prefixProperty, Clicks: 1, Impressions: 3, Position: 4})
	}
	e.fake.SetFirstIncomplete(e.day(2))
	e.connectServiceAccount(domainProperty)
	snapshot := func() string {
		var out string
		err := e.db.QueryRow(e.ctx, `SELECT string_agg(t, '|' ORDER BY t) FROM (
			SELECT concat_ws(',', 's', day, clicks, impressions, position, is_final) t FROM search_site_daily
			UNION ALL SELECT concat_ws(',', 'q', first_day, last_day, query, clicks, impressions, position, is_final) FROM search_query_stats
			UNION ALL SELECT concat_ws(',', 'p', first_day, last_day, page, clicks, impressions, position, is_final) FROM search_page_stats) x`).Scan(&out)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	e.sync()
	first := snapshot()
	e.sync()
	e.sync()
	if again := snapshot(); again != first || first == "" {
		t.Fatalf("a re-sync changed the stored rows:\n%s\n%s", first, again)
	}
}

func TestPagingPast25000Rows(t *testing.T) {
	e := newEnv(t)
	const n = 30001
	rows := make([]searchtest.Row, n)
	for i := range rows {
		rows[i] = searchtest.Row{Date: e.day(3), Query: fmt.Sprintf("query %d", i), Page: fmt.Sprintf("%spage/%d", prefixProperty, i%40), Clicks: i % 3, Impressions: 1 + i%7, Position: 9}
	}
	e.fake.SetRows(domainProperty, rows...)
	e.connectServiceAccount(domainProperty)
	e.sync()
	if got := e.count(`SELECT count(*) FROM search_query_stats`); got != n {
		t.Fatalf("query rows stored = %d, want %d", got, n)
	}
	var starts []int
	for _, q := range e.fake.Queries() {
		if slices.Equal(q.Dimensions, []string{"date", "query"}) && q.StartDate <= e.day(3) && q.EndDate >= e.day(3) {
			starts = append(starts, q.StartRow)
			if q.RowLimit != 25000 || q.DataState != "all" {
				t.Errorf("request asked rowLimit %d dataState %q, want 25000 and all", q.RowLimit, q.DataState)
			}
		}
	}
	if !slices.Equal(starts, []int{0, 25000}) {
		t.Fatalf("startRow sequence %v, want [0 25000]", starts)
	}
}

func TestBrandAndNonBrand(t *testing.T) {
	e := newEnv(t)
	for n := 3; n <= 30; n++ {
		e.fake.SetRows(domainProperty,
			searchtest.Row{Date: e.day(n), Query: "fernhollow pricing", Page: prefixProperty + "pricing", Clicks: 10, Impressions: 100, Position: 1},
			searchtest.Row{Date: e.day(n), Query: "Fern Hollow login", Page: prefixProperty, Clicks: 5, Impressions: 20, Position: 1},
			searchtest.Row{Date: e.day(n), Query: "go api hosting", Page: prefixProperty + "docs", Clicks: 7, Impressions: 300, Position: 6},
			searchtest.Row{Date: e.day(n), Query: "", Page: prefixProperty + "docs", Clicks: 4, Impressions: 80, Position: 9},
		)
	}
	e.connectServiceAccount(domainProperty)
	e.sync()
	sum, err := e.svc.Summary(e.ctx, search.Google)
	if err != nil {
		t.Fatal(err)
	}
	c := sum.Current
	if c == nil || c.From != e.day(30) || c.To != e.day(3) {
		t.Fatalf("headline window = %+v", c)
	}
	if c.Clicks != 26*28 || c.BrandClicks != 15*28 || c.NonBrandClicks != 7*28 || c.UnlistedClicks != 4*28 {
		t.Fatalf("headline clicks %d brand %d non-brand %d unlisted %d; want per day 26, 15, 7 and 4 over 28 days",
			c.Clicks, c.BrandClicks, c.NonBrandClicks, c.UnlistedClicks)
	}
	top, err := e.svc.TopQueries(e.ctx, search.Google, search.Top{NonBrand: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(top.Queries) != 1 || top.Queries[0].Query != "go api hosting" || top.Queries[0].Branded {
		t.Fatalf("top non-brand queries = %+v", top.Queries)
	}
	all, err := e.svc.TopQueries(e.ctx, search.Google, search.Top{})
	if err != nil || len(all.Queries) != 3 || all.Queries[0].Query != "fernhollow pricing" || !all.Queries[0].Branded {
		t.Fatalf("top queries = %+v, %v", all.Queries, err)
	}
	split, err := e.svc.Brand(e.ctx, search.Google, search.Range{})
	if err != nil {
		t.Fatal(err)
	}
	if len(split.Points) != 1 || split.Points[0] != (search.BrandPoint{Date: e.day(3), Clicks: 26 * 28, BrandClicks: 15 * 28, NonBrandClicks: 7 * 28, UnlistedClicks: 4 * 28}) {
		t.Fatalf("brand split = %+v, want one full 28-day window", split.Points)
	}
	if !slices.Equal(split.Terms, []string{"fernhollow", "fern hollow"}) {
		t.Fatalf("default branded terms = %v", split.Terms)
	}

	if _, err := e.cfg.SetBrandedTerms(e.ctx, []string{"API Hosting"}); err != nil {
		t.Fatal(err)
	}
	sum, _ = e.svc.Summary(e.ctx, search.Google)
	if sum.Current.BrandClicks != 7*28 || sum.Current.NonBrandClicks != 15*28 || sum.Current.UnlistedClicks != 4*28 {
		t.Fatalf("with the terms changed: brand %d non-brand %d unlisted %d", sum.Current.BrandClicks, sum.Current.NonBrandClicks, sum.Current.UnlistedClicks)
	}
	v, err := e.cfg.SetBrandedTerms(e.ctx, nil)
	if err != nil || !v.BrandedTermsDefault || !slices.Equal(v.BrandedTerms, []string{"fernhollow", "fern hollow"}) {
		t.Fatalf("back to the default terms: %v %v, %v", v.BrandedTerms, v.BrandedTermsDefault, err)
	}

	pages, err := e.svc.TopPages(e.ctx, search.Google, search.Top{Limit: 2})
	if err != nil || len(pages.Pages) != 2 || pages.Pages[0].Page != prefixProperty+"docs" || pages.Pages[0].Clicks != 11*28 {
		t.Fatalf("top pages = %+v, %v", pages.Pages, err)
	}
	day, err := e.svc.GooglePageDaily(e.ctx, prefixProperty+"pricing", e.now.AddDate(0, 0, -5), e.now.AddDate(0, 0, -3))
	if err != nil || len(day) != 3 || day[0].Date != e.day(5) || day[0].Clicks != 10 || day[0].CTR != 0.1 {
		t.Fatalf("page daily = %+v, %v", day, err)
	}
}

func TestTopRowsIncludeThePrecedingWindow(t *testing.T) {
	e := newEnv(t)
	for n := 3; n <= 6; n++ {
		e.fake.SetRows(domainProperty, searchtest.Row{
			Date: e.day(n), Query: "go api hosting", Page: prefixProperty + "docs",
			Clicks: n, Impressions: 100, Position: 3,
		})
	}
	e.connectServiceAccount(domainProperty)
	e.sync()
	opt := search.Top{Days: 2}
	pages, err := e.svc.TopPages(e.ctx, search.Google, opt)
	if err != nil || len(pages.Pages) != 1 {
		t.Fatalf("pages = %+v, %v", pages, err)
	}
	page := pages.Pages[0]
	if page.Clicks != 7 || page.PreviousClicks == nil || *page.PreviousClicks != 11 {
		t.Fatalf("page = %+v, want 7 current and 11 previous clicks", page)
	}
	queries, err := e.svc.TopQueries(e.ctx, search.Google, opt)
	if err != nil || len(queries.Queries) != 1 {
		t.Fatalf("queries = %+v, %v", queries, err)
	}
	query := queries.Queries[0]
	if query.Clicks != 7 || query.PreviousClicks == nil || *query.PreviousClicks != 11 {
		t.Fatalf("query = %+v, want 7 current and 11 previous clicks", query)
	}
	tooEarly, err := e.svc.TopPages(e.ctx, search.Google, search.Top{Days: 3})
	if err != nil || len(tooEarly.Pages) != 1 || tooEarly.Pages[0].PreviousClicks != nil {
		t.Fatalf("pages with incomplete previous window = %+v, %v", tooEarly, err)
	}
}

func TestGoals(t *testing.T) {
	e := newEnv(t)
	goals, err := e.svc.Goals(e.ctx)
	if err != nil || len(goals) != 0 {
		t.Fatalf("goals on a new instance = %v, %v; want none", goals, err)
	}
	if _, err := e.svc.UpsertGoal(e.ctx, search.GoalInput{Provider: search.Google, Metric: "sessions", WindowDays: 28, Target: 1, DueOn: "2028-03-15"}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("unknown metric: %v", err)
	}
	if _, err := e.svc.UpsertGoal(e.ctx, search.GoalInput{Provider: "yahoo", Metric: search.MetricClicks, WindowDays: 28, Target: 1, DueOn: "2028-03-15"}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("unknown provider: %v", err)
	}
	if _, err := e.svc.UpsertGoal(e.ctx, search.GoalInput{Provider: search.Google, Metric: search.MetricClicks, WindowDays: 30, Target: 1, DueOn: "2028-03-15"}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a 30-day window: %v", err)
	}
	g, err := e.svc.UpsertGoal(e.ctx, search.GoalInput{Provider: search.Google, Metric: search.MetricClicks, WindowDays: 28, Target: 1000, DueOn: "2028-03-15"})
	if err != nil || g.Progress != nil {
		t.Fatalf("a goal before any data: %+v, %v", g, err)
	}

	// 100 days of 10 clicks and 100 impressions, the last two partial with
	// far more, which no goal may count.
	for n := 1; n <= 100; n++ {
		r := site(e.day(n), 10, 100)
		if n <= 2 {
			r.Clicks, r.Impressions = 5000, 50000
		}
		e.fake.SetRows(domainProperty, r)
	}
	e.fake.SetFirstIncomplete(e.day(2))
	e.connectServiceAccount(domainProperty)
	e.sync()

	same, err := e.svc.UpsertGoal(e.ctx, search.GoalInput{Provider: search.Google, Metric: search.MetricClicks, WindowDays: 28, Target: 200, DueOn: "2028-03-15"})
	if err != nil || same.ID != g.ID || same.Target != 200 {
		t.Fatalf("the same goal again: %+v, %v; want goal %d with the new target", same, err, g.ID)
	}
	p := same.Progress
	if p == nil || p.Value != 280 || !p.Reached || p.To != e.day(3) || p.From != e.day(30) || p.DaysWithData != 28 || p.Fraction != 1.4 {
		t.Fatalf("28-day clicks progress = %+v", p)
	}
	imp, err := e.svc.UpsertGoal(e.ctx, search.GoalInput{Provider: search.Google, Metric: search.MetricImpressions, WindowDays: 90, Target: 10000, DueOn: "2028-03-15"})
	if err != nil || imp.Progress.Value != 9000 || imp.Progress.Reached || imp.Progress.From != e.day(92) {
		t.Fatalf("90-day impressions progress = %+v, %v", imp.Progress, err)
	}
	nb, err := e.svc.UpsertGoal(e.ctx, search.GoalInput{Provider: search.Google, Metric: search.MetricNonBrandClicks, WindowDays: 28, Target: 240, DueOn: "2028-03-15"})
	if err != nil || nb.Progress.Value != 280 {
		t.Fatalf("non-brand clicks progress = %+v, %v", nb.Progress, err)
	}
	if _, err := e.svc.UpdateGoal(e.ctx, imp.ID, search.GoalInput{Provider: search.Google, Metric: search.MetricClicks, WindowDays: 28, Target: 5, DueOn: "2028-03-15"}); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("updating a goal onto another's key: %v", err)
	}
	edit := search.GoalInput{Provider: search.Google, Metric: search.MetricClicks, WindowDays: 28, Target: 400, DueOn: "2028-04-01"}
	updated, err := e.svc.UpdateGoal(e.ctx, imp.ID, edit)
	if err != nil || updated.ID != imp.ID || updated.GoalInput != edit || updated.Progress == nil || updated.Progress.Value != 280 || updated.Progress.Fraction != 0.7 {
		t.Fatalf("updated goal = %+v, progress = %+v, %v", updated, updated.Progress, err)
	}
	if _, err := e.svc.UpdateGoal(e.ctx, -1, edit); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("updating a missing goal: %v", err)
	}
	if err := e.svc.DeleteGoal(e.ctx, imp.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteGoal(e.ctx, imp.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("deleting it twice: %v", err)
	}
	if goals, _ := e.svc.Goals(e.ctx); len(goals) != 2 {
		t.Fatalf("goals left = %d", len(goals))
	}
}

func TestSyncSchedule(t *testing.T) {
	e := newEnv(t)
	e.fake.SetRows(domainProperty, site(e.day(3), 1, 10))
	before := e.db.Stat().AcquireCount()
	if err := e.svc.SyncIfDue(e.ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.db.Stat().AcquireCount() - before; got != 1 {
		t.Fatalf("idle poll acquired %d connections, want just the due check", got)
	}
	if n := e.count(`SELECT count(*) FROM job_run`); n != 0 {
		t.Fatal("a sync ran with nothing connected")
	}
	if _, err := e.db.Exec(e.ctx, `INSERT INTO job_run (job, provider, trigger, started_at) VALUES ('search_sync', 'google', 'scheduled', $1)`, e.now.Add(-3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if !e.status().Syncing {
		t.Fatal("a running sync does not show as syncing")
	}
	unlock, err := db.Lock(e.ctx, e.db, db.EntityLock("byname.search.sync"))
	if err != nil {
		t.Fatal(err)
	}
	err = e.svc.SyncIfDue(e.ctx)
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	if !e.status().Syncing {
		t.Fatal("recovered a sync while another replica held the lock")
	}
	if err := e.svc.SyncIfDue(e.ctx); err != nil {
		t.Fatal(err)
	}
	if e.status().Syncing || e.count(`SELECT count(*) FROM job_run WHERE status = 'failed'`) != 1 {
		t.Fatal("a sync a crash cut off still shows as running")
	}
	if _, err := e.db.Exec(e.ctx, `DELETE FROM job_run`); err != nil {
		t.Fatal(err)
	}
	e.connectServiceAccount(domainProperty)
	syncs := func() int64 { return e.count(`SELECT count(*) FROM job_run WHERE job = 'search_sync'`) }
	for range 2 {
		if err := e.svc.SyncIfDue(e.ctx); err != nil {
			t.Fatal(err)
		}
	}
	if syncs() != 1 {
		t.Fatalf("syncs right after connecting = %d, want 1", syncs())
	}
	starts := map[string]bool{}
	for _, q := range e.fake.Queries() {
		starts[q.StartDate] = true
	}
	if backfill := e.now.AddDate(0, -16, 0).Format(time.DateOnly); !starts[backfill] {
		t.Fatalf("the first sync's windows start on %v, want one on %s (16 months back)", starts, backfill)
	}

	e.now = e.now.Add(23 * time.Hour)
	_ = e.svc.SyncIfDue(e.ctx)
	if syncs() != 1 {
		t.Fatal("synced again within a day")
	}
	e.now = e.now.Add(2 * time.Hour)
	delete(e.fake.ServiceAccounts, saEmail)
	if err := e.svc.SyncIfDue(e.ctx); !errors.Is(err, core.ErrUpstream) {
		t.Fatalf("a sync Google refuses: %v", err)
	}
	if st := e.status(); !strings.Contains(st.LastSyncError, "Google refused") {
		t.Fatalf("last sync error = %q", st.LastSyncError)
	}
	e.now = e.now.Add(30 * time.Minute)
	_ = e.svc.SyncIfDue(e.ctx)
	if syncs() != 2 {
		t.Fatalf("syncs = %d; a failed sync retried within the hour", syncs())
	}

	e.connectServiceAccount(prefixProperty)
	if _, err := e.svc.SetSite(e.ctx, search.Google, search.SiteInput{Site: prefixProperty, Backfill: new(false)}); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(31 * time.Minute)
	if err := e.svc.SyncIfDue(e.ctx); err != nil {
		t.Fatal(err)
	}
	last := e.fake.Queries()[len(e.fake.Queries())-1]
	if last.Site != prefixProperty || last.StartDate != e.day(27) {
		t.Fatalf("a new property without backfill pulled %s from %s, want %s from %s", last.Site, last.StartDate, prefixProperty, e.day(27))
	}
}

func TestSyncRecovers(t *testing.T) {
	e := newEnv(t)
	for n := 1; n <= 60; n++ {
		e.fake.SetRows(domainProperty, site(e.day(n), 1, 10))
	}
	long := searchtest.Row{Date: e.day(5), Query: "fernhollow docs", Page: prefixProperty + "docs?ref=" + strings.Repeat("x", 2500), Clicks: 1, Impressions: 2, Position: 3}
	e.fake.SetRows(domainProperty, site(e.day(5), 1, 10), long)
	if _, err := e.svc.ConnectKey(e.ctx, search.Google, e.fake.ServiceAccountKey(t, saEmail)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SetSite(e.ctx, search.Google, search.SiteInput{Site: domainProperty, Backfill: new(false)}); err != nil {
		t.Fatal(err)
	}
	e.sync()
	days := func() int64 { return e.count(`SELECT count(*) FROM search_site_daily`) }
	if days() != 27 {
		t.Fatalf("days without backfill = %d, want the 27 stored of the last 28", days())
	}
	if n := e.count(`SELECT count(*) FROM search_page_stats WHERE length(page) > 2000`); n != 0 {
		t.Fatal("a key too long for an index entry was stored")
	}

	// Backfill turned on fails after committing older chunks, then a
	// property pick waiting on the failure is not held back an hour.
	if _, err := e.svc.SetSite(e.ctx, search.Google, search.SiteInput{Site: domainProperty}); err != nil {
		t.Fatal(err)
	}
	e.fake.FailQueriesFrom(e.day(20))
	if err := e.svc.SyncIfDue(e.ctx); !errors.Is(err, core.ErrUpstream) {
		t.Fatalf("a sync Google fails: %v", err)
	}
	if days() <= 27 {
		t.Fatal("the failed backfill committed no older chunk; the test does not cover a partial backfill")
	}
	e.fake.FailQueriesFrom("")
	if err := e.svc.SyncIfDue(e.ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM job_run WHERE job = 'search_sync'`); n != 2 {
		t.Fatalf("syncs = %d; a failed sync retried within the hour", n)
	}
	if _, err := e.svc.SetSite(e.ctx, search.Google, search.SiteInput{Site: domainProperty}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SyncIfDue(e.ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM job_run WHERE job = 'search_sync'`); n != 3 {
		t.Fatalf("syncs = %d; picking the property again waited out the failure's backoff", n)
	}
	if days() != 60 {
		t.Fatalf("days after the backfill recovered = %d, want 60", days())
	}

	e.fake.FailQueriesFrom(e.day(0))
	e.now = e.now.Add(25 * time.Hour)
	_ = e.svc.SyncIfDue(e.ctx)
	e.fake.FailQueriesFrom("")
	if _, err := e.svc.SetSite(e.ctx, search.Google, search.SiteInput{Site: prefixProperty}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SyncIfDue(e.ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM job_run WHERE job = 'search_sync'`); n != 5 {
		t.Fatalf("syncs = %d; picking a property after a failure waited out the backoff", n)
	}

	e.now = e.now.Add(time.Hour)
	if _, err := e.svc.ConnectKey(e.ctx, search.Google, e.fake.ServiceAccountKey(t, saEmail)); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SyncIfDue(e.ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM job_run WHERE job = 'search_sync'`); n != 6 {
		t.Fatalf("syncs = %d; a new credential was not tried at once", n)
	}
}

func TestDefaultBrandedTermsSkipOneLetterAliases(t *testing.T) {
	e := newEnv(t)
	v, err := e.cfg.Settings(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	v.Brand.Aliases = []string{"F", "Fern Hollow"}
	if v, err = e.cfg.PutSettings(e.ctx, v.Settings); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(v.BrandedTerms, []string{"fernhollow", "fern hollow"}) {
		t.Fatalf("default branded terms = %v", v.BrandedTerms)
	}
}

// A term matches as plain text: its own %, _ and \ are not wildcards.
func TestBrandedTermsAreNotPatterns(t *testing.T) {
	e := newEnv(t)
	for i, q := range []string{"100% cotton", "100 cotton", "a_b tool", "axb tool", `c\d path`, "cd path", "ÉCLAIR shop"} {
		e.fake.SetRows(domainProperty, searchtest.Row{Date: e.day(5 + i), Query: q, Page: prefixProperty, Clicks: 1, Impressions: 1, Position: 1})
	}
	e.connectServiceAccount(domainProperty)
	e.sync()
	must(e.cfg.SetBrandedTerms(e.ctx, []string{"100%", "a_b", `c\d`, "éclair"}))
	var branded []string
	for _, q := range must(e.svc.TopQueries(e.ctx, search.Google, search.Top{})).Queries {
		if q.Branded {
			branded = append(branded, q.Query)
		}
	}
	slices.Sort(branded)
	if want := []string{"100% cotton", "a_b tool", `c\d path`, "ÉCLAIR shop"}; !slices.Equal(branded, want) {
		t.Fatalf("branded queries = %s, want %s", strings.Join(branded, ", "), strings.Join(want, ", "))
	}
	if n := len(must(e.svc.TopQueries(e.ctx, search.Google, search.Top{NonBrand: true})).Queries); n != 3 {
		t.Fatalf("non-brand queries = %d, want 3", n)
	}
}

func TestInspectURL(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.InspectURL(e.ctx, prefixProperty+"pricing"); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("inspecting while not connected: %v", err)
	}
	crawled := time.Date(2026, 11, 19, 14, 3, 0, 0, time.UTC)
	e.fake.SetInspection(prefixProperty+"pricing", searchtest.Inspection{Verdict: "PASS", CoverageState: "Submitted and indexed",
		LastCrawl: crawled, GoogleCanonical: prefixProperty + "pricing", UserCanonical: prefixProperty + "pricing/"})
	e.connectServiceAccount(domainProperty)
	in, err := e.svc.InspectURL(e.ctx, prefixProperty+"pricing")
	if err != nil {
		t.Fatal(err)
	}
	if in.CoverageState != "Submitted and indexed" || in.LastCrawl == nil || !in.LastCrawl.Equal(crawled) ||
		in.GoogleCanonical != prefixProperty+"pricing" || in.UserCanonical != prefixProperty+"pricing/" || in.Verdict != "PASS" {
		t.Fatalf("inspection = %+v", in)
	}
	unknown, err := e.svc.InspectURL(e.ctx, prefixProperty+"new")
	if err != nil || unknown.LastCrawl != nil || unknown.CoverageState != "URL is unknown to Google" {
		t.Fatalf("an uncrawled URL = %+v, %v", unknown, err)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

type countingTerms struct {
	calls int
	terms []string
}

func (c *countingTerms) BrandedTerms(context.Context) ([]string, error) {
	c.calls++
	return c.terms, nil
}

func TestPeriodTermsPerRead(t *testing.T) {
	e := newEnv(t)
	terms := &countingTerms{}
	svc := search.New(e.db, search.Options{Terms: terms})
	for _, days := range []int{28, 90} {
		in := search.GoalInput{Provider: search.Google, Metric: search.MetricNonBrandClicks, WindowDays: days, Target: 10, DueOn: "2028-03-15"}
		if _, err := e.svc.UpsertGoal(e.ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.Summary(e.ctx, search.Google); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Goals(e.ctx); err != nil {
		t.Fatal(err)
	}
	if terms.calls != 0 {
		t.Fatalf("loaded terms %d times without data", terms.calls)
	}

	for _, n := range []int{3, 31} {
		e.fake.SetRows(domainProperty, searchtest.Row{Date: e.day(n), Query: "fernhollow pricing", Page: prefixProperty, Clicks: 5, Impressions: 10, Position: 1})
	}
	e.connectServiceAccount(domainProperty)
	e.sync()

	check := func(want int64) {
		t.Helper()
		terms.calls = 0
		sum, err := svc.Summary(e.ctx, search.Google)
		if err != nil {
			t.Fatal(err)
		}
		if terms.calls != 1 || sum.Current == nil || sum.Previous == nil || sum.Current.NonBrandClicks != want || sum.Previous.NonBrandClicks != want {
			t.Fatalf("summary loaded terms %d times, current %+v previous %+v, want %d non-brand clicks each", terms.calls, sum.Current, sum.Previous, want)
		}
		terms.calls = 0
		goals, err := svc.Goals(e.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if terms.calls != 1 || len(goals) != 2 {
			t.Fatalf("got %d goals and %d terms reads, want 2 and 1", len(goals), terms.calls)
		}
		for i, value := range []int64{want, 2 * want} {
			if p := goals[i].Progress; p == nil || p.Value != value {
				t.Fatalf("%d-day progress = %+v, want %d non-brand clicks", goals[i].WindowDays, p, value)
			}
		}
	}
	check(5)
	terms.terms = []string{"fernhollow"}
	check(0)
}
