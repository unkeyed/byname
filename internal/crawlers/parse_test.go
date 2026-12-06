package crawlers

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

// Each fixture is built from the field names its platform documents.
func TestParseEachPlatform(t *testing.T) {
	for _, tc := range []struct {
		file  string
		docs  string
		lines int
		want  []Hit
	}{
		{
			file: "vercel.json", docs: "https://vercel.com/docs/drains/reference/logs", lines: 3,
			want: []Hit{{
				At: time.UnixMilli(1573817250172).UTC(), Crawler: "chatgpt-user", Host: "example.com", Path: "/blog/launch", Status: 200, IP: "23.98.142.177",
				UserAgent: "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; ChatGPT-User/1.0; +https://openai.com/bot",
			}},
		},
		{
			file: "netlify.ndjson", docs: "https://docs.netlify.com/manage/monitoring/log-drains/", lines: 3,
			want: []Hit{{
				At: time.Date(2021, 8, 24, 18, 54, 34, 831e6, time.UTC), Crawler: "claudebot", Host: "example.com", Path: "/docs/setup", Status: 200, IP: "52.230.152.10",
				UserAgent: "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; ClaudeBot/1.0; +claudebot@anthropic.com)",
			}},
		},
		{
			// EdgeStartTimestamp is unixnano, unix or RFC 3339 by the job's timestamp_format.
			file: "cloudflare.ndjson", docs: "https://developers.cloudflare.com/logs/logpush/logpush-job/datasets/zone/http_requests/", lines: 4,
			want: []Hit{
				{
					At: time.Unix(1733490000, 123456000).UTC(), Crawler: "perplexitybot", Host: "www.example.com", Path: "/pricing", Status: 200, IP: "2a06:98c0:3600::103",
					UserAgent: "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; PerplexityBot/1.0; +https://perplexity.ai/perplexitybot)",
				},
				{
					At: time.Date(2024, 12, 6, 13, 0, 2, 0, time.UTC), Crawler: "gptbot", Host: "www.example.com", Path: "/robots.txt", Status: 404, IP: "192.0.2.11",
					UserAgent: "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; GPTBot/1.1; +https://openai.com/gptbot)",
				},
				{
					At: time.Unix(1733490003, 0).UTC(), Crawler: "meta-externalagent", Host: "www.example.com", Path: "/blog", Status: 200, IP: "192.0.2.12",
					UserAgent: "meta-externalagent/1.1 (+https://developers.facebook.com/docs/sharing/webmasters/crawler)",
				},
			},
		},
		{
			file: "caddy.ndjson", docs: "https://caddyserver.com/docs/logging", lines: 2,
			want: []Hit{{
				At: time.Unix(1646861401, 524102000).UTC(), Crawler: "claude-user", Host: "blog.example.com", Path: "/posts/hello", Status: 200, IP: "66.249.66.1",
				UserAgent: "Mozilla/5.0 (compatible; Claude-User/1.0; +Claude-User@anthropic.com)",
			}},
		},
		{
			// nginx's and Apache's combined format; Apache writes a quote in a
			// header as \". A Common Log Format line has no user agent.
			file: "combined.log", docs: "https://httpd.apache.org/docs/2.4/mod/mod_log_config.html", lines: 6,
			want: []Hit{
				{
					At: time.Date(2026, 12, 6, 10, 15, 32, 0, time.UTC), Crawler: "oai-searchbot", Path: "/docs/api", Status: 200, IP: "52.167.144.20",
					UserAgent: "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; OAI-SearchBot/1.0; +https://openai.com/searchbot)",
				},
				{
					At: time.Date(2026, 12, 6, 10, 16, 0, 0, time.UTC), Crawler: "applebot", Path: "/about", Status: 301, IP: "17.241.75.1",
					UserAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Safari/605.1.15 (Applebot/0.1; +http://www.apple.com/go/applebot)",
				},
				{
					At: time.Date(2026, 12, 6, 10, 16, 1, 0, time.UTC), Crawler: "amazonbot", Path: "/quote", Status: 200, IP: "198.51.100.7",
					UserAgent: `a "quoted" Amazonbot/0.1`,
				},
			},
		},
		{
			// Vector's http sink sends a JSON array of events by default; a
			// file source puts the raw line in message and the machine's
			// name in host.
			file: "vector.json", docs: "https://vector.dev/docs/reference/configuration/sources/file/", lines: 2,
			want: []Hit{{
				At: time.Date(2026, 12, 6, 10, 20, 0, 0, time.UTC), Crawler: "ccbot", Path: "/changelog", Status: 200, IP: "2600:1f28:365:80b0::1",
				UserAgent: "CCBot/2.0 (https://commoncrawl.org/faq/)",
			}},
		},
	} {
		t.Run(tc.file, func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join("testdata", tc.file))
			if err != nil {
				t.Fatal(err)
			}
			hits, lines := Parse(body, now)
			if lines != tc.lines {
				t.Errorf("lines = %d, want %d (format documented at %s)", lines, tc.lines, tc.docs)
			}
			if !slices.EqualFunc(hits, tc.want, sameHit) {
				t.Errorf("hits =\n%+v\nwant\n%+v\n(format documented at %s)", hits, tc.want, tc.docs)
			}
		})
	}
}

