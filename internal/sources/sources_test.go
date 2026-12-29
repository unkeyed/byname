package sources_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/checks/checkstest"
	"github.com/unkeyed/byname/internal/config"
	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/engines/tregtest"
	"github.com/unkeyed/byname/internal/secretbox"
	"github.com/unkeyed/byname/internal/sources"
	"github.com/unkeyed/byname/internal/testdb"
)

var ctx = context.Background()

type env struct {
	db     *pgxpool.Pool
	config *config.Service
	treg   *tregtest.Server
	now    time.Time
}

func setup(t *testing.T) *env {
	t.Helper()
	e := &env{db: testdb.New(t), treg: tregtest.New(t), now: time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)}
	e.config = config.New(e.db, config.Options{Secrets: secretbox.ForTest(), TregBaseURL: e.treg.URL})
	checkstest.Seed(t, e.config, e.treg, nil)
	return e
}

// service is a fetcher allowed to reach the httptest sites on 127.0.0.1,
// with no pause between requests to one host.
func (e *env) service(o sources.Options) *sources.Service {
	o.AllowPrivate = true
	if o.HostDelay == 0 {
		o.HostDelay = time.Nanosecond
	}
	o.Now = func() time.Time { return e.now }
	return sources.New(e.db, e.config, o)
}

// cite stores one finished run whose answer cites urls.
func (e *env) cite(t *testing.T, urls ...string) {
	t.Helper()
	var answer int64
	err := e.db.QueryRow(ctx, `WITH r AS (
			INSERT INTO run (question_set_id, trigger, status) SELECT id, 'run_now', 'completed' FROM question_set LIMIT 1 RETURNING id, question_set_id
		)
		INSERT INTO answer (run_id, question_id, surface_model_id, endpoint, fidelity, status, attempts, mentioned, cited)
		SELECT r.id, (SELECT id FROM question WHERE set_id = r.question_set_id ORDER BY ord LIMIT 1), (SELECT min(id) FROM surface_model),
			'test', 'app', 'ok', 1, false, false FROM r RETURNING id`).Scan(&answer)
	if err != nil {
		t.Fatal(err)
	}
	for i, u := range urls {
		if _, err := e.db.Exec(ctx, `INSERT INTO citation (answer_id, ord, url, domain, is_self) VALUES ($1, $2, $3, '', false)`, answer, i, u); err != nil {
			t.Fatal(err)
		}
	}
}

type row struct {
	status  string
	self    *bool
	brands  []string
	err     string
	fetched time.Time
	hash    *string
	http    *int
	readBy  string
}

func (e *env) page(t *testing.T, url string) row {
	t.Helper()
	var r row
	if err := e.db.QueryRow(ctx, `SELECT status, self_present, brands_present, coalesce(error, ''), fetched_at, content_hash, http_status, coalesce(read_by, '')
		FROM source_page WHERE url = $1`, url).
		Scan(&r.status, &r.self, &r.brands, &r.err, &r.fetched, &r.hash, &r.http, &r.readBy); err != nil {
		t.Fatalf("source_page %s: %v", url, err)
	}
	return r
}

func (e *env) count(t *testing.T, sql string) int {
	t.Helper()
	var n int
	if err := e.db.QueryRow(ctx, sql).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

type site map[string]func(w http.ResponseWriter, r *http.Request)

func serve(t *testing.T, s site) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h, ok := s[r.URL.Path]; ok {
			h(w, r)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func html(body string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, body)
	}
}

