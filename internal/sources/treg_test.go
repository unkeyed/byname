package sources_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/unkeyed/byname/internal/checks/checkstest"
	"github.com/unkeyed/byname/internal/config"
	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/discovery"
	"github.com/unkeyed/byname/internal/engines"
	"github.com/unkeyed/byname/internal/engines/tregtest"
	"github.com/unkeyed/byname/internal/instance"
	"github.com/unkeyed/byname/internal/results"
	"github.com/unkeyed/byname/internal/social"
	"github.com/unkeyed/byname/internal/sources"
	"github.com/unkeyed/byname/internal/testdb"
)

// article is an HTML page with enough text to be more than a shell.
func article(text string) string {
	return "<html><body><h1>" + text + "</h1><p>" + strings.Repeat("Words about gateways. ", 20) + "</p></body></html>"
}

func answer(status int, contentType, body string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}
}

func blocked(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }

// run is one round that must succeed.
func (e *env) run(t *testing.T, o sources.Options) {
	t.Helper()
	if _, err := e.service(o).Run(ctx); err != nil {
		t.Fatal(err)
	}
}

type paidCall struct {
	status, err, id string
	cost            *float64
}

// paid is every stored read through Treg, oldest first.
func (e *env) paid(t *testing.T) []paidCall {
	t.Helper()
	rows, err := e.db.Query(ctx, `SELECT c.status, coalesce(c.error, ''), c.treg_call_id, c.cost_usd::float8 FROM source_call c
		JOIN job_run j ON j.id = c.job_run_id AND j.job = 'source_fetch' WHERE c.tool = 'treg.web.extract' ORDER BY c.id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []paidCall
	for rows.Next() {
		var c paidCall
		if err := rows.Scan(&c.status, &c.err, &c.id, &c.cost); err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	if rows.Err() != nil {
		t.Fatal(rows.Err())
	}
	return out
}

func usd(v float64) *float64 { return &v }

func is(got, want *float64) bool {
	return (got == nil) == (want == nil) && (got == nil || (*got-*want < 1e-9 && *want-*got < 1e-9))
}

func TestTregReadsWhatTheSiteDoesNotServe(t *testing.T) {
	const text = "# Gateways\n\n**Contoso** beats [the rest](https://northwind.example/Northwind)."
	for name, tc := range map[string]struct {
		page func(http.ResponseWriter, *http.Request)
		http *int
	}{
		"a blocked page":              {blocked, new(403)},
		"a page whose site is down":   {answer(503, "application/json", `{}`), new(503)},
		"a page built in the browser": {html(`<div id="root"></div><noscript>` + strings.Repeat("Turn on JavaScript. ", 20) + `</noscript>`), new(200)},
		"a page that never answers": {func(_ http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			e.treg.SetBody(engines.PageExtract.ID, tregtest.ExtractBody(map[string]any{"markdown": text}))
			srv := serve(t, site{"/p": tc.page})
			e.cite(t, srv.URL+"/p")
			e.run(t, sources.Options{Timeout: 300 * time.Millisecond})

			sum := sha256.Sum256([]byte(text))
			p := e.page(t, srv.URL+"/p")
			if p.status != "ok" || p.readBy != "treg" || p.err != "" || p.self == nil || *p.self || !slices.Equal(p.brands, []string{"Contoso"}) ||
				p.hash == nil || *p.hash != hex.EncodeToString(sum[:]) {
				t.Errorf("page = %+v; want Treg's text read, with Contoso named and you not, since only a link holds your name", p)
			}
			if (p.http == nil) != (tc.http == nil) || (p.http != nil && *p.http != *tc.http) {
				t.Errorf("http_status = %v, want the site's own", p.http)
			}
			if got := e.paid(t); len(got) != 1 || got[0].status != "ok" || !is(got[0].cost, usd(0.01)) || got[0].id == "" {
				t.Errorf("stored calls = %+v, want one for $0.01", got)
			}
			calls := e.treg.Calls()
			if len(calls) != 1 || calls[0].Tool != "treg.web.extract" || calls[0].MaxCost != "0.01" || calls[0].CacheControl != "" {
				t.Fatalf("calls = %+v, want one read with a cost ceiling and Treg's cache left on", calls)
			}
			var sent struct{ URL string }
			if err := json.Unmarshal([]byte(calls[0].Sent), &sent); err != nil || sent.URL != srv.URL+"/p" {
				t.Errorf("sent %s, want the cited URL", calls[0].Sent)
			}
			if key := regexp.MustCompile(`^byname/source/[0-9a-f]{16}/1$`); !key.MatchString(calls[0].IdempotencyKey) {
				t.Errorf("idempotency key %q", calls[0].IdempotencyKey)
			}
		})
	}
}

func TestTregIsNotAskedForAPageBynameReadOrMayNotRead(t *testing.T) {
	robots := func(status int, body string) func(http.ResponseWriter, *http.Request) {
		return answer(status, "text/plain", body)
	}
	for name, tc := range map[string]struct {
		site           site
		status, readBy string
		err            string
		brands         []string
	}{
		"a page the site serves": {site{"/p": html(article("Contoso"))}, "ok", "direct", "", []string{"Contoso"}},
		"markdown": {site{"/p": func(w http.ResponseWriter, r *http.Request) {
			if !strings.Contains(r.Header.Get("Accept"), "text/markdown") {
				w.WriteHeader(http.StatusNotAcceptable)
				return
			}
			answer(200, "text/markdown; charset=utf-8", "Use [Contoso](https://redis.example/Redis).")(w, r)
		}}, "ok", "direct", "", []string{"Contoso"}},
		"short plain text":         {site{"/p": answer(200, "text/plain", "Contoso")}, "ok", "direct", "", []string{"Contoso"}},
		"robots.txt disallows it":  {site{"/robots.txt": robots(200, "User-agent: *\nDisallow: /"), "/p": blocked}, "disallowed", "", "robots.txt", nil},
		"robots.txt is unreadable": {site{"/robots.txt": robots(500, ""), "/p": blocked}, "failed", "", "robots.txt could not be read", nil},
		"a PDF":                    {site{"/p": answer(200, "application/pdf", "%PDF Contoso")}, "failed", "", "not a web page (application/pdf)", nil},
		"an oversized page":        {site{"/p": html(strings.Repeat("Contoso ", 400))}, "failed", "", "larger than 1 KiB", nil},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			srv := serve(t, tc.site)
			e.cite(t, srv.URL+"/p")
			e.run(t, sources.Options{MaxBody: 1024})
			p := e.page(t, srv.URL+"/p")
			if p.status != tc.status || p.readBy != tc.readBy || !strings.HasPrefix(p.err, tc.err) || (tc.err == "") != (p.err == "") || !slices.Equal(p.brands, tc.brands) {
				t.Errorf("page = %+v, want %s read by %q with error %q and brands %v", p, tc.status, tc.readBy, tc.err, tc.brands)
			}
			if n := len(e.treg.Calls()); n != 0 {
				t.Errorf("%d Treg calls, want none", n)
			}
		})
	}
}

// A public page must not make Byname, or Treg for it, open a private
// address by redirecting to one.
func TestARedirectToAPrivateAddressIsNotReadThroughTreg(t *testing.T) {
	e := setup(t)
	hits := 0
	private := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	t.Cleanup(private.Close)
	public := serve(t, site{"/p": func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, private.URL+"/admin", http.StatusFound)
	}})
	svc := sources.New(e.db, e.config, sources.Options{Now: func() time.Time { return e.now }})
	sources.ReachAt(svc, "site.example", strings.TrimPrefix(public.URL, "http://"))
	e.cite(t, "http://site.example/p")
	if _, err := svc.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if p := e.page(t, "http://site.example/p"); p.status != "refused" || !strings.Contains(p.err, "private, loopback") {
		t.Errorf("page = %+v, want refused by the address guard", p)
	}
	if n := len(e.treg.Calls()); n != 0 || hits != 0 {
		t.Errorf("%d Treg calls and %d requests to the private address, want none", n, hits)
	}
}

func TestAPageStaysUnreadWithoutATokenOrOverTheMonthlyCap(t *testing.T) {
	pages := site{"/a": blocked, "/b": blocked}
	t.Run("no token", func(t *testing.T) {
		e := setup(t)
		for surface := range checkstest.Pairs {
			if _, err := e.config.PutSurface(ctx, surface, config.SurfaceInput{}); err != nil {
				t.Fatal(err)
			}
		}
		if err := e.config.DeleteCredential(ctx, "treg"); err != nil {
			t.Fatal(err)
		}
		srv := serve(t, pages)
		e.cite(t, srv.URL+"/a")
		e.run(t, sources.Options{})
		if p := e.page(t, srv.URL+"/a"); p.status != "failed" || p.err != "HTTP 403" || len(e.treg.Calls()) != 0 {
			t.Errorf("page = %+v after %d Treg calls, want the site's 403 and none", p, len(e.treg.Calls()))
		}
	})
	t.Run("cap reached by the first page", func(t *testing.T) {
		e := setup(t)
		s := checkstest.Settings()
		s.SpendCapMonthUSD = usd(0.01)
		if _, err := e.config.PutSettings(ctx, s); err != nil {
			t.Fatal(err)
		}
		srv := serve(t, pages)
		e.cite(t, srv.URL+"/a", srv.URL+"/b")
		e.run(t, sources.Options{})
		if p := e.page(t, srv.URL+"/b"); p.status != "failed" || p.err != "HTTP 403" || len(e.treg.Calls()) != 1 {
			t.Errorf("the second page = %+v after %d Treg calls, want the site's 403 and only the first page's call", p, len(e.treg.Calls()))
		}
	})
}

// More hosts at once must not mean more money at risk: a call counts toward
// the cap only once it is stored, so the calls under way when the cap is
// reached are what a round can overspend.
func TestTheMonthlyCapHoldsHoweverManyHostsAreFetchedAtOnce(t *testing.T) {
	const pages, underWay = 24, 4
	e := setup(t)
	s := checkstest.Settings()
	s.SpendCapMonthUSD = usd(0.05)
	if _, err := e.config.PutSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	e.treg.SetBody(engines.PageExtract.ID, tregtest.ExtractBody("Contoso"))
	var now, peak atomic.Int32
	e.treg.Before(func(tregtest.Call) *tregtest.Refusal {
		n := now.Add(1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		time.Sleep(30 * time.Millisecond)
		now.Add(-1)
		return nil
	})
	var urls []string
	for range pages {
		urls = append(urls, serve(t, site{"/p": blocked}).URL+"/p")
	}
	e.cite(t, urls...)
	if n, err := e.service(sources.Options{Hosts: pages}).Run(ctx); err != nil || n != pages {
		t.Fatalf("Run = %d, %v; want %d", n, err, pages)
	}
	if n := peak.Load(); n > underWay {
		t.Errorf("%d reads through Treg at once, want at most %d", n, underWay)
	}
	calls := len(e.treg.Calls())
	if calls < 5 || calls > 5+underWay-1 {
		t.Errorf("%d Treg calls, want the 5 the cap pays for and at most the %d under way with the last", calls, underWay-1)
	}
	if n := e.count(t, `SELECT count(*) FROM source_page WHERE error = 'HTTP 403'`); n != pages-calls {
		t.Errorf("%d pages kept the site's own answer, want the %d not paid for", n, pages-calls)
	}
}

// Pages waiting for their turn to be read through Treg do not hold a round
// open past its time. They stay due, unpaid, for the next one.
func TestAPageWithNoTurnAtTregWaitsForTheNextRound(t *testing.T) {
	e := setup(t)
	e.treg.SetBody(engines.PageExtract.ID, tregtest.ExtractBody("Contoso"))
	e.treg.Before(func(tregtest.Call) *tregtest.Refusal { time.Sleep(time.Second); return nil })
	var urls []string
	for range 6 {
		urls = append(urls, serve(t, site{"/p": blocked}).URL+"/p")
	}
	e.cite(t, urls...)
	svc := e.service(sources.Options{Hosts: 6, RoundTime: 300 * time.Millisecond})
	for round, want := range []int{4, 2} {
		if n, err := svc.Run(ctx); err != nil || n != want {
			t.Fatalf("round %d = %d, %v; want %d", round+1, n, err, want)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM source_page WHERE read_by = 'treg'`); n != 6 || len(e.paid(t)) != 6 || len(e.treg.Calls()) != 6 {
		t.Errorf("%d pages read for %d stored and %d made calls, want 6 of each", n, len(e.paid(t)), len(e.treg.Calls()))
	}
}