func sameHit(a, b Hit) bool {
	return a.At.Equal(b.At) && a.Crawler == b.Crawler && a.Host == b.Host && a.Path == b.Path && a.Status == b.Status && a.IP == b.IP && a.UserAgent == b.UserAgent
}

// The snippets send plain field names, one object or an array of them.
func TestParsePlainFields(t *testing.T) {
	body := `{"timestamp":"2026-12-06T11:00:00.250Z","url":"https://Docs.Example.com/start?token=x#top","user_agent":"Mozilla/5.0 (compatible; Claude-SearchBot/1.0)","status":"200","ip":"::ffff:10.0.0.1"}`
	hits, lines := Parse([]byte(body), now)
	want := Hit{At: time.Date(2026, 12, 6, 11, 0, 0, 250e6, time.UTC), Crawler: "claude-searchbot", Host: "docs.example.com", Path: "/start", Status: 200, IP: "10.0.0.1",
		UserAgent: "Mozilla/5.0 (compatible; Claude-SearchBot/1.0)"}
	if lines != 1 || len(hits) != 1 || !sameHit(hits[0], want) {
		t.Fatalf("Parse = %+v, %d; want %+v, 1", hits, lines, want)
	}
}

func TestParseWithoutATimeUsesNow(t *testing.T) {
	hits, _ := Parse([]byte(`[{"path":"/a","userAgent":"GPTBot/1.1"}]`), now)
	if len(hits) != 1 || !hits[0].At.Equal(now) || hits[0].Status != 0 || hits[0].IP != "" || hits[0].Host != "" {
		t.Fatalf("hits = %+v; want one at now with no status, address or host", hits)
	}
}

func TestParseNeverKeepsAQueryString(t *testing.T) {
	for _, body := range []string{
		`{"url":"/p?email=a@b.c","ua":"GPTBot"}`,
		`{"url":"https://x.com/p?email=a@b.c","ua":"GPTBot"}`,
		`1.2.3.4 - - [06/Dec/2026:10:15:32 +0000] "GET /p?email=a@b.c HTTP/1.1" 200 1 "-" "GPTBot/1.1"`,
	} {
		hits, _ := Parse([]byte(body), now)
		if len(hits) != 1 || hits[0].Path != "/p" {
			t.Errorf("Parse(%s) = %+v; want path /p", body, hits)
		}
	}
}

// A body that is not one valid JSON document is read line by line, so one
// broken record costs that record only.
func TestParseSkipsABrokenRecord(t *testing.T) {
	body := "{\"ua\":\"GPTBot\",\"path\":\"/a\"}\n{\"ua\":\"GPTBot\",\"pa\n{\"ua\":\"ClaudeBot\",\"path\":\"/b\"}\n"
	hits, lines := Parse([]byte(body), now)
	if lines != 3 || len(hits) != 2 || hits[0].Path != "/a" || hits[1].Path != "/b" {
		t.Fatalf("Parse = %+v, %d lines; want /a and /b of 3 lines", hits, lines)
	}
}

func TestParseCutsLongFields(t *testing.T) {
	ua := "GPTBot/1.1 " + strings.Repeat("é", 400)
	path := "/" + strings.Repeat("a", 3000)
	hits, _ := Parse([]byte(`{"ua":"`+ua+`","path":"`+path+`\u0000"}`), now)
	if len(hits) != 1 {
		t.Fatalf("hits = %+v", hits)
	}
	h := hits[0]
	if len(h.UserAgent) > maxUserAgent || !strings.HasPrefix(h.UserAgent, "GPTBot/1.1 é") || strings.ContainsRune(h.UserAgent, '�') {
		t.Errorf("user agent = %d bytes %q; want at most %d, cut on a character", len(h.UserAgent), h.UserAgent[:20], maxUserAgent)
	}
	if len(h.Path) != maxPath || strings.ContainsRune(h.Path, 0) {
		t.Errorf("path = %d bytes; want %d without NUL", len(h.Path), maxPath)
	}
}

func TestParseCountsLinesWithoutAI(t *testing.T) {
	hits, lines := Parse([]byte("[]"), now)
	if hits != nil || lines != 0 {
		t.Fatalf("empty array = %v, %d", hits, lines)
	}
	hits, lines = Parse([]byte("garbage\nmore garbage\n"), now)
	if hits != nil || lines != 2 {
		t.Fatalf("garbage = %v, %d; want none of 2 lines", hits, lines)
	}
}
