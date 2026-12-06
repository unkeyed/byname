package crawlers

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Hit is one request from an AI crawler.
type Hit struct {
	At time.Time `json:"at"`
	// Crawler is the registry Key.
	Crawler string `json:"crawler"`
	// Host is empty when the log format has none, as in nginx's combined
	// format.
	Host string `json:"host"`
	// Path never carries the query string, which can hold tokens or
	// personal data.
	Path string `json:"path"`
	// Status is 0 when the log does not say.
	Status int `json:"status"`
	// IP is the client address, empty when the log does not say.
	IP        string `json:"ip"`
	UserAgent string `json:"user_agent" jsonschema:"as sent, cut to 512 bytes"`
}

// Lengths a hit keeps. Path and host are part of the row's natural key,
// so they stay well under Postgres's index row limit.
const (
	maxUserAgent = 512
	maxPath      = 1024
	maxHost      = 255
)

// aliases is, for each fact a hit needs, the JSON paths to try in order:
// the field names log drains and JSON access logs use, then plain names.
// A path segment matches a key exactly, or else case-insensitively. A
// value that is an array gives its first element.
var aliases = struct {
	userAgent, url, host, status, at, ip []string
}{
	userAgent: []string{
		"proxy.userAgent",            // Vercel
		"ClientRequestUserAgent",     // Cloudflare Logpush
		"request.headers.User-Agent", // Caddy
		"user_agent", "userAgent", "http_user_agent", "ua",
	},
	url: []string{
		"proxy.path",
		"ClientRequestURI",
		"request.uri",
		"path", "url", "uri", "request_uri",
	},
	host: []string{
		"proxy.host",
		"ClientRequestHost",
		"request.host",
		"host", "hostname",
	},
	status: []string{
		"proxy.statusCode",
		"EdgeResponseStatus",
		"status", "statusCode", "status_code",
	},
	at: []string{
		"proxy.timestamp",
		"EdgeStartTimestamp",
		"ts", "timestamp", "time", "@timestamp", "date",
	},
	ip: []string{
		"proxy.clientIp",
		"ClientIP",
		"request.client_ip", "request.remote_ip",
		"client_ip", "clientIp", "ip", "remote_addr",
	},
}

// wrapped is where a shipper such as Vector or Fluent Bit puts a raw
// access log line when it sends each line as a JSON object.
var wrapped = []string{"message", "log"}

// Parse finds the AI crawler hits in a request log body, and counts every
// log line or record it saw, AI or not. The body is a JSON array of
// objects, objects one after another (NDJSON), or plain text lines in
// Combined or Common Log Format. A record with no time is dated now.
func Parse(body []byte, now time.Time) (hits []Hit, lines int) {
	keep := func(h Hit, ok bool) {
		lines++
		if ok {
			hits = append(hits, h)
		}
	}
	trimmed := bytes.TrimSpace(body)
	switch {
	case bytes.HasPrefix(trimmed, []byte("[")):
		var records []any
		if err := decoder(trimmed).Decode(&records); err == nil {
			for _, r := range records {
				keep(fromRecord(r, now))
			}
			return hits, lines
		}
	case bytes.HasPrefix(trimmed, []byte("{")):
		if records, ok := objects(trimmed); ok {
			for _, r := range records {
				keep(fromRecord(r, now))
			}
			return hits, lines
		}
	}
	// Plain text, or JSON that did not decode as a whole: one record per
	// line, each read as a JSON object if it is one.
	sc := bufio.NewScanner(bytes.NewReader(trimmed))
	sc.Buffer(make([]byte, 64*1024), len(trimmed)+1)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var r any
		if line[0] == '{' && decoder(line).Decode(&r) == nil {
			keep(fromRecord(r, now))
			continue
		}
		keep(fromLine(string(line), now))
	}
	return hits, lines
}

func decoder(b []byte) *json.Decoder {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	return d
}

// objects decodes JSON values one after another, newline-separated or
// not, and is false if any fails to decode.
func objects(b []byte) ([]any, bool) {
	d := decoder(b)
	var out []any
	for {
		var r any
		err := d.Decode(&r)
		if errors.Is(err, io.EOF) {
			return out, true
		}
		if err != nil {
			return nil, false
		}
		out = append(out, r)
	}
}