func TestBrandsOnPage(t *testing.T) {
	e := setup(t)
	var agents []string
	var mu sync.Mutex
	srv := serve(t, site{
		"/both": func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			agents = append(agents, r.UserAgent())
			mu.Unlock()
			html(`<html><head><title>Gateways compared</title></head><body><p>Northwind&nbsp;Cloud and <b>Contoso</b> both work.</p></body></html>`)(w, r)
		},
		"/competitor-only": html(`<body><p>Use Contoso Gateway.</p><script>var x = "Northwind";</script><!-- Northwind --><a href="https://northwind.example">docs</a></body>`),
		"/lowercase":       html(`<body>northwind and contoso in lower case are not names.</body>`),
	})
	e.cite(t, srv.URL+"/both", srv.URL+"/competitor-only", srv.URL+"/lowercase")

	n, err := e.service(sources.Options{UserAgent: "Byname/test"}).Run(ctx)
	if err != nil || n != 3 {
		t.Fatalf("Run = %d, %v; want 3 pages fetched", n, err)
	}
	both := e.page(t, srv.URL+"/both")
	if both.status != "ok" || both.self == nil || !*both.self || !slices.Equal(both.brands, []string{"Contoso"}) || both.hash == nil {
		t.Errorf("/both = %+v; want ok, you present, Contoso named, a content hash", both)
	}
	comp := e.page(t, srv.URL+"/competitor-only")
	if comp.status != "ok" || comp.self == nil || *comp.self || !slices.Equal(comp.brands, []string{"Contoso"}) {
		t.Errorf("/competitor-only = %+v; want you absent (a script, a comment and a link are not text) and Contoso named", comp)
	}
	lower := e.page(t, srv.URL+"/lowercase")
	if lower.self == nil || *lower.self || len(lower.brands) != 0 {
		t.Errorf("/lowercase = %+v; want nothing matched under whole-word, case-sensitive matching", lower)
	}
	if len(agents) != 1 || agents[0] != "Byname/test" {
		t.Errorf("user agents = %v, want Byname/test", agents)
	}
	if got := e.count(t, `SELECT count(*) FROM job_run WHERE job = 'source_fetch' AND status = 'completed' AND finished_at IS NOT NULL`); got != 1 {
		t.Errorf("completed source_fetch jobs = %d, want 1", got)
	}
}

func TestSelfAnywhereMatchesLikeAnswers(t *testing.T) {
	e := setup(t)
	s := checkstest.Settings()
	s.MatchMode = "self_anywhere"
	if _, err := e.config.PutSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	srv := serve(t, site{"/p": html(`<p>try NORTHWIND today</p>`)})
	e.cite(t, srv.URL+"/p")
	if _, err := e.service(sources.Options{}).Run(ctx); err != nil {
		t.Fatal(err)
	}
	if p := e.page(t, srv.URL+"/p"); p.self == nil || !*p.self {
		t.Errorf("page = %+v; want you present, as an answer's text would be under self_anywhere", p)
	}
}

func TestLimits(t *testing.T) {
	e := setup(t)
	srv := serve(t, site{
		"/robots.txt": func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, "User-agent: *\nDisallow: /\n\nUser-agent: byname\nDisallow: /private\nAllow: /private/ok\n")
		},
		"/private/page": html(`<p>Northwind</p>`),
		"/private/ok":   html(`<p>Northwind</p>`),
		"/big":          html(strings.Repeat("Northwind ", 400)),
		"/slow": func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(2 * time.Second):
			case <-r.Context().Done():
			}
			html(`<p>Northwind</p>`)(w, r)
		},
		"/paper.pdf": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/pdf")
			fmt.Fprint(w, "%PDF Northwind")
		},
	})
	e.cite(t, srv.URL+"/private/page", srv.URL+"/private/ok", srv.URL+"/big", srv.URL+"/slow", srv.URL+"/paper.pdf", srv.URL+"/gone", "ftp://files.example/x")

	if _, err := e.service(sources.Options{MaxBody: 1024, Timeout: 300 * time.Millisecond}).Run(ctx); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]struct{ status, err string }{
		"/private/page": {"disallowed", "robots.txt"},
		"/private/ok":   {"ok", ""},
		"/big":          {"failed", "larger than 1 KiB"},
		"/slow":         {"failed", "timed out"},
		"/paper.pdf":    {"failed", "application/pdf"},
		"/gone":         {"failed", "HTTP 404"},
	} {
		p := e.page(t, srv.URL+path)
		if p.status != want.status || (want.err == "" && p.err != "") || !strings.Contains(p.err, want.err) {
			t.Errorf("%s = %s %q, want %s with %q", path, p.status, p.err, want.status, want.err)
		}
		if p.status != "ok" && p.self != nil {
			t.Errorf("%s: self_present = %v, want null when not read", path, *p.self)
		}
	}
	if p := e.page(t, "ftp://files.example/x"); p.status != "refused" {
		t.Errorf("ftp URL = %+v, want refused", p)
	}
}

