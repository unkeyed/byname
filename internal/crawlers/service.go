package crawlers

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/unkeyed/byname/internal/auth"
	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/db"
)

const (
	// MaxBody is the most a request may hold once gunzipped.
	MaxBody = 10 << 20
	// Retention is how long a hit is kept.
	Retention = retentionDays * 24 * time.Hour

	tokenPrefix   = "byn_crawl_"
	defaultDays   = 28
	retentionDays = 90
	maxLimit      = 200
)

var errToken = fmt.Errorf("%w: the ingest token is missing or wrong; an admin creates one under Search > AI crawlers", auth.ErrUnauthorized)

type Service struct {
	db     db.Pool
	ingest string
	now    func() time.Time
}

type Options struct {
	// PublicURL is this instance's address, and Slug the entity's: the
	// ingest URL is under /e/<slug>, which every entity answers on.
	PublicURL *url.URL
	Slug      string
	Now       func() time.Time
}

func New(pool db.Pool, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.PublicURL == nil {
		o.PublicURL = &url.URL{Scheme: "http", Host: "localhost:8080"}
	}
	return &Service{db: pool, ingest: o.PublicURL.Scheme + "://" + o.PublicURL.Host + "/e/" + o.Slug + "/ingest/crawlers", now: o.Now}
}

// Received is what one ingest request did.
type Received struct {
	Lines    int `json:"lines" jsonschema:"log lines or records in the body, AI or not"`
	Crawlers int `json:"crawlers" jsonschema:"of those, requests from a known AI crawler"`
	New      int `json:"new" jsonschema:"of those, requests not already stored; a resent batch adds none"`
}

// Ingest checks token, then reads a request log body of at most MaxBody,
// gunzipped when encoding is gzip or the body starts with gzip's magic
// number, and stores its AI crawler hits. Every line counts toward the
// lines received, so the page shows logs arrive before any crawler does.
func (s *Service) Ingest(ctx context.Context, token string, body io.Reader, encoding string) (Received, error) {
	if err := s.checkToken(ctx, token); err != nil {
		return Received{}, err
	}
	raw, err := readBody(body, encoding)
	if err != nil {
		return Received{}, err
	}
	hits, lines := Parse(raw, s.now())
	cols := struct {
		at                          []time.Time
		crawler, host, path, ip, ua []string
		status                      []int32
	}{}
	for _, h := range hits {
		cols.at = append(cols.at, h.At)
		cols.crawler = append(cols.crawler, h.Crawler)
		cols.host = append(cols.host, h.Host)
		cols.path = append(cols.path, h.Path)
		cols.status = append(cols.status, int32(h.Status))
		cols.ip = append(cols.ip, h.IP)
		cols.ua = append(cols.ua, h.UserAgent)
	}
	r := Received{Lines: lines, Crawlers: len(hits)}
	err = s.db.QueryRow(ctx, `WITH added AS (
			INSERT INTO crawler_hit (at, crawler, host, path, status, ip, user_agent)
			SELECT at, crawler, host, path, status::smallint, NULLIF(ip, '')::inet, ua
			FROM unnest($1::timestamptz[], $2::text[], $3::text[], $4::text[], $5::int[], $6::text[], $7::text[])
				AS t(at, crawler, host, path, status, ip, ua)
			ON CONFLICT DO NOTHING
			RETURNING 1
		), received AS (
			-- Postgres runs every data-modifying WITH, read or not.
			UPDATE instance_settings SET crawler_lines = crawler_lines + $8, crawler_last_received_at = $9
		)
		SELECT count(*) FROM added`,
		cols.at, cols.crawler, cols.host, cols.path, cols.status, cols.ip, cols.ua, lines, s.now()).Scan(&r.New)
	return r, err
}

// checkToken compares hashes in constant time, so how long it takes says
// nothing about the stored token.
func (s *Service) checkToken(ctx context.Context, token string) error {
	if !strings.HasPrefix(token, tokenPrefix) {
		return errToken
	}
	var stored []byte
	if err := s.db.QueryRow(ctx, `SELECT crawler_token_hash FROM instance_settings`).Scan(&stored); err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(token))
	if stored == nil || subtle.ConstantTimeCompare(stored, sum[:]) != 1 {
		return errToken
	}
	return nil
}