func fromRecord(r any, now time.Time) (Hit, bool) {
	obj, ok := r.(map[string]any)
	if !ok {
		return Hit{}, false
	}
	ua := str(first(obj, aliases.userAgent))
	if ua == "" {
		for _, k := range wrapped {
			if line := str(lookup(obj, k)); line != "" {
				return fromLine(line, now)
			}
		}
		return Hit{}, false
	}
	c, ok := Identify(ua)
	if !ok {
		return Hit{}, false
	}
	h := Hit{Crawler: c.Key, UserAgent: clean(ua, maxUserAgent), At: now}
	h.Host, h.Path = target(str(first(obj, aliases.url)))
	if host := str(first(obj, aliases.host)); host != "" {
		h.Host = host
	}
	h.Host = clean(strings.ToLower(h.Host), maxHost)
	h.Status = status(first(obj, aliases.status))
	h.IP = ip(str(first(obj, aliases.ip)))
	if at, ok := timestamp(first(obj, aliases.at)); ok {
		h.At = at
	}
	h.At = h.At.UTC().Truncate(time.Microsecond)
	return h, true
}

// clf is Combined Log Format (nginx's and Apache's default) and Common
// Log Format, with any quoted fields after the size in tail.
var (
	clf    = regexp.MustCompile(`^(\S+) \S+ \S+ \[([^\]]+)\] "((?:[^"\\]|\\.)*)" (\d{3}) \S+((?:\s+"(?:[^"\\]|\\.)*")*)`)
	quoted = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"`)
)

const clfTime = "02/Jan/2006:15:04:05 -0700"

// fromLine reads one access log line. Combined format's quoted fields
// after the size are the referer and then the user agent; a line with a
// single quoted field there carries just the user agent.
func fromLine(line string, now time.Time) (Hit, bool) {
	m := clf.FindStringSubmatch(line)
	if m == nil {
		return Hit{}, false
	}
	tail := quoted.FindAllStringSubmatch(m[5], -1)
	var ua string
	switch len(tail) {
	case 0:
		return Hit{}, false
	case 1:
		ua = unescape(tail[0][1])
	default:
		ua = unescape(tail[1][1])
	}
	c, ok := Identify(ua)
	if !ok {
		return Hit{}, false
	}
	h := Hit{Crawler: c.Key, UserAgent: clean(ua, maxUserAgent), IP: ip(m[1]), At: now}
	if at, err := time.Parse(clfTime, m[2]); err == nil {
		h.At = at
	}
	h.At = h.At.UTC().Truncate(time.Microsecond)
	req := strings.Fields(unescape(m[3]))
	raw := ""
	if len(req) >= 2 {
		raw = req[1]
	}
	h.Host, h.Path = target(raw)
	h.Host = clean(strings.ToLower(h.Host), maxHost)
	h.Status, _ = strconv.Atoi(m[4])
	return h, true
}

func unescape(s string) string {
	return strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(s)
}

// target splits a request target into host, when it is a full URL, and
// the path without its query string or fragment.
func target(raw string) (host, path string) {
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		if u, err := url.Parse(raw); err == nil {
			host, raw = u.Host, u.EscapedPath()
		}
	}
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i]
	}
	if raw == "" {
		raw = "/"
	}
	return host, clean(raw, maxPath)
}

// first is the value at the first of paths that obj has.
func first(obj map[string]any, paths []string) any {
	for _, p := range paths {
		if v := lookup(obj, p); v != nil {
			return v
		}
	}
	return nil
}

func lookup(obj map[string]any, path string) any {
	var v any = obj
	for seg := range strings.SplitSeq(path, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		next, ok := m[seg]
		if !ok {
			for k, val := range m {
				if strings.EqualFold(k, seg) {
					next, ok = val, true
					break
				}
			}
		}
		if !ok {
			return nil
		}
		v = next
	}
	if a, ok := v.([]any); ok {
		if len(a) == 0 {
			return nil
		}
		return a[0]
	}
	return v
}

func str(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	}
	return ""
}

func status(v any) int {
	n, err := strconv.Atoi(str(v))
	if err != nil || n < 100 || n > 599 {
		return 0
	}
	return n
}

func ip(s string) string {
	a, err := netip.ParseAddr(strings.Trim(s, "[]"))
	if err != nil {
		return ""
	}
	return a.Unmap().String()
}

// timestamp reads RFC 3339, the access log time format, or a unix time
// in seconds (with a fraction or not), milliseconds, microseconds or
// nanoseconds, told apart by size.
func timestamp(v any) (time.Time, bool) {
	s := str(v)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, clfTime} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		switch a := abs(n); {
		case a < 1e11:
			return time.Unix(n, 0), true
		case a < 1e14:
			return time.UnixMilli(n), true
		case a < 1e17:
			return time.UnixMicro(n), true
		default:
			return time.Unix(0, n), true
		}
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && !math.IsInf(f, 0) && !math.IsNaN(f) && math.Abs(f) < 1e11 {
		sec, frac := math.Modf(f)
		return time.Unix(int64(sec), int64(math.Round(frac*1e6))*1e3), true
	}
	return time.Time{}, false
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// clean makes s valid UTF-8 without NUL bytes, which Postgres text
// refuses, and cuts it to at most max bytes on a character boundary.
func clean(s string, max int) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "�"), "\x00", "")
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
