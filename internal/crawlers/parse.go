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
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Hit struct {
	At      time.Time `json:"at"`
	Crawler string    `json:"crawler"`
	Host    string    `json:"host"`
	// Path never carries the query string, which can hold tokens or
	// personal data.
	Path      string `json:"path"`
	Status    int    `json:"status"`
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
//
// It holds the hits and about one record at a time, not the body, and
// fully decodes only records that may name a crawler. It always reads to
// the end, and an error is r's own.
func Parse(r io.Reader, now time.Time) (hits []Hit, lines int, err error) {
	br := bufio.NewReaderSize(r, bufferSize)
	for {
		c, _, err := br.ReadRune()
		if errors.Is(err, io.EOF) {
			return nil, 0, nil
		}
		if err != nil {
			return nil, 0, err
		}
		if !unicode.IsSpace(c) {
			break
		}
	}
	if err := br.UnreadRune(); err != nil {
		return nil, 0, err
	}
	start, err := br.Peek(1)
	if err != nil {
		return nil, 0, err
	}
	switch start[0] {
	case '[':
		return parseJSON(br, true, now)
	case '{':
		return parseNDJSON(br, now)
	}
	l := lineParser{now: now}
	if _, err := io.Copy(&l, br); err != nil {
		return nil, 0, err
	}
	l.end()
	return l.hits, l.lines, nil
}

// bufferSize is what is read at a time, and the longest line parseNDJSON
// takes.
const bufferSize = 64 << 10

// parseNDJSON reads a body while each line is exactly one object, which
// counts the same read as lines or as JSON. From the first line that is
// not, parseJSON has to find out which of the two the body is.
func parseNDJSON(br *bufio.Reader, now time.Time) (hits []Hit, lines int, err error) {
	var f filter
	var d recordDecoder
	for {
		line, err := br.ReadSlice('\n')
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
			return nil, 0, err
		}
		last := errors.Is(err, io.EOF)
		record := bytes.Trim(line, " \t\r\n")
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
		case len(record) == 0:
			if last {
				return hits, lines, nil
			}
			continue
		case record[0] != '{':
		case f.mayName(record):
			if v, rest, err := d.decode(record); err == nil && rest == 0 {
				lines++
				if h, ok := fromRecord(v, now); ok {
					hits = append(hits, h)
				}
				continue
			}
		case json.Valid(record):
			lines++
			continue
		}
		more, n, err := parseJSON(io.MultiReader(bytes.NewReader(bytes.Clone(line)), br), false, now)
		return append(hits, more...), lines + n, err
	}
}

// parseJSON reads a JSON array, or JSON values one after another. JSON
// that turns out to be broken, even at its very end, counts as lines
// instead, so it reads the body both ways until it knows.
func parseJSON(r io.Reader, array bool, now time.Time) (hits []Hit, lines int, err error) {
	l := lineParser{now: now, hold: true}
	hits, lines, ok := records(io.TeeReader(r, &l), array, now)
	if ok {
		if _, err := io.Copy(io.Discard, r); err != nil {
			return nil, 0, err
		}
		return hits, lines, nil
	}
	l.release()
	if _, err := io.Copy(&l, r); err != nil {
		return nil, 0, err
	}
	l.end()
	return l.hits, l.lines, nil
}

// records reads the elements of an array, ignoring what follows it, or
// JSON values up to the end. It is not ok when the JSON is broken.
func records(r io.Reader, array bool, now time.Time) (hits []Hit, lines int, ok bool) {
	d := json.NewDecoder(r)
	d.UseNumber()
	if array {
		if _, err := d.Token(); err != nil {
			return nil, 0, false
		}
	}
	var f filter
	var one recordDecoder
	var raw json.RawMessage
	hit := false
	for !array || d.More() {
		// In a log already filtered to AI crawlers a hit follows a hit, and
		// looking before decoding costs more than it saves.
		var v any
		var err error
		if hit {
			err = d.Decode(&v)
		} else {
			raw = raw[:0]
			err = d.Decode(&raw)
		}
		if err != nil {
			// Space that JSON does not know, such as U+00A0, may end a body.
			ok := !array && (errors.Is(err, io.EOF) || onlySpace(io.MultiReader(d.Buffered(), r)))
			return hits, lines, ok
		}
		lines++
		if !hit {
			if !f.mayName(raw) {
				continue
			}
			if v, _, err = one.decode(raw); err != nil {
				return nil, 0, false
			}
		}
		var h Hit
		if h, hit = fromRecord(v, now); hit {
			hits = append(hits, h)
		}
	}
	_, err := d.Token()
	return hits, lines, err == nil
}

