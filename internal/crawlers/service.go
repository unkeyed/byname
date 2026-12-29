package crawlers

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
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
	MaxBody   = 10 << 20
	Retention = retentionDays * 24 * time.Hour

	tokenPrefix   = "byn_crawl_"
	defaultDays   = 28
	retentionDays = 90
	maxLimit      = 200
)

var errToken = fmt.Errorf("%w: the ingest token is missing or wrong; an admin creates one under Search > AI crawlers", auth.ErrUnauthorized)

type Service struct {
	db     db.Pool
	origin string
	now    func() time.Time
}

type Options struct {
	PublicURL *url.URL
	Now       func() time.Time
}

func New(pool db.Pool, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.PublicURL == nil {
		o.PublicURL = &url.URL{Scheme: "http", Host: "localhost:8080"}
	}
	return &Service{db: pool, origin: o.PublicURL.Scheme + "://" + o.PublicURL.Host, now: o.Now}
}

type Received struct {
	Lines    int `json:"lines" jsonschema:"log lines or records in the body, AI or not"`
	Crawlers int `json:"crawlers" jsonschema:"of those, requests from a known AI crawler"`
	New      int `json:"new" jsonschema:"of those, requests not already stored; a resent batch adds none"`
}

// Ingest checks token, then reads a request log body of at most MaxBody,
// gunzipped when encoding is gzip or the body starts with gzip's magic
// number, and stores its AI crawler hits. Every line counts toward the
// lines received, so the page shows logs arrive before any crawler does.
// It parses the body as it arrives and stores nothing until all of it did,
// so a batch cut off on the way is refused whole.
func (s *Service) Ingest(ctx context.Context, token string, body io.Reader, encoding string) (Received, error) {
	if err := s.checkToken(ctx, token); err != nil {
		return Received{}, err
	}
	r, err := openBody(body, encoding)
	if err != nil {
		return Received{}, err
	}
	hits, lines, err := Parse(r, s.now())
	if err != nil {
		return Received{}, err
	}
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
	got := Received{Lines: lines, Crawlers: len(hits)}
	err = s.db.QueryRow(ctx, `WITH received AS (
			UPDATE instance_settings SET crawler_lines = crawler_lines + $8, crawler_last_received_at = $9
			RETURNING crawler_pruned_before
		), added AS (
			INSERT INTO crawler_hit (at, crawler, host, path, status, ip, user_agent)
			SELECT at, crawler, host, path, status::smallint, NULLIF(ip, '')::inet, ua
			FROM unnest($1::timestamptz[], $2::text[], $3::text[], $4::text[], $5::int[], $6::text[], $7::text[])
				AS t(at, crawler, host, path, status, ip, ua)
			WHERE at >= coalesce((SELECT crawler_pruned_before FROM received), '-infinity'::timestamptz)
			ON CONFLICT DO NOTHING
			RETURNING 1
		)
		SELECT count(*) FROM added`,
		cols.at, cols.crawler, cols.host, cols.path, cols.status, cols.ip, cols.ua, lines, s.now()).Scan(&got.New)
	return got, err
}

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

func openBody(body io.Reader, encoding string) (io.Reader, error) {
	br := bufio.NewReader(body)
	var r io.Reader = br
	magic, _ := br.Peek(2)
	if strings.EqualFold(strings.TrimSpace(encoding), "gzip") || len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return nil, fmt.Errorf("%w: the body is not valid gzip: %v", core.ErrInvalid, err)
		}
		r = gz
	}
	return &limitedBody{r: io.LimitedReader{R: r, N: MaxBody + 1}}, nil
}

// limitedBody fails a body over MaxBody. Its error stays, so a parser that
// reads on after one cannot take the body as complete.
type limitedBody struct {
	r   io.LimitedReader
	err error
}

func (b *limitedBody) Read(p []byte) (int, error) {
	if b.err != nil {
		return 0, b.err
	}
	n, err := b.r.Read(p)
	switch {
	case err != nil && !errors.Is(err, io.EOF):
		err = fmt.Errorf("%w: reading the body failed: %v", core.ErrInvalid, err)
	case b.r.N <= 0:
		err = fmt.Errorf("%w: the body is over %d MiB once unzipped; send smaller batches", core.ErrInvalid, MaxBody>>20)
	}
	b.err = err
	return n, err
}

type Token struct {
	Token string `json:"token" jsonschema:"the ingest token; Byname keeps only its hash, so this is the only time it is shown"`
	URL   string `json:"url" jsonschema:"the ingest URL with the token in its query string, for drains that take only a URL"`
	Hint  string `json:"hint" jsonschema:"the token's last 4 characters, which the page shows afterwards"`
}