func readBody(body io.Reader, encoding string) ([]byte, error) {
	br := bufio.NewReader(body)
	var r io.Reader = br
	magic, _ := br.Peek(2)
	if strings.EqualFold(strings.TrimSpace(encoding), "gzip") || len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return nil, fmt.Errorf("%w: the body is not valid gzip: %v", core.ErrInvalid, err)
		}
		defer gz.Close()
		r = gz
	}
	raw, err := io.ReadAll(io.LimitReader(r, MaxBody+1))
	if err != nil {
		return nil, fmt.Errorf("%w: reading the body failed: %v", core.ErrInvalid, err)
	}
	if len(raw) > MaxBody {
		return nil, fmt.Errorf("%w: the body is over %d MiB once unzipped; send smaller batches", core.ErrInvalid, MaxBody>>20)
	}
	return raw, nil
}

// Token is a new ingest token, shown once.
type Token struct {
	Token string `json:"token" jsonschema:"the ingest token; Byname keeps only its hash, so this is the only time it is shown"`
	URL   string `json:"url" jsonschema:"the ingest URL with the token in its query string, for drains that take only a URL"`
	Hint  string `json:"hint" jsonschema:"the token's last 4 characters, which the page shows afterwards"`
}

// RotateToken makes a new ingest token. The previous one stops working at
// once.
func (s *Service) RotateToken(ctx context.Context) (Token, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return Token{}, err
	}
	t := Token{Token: tokenPrefix + base64.RawURLEncoding.EncodeToString(b)}
	t.Hint = t.Token[len(t.Token)-4:]
	t.URL = s.ingest + "?token=" + t.Token
	sum := sha256.Sum256([]byte(t.Token))
	if _, err := s.db.Exec(ctx, `UPDATE instance_settings SET crawler_token_hash = $1, crawler_token_hint = $2, updated_at = now()`, sum[:], t.Hint); err != nil {
		return Token{}, err
	}
	return t, nil
}

// Prune deletes hits past Retention.
func (s *Service) Prune(ctx context.Context) (int64, error) {
	tag, err := s.db.Exec(ctx, `DELETE FROM crawler_hit WHERE at < $1`, s.now().Add(-Retention))
	return tag.RowsAffected(), err
}

// Status is whether logs arrive.
type Status struct {
	// Connected is whether an ingest token exists.
	Connected      bool       `json:"connected" jsonschema:"whether an admin created an ingest token"`
	Hint           string     `json:"hint" jsonschema:"the ingest token's last 4 characters; the token itself is never returned"`
	IngestURL      string     `json:"ingest_url" jsonschema:"where logs go, without the token"`
	Lines          int64      `json:"lines" jsonschema:"log lines or records received, AI or not"`
	LastReceivedAt *time.Time `json:"last_received_at" jsonschema:"when the last request with a valid token arrived; null before the first"`
	// Pattern is MatchPattern, for the snippets.
	Pattern string `json:"pattern" jsonschema:"a regular expression of every known crawler's user agent token, to match case-insensitively"`
}

type CrawlerHits struct {
	Crawler
	Hits     int       `json:"hits"`
	Pages    int       `json:"pages" jsonschema:"distinct paths fetched"`
	LastSeen time.Time `json:"last_seen"`
}

type PurposeHits struct {
	Purpose Purpose `json:"purpose"`
	Hits    int     `json:"hits"`
	// Previous is the same number of days before, for a trend.
	Previous int `json:"previous" jsonschema:"hits in the as many days before the range, for a trend"`
}

type Day struct {
	Date     string `json:"date" jsonschema:"YYYY-MM-DD in the instance's time zone"`
	User     int    `json:"user"`
	Search   int    `json:"search"`
	Training int    `json:"training"`
}

type Page struct {
	Host     string   `json:"host"`
	Path     string   `json:"path"`
	Hits     int      `json:"hits"`
	Crawlers []string `json:"crawlers" jsonschema:"registry keys of the crawlers that fetched it, most hits first"`
}