func TestRedirectsRespectDestinationRobots(t *testing.T) {
	e := setup(t)
	var hits atomic.Int32
	private := func(http.ResponseWriter, *http.Request) { hits.Add(1) }
	rules := html("User-agent: *\nDisallow: /private")
	dst := serve(t, site{"/robots.txt": rules, "/private": private, "/public": html(strings.Repeat("Northwind ", 30))})
	unread := serve(t, site{"/robots.txt": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }, "/private": private})
	src := serve(t, site{
		"/robots.txt": rules, "/private": private,
		"/same":    http.RedirectHandler("/private", 302).ServeHTTP,
		"/other":   http.RedirectHandler(dst.URL+"/private", 302).ServeHTTP,
		"/allowed": http.RedirectHandler(dst.URL+"/public", 302).ServeHTTP,
		"/unread":  http.RedirectHandler(unread.URL+"/private", 302).ServeHTTP,
	})
	e.cite(t, src.URL+"/same", src.URL+"/other", src.URL+"/allowed", src.URL+"/unread")
	if _, err := e.service(sources.Options{}).Run(ctx); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{"/same": "disallowed", "/other": "disallowed", "/allowed": "ok", "/unread": "failed"} {
		if p := e.page(t, src.URL+path); p.status != want {
			t.Errorf("%s = %+v, want %s", path, p, want)
		}
	}
	if hits.Load() != 0 || len(e.treg.Calls()) != 0 {
		t.Fatalf("got %d blocked requests and %d Treg calls, want none", hits.Load(), len(e.treg.Calls()))
	}
}

func TestRoundStopsWhenRobotsUsesRemainingTime(t *testing.T) {
	e := setup(t)
	var requests atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/robots.txt" {
			t.Errorf("started %s after the deadline", r.URL.Path)
		}
		http.Redirect(w, r, "/robots-next", http.StatusFound)
	})
	a, b := httptest.NewServer(handler), httptest.NewServer(handler)
	t.Cleanup(a.Close)
	t.Cleanup(b.Close)
	e.cite(t, a.URL+"/a", b.URL+"/b")
	svc := sources.New(e.db, e.config, sources.Options{
		AllowPrivate: true, Hosts: 1, RoundTime: time.Second,
		Now: func() time.Time { return e.now.Add(time.Duration(requests.Load()) * time.Second) },
	})
	if n, err := svc.Run(ctx); err != nil || n != 0 || requests.Load() != 1 {
		t.Fatalf("Run = %d, %v, requests = %d, want only the first robots request", n, err, requests.Load())
	}
}

func TestPublicClientRedirectLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.Redirect(w, r, r.URL.Path[:len(r.URL.Path)-1], http.StatusFound)
		}
	}))
	t.Cleanup(srv.Close)
	client := sources.PublicClient(true)
	resp, err := client.Get(srv.URL + "/12345")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Request.URL.Path != "/" {
		t.Fatalf("fifth redirect stopped at %s", resp.Request.URL)
	}
	if resp, err := client.Get(srv.URL + "/123456"); err == nil {
		resp.Body.Close()
		t.Fatal("followed a sixth redirect")
	} else if !strings.Contains(err.Error(), "more than 5 redirects") {
		t.Fatal(err)
	}
}

func TestPrivateAddressesRefusedByDefault(t *testing.T) {
	e := setup(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, "Northwind")
	}))
	t.Cleanup(srv.Close)
	e.cite(t, srv.URL+"/page", strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)+"/page")

	strict := sources.New(e.db, e.config, sources.Options{Now: func() time.Time { return e.now }})
	if _, err := strict.Run(ctx); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{srv.URL + "/page", strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/page"} {
		if p := e.page(t, u); p.status != "refused" || !strings.Contains(p.err, "private, loopback") {
			t.Errorf("%s = %+v, want refused by the address guard", u, p)
		}
	}
	if hits.Load() != 0 {
		t.Errorf("the loopback site was hit %d times, want none", hits.Load())
	}
}