func (s *Service) ingestURL(slug string) string {
	return s.origin + "/e/" + slug + "/ingest/crawlers"
}

func (s *Service) RotateToken(ctx context.Context) (Token, error) {
	b := make([]byte, 24)
	rand.Read(b)
	t := Token{Token: tokenPrefix + base64.RawURLEncoding.EncodeToString(b)}
	t.Hint = t.Token[len(t.Token)-4:]
	var slug string
	sum := sha256.Sum256([]byte(t.Token))
	if err := s.db.QueryRow(ctx, `UPDATE instance_settings SET crawler_token_hash = $1, crawler_token_hint = $2, updated_at = now()
		FROM entity e WHERE e.schema_name = current_schema() RETURNING e.slug`, sum[:], t.Hint).Scan(&slug); err != nil {
		return Token{}, err
	}
	t.URL = s.ingestURL(slug) + "?token=" + t.Token
	return t, nil
}

func (s *Service) Prune(ctx context.Context) (int64, error) {
	now := s.now()
	var removed int64
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Serialize with ingestion before taking the snapshot for the delete.
		cutoff := now.Add(-Retention)
		if _, err := tx.Exec(ctx, `UPDATE instance_settings SET crawler_pruned_before = greatest(crawler_pruned_before, $1)`, cutoff); err != nil {
			return err
		}
		// Quarter-hour buckets preserve local calendar boundaries even if
		// the instance changes its time zone after pruning.
		if err := tx.QueryRow(ctx, `WITH expired AS (
				DELETE FROM crawler_hit WHERE at < $1 RETURNING at, crawler
			), saved AS (
				INSERT INTO crawler_count (at, crawler, hits)
				SELECT date_bin('15 minutes', at, 'epoch'::timestamptz), crawler, count(*)
				FROM expired WHERE at >= $2 GROUP BY 1, 2
				ON CONFLICT (at, crawler) DO UPDATE SET hits = crawler_count.hits + excluded.hits
			)
			SELECT count(*) FROM expired`, cutoff, now.Add(-2*Retention)).Scan(&removed); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM crawler_count WHERE at < $1`, now.Add(-2*Retention))
		return err
	})
	return removed, err
}

type Status struct {
	Connected      bool       `json:"connected" jsonschema:"whether an admin created an ingest token"`
	Hint           string     `json:"hint" jsonschema:"the ingest token's last 4 characters; the token itself is never returned"`
	IngestURL      string     `json:"ingest_url" jsonschema:"where logs go, without the token"`
	Lines          int64      `json:"lines" jsonschema:"log lines or records received, AI or not"`
	LastReceivedAt *time.Time `json:"last_received_at" jsonschema:"when the last request with a valid token arrived; null before the first"`
	Pattern        string     `json:"pattern" jsonschema:"a regular expression of every known crawler's user agent token, to match case-insensitively"`
}

type CrawlerHits struct {
	Crawler
	Hits     int       `json:"hits"`
	Pages    int       `json:"pages" jsonschema:"distinct paths fetched"`
	LastSeen time.Time `json:"last_seen"`
}

type PurposeHits struct {
	Purpose  Purpose `json:"purpose"`
	Hits     int     `json:"hits"`
	Previous int     `json:"previous" jsonschema:"hits in the as many days before the range, for a trend"`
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
	Known    []Crawler     `json:"known" jsonschema:"every crawler Byname recognizes, identified by user agent only"`
}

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
	var zone, slug string
	if err := s.db.QueryRow(ctx, `SELECT crawler_token_hash, crawler_token_hint, crawler_lines, crawler_last_received_at, time_zone, e.slug
		FROM instance_settings CROSS JOIN entity e WHERE e.schema_name = current_schema()`).
		Scan(&hash, &hint, &v.Status.Lines, &v.Status.LastReceivedAt, &zone, &slug); err != nil {
		return v, err
	}
	v.Status.Connected, v.Status.IngestURL, v.Status.Pattern = hash != nil, s.ingestURL(slug), MatchPattern()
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

	for d := first; !d.After(today); d = d.AddDate(0, 0, 1) {
		v.Daily = append(v.Daily, Day{Date: d.Format(time.DateOnly)})
	}
	byDate := map[string]*Day{}
	for i := range v.Daily {
		byDate[v.Daily[i].Date] = &v.Daily[i]
	}
	// Converting every hit's time to the time zone is slow, so this finds
	// the first instant of each day and compares hits with those. Clocks
	// change on a quarter hour, so quarter hours find every day's start.
	//
	// Both reads are planned for their own dates. A prepared statement's
	// plan guesses how many hits any dates cover, and sorts them on disk.
	rows, err := s.db.Query(ctx, `WITH day AS (
			SELECT date, start, row_number() OVER (ORDER BY start) AS bucket
			FROM (SELECT (t AT TIME ZONE $3)::date AS date, min(t) AS start
				FROM generate_series($1::timestamptz, $4::timestamptz, interval '15 minutes') t GROUP BY 1) d
		), hit AS (
			SELECT width_bucket(at, ARRAY(SELECT start FROM day ORDER BY start)) AS bucket, crawler,
				count(*) FILTER (WHERE at >= $1) AS hits, count(*) FILTER (WHERE at < $1) AS previous
			FROM crawler_hit WHERE at >= $2 AND at <= $4 GROUP BY 1, 2
		)
		SELECT COALESCE(to_char(date, 'YYYY-MM-DD'), ''), crawler, hits, previous FROM hit LEFT JOIN day USING (bucket)
		UNION ALL
		SELECT '', crawler, 0, sum(hits)::bigint FROM crawler_count WHERE at >= $2 AND at < $1 GROUP BY crawler`,
		pgx.QueryExecModeCacheDescribe, first, before, loc.String(), today)
	if err != nil {
		return v, err
	}
	var date, key string
	var n, previous int
	var hasCurrentHits bool
	if _, err := pgx.ForEachRow(rows, []any{&date, &key, &n, &previous}, func() error {
		// Pages include hits even when the crawler is no longer in the registry.
		hasCurrentHits = hasCurrentHits || n > 0
		known, ok := Lookup(key)
		if !ok {
			return nil
		}
		purposes[known.Purpose].Previous += previous
		d := byDate[date]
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

	if !hasCurrentHits {
		return v, nil
	}

	// One pass groups the hits by page and crawler, and both lists read
	// that. A row without a path is a crawler. Grouping in byte order is
	// much faster than in the database's own, which only ties need.
	rows, err = s.db.Query(ctx, `WITH fetched AS (
			SELECT host COLLATE "C" AS host, path COLLATE "C" AS path, crawler COLLATE "C" AS crawler, count(*) AS n, max(at) AS last
			FROM crawler_hit WHERE at >= $1 AND at <= $2 GROUP BY 1, 2, 3
		), top AS (
			SELECT host, path, sum(n)::bigint AS hits FROM fetched GROUP BY 1, 2
			ORDER BY 3 DESC, path COLLATE "default", host COLLATE "default" LIMIT 20
		)
		SELECT crawler COLLATE "default" AS crawler, NULL AS host, NULL AS path, sum(n)::bigint AS hits, count(*), max(last), NULL::text[]
			FROM fetched GROUP BY fetched.crawler
		UNION ALL
		SELECT NULL, host COLLATE "default", path COLLATE "default", hits, NULL, NULL, array_agg(f.crawler ORDER BY f.n DESC, f.crawler COLLATE "default")
			FROM top JOIN fetched f USING (host, path) GROUP BY host, path, hits
		ORDER BY hits DESC, path, host, crawler`, pgx.QueryExecModeCacheDescribe, first, today)
	if err != nil {
		return v, err
	}
	var crawler, host, path *string
	var hits int
	var pages *int
	var last *time.Time
	var by []string
	_, err = pgx.ForEachRow(rows, []any{&crawler, &host, &path, &hits, &pages, &last, &by}, func() error {
		if path != nil {
			v.Pages = append(v.Pages, Page{Host: *host, Path: *path, Hits: hits, Crawlers: by})
			by = nil
			return nil
		}
		if known, ok := Lookup(*crawler); ok {
			purposes[known.Purpose].Hits += hits
			v.Crawlers = append(v.Crawlers, CrawlerHits{Crawler: known, Hits: hits, Pages: *pages, LastSeen: *last})
		}
		return nil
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
	Hits []Hit  `json:"hits" jsonschema:"newest first"`
	Next string `json:"next" jsonschema:"pass as before for the next page; empty on the last page"`
}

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
		WHERE at <= $6 AND ($1 = '' OR crawler = $1) AND ($2 = '' OR path = $2) AND ($3::timestamptz IS NULL OR (at, id) < ($3, $4))
		ORDER BY at DESC, id DESC LIMIT $5`, f.Crawler, f.Path, at, id, f.Limit+1, s.now())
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