// A page Treg cannot read either costs what Treg charged for trying and
// leaves what the site said.
func TestAFailedReadThroughTregLeavesTheSitesOwnAnswer(t *testing.T) {
	e := setup(t)
	srv := serve(t, site{"/blocked": blocked, "/thin": html(`<p>Contoso</p>`)})
	e.cite(t, srv.URL+"/blocked", srv.URL+"/thin")
	e.run(t, sources.Options{})
	if p := e.page(t, srv.URL+"/blocked"); p.status != "failed" || p.err != "HTTP 403; Treg could not read it either: no text found on the page" || p.readBy != "" || *p.http != 403 {
		t.Errorf("the blocked page = %+v, want failed with both reasons", p)
	}
	if p := e.page(t, srv.URL+"/thin"); p.status != "ok" || p.err != "" || p.readBy != "direct" || !slices.Equal(p.brands, []string{"Contoso"}) {
		t.Errorf("the thin page = %+v, want what its own site said", p)
	}
	got := e.paid(t)
	if len(got) != 2 {
		t.Fatalf("stored calls = %+v, want 2", got)
	}
	for _, c := range got {
		if c.status != "failed" || c.err != "no text found on the page" || !is(c.cost, usd(0.01)) {
			t.Errorf("stored call = %+v, want failed with its $0.01", c)
		}
	}
}