func TestOneRequestAtATimePerHost(t *testing.T) {
	e := setup(t)
	type counter struct{ now, peak atomic.Int32 }
	var global counter
	var urls []string
	var sites []*counter
	for range 3 {
		c := &counter{}
		sites = append(sites, c)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, k := range []*counter{c, &global} {
				n := k.now.Add(1)
				for p := k.peak.Load(); n > p && !k.peak.CompareAndSwap(p, n); p = k.peak.Load() {
				}
			}
			time.Sleep(40 * time.Millisecond)
			c.now.Add(-1)
			global.now.Add(-1)
			if r.URL.Path == "/robots.txt" {
				http.NotFound(w, r)
				return
			}
			html(`<p>Contoso</p>`)(w, r)
		}))
		t.Cleanup(srv.Close)
		for i := range 4 {
			urls = append(urls, fmt.Sprintf("%s/p%d", srv.URL, i))
		}
	}
	e.cite(t, urls...)
	n, err := e.service(sources.Options{Hosts: 2}).Run(ctx)
	if err != nil || n != 12 {
		t.Fatalf("Run = %d, %v; want 12", n, err)
	}
	for i, c := range sites {
		if c.peak.Load() != 1 {
			t.Errorf("site %d saw %d requests at once, want 1", i, c.peak.Load())
		}
	}
	if p := global.peak.Load(); p > 2 {
		t.Errorf("%d requests at once across sites, want at most Hosts = 2", p)
	}
}