type Summary struct {
	Status   Status        `json:"status"`
	Days     int           `json:"days"`
	Purposes []PurposeHits `json:"purposes" jsonschema:"hits by purpose: user, search, training"`
	Crawlers []CrawlerHits `json:"crawlers" jsonschema:"crawlers seen in the range, most hits first"`
	Daily    []Day         `json:"daily" jsonschema:"hits per day by purpose, every day of the range, oldest first"`
	Pages    []Page        `json:"pages" jsonschema:"the 20 most fetched pages"`
	// Known is the registry, so a reader can name every key.
	Known []Crawler `json:"known" jsonschema:"every crawler Byname recognizes, identified by user agent only"`
}

// Summary is the last days days, 28 when 0 and at most 90, counted in
// whole days of the instance's time zone.
func (s *Service) Summary(ctx context.Context, days int) (Summary, error) {
	if days == 0 {
		days = defaultDays
	}
	if days < 1 || days > retentionDays {
		return Summary{}, fmt.Errorf("%w: days must be from 1 to %d, got %d", core.ErrInvalid, retentionDays, days)
	}
	v := Summary{Days: days, Purposes: []PurposeHits{}, Crawlers: []CrawlerHits{}, Daily: []Day{}, Pages: []Page{}, Known: Registry()}
	var hash []byte
	var hint *string
	var zone string
	if err := s.db.QueryRow(ctx, `SELECT crawler_token_hash, crawler_token_hint, crawler_lines, crawler_last_received_at, time_zone FROM instance_settings`).
		Scan(&hash, &hint, &v.Status.Lines, &v.Status.LastReceivedAt, &zone); err != nil {
		return v, err
	}
	v.Status.Connected, v.Status.IngestURL, v.Status.Pattern = hash != nil, s.ingest, MatchPattern()
	if hint != nil {
		v.Status.Hint = *hint
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	today := s.now().In(loc)
	first := time.Date(today.Year(), today.Month(), today.Day()-days+1, 0, 0, 0, 0, loc)
	before := time.Date(today.Year(), today.Month(), today.Day()-2*days+1, 0, 0, 0, 0, loc)

	purposes := map[Purpose]*PurposeHits{}
	for _, p := range Purposes {
		v.Purposes = append(v.Purposes, PurposeHits{Purpose: p})
	}
	for i := range v.Purposes {
		purposes[v.Purposes[i].Purpose] = &v.Purposes[i]
	}
	rows, err := s.db.Query(ctx, `SELECT crawler, count(*) FILTER (WHERE at >= $1), count(*) FILTER (WHERE at < $1),
			count(DISTINCT (host, path)) FILTER (WHERE at >= $1), max(at)
		FROM crawler_hit WHERE at >= $2 GROUP BY crawler ORDER BY 2 DESC, crawler`, first, before)
	if err != nil {
		return v, err
	}
	var key string
	var c CrawlerHits
	var previous int
	if _, err := pgx.ForEachRow(rows, []any{&key, &c.Hits, &previous, &c.Pages, &c.LastSeen}, func() error {
		known, ok := Lookup(key)
		if !ok {
			return nil
		}
		c.Crawler = known
		purposes[known.Purpose].Hits += c.Hits
		purposes[known.Purpose].Previous += previous
		if c.Hits > 0 {
			v.Crawlers = append(v.Crawlers, c)
		}
		return nil
	}); err != nil {
		return v, err
	}

	byDate := map[string]*Day{}
	for d := first; !d.After(today); d = d.AddDate(0, 0, 1) {
		v.Daily = append(v.Daily, Day{Date: d.Format(time.DateOnly)})
	}
	for i := range v.Daily {
		byDate[v.Daily[i].Date] = &v.Daily[i]
	}
	rows, err = s.db.Query(ctx, `SELECT to_char((at AT TIME ZONE $2)::date, 'YYYY-MM-DD'), crawler, count(*)
		FROM crawler_hit WHERE at >= $1 GROUP BY 1, 2`, first, loc.String())
	if err != nil {
		return v, err
	}
	var date string
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&date, &key, &n}, func() error {
		d, known := byDate[date], byKey[key]
		switch {
		case d == nil:
		case known.Purpose == User:
			d.User += n
		case known.Purpose == Search:
			d.Search += n
		case known.Purpose == Training:
			d.Training += n
		}
		return nil
	}); err != nil {
		return v, err
	}

	rows, err = s.db.Query(ctx, `SELECT host, path, sum(n)::int, array_agg(crawler ORDER BY n DESC, crawler)
		FROM (SELECT host, path, crawler, count(*) AS n FROM crawler_hit WHERE at >= $1 GROUP BY 1, 2, 3) t
		GROUP BY host, path ORDER BY 3 DESC, path, host LIMIT 20`, first)
	if err != nil {
		return v, err
	}
	v.Pages, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Page, error) {
		var p Page
		return p, r.Scan(&p.Host, &p.Path, &p.Hits, &p.Crawlers)
	})
	return v, err
}