func TestARefusalAboutTheAccountStopsTheRoundsPaidReads(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
		calls  int
	}{
		{401, "invalid_token", 1}, {402, "insufficient_balance", 1}, {403, "admission_denied", 1}, {429, "org_rate_limit", 1},
		{402, "route_max_cost", 2}, {503, "upstream_busy", 2},
	} {
		t.Run(tc.code, func(t *testing.T) {
			e := setup(t)
			e.treg.Before(func(tregtest.Call) *tregtest.Refusal { return &tregtest.Refusal{Status: tc.status, Code: tc.code} })
			srv := serve(t, site{"/a": blocked, "/b": blocked, "/c": html(article("Contoso"))})
			e.cite(t, srv.URL+"/a", srv.URL+"/b", srv.URL+"/c")
			e.run(t, sources.Options{})
			got := e.paid(t)
			if len(e.treg.Calls()) != tc.calls || len(got) != tc.calls || got[0].status != "refused" || !strings.Contains(got[0].err, tc.code) || got[0].cost != nil {
				t.Errorf("%d Treg calls, stored %+v; want %d, refused with Treg's code and no cost", len(e.treg.Calls()), got, tc.calls)
			}
			if p := e.page(t, srv.URL+"/a"); p.status != "failed" || !strings.HasPrefix(p.err, "HTTP 403; Treg could not read it either: ") {
				t.Errorf("the first page = %+v, want failed with both reasons", p)
			}
			if p := e.page(t, srv.URL+"/c"); p.status != "ok" {
				t.Errorf("the last page = %+v, want the free fetches to go on", p)
			}
		})
	}
}

