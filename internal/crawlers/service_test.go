package crawlers_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/auth"
	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/crawlers"
	"github.com/unkeyed/byname/internal/testdb"
)

var now = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

type env struct {
	t   *testing.T
	ctx context.Context
	db  *pgxpool.Pool
	svc *crawlers.Service
	at  time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, ctx: context.Background(), db: testdb.New(t), at: now}
	if _, err := e.db.Exec(e.ctx, `UPDATE entity SET slug = 'northwind' WHERE schema_name = current_schema()`); err != nil {
		t.Fatal(err)
	}
	e.svc = crawlers.New(e.db, crawlers.Options{
		PublicURL: &url.URL{Scheme: "https", Host: "byname.example.com"},
		Now:       func() time.Time { return e.at },
	})
	return e
}

func (e *env) token() string {
	e.t.Helper()
	tok, err := e.svc.RotateToken(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	return tok.Token
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (e *env) ingest(token string, body []byte, encoding string) crawlers.Received {
	e.t.Helper()
	r, err := e.svc.Ingest(e.ctx, token, bytes.NewReader(body), encoding)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

type row struct {
	At              time.Time
	Crawler, Host   string
	Path, IP, Agent string
	Status          int
}

func (e *env) rows() []row {
	e.t.Helper()
	rs, err := e.db.Query(e.ctx, `SELECT at, crawler, host, path, COALESCE(host(ip), ''), user_agent, status FROM crawler_hit ORDER BY at, crawler`)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rs.Close()
	var out []row
	for rs.Next() {
		var r row
		if err := rs.Scan(&r.At, &r.Crawler, &r.Host, &r.Path, &r.IP, &r.Agent, &r.Status); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func TestRenameUpdatesBothIngestURLs(t *testing.T) {
	e := newEnv(t)
	if _, err := e.db.Exec(e.ctx, `UPDATE entity SET slug = 'renamed' WHERE schema_name = current_schema()`); err != nil {
		t.Fatal(err)
	}
	const want = "https://byname.example.com/e/renamed/ingest/crawlers"
	tok, err := e.svc.RotateToken(e.ctx)
	if err != nil || tok.URL != want+"?token="+tok.Token {
		t.Fatalf("rotation after rename: %q, %v", tok.URL, err)
	}
	s, err := e.svc.Summary(e.ctx, 7)
	if err != nil || s.Status.IngestURL != want {
		t.Fatalf("summary after rename: %q, %v", s.Status.IngestURL, err)
	}
}

func TestTokenURLIsUnderTheEntity(t *testing.T) {
	e := newEnv(t)
	tok, err := e.svc.RotateToken(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tok.Token, "byn_crawl_") || tok.URL != "https://byname.example.com/e/northwind/ingest/crawlers?token="+tok.Token || tok.Hint != tok.Token[len(tok.Token)-4:] {
		t.Fatalf("token = %+v", tok)
	}
	var hash []byte
	if err := e.db.QueryRow(e.ctx, `SELECT crawler_token_hash FROM instance_settings`).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256([]byte(tok.Token))
	if !bytes.Equal(hash, want[:]) {
		t.Fatalf("stored %x; want only the SHA-256 of the token", hash)
	}
}

func TestIngestTwiceConvergesToTheSameRows(t *testing.T) {
	e := newEnv(t)
	tok := e.token()
	body := fixture(t, "combined.log")
	first := e.ingest(tok, body, "")
	want := e.rows()
	if first != (crawlers.Received{Lines: 6, Crawlers: 3, New: 3}) || len(want) != 3 {
		t.Fatalf("first ingest = %+v, %d rows; want 6 lines, 3 crawler hits, all new", first, len(want))
	}
	again := e.ingest(tok, body, "")
	if again != (crawlers.Received{Lines: 6, Crawlers: 3, New: 0}) {
		t.Fatalf("resend = %+v; want the same 3 hits, none new", again)
	}
	got := e.rows()
	if len(got) != len(want) {
		t.Fatalf("rows after resend = %d, want %d", len(got), len(want))
	}
	for i := range got {
		if !got[i].At.Equal(want[i].At) || got[i].Crawler != want[i].Crawler || got[i].Path != want[i].Path || got[i].IP != want[i].IP {
			t.Fatalf("row %d changed: %+v, was %+v", i, got[i], want[i])
		}
	}
}

func TestIngestDedupesHitsWithoutAnAddress(t *testing.T) {
	e := newEnv(t)
	tok := e.token()
	body := []byte(`[{"timestamp":"2026-12-06T10:00:00Z","path":"/a","user_agent":"GPTBot/1.1"},{"timestamp":"2026-12-06T10:00:00Z","path":"/a","user_agent":"GPTBot/1.1"}]`)
	if r := e.ingest(tok, body, ""); r.New != 1 {
		t.Fatalf("ingest = %+v; want 1 new", r)
	}
	if r := e.ingest(tok, body, ""); r.New != 0 {
		t.Fatalf("resend = %+v; want none new", r)
	}
}

type failReader struct{ t *testing.T }

func (f failReader) Read([]byte) (int, error) {
	f.t.Error("the body was read before the token was checked")
	return 0, errors.New("read")
}

func TestIngestRejectsABadTokenBeforeReadingTheBody(t *testing.T) {
	e := newEnv(t)
	check := func(name, token string) {
		t.Helper()
		_, err := e.svc.Ingest(e.ctx, token, failReader{t}, "")
		if !errors.Is(err, auth.ErrUnauthorized) {
			t.Errorf("%s: err = %v; want unauthorized", name, err)
		}
	}
	check("before any token exists", "byn_crawl_x")
	old := e.token()
	check("no token", "")
	check("another token", "byn_crawl_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
	check("token without its prefix", strings.TrimPrefix(old, "byn_crawl_"))
	e.token()
	check("the token before a rotation", old)
}

func TestIngestGzip(t *testing.T) {
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	w.Write(fixture(t, "cloudflare.ndjson"))
	w.Close()
	for _, encoding := range []string{"gzip", ""} {
		e := newEnv(t)
		r := e.ingest(e.token(), gz.Bytes(), encoding)
		if r != (crawlers.Received{Lines: 4, Crawlers: 3, New: 3}) {
			t.Errorf("Content-Encoding %q: %+v; want 4 lines, 3 hits", encoding, r)
		}
	}
	e := newEnv(t)
	if _, err := e.svc.Ingest(e.ctx, e.token(), strings.NewReader("not gzip"), "gzip"); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("a body that says gzip but is not: %v; want invalid", err)
	}
}

func TestIngestRefusesABodyOverTheLimit(t *testing.T) {
	e := newEnv(t)
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	w.Write(bytes.Repeat([]byte("x"), crawlers.MaxBody+1))
	w.Close()
	if _, err := e.svc.Ingest(e.ctx, e.token(), &gz, ""); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a body over 10 MiB once unzipped: %v; want invalid", err)
	}
}

func TestIngestStoresNothingOfABatchCutOffOnTheWay(t *testing.T) {
	e := newEnv(t)
	tok := e.token()
	body := fixture(t, "cloudflare.ndjson")
	for _, cut := range []int{0, bytes.IndexByte(body, '\n') + 1, len(body)} {
		r := io.MultiReader(bytes.NewReader(body[:cut]), iotest.ErrReader(io.ErrUnexpectedEOF))
		if _, err := e.svc.Ingest(e.ctx, tok, r, ""); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("cut off after %d bytes: %v; want invalid", cut, err)
		}
	}
	s, err := e.svc.Summary(e.ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if rows := e.rows(); len(rows) != 0 || s.Status.Lines != 0 || s.Status.LastReceivedAt != nil {
		t.Fatalf("stored %d rows, status %+v; want nothing of a cut off batch", len(rows), s.Status)
	}
	if r := e.ingest(tok, body, ""); r != (crawlers.Received{Lines: 4, Crawlers: 3, New: 3}) {
		t.Fatalf("resend = %+v; want 4 lines, 3 hits, all new", r)
	}
}

func TestIngestStoresOnlyAILinesWithoutQueryStrings(t *testing.T) {
	e := newEnv(t)
	tok := e.token()
	e.ingest(tok, fixture(t, "vercel.json"), "")
	e.ingest(tok, fixture(t, "netlify.ndjson"), "")
	e.ingest(tok, fixture(t, "cloudflare.ndjson"), "")
	rows := e.rows()
	if len(rows) != 5 {
		t.Fatalf("stored %d rows; want the 5 AI hits of 10 lines", len(rows))
	}
	for _, r := range rows {
		if _, ok := crawlers.Lookup(r.Crawler); !ok || strings.ContainsAny(r.Path, "?#") || strings.Contains(r.Agent, "Chrome/131") {
			t.Errorf("stored %+v", r)
		}
	}
	s, err := e.svc.Summary(e.ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if s.Status.Lines != 10 || s.Status.LastReceivedAt == nil || !s.Status.LastReceivedAt.Equal(now) {
		t.Fatalf("status = %+v; want 10 lines received at %s", s.Status, now)
	}
}

func TestSummary(t *testing.T) {
	e := newEnv(t)
	tok := e.token()
	at := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	body := `[
		{"timestamp":"` + at(-time.Hour) + `","url":"https://example.com/later","user_agent":"GPTBot"},
		{"timestamp":"` + at(-48*time.Hour) + `","url":"https://example.com/future","user_agent":"GPTBot"},
		{"timestamp":"` + at(time.Hour) + `","url":"https://example.com/pricing?x=1","user_agent":"ChatGPT-User/1.0","status":200},
		{"timestamp":"` + at(2*time.Hour) + `","url":"https://example.com/pricing","user_agent":"Claude-User/1.0","status":200},
		{"timestamp":"` + at(26*time.Hour) + `","url":"https://example.com/docs","user_agent":"GPTBot/1.1","status":200},
		{"timestamp":"` + at(27*time.Hour) + `","url":"https://example.com/pricing","user_agent":"ChatGPT-User/1.0","status":200},
		{"timestamp":"` + at(10*24*time.Hour) + `","url":"https://example.com/old","user_agent":"PerplexityBot/1.0","status":200},
		{"timestamp":"` + at(time.Hour) + `","url":"https://example.com/","user_agent":"Mozilla/5.0 Chrome/131","status":200}
	]`
	e.ingest(tok, []byte(body), "")

	page, err := e.svc.Hits(e.ctx, crawlers.HitFilter{})
	if err != nil || len(page.Hits) != 5 {
		t.Fatalf("past hits = %d, %v", len(page.Hits), err)
	}
	s, err := e.svc.Summary(e.ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Status.Connected || s.Status.IngestURL != "https://byname.example.com/e/northwind/ingest/crawlers" || s.Status.Hint != tok[len(tok)-4:] || s.Status.Pattern != crawlers.MatchPattern() {
		t.Errorf("status = %+v", s.Status)
	}
	if want := []crawlers.PurposeHits{{Purpose: crawlers.User, Hits: 3}, {Purpose: crawlers.Search, Previous: 1}, {Purpose: crawlers.Training, Hits: 1}}; !slices.Equal(s.Purposes, want) {
		t.Errorf("purposes = %+v; want %+v", s.Purposes, want)
	}
	if len(s.Crawlers) != 3 || s.Crawlers[0].Key != "chatgpt-user" || s.Crawlers[0].Hits != 2 || s.Crawlers[0].Pages != 1 || s.Crawlers[0].Operator != "OpenAI" ||
		!s.Crawlers[0].LastSeen.Equal(now.Add(-time.Hour)) {
		t.Errorf("crawlers = %+v; want chatgpt-user first with 2 hits on 1 page", s.Crawlers)
	}
	if len(s.Daily) != 7 || s.Daily[6] != (crawlers.Day{Date: "2026-12-06", User: 2}) || s.Daily[5] != (crawlers.Day{Date: "2026-12-05", User: 1, Training: 1}) {
		t.Errorf("daily = %+v", s.Daily)
	}
	if len(s.Pages) != 2 || s.Pages[0].Path != "/pricing" || s.Pages[0].Hits != 3 || s.Pages[0].Host != "example.com" ||
		strings.Join(s.Pages[0].Crawlers, ",") != "chatgpt-user,claude-user" {
		t.Errorf("pages = %+v", s.Pages)
	}
	if len(s.Known) != len(crawlers.Registry()) {
		t.Errorf("known = %d crawlers; want the registry", len(s.Known))
	}
	if _, err := e.svc.Summary(e.ctx, 91); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("91 days: %v; want invalid, past the retention", err)
	}
}

func TestSummaryPreviousOnly(t *testing.T) {
	e := newEnv(t)
	if _, err := e.db.Exec(e.ctx, `INSERT INTO crawler_hit (at, crawler, path, user_agent)
		VALUES ($1, 'chatgpt-user', '/old', 'ChatGPT-User')`, now.AddDate(0, 0, -2)); err != nil {
		t.Fatal(err)
	}
	before := e.db.Stat().AcquireCount()
	s, err := e.svc.Summary(e.ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.db.Stat().AcquireCount() - before; got > 2 {
		t.Errorf("summary acquired %d connections, want at most 2 for settings and totals", got)
	}
	if s.Purposes[0] != (crawlers.PurposeHits{Purpose: crawlers.User, Previous: 1}) ||
		!slices.Equal(s.Daily, []crawlers.Day{{Date: "2026-12-05"}, {Date: "2026-12-06"}}) ||
		s.Pages == nil || len(s.Pages) != 0 || s.Crawlers == nil || len(s.Crawlers) != 0 {
		t.Errorf("summary = %+v", s)
	}
}

func TestSummaryUnknownCrawlerStillCountsTowardPages(t *testing.T) {
	e := newEnv(t)
	if _, err := e.db.Exec(e.ctx, `INSERT INTO crawler_hit (at, crawler, path, user_agent)
		VALUES ($1, 'retired', '/docs', 'Retired')`, now); err != nil {
		t.Fatal(err)
	}
	s, err := e.svc.Summary(e.ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Crawlers) != 0 || len(s.Pages) != 1 || s.Pages[0].Path != "/docs" ||
		s.Pages[0].Hits != 1 || !slices.Equal(s.Pages[0].Crawlers, []string{"retired"}) {
		t.Errorf("crawlers = %+v, pages = %+v", s.Crawlers, s.Pages)
	}
}

// Clocks change at midnight in Cairo and Beirut, so a day there can start at
// 01:00.
func TestSummaryCountsLocalDaysAcrossClockChanges(t *testing.T) {
	e := newEnv(t)
	if _, err := e.db.Exec(e.ctx, `INSERT INTO crawler_hit (at, crawler, path, user_agent)
		SELECT at + shift, 'gptbot', '/', '' FROM generate_series('2026-01-01'::timestamptz, '2026-12-31', '30 minutes') at,
			unnest(ARRAY['0', '-1 microsecond']::interval[]) shift`); err != nil {
		t.Fatal(err)
	}
	for zone, short := range map[string]map[string]int{
		"UTC":                 {},
		"Europe/London":       {"2026-03-29": 23, "2026-10-25": 25},
		"America/New_York":    {"2026-03-08": 23, "2026-11-01": 25},
		"Asia/Kolkata":        {},
		"Asia/Kathmandu":      {},
		"Australia/Lord_Howe": {},
		"Africa/Cairo":        {"2026-04-24": 23},
		"Asia/Beirut":         {"2026-03-29": 23},
	} {
		if _, err := e.db.Exec(e.ctx, `UPDATE instance_settings SET time_zone = $1`, zone); err != nil {
			t.Fatal(err)
		}
		rows, err := e.db.Query(e.ctx, `SELECT to_char((at AT TIME ZONE $1)::date, 'YYYY-MM-DD') AS date, count(*) AS n FROM crawler_hit GROUP BY 1`, zone)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]int{}
		var date string
		var n int
		if _, err := pgx.ForEachRow(rows, []any{&date, &n}, func() error { want[date] = n; return nil }); err != nil {
			t.Fatal(err)
		}
		seen := 0
		for _, e.at = range []time.Time{time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC), time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)} {
			s, err := e.svc.Summary(e.ctx, 90)
			if err != nil {
				t.Fatal(err)
			}
			if len(s.Daily) != 90 {
				t.Fatalf("%s: %d days; want 90", zone, len(s.Daily))
			}
			for _, d := range s.Daily {
				if d.Date == s.Daily[len(s.Daily)-1].Date {
					var throughNow int
					if err := e.db.QueryRow(e.ctx, `SELECT count(*) FROM crawler_hit WHERE at <= $1 AND (at AT TIME ZONE $2)::date = $3::date`, e.at, zone, d.Date).Scan(&throughNow); err != nil {
						t.Fatal(err)
					}
					want[d.Date] = throughNow
				}
				if d.Training != want[d.Date] {
					t.Errorf("%s %s: %d hits; want %d", zone, d.Date, d.Training, want[d.Date])
				}
				if hours, ok := short[d.Date]; ok {
					seen++
					if d.Training != hours*4 {
						t.Errorf("%s %s: %d hits; want 4 for each of %d hours", zone, d.Date, d.Training, hours)
					}
				}
			}
		}
		if seen != len(short) {
			t.Errorf("%s: checked %d clock changes; want %d", zone, seen, len(short))
		}
	}
}

func TestSummaryOrdersTiesAndTrimsPages(t *testing.T) {
	e := newEnv(t)
	hits := func(crawler, host, path string, n int, ago time.Duration) {
		t.Helper()
		if _, err := e.db.Exec(e.ctx, `INSERT INTO crawler_hit (at, crawler, host, path, user_agent)
			SELECT $1::timestamptz - make_interval(secs => i), $2, $3, $4, '' FROM generate_series(1, $5) i`, now.Add(-ago), crawler, host, path, n); err != nil {
			t.Fatal(err)
		}
	}
	hits("gptbot", "a.test", "/top", 5, 0)
	hits("claudebot", "a.test", "/top", 5, 0)
	hits("retired-bot", "a.test", "/top", 6, 0)
	hits("claude-user", "b.test", "/tie", 5, 0)
	hits("gptbot", "a.test", "/tie", 5, 0)
	for i := range 25 {
		hits("claude-user", "a.test", fmt.Sprintf("/p-%02d", i), 1, 0)
		hits("claudebot", "a.test", fmt.Sprintf("/P%02d", i), 1, 0)
	}
	hits("ccbot", "a.test", "/top", 7, 8*24*time.Hour)
	hits("gptbot", "a.test", "/before", 3, 8*24*time.Hour)
	hits("gptbot", "a.test", "/tomorrow", 1, -24*time.Hour)

	s, err := e.svc.Summary(e.ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := e.db.Query(e.ctx, `SELECT host, path, sum(n)::int AS hits, array_agg(crawler ORDER BY n DESC, crawler) AS crawlers
		FROM (SELECT host, path, crawler, count(*) AS n FROM crawler_hit WHERE at >= '2026-11-30' AND at <= '2026-12-06 12:00Z' GROUP BY 1, 2, 3) t
		GROUP BY host, path ORDER BY 3 DESC, path, host LIMIT 20`)
	if err != nil {
		t.Fatal(err)
	}
	want, err := pgx.CollectRows(rows, pgx.RowToStructByName[crawlers.Page])
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.Pages, want) {
		t.Errorf("pages = %+v; want %+v", s.Pages, want)
	}
	if p := s.Pages[0]; p.Path != "/top" || p.Hits != 16 || p.Crawlers[0] != "retired-bot" {
		t.Errorf("first page = %+v; want /top with 16 hits, retired-bot first", p)
	}
	if s.Pages[1].Host != "a.test" || s.Pages[2].Host != "b.test" || s.Pages[1].Path != "/tie" || s.Pages[2].Path != "/tie" {
		t.Errorf("tied pages = %+v; want /tie on a.test, then b.test", s.Pages[1:3])
	}

	rows, err = e.db.Query(e.ctx, `SELECT crawler FROM crawler_hit WHERE at >= '2026-11-30' AND at <= '2026-12-06 12:00Z' AND crawler <> 'retired-bot' GROUP BY 1 ORDER BY count(*) DESC, crawler`)
	if err != nil {
		t.Fatal(err)
	}
	order, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	pages := map[string]int{}
	for _, c := range s.Crawlers {
		got = append(got, c.Key)
		pages[c.Key] = c.Pages
	}
	if !slices.Equal(got, order) {
		t.Errorf("crawlers = %v; want %v, without the unknown one or the one seen only before", got, order)
	}
	if want := map[string]int{"claude-user": 26, "claudebot": 26, "gptbot": 2}; !maps.Equal(pages, want) {
		t.Errorf("pages by crawler = %v; want %v", pages, want)
	}
	if want := []crawlers.PurposeHits{{Purpose: crawlers.User, Hits: 30}, {Purpose: crawlers.Search}, {Purpose: crawlers.Training, Hits: 40, Previous: 10}}; !slices.Equal(s.Purposes, want) {
		t.Errorf("purposes = %+v; want %+v", s.Purposes, want)
	}
	if today := s.Daily[6]; today != (crawlers.Day{Date: "2026-12-06", User: 30, Training: 40}) {
		t.Errorf("today = %+v; want the hit stamped tomorrow left out", today)
	}
}

func TestSummaryBeforeAnyToken(t *testing.T) {
	e := newEnv(t)
	s, err := e.svc.Summary(e.ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if s.Status.Connected || s.Status.Hint != "" || s.Status.Lines != 0 || s.Status.LastReceivedAt != nil || s.Days != 28 || len(s.Daily) != 28 || s.Crawlers == nil || s.Pages == nil {
		t.Fatalf("summary = %+v", s)
	}
}

func TestHitsPagesNewestFirst(t *testing.T) {
	e := newEnv(t)
	tok := e.token()
	var lines []string
	for i := range 5 {
		ua := "GPTBot/1.1"
		if i%2 == 1 {
			ua = "ClaudeBot/1.0"
		}
		lines = append(lines, `{"timestamp":"`+now.Add(-time.Duration(i)*time.Minute).Format(time.RFC3339)+`","path":"/p","user_agent":"`+ua+`","ip":"10.0.0.`+string(rune('1'+i))+`"}`)
	}
	e.ingest(tok, []byte(strings.Join(lines, "\n")), "")

	var seen []time.Time
	f := crawlers.HitFilter{Limit: 2}
	for {
		page, err := e.svc.Hits(e.ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range page.Hits {
			seen = append(seen, h.At)
		}
		if page.Next == "" {
			break
		}
		f.Before = page.Next
	}
	if len(seen) != 5 {
		t.Fatalf("paged through %d hits; want 5", len(seen))
	}
	for i := 1; i < len(seen); i++ {
		if !seen[i].Before(seen[i-1]) {
			t.Fatalf("hits not newest first: %v", seen)
		}
	}
	page, err := e.svc.Hits(e.ctx, crawlers.HitFilter{Crawler: "claudebot"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Hits) != 2 || page.Hits[0].Crawler != "claudebot" || page.Hits[0].IP != "10.0.0.2" {
		t.Fatalf("claudebot hits = %+v", page.Hits)
	}
	if _, err := e.svc.Hits(e.ctx, crawlers.HitFilter{Crawler: "nobot"}); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("unknown crawler: %v; want invalid", err)
	}
	if _, err := e.svc.Hits(e.ctx, crawlers.HitFilter{Before: "yesterday"}); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("bad cursor: %v; want invalid", err)
	}
}

func TestPruneDeletesHitsPastRetention(t *testing.T) {
	e := newEnv(t)
	tok := e.token()
	e.ingest(tok, []byte(`{"timestamp":"`+now.Add(-91*24*time.Hour).Format(time.RFC3339)+`","path":"/old","user_agent":"GPTBot"}
{"timestamp":"`+now.Add(-89*24*time.Hour).Format(time.RFC3339)+`","path":"/kept","user_agent":"GPTBot"}`), "")
	n, err := e.svc.Prune(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Prune(e.ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.ingest(tok, []byte(`{"timestamp":"`+now.Add(-91*24*time.Hour).Format(time.RFC3339)+`","path":"/old","user_agent":"GPTBot"}`), ""); got.New != 0 {
		t.Fatal("expired request was counted again")
	}
	s, err := e.svc.Summary(e.ctx, 90)
	if err != nil || s.Purposes[2] != (crawlers.PurposeHits{Purpose: crawlers.Training, Hits: 1, Previous: 1}) {
		t.Fatalf("after pruning: %+v, %v", s.Purposes, err)
	}
	if rows := e.rows(); n != 1 || len(rows) != 1 || rows[0].Path != "/kept" {
		t.Fatalf("pruned %d, left %+v; want /old gone and /kept kept", n, rows)
	}
}