type HitFilter struct {
	Crawler string `json:"crawler,omitempty" jsonschema:"a crawler's registry key, such as gptbot; empty for every crawler"`
	Path    string `json:"path,omitempty" jsonschema:"an exact path, such as /pricing; empty for every page"`
	Before  string `json:"before,omitempty" jsonschema:"the next cursor of the previous page; empty for the newest"`
	Limit   int    `json:"limit,omitempty" jsonschema:"hits per page, at most 200; 50 when 0"`
}

type HitPage struct {
	Hits []Hit `json:"hits" jsonschema:"newest first"`
	// Next is the cursor for the page after this one.
	Next string `json:"next" jsonschema:"pass as before for the next page; empty on the last page"`
}

// Hits is the stored log, newest first.
func (s *Service) Hits(ctx context.Context, f HitFilter) (HitPage, error) {
	page := HitPage{Hits: []Hit{}}
	if f.Crawler != "" {
		if _, ok := Lookup(f.Crawler); !ok {
			return page, fmt.Errorf("%w: unknown crawler %q", core.ErrInvalid, f.Crawler)
		}
	}
	if f.Limit == 0 {
		f.Limit = 50
	}
	if f.Limit < 1 || f.Limit > maxLimit {
		return page, fmt.Errorf("%w: limit must be from 1 to %d, got %d", core.ErrInvalid, maxLimit, f.Limit)
	}
	var at *time.Time
	var id int64
	if f.Before != "" {
		micros, rest, ok := strings.Cut(f.Before, ".")
		m, merr := strconv.ParseInt(micros, 10, 64)
		var ierr error
		id, ierr = strconv.ParseInt(rest, 10, 64)
		if !ok || merr != nil || ierr != nil {
			return page, fmt.Errorf("%w: before must be the next cursor of a previous page, got %q", core.ErrInvalid, f.Before)
		}
		t := time.UnixMicro(m)
		at = &t
	}
	rows, err := s.db.Query(ctx, `SELECT id, at, crawler, host, path, status, COALESCE(host(ip), ''), user_agent FROM crawler_hit
		WHERE ($1 = '' OR crawler = $1) AND ($2 = '' OR path = $2) AND ($3::timestamptz IS NULL OR (at, id) < ($3, $4))
		ORDER BY at DESC, id DESC LIMIT $5`, f.Crawler, f.Path, at, id, f.Limit+1)
	if err != nil {
		return page, err
	}
	var ids []int64
	var h Hit
	if _, err := pgx.ForEachRow(rows, []any{&id, &h.At, &h.Crawler, &h.Host, &h.Path, &h.Status, &h.IP, &h.UserAgent}, func() error {
		ids = append(ids, id)
		page.Hits = append(page.Hits, h)
		return nil
	}); err != nil {
		return page, err
	}
	if len(page.Hits) > f.Limit {
		page.Hits = page.Hits[:f.Limit]
		last := page.Hits[f.Limit-1]
		page.Next = strconv.FormatInt(last.At.UnixMicro(), 10) + "." + strconv.FormatInt(ids[f.Limit-1], 10)
	}
	return page, nil
}