// Treg keeps an answer under its key for a day. A refetch wants the page as
// it is now, so it takes a new key, unless Treg made no call for the last.
func TestARefetchIsANewCall(t *testing.T) {
	e := setup(t)
	srv := serve(t, site{"/p": blocked})
	e.cite(t, srv.URL+"/p")
	refuse := func(r *tregtest.Refusal) { e.treg.Before(func(tregtest.Call) *tregtest.Refusal { return r }) }
	refuse(&tregtest.Refusal{Status: 503, Code: "upstream_busy"})
	e.run(t, sources.Options{})
	refuse(nil)
	for range 2 {
		e.now = e.now.Add(8 * 24 * time.Hour)
		e.run(t, sources.Options{})
	}
	// The first answer to the third key is one Treg no longer has.
	refuse(&tregtest.Refusal{Status: 410, Code: "idempotency_response_lost"})
	e.now = e.now.Add(8 * 24 * time.Hour)
	e.run(t, sources.Options{})
	refuse(nil)
	e.now = e.now.Add(8 * 24 * time.Hour)
	e.run(t, sources.Options{})

	var numbers []string
	for _, c := range e.treg.Calls() {
		if c.Replay {
			t.Errorf("%s was replayed, want a new read", c.IdempotencyKey)
		}
		numbers = append(numbers, c.IdempotencyKey[strings.LastIndex(c.IdempotencyKey, "/")+1:])
	}
	if want := []string{"1", "1", "2", "3", "4"}; !slices.Equal(numbers, want) {
		t.Errorf("key numbers %v, want %v: a refused call keeps its number, any other takes the next", numbers, want)
	}
}