// A site cited many times must not hold up every other one: each host gets a
// page read before any gets a second, and new pages come before refreshes.
func TestHostsTakeTurns(t *testing.T) {
	e := setup(t)
	pages := site{}
	for i := range 6 {
		pages[fmt.Sprintf("/%d", i)] = html(article("Contoso"))
	}
	var hosts []string
	for range 3 {
		hosts = append(hosts, strings.Replace(serve(t, pages).URL, "127.0.0.1", "localhost", 1))
	}
	// The host whose URLs sort first is the one with many pages, cited in
	// either case.
	slices.Sort(hosts)
	for i := range 6 {
		host := hosts[0]
		if i%2 == 1 {
			host = strings.Replace(host, "localhost", "LOCALHOST", 1)
		}
		e.cite(t, fmt.Sprintf("%s/%d", host, i))
	}
	e.cite(t, hosts[1]+"/0", hosts[2]+"/0")
	svc := e.service(sources.Options{PerRound: 3})
	if n, err := svc.Run(ctx); err != nil || n != 3 {
		t.Fatalf("Run = %d, %v; want 3", n, err)
	}
	for i, host := range hosts {
		if n := e.count(t, `SELECT count(*) FROM source_page WHERE lower(url) LIKE '`+host+`/%'`); n != 1 {
			t.Errorf("host %d had %d pages read in the first round, want 1 each", i, n)
		}
	}
	// Everything read so far is due a refresh, and still waits for the five
	// pages never read.
	e.now = e.now.Add(8 * 24 * time.Hour)
	for range 2 {
		if _, err := svc.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM source_page`); n != 8 {
		t.Errorf("%d pages read after three rounds of 3, want all 8 before any is read again", n)
	}
}

// One site is asked one thing at a time, with a pause between two pages, also
// when answers cite it over http and https and in different case.
func TestOneSiteIsPacedAsOneHoweverItIsSpelled(t *testing.T) {
	const delay = 60 * time.Millisecond
	e := setup(t)
	var mu sync.Mutex
	var now, peak int
	var pageEnd time.Time
	var gaps []time.Duration
	robots := map[string]int{}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		mu.Lock()
		now++
		peak = max(peak, now)
		if !pageEnd.IsZero() {
			gaps = append(gaps, time.Since(pageEnd))
			pageEnd = time.Time{}
		}
		if r.URL.Path == "/robots.txt" {
			robots[scheme]++
		}
		mu.Unlock()
		time.Sleep(10 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		now--
		if r.URL.Path == "/robots.txt" {
			if scheme == "https" {
				fmt.Fprint(w, "User-agent: *\nDisallow: /private")
				return
			}
			http.NotFound(w, r)
			return
		}
		pageEnd = time.Now()
		html(article("Contoso"))(w, r)
	})
	plain, secure := httptest.NewServer(h), httptest.NewTLSServer(h)
	t.Cleanup(plain.Close)
	t.Cleanup(secure.Close)
	svc := sources.New(e.db, e.config, sources.Options{Hosts: 8, HostDelay: delay, Now: func() time.Time { return e.now }})
	sources.ReachAt(svc, "site.example", strings.TrimPrefix(plain.URL, "http://"))
	sources.ReachTLSAt(svc, "site.example", strings.TrimPrefix(secure.URL, "https://"))
	e.cite(t, "http://site.example/a", "http://site.example/private", "https://site.example/b", "https://Site.Example/c", "https://site.example/private")
	if n, err := svc.Run(ctx); err != nil || n != 5 {
		t.Fatalf("Run = %d, %v; want 5", n, err)
	}
	if peak != 1 {
		t.Errorf("the site saw %d requests at once, want 1", peak)
	}
	if len(gaps) == 0 {
		t.Error("no request followed a page, want the pauses measured")
	}
	for _, g := range gaps {
		if g < delay {
			t.Errorf("a request came %v after a page, want at least %v", g, delay)
		}
	}
	if robots["http"] != 1 || robots["https"] != 1 {
		t.Errorf("robots.txt reads = %v, want one for each scheme", robots)
	}
	if p := e.page(t, "http://site.example/private"); p.status != "ok" {
		t.Errorf("the http page = %+v, want it read: only https disallows it", p)
	}
	if p := e.page(t, "https://site.example/private"); p.status != "disallowed" {
		t.Errorf("the https page = %+v, want its own robots.txt followed", p)
	}
}

// A site that is down for a moment must not lose its pages for a week. Its
// robots.txt is asked for once a round, however many pages wait on it.
func TestPagesWaitHoursNotDaysForAnUnreadableRobots(t *testing.T) {
	e := setup(t)
	var down atomic.Bool
	var asked atomic.Int32
	down.Store(true)
	srv := serve(t, site{
		"/robots.txt": func(w http.ResponseWriter, r *http.Request) {
			asked.Add(1)
			if down.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			http.NotFound(w, r)
		},
		"/a": html(article("Contoso")), "/b": html(article("Contoso")), "/c": html(article("Contoso")),
	})
	e.cite(t, srv.URL+"/a", srv.URL+"/b", srv.URL+"/c", srv.URL+"/gone")
	// Marking pages asks the site for nothing, so it must not pause for it.
	short, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if n, err := e.service(sources.Options{HostDelay: time.Hour}).Run(short); err != nil || n != 4 || asked.Load() != 1 {
		t.Fatalf("Run = %d, %v after %d robots.txt requests; want 4 pages after 1", n, err, asked.Load())
	}
	if p := e.page(t, srv.URL+"/a"); p.status != "failed" || !strings.HasPrefix(p.err, "robots.txt could not be read: ") {
		t.Errorf("page = %+v, want why it was not read", p)
	}
	svc := e.service(sources.Options{})
	e.now = e.now.Add(5 * time.Hour)
	if n, err := svc.Run(ctx); err != nil || n != 0 {
		t.Fatalf("5 hours later = %d, %v; want nothing due yet", n, err)
	}
	down.Store(false)
	e.now = e.now.Add(2 * time.Hour)
	if n, err := svc.Run(ctx); err != nil || n != 4 {
		t.Fatalf("7 hours later = %d, %v; want the pages tried again", n, err)
	}
	if p := e.page(t, srv.URL+"/a"); p.status != "ok" || p.err != "" {
		t.Errorf("page = %+v, want it read once the site is back", p)
	}
	e.now = e.now.Add(24 * time.Hour)
	if n, err := svc.Run(ctx); err != nil || n != 0 {
		t.Errorf("a day later = %d, %v; want nothing: read pages and the site's own 404 wait their week", n, err)
	}
	if n := len(e.treg.Calls()); n != 1 {
		t.Errorf("%d Treg calls, want only the one for the 404", n)
	}
}

func TestRefetchIsIdempotent(t *testing.T) {
	e := setup(t)
	body := `<p>Contoso</p>`
	var mu sync.Mutex
	var hits int
	srv := serve(t, site{"/p": func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		hits++
		html(body)(w, r)
	}})
	e.cite(t, srv.URL+"/p")
	e.cite(t, srv.URL+"/p")
	svc := e.service(sources.Options{RefetchAfter: 7 * 24 * time.Hour})

	if n, err := svc.Run(ctx); err != nil || n != 1 {
		t.Fatalf("first round = %d, %v; want the URL cited twice fetched once", n, err)
	}
	first := e.page(t, srv.URL+"/p")
	e.now = e.now.Add(6 * 24 * time.Hour)
	if n, err := svc.Run(ctx); err != nil || n != 0 {
		t.Fatalf("second round = %d, %v; want nothing due", n, err)
	}
	if jobs := e.count(t, `SELECT count(*) FROM job_run WHERE job = 'source_fetch'`); jobs != 1 {
		t.Errorf("source_fetch jobs = %d, want 1: a round with nothing due logs nothing", jobs)
	}

	mu.Lock()
	body = `<p>Contoso and Northwind</p>`
	mu.Unlock()
	e.now = e.now.Add(2 * 24 * time.Hour)
	if n, err := svc.Run(ctx); err != nil || n != 1 {
		t.Fatalf("refresh round = %d, %v; want the stale page fetched again", n, err)
	}
	again := e.page(t, srv.URL+"/p")
	if !again.fetched.After(first.fetched) || again.self == nil || !*again.self || *again.hash == *first.hash {
		t.Errorf("after refresh = %+v, before %+v; want a later fetch that now finds you, with a new hash", again, first)
	}
	if rows := e.count(t, `SELECT count(*) FROM source_page`); rows != 1 || hits != 2 {
		t.Errorf("source_page rows = %d, page hits = %d; want one row and two fetches", rows, hits)
	}
}

// Go can spell a parsed URL another way than the answer cited it. Stored
// under that other spelling, the page would stay due and be fetched, and
// perhaps paid for, on every tick.
func TestAPageIsFetchedOnceHoweverItsURLIsSpelled(t *testing.T) {
	e := setup(t)
	srv := serve(t, site{"/wiki/Größe": html(article("Contoso"))})
	e.cite(t, srv.URL+"/wiki/Größe", srv.URL+"/wiki/Gr%C3%B6%C3%9Fe#")
	svc := e.service(sources.Options{})
	for round, want := range []int{2, 0} {
		if n, err := svc.Run(ctx); err != nil || n != want {
			t.Fatalf("round %d = %d, %v; want %d pages fetched", round+1, n, err, want)
		}
	}
	if p := e.page(t, srv.URL+"/wiki/Größe"); p.status != "ok" || !slices.Equal(p.brands, []string{"Contoso"}) {
		t.Errorf("page = %+v, want it read under the URL answers cite", p)
	}
}

func TestInterruptedRoundIsClosed(t *testing.T) {
	e := setup(t)
	var id int64
	if err := e.db.QueryRow(ctx, `INSERT INTO job_run (job, trigger, status) VALUES ('source_fetch', 'scheduled', 'running') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.service(sources.Options{}).Run(ctx); err != nil {
		t.Fatal(err)
	}
	var failed bool
	if err := e.db.QueryRow(ctx, `SELECT status = 'failed' AND finished_at IS NOT NULL AND error IS NOT NULL FROM job_run WHERE id = $1`, id).Scan(&failed); err != nil || !failed {
		t.Errorf("interrupted round %d should have a recorded failure, got %v, %v", id, failed, err)
	}
}

// Every entity's jobs share the few lock connections. A round that
// cannot get one soon skips this tick, as when another process holds the
// lock, rather than holding up the scheduler until one frees.
func TestARoundSkipsWhenEveryLockConnectionIsBusy(t *testing.T) {
	e := setup(t)
	srv := serve(t, site{"/p": html(`<p>Contoso</p>`)})
	e.cite(t, srv.URL+"/p")
	cfg := e.db.Config().Copy()
	cfg.MaxConns = 1
	locks, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(locks.Close)
	held, err := locks.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	release := sync.OnceFunc(held.Release)
	t.Cleanup(release)
	svc := sources.New(db.Lanes{Web: e.db, Jobs: e.db, Locks: locks}, e.config,
		sources.Options{AllowPrivate: true, HostDelay: time.Nanosecond, Now: func() time.Time { return e.now }})

	short, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if n, err := svc.Run(short); err != nil || n != 0 {
		t.Fatalf("a round while every lock connection is held = %d, %v; want it skipped", n, err)
	}
	if n := e.count(t, `SELECT count(*) FROM job_run WHERE job = 'source_fetch'`); n != 0 {
		t.Fatalf("%d source_fetch jobs logged by a skipped round, want none", n)
	}
	release()
	if n, err := svc.Run(ctx); err != nil || n != 1 {
		t.Fatalf("the next round once a lock connection is free = %d, %v; want the page fetched", n, err)
	}
}