func onlySpace(r io.Reader) bool {
	br := bufio.NewReader(r)
	for {
		c, _, err := br.ReadRune()
		if err != nil {
			return errors.Is(err, io.EOF)
		}
		if !unicode.IsSpace(c) {
			return false
		}
	}
}

// recordDecoder decodes one record after another through one buffer.
type recordDecoder struct {
	src bytes.Reader
	d   *json.Decoder
}

// decode reads the first JSON value of b, and says how many bytes follow.
func (r *recordDecoder) decode(b []byte) (v any, rest int, err error) {
	r.src.Reset(b)
	if r.d == nil {
		r.d = json.NewDecoder(&r.src)
		r.d.UseNumber()
	}
	start := r.d.InputOffset()
	err = r.d.Decode(&v)
	rest = len(b) - int(r.d.InputOffset()-start)
	if err != nil || rest > 0 {
		r.d = nil // it still holds what it did not read
	}
	return v, rest, err
}

// lineParser reads the log lines written to it. While hold is set it only
// keeps the lines that may name a crawler, for release to parse.
type lineParser struct {
	now   time.Time
	hits  []Hit
	lines int

	hold bool
	held [][]byte

	filter filter
	record recordDecoder
	part   []byte // the start of a line still being written
	check  int    // the length of part at which to look at it again
	skip   bool   // the line has no hit, so only its end matters
}

func (l *lineParser) Write(b []byte) (int, error) {
	n := len(b)
	for {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			break
		}
		if len(l.part) == 0 && !l.skip {
			l.line(b[:i])
		} else {
			l.add(b[:i])
			l.end()
		}
		b = b[i+1:]
	}
	l.add(b)
	return n, nil
}

// add keeps the next piece of a line, unless the line is a long one that
// can no longer be a hit, such as a whole JSON array on one line.
func (l *lineParser) add(b []byte) {
	if l.skip {
		return
	}
	l.part = append(l.part, b...)
	if len(l.part) < max(l.check, bufferSize) {
		return
	}
	l.check = 2 * len(l.part)
	if t := bytes.TrimSpace(l.part); len(t) > 0 && t[0] != '{' && !mayBeAccessLog(t) {
		l.skip, l.part = true, nil
	}
}

// end is the end of the line in part.
func (l *lineParser) end() {
	if l.skip {
		l.lines++
	} else {
		l.line(l.part)
	}
	l.part, l.check, l.skip = l.part[:0], 0, false
}

func (l *lineParser) line(b []byte) {
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return
	}
	l.lines++
	switch {
	case !l.filter.mayName(b):
	case l.hold:
		l.held = append(l.held, bytes.Clone(b))
	default:
		l.parse(b)
	}
}

func (l *lineParser) parse(b []byte) {
	if b[0] == '{' {
		if v, _, err := l.record.decode(b); err == nil {
			l.keep(fromRecord(v, l.now))
			return
		}
	}
	l.keep(fromLine(string(b), l.now))
}

func (l *lineParser) keep(h Hit, ok bool) {
	if ok {
		l.hits = append(l.hits, h)
	}
}

func (l *lineParser) release() {
	for _, b := range l.held {
		l.parse(b)
	}
	l.hold, l.held = false, nil
}

// filter finds the few records worth decoding.
type filter struct{ lower []byte }

// mayName is false only when no string in b, JSON or an access log line,
// can carry a registry token as Identify reads it.
func (f *filter) mayName(b []byte) bool {
	f.lower = slices.Grow(f.lower[:0], len(b))[:len(b)]
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		f.lower[i] = c
	}
	for _, t := range lowerTokens {
		if bytes.Contains(f.lower, t) {
			return true
		}
	}
	for _, e := range disguises {
		if bytes.Contains(b, e) {
			return true
		}
	}
	return false
}

var lowerTokens = func() [][]byte {
	var t [][]byte
	for _, c := range registry {
		t = append(t, []byte(strings.ToLower(c.Token)))
	}
	return t
}()

// disguises can stand for a token's letters: a JSON escape, and the two
// characters outside ASCII whose lower case is in ASCII, k and i.
var disguises = [][]byte{[]byte(`\u`), []byte("\u212a"), []byte("\u0130")}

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

// mayBeAccessLog is false when no line that starts with b matches clf.
func mayBeAccessLog(b []byte) bool {
	for range 3 {
		i := bytes.IndexAny(b, " \t\n\f\r")
		if i < 0 {
			return true
		}
		if i == 0 || b[i] != ' ' {
			return false
		}
		b = b[i+1:]
	}
	return len(b) == 0 || b[0] == '['
}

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