func TestALostPageIsReplayedNotPaidTwice(t *testing.T) {
	e := setup(t)
	e.treg.SetBody(engines.PageExtract.ID, tregtest.ExtractBody("Contoso"))
	e.treg.Lose(func(c tregtest.Call) bool { return !c.Replay })
	busy := true
	e.treg.Before(func(c tregtest.Call) *tregtest.Refusal {
		if c.Replay && busy {
			busy = false
			return &tregtest.Refusal{Status: 409, Code: "idempotency_in_progress", RetryAfterS: 1}
		}
		return nil
	})
	srv := serve(t, site{"/p": blocked})
	e.cite(t, srv.URL+"/p")
	e.run(t, sources.Options{})
	if p := e.page(t, srv.URL+"/p"); p.status != "ok" || p.readBy != "treg" {
		t.Errorf("page = %+v, want Treg's answer once it came", p)
	}
	keys := map[string]bool{}
	for _, c := range e.treg.Calls() {
		keys[c.IdempotencyKey] = true
	}
	if e.treg.Answers() != 1 || len(e.treg.Calls()) != 3 || len(keys) != 1 {
		t.Errorf("%d paid of %d calls under %d keys, want 1 of 3 under one", e.treg.Answers(), len(e.treg.Calls()), len(keys))
	}
	if got := e.paid(t); len(got) != 1 || got[0].status != "ok" || !is(got[0].cost, usd(0.01)) {
		t.Errorf("stored calls = %+v, want the one that was paid", got)
	}
}

func TestReadingThroughTregGivesUpAtItsTimeout(t *testing.T) {
	e := setup(t)
	e.treg.Before(func(tregtest.Call) *tregtest.Refusal {
		return &tregtest.Refusal{Status: 409, Code: "idempotency_in_progress", RetryAfterS: 5}
	})
	srv := serve(t, site{"/a": blocked, "/b": blocked})
	e.cite(t, srv.URL+"/a", srv.URL+"/b")
	start := time.Now()
	e.run(t, sources.Options{TregTimeout: 100 * time.Millisecond})
	if took := time.Since(start); took > 4*time.Second {
		t.Errorf("the round took %v, want it to stop waiting at the timeout", took)
	}
	for _, path := range []string{"/a", "/b"} {
		if p := e.page(t, srv.URL+path); p.status != "failed" || !strings.Contains(p.err, "HTTP 403") || !strings.Contains(p.err, "idempotency_in_progress") {
			t.Errorf("%s = %+v, want the site's 403 and why Treg gave nothing", path, p)
		}
	}
}

// A process that stops in the middle of a read records nothing, so the next
// round asks with the same key and gets the answer already paid for.
func TestAReadCutOffByAStopIsReplayedNextRound(t *testing.T) {
	e := setup(t)
	e.treg.SetBody(engines.PageExtract.ID, tregtest.ExtractBody("Contoso"))
	stopping, stop := context.WithCancel(ctx)
	defer stop()
	var once sync.Once
	e.treg.Lose(func(tregtest.Call) bool {
		lost := false
		once.Do(func() { stop(); lost = true })
		return lost
	})
	srv := serve(t, site{"/p": blocked})
	e.cite(t, srv.URL+"/p")
	if _, err := e.service(sources.Options{}).Run(stopping); err == nil {
		t.Fatal("a round cut off by a stop returned no error")
	}
	if n := e.count(t, `SELECT (SELECT count(*) FROM source_call) + (SELECT count(*) FROM source_page)`); n != 0 {
		t.Fatalf("%d rows stored for a read that never finished, want none", n)
	}
	e.run(t, sources.Options{})
	if p := e.page(t, srv.URL+"/p"); p.status != "ok" || !slices.Equal(p.brands, []string{"Contoso"}) {
		t.Errorf("page after the next round = %+v, want Treg's answer", p)
	}
	if got := e.paid(t); e.treg.Answers() != 1 || len(e.treg.Calls()) != 2 || len(got) != 1 || !is(got[0].cost, usd(0.01)) {
		t.Errorf("%d paid of %d calls, stored %+v; want one paid, replayed and stored with its cost", e.treg.Answers(), len(e.treg.Calls()), got)
	}
}

// What a round paid shows wherever spending does, and a page says who read
// it.
func TestReadsThroughTregAreCountedAsSpend(t *testing.T) {
	e := setup(t)
	e.now = time.Now()
	e.treg.SetBody(engines.PageExtract.ID, tregtest.ExtractBody("Contoso"))
	srv := serve(t, site{"/a": blocked, "/b": blocked, "/c": html(article("Contoso"))})
	costs := func() instance.MonthCost {
		t.Helper()
		quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
		c, err := instance.New("test", e.db, e.config, social.New(e.db, e.config, social.Options{}), discovery.New(e.db, e.config, discovery.Options{Log: quiet})).Costs(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return c.Month
	}
	before := costs()
	e.cite(t, srv.URL+"/c")
	e.run(t, sources.Options{})
	e.cite(t, srv.URL+"/a")
	e.run(t, sources.Options{})
	e.treg.SetCost(engines.PageExtract.ID, nil)
	e.cite(t, srv.URL+"/b")
	e.run(t, sources.Options{})

	if n := e.count(t, `SELECT count(*) FROM spend WHERE source = 'sources' AND usd = 0.01 AND run_id IS NULL`); n != 1 {
		t.Errorf("%d rows in spend, want the one call that reported a cost", n)
	}
	after := costs()
	if after.SourcesUSD != 0.01 || !is(usd(after.SpentUSD), usd(before.SpentUSD+0.01)) || after.MissingCostCalls != before.MissingCostCalls+1 {
		t.Errorf("the month = %+v, before %+v; want $0.01 more on sources and one more call without a price", after, before)
	}
	res := results.New(e.db)
	jobs, err := res.Jobs(ctx, 3)
	if err != nil || len(jobs) != 3 {
		t.Fatalf("jobs = %+v, %v", jobs, err)
	}
	if jobs[0].SpendUSD != nil || !is(jobs[1].SpendUSD, usd(0.01)) || jobs[2].SpendUSD != nil {
		t.Errorf("jobs newest first spent %v, %v, %v; want null for no known cost, $0.01, and null for a round that paid for nothing", jobs[0].SpendUSD, jobs[1].SpendUSD, jobs[2].SpendUSD)
	}
	cited, err := res.Sources(ctx, nil, results.Scope{})
	if err != nil || len(cited.Pages) != 3 {
		t.Fatalf("sources = %+v, %v", cited, err)
	}
	for _, p := range cited.Pages {
		want := "treg"
		if strings.HasSuffix(p.URL, "/c") {
			want = "direct"
		}
		if p.Check == nil || p.Check.ReadBy == nil || *p.Check.ReadBy != want {
			t.Errorf("%s = %+v, want read by %s", p.URL, p.Check, want)
		}
	}
}

func TestPagesReadBeforeTheUpgradeWereReadDirectly(t *testing.T) {
	pool := testdb.Through(t, "018_samples.sql")
	if _, err := pool.Exec(ctx, `INSERT INTO source_page (url, domain, status, fetched_at, self_present) VALUES
		('https://a.example/ok', 'a.example', 'ok', now(), true), ('https://a.example/gone', 'a.example', 'failed', now(), NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var ok, gone *string
	if err := pool.QueryRow(ctx, `SELECT (SELECT read_by FROM source_page WHERE status = 'ok'), (SELECT read_by FROM source_page WHERE status = 'failed')`).Scan(&ok, &gone); err != nil {
		t.Fatal(err)
	}
	if ok == nil || *ok != "direct" || gone != nil {
		t.Errorf("read_by = %v for a page that was read and %v for one that was not, want direct and null", ok, gone)
	}
}

func TestAPageNothingCitesAnyMoreIsNotReadAgain(t *testing.T) {
	e := setup(t)
	srv := serve(t, site{"/p": blocked})
	e.cite(t, srv.URL+"/p")
	e.run(t, sources.Options{})
	if _, err := e.db.Exec(ctx, `DELETE FROM citation`); err != nil {
		t.Fatal(err)
	}
	before := len(e.treg.Calls())
	e.now = e.now.Add(8 * 24 * time.Hour)
	if n, err := e.service(sources.Options{}).Run(ctx); err != nil || n != 0 || len(e.treg.Calls()) != before {
		t.Errorf("a round after the citation went = %d, %v and %d more Treg calls; want nothing read or paid for", n, err, len(e.treg.Calls())-before)
	}
}
