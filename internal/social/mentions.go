package social

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/notify"
)

// Call is the Treg search call that first found a post.
type Call struct {
	ID         int64  `json:"id"`
	TregCallID string `json:"treg_call_id"`
	Route      Route  `json:"route" jsonschema:"treg or direct"`
	// CostUSD is the whole call's cost, shared by every post it found: nil
	// when Treg reported no cost, a known 0 for a direct call.
	CostUSD     *float64 `json:"cost_usd" jsonschema:"the whole call's cost, shared by every post it found; null when Treg reported no cost, 0 for a direct call, which is free"`
	CostMissing bool     `json:"cost_missing" jsonschema:"true when Treg reported no cost for the call, which is not the same as free"`
}

// Mention is a search result and why it does or does not count today.
type Mention struct {
	ID           int64      `json:"id"`
	Network      Network    `json:"network" jsonschema:"x, reddit, hackernews, linkedin, youtube, threads or bluesky"`
	PostID       string     `json:"post_id" jsonschema:"the network's own id for the post"`
	URL          string     `json:"url"`
	AuthorHandle string     `json:"author_handle" jsonschema:"lowercase, with no @ or u/; empty when the network gives none"`
	AuthorName   string     `json:"author_name"`
	Text         string     `json:"text"`
	PostedAt     time.Time  `json:"posted_at"`
	PostedApprox bool       `json:"posted_approx" jsonschema:"true when posted_at is the first sighting of an undated Reddit post or an estimate from a YouTube video's age"`
	Engagement   Engagement `json:"engagement"`
	Term         string     `json:"term" jsonschema:"the search term that found it"`
	FirstSeenAt  time.Time  `json:"first_seen_at"`
	Subreddit    string     `json:"subreddit" jsonschema:"the subreddit a Reddit post is in, lowercase, without r/; empty on other networks"`
	Status       string     `json:"status" jsonschema:"relevant, possible (name only) or hidden (excluded or dismissed)"`
	Reason       string     `json:"reason" jsonschema:"the evidence for this classification or why the post was excluded"`
	Decision     string     `json:"decision" jsonschema:"auto, keep or hide; explicit account and topic filters take precedence"`
	Hidden       bool       `json:"hidden" jsonschema:"true for any post outside the relevant feed, including possible matches"`
	LeftOutAs    string     `json:"left_out_as" jsonschema:"the left-out label that hides its author, empty when the author is not left out"`
	FilteredBy   string     `json:"filtered_by" jsonschema:"why a filter hides it, such as topic weather, r/weather, not in your subreddits or none of your topics; empty when no filter does"`
	Call         *Call      `json:"call" jsonschema:"the Treg call that first found it"`
}

// Matching options can only affect posts without a decision, exclusion
// or direct match. Keep that distinction in one place so previews can
// show the impact of a change using the very same rules as the feed.
const candidates = ` FROM social_mention m
	LEFT JOIN social_left_out l ON l.network = m.network AND l.handle = m.author_handle
	CROSS JOIN (` + filterSet + `) f
	CROSS JOIN LATERAL (SELECT ` + filterReason + ` AS reason OFFSET 0) fr
	CROSS JOIN LATERAL (SELECT coalesce(
		'Account · ' || l.label, nullif(fr.reason, ''),
		CASE WHEN m.decision = 'hide' THEN 'Hidden by your team'
			WHEN m.decision = 'keep' THEN 'Kept by your team' END,
		CASE WHEN strpos(m.text, '.') > 0 OR cardinality(m.linked_hosts) > 0
			THEN 'Domain · ' || (regexp_match(m.text || ' ' || array_to_string(m.linked_hosts, ' '), @domains, 'i'))[1] END,
		CASE WHEN strpos(m.text, '@') > 0 THEN 'Tagged · ' || (regexp_match(m.text, @handles, 'i'))[1] END,
		'Name · ' || (regexp_match(m.text, @phrases, 'i'))[1],
		CASE WHEN f.required_topics IS NOT NULL THEN 'Included topic'
			WHEN m.network = 'reddit' AND f.required_subs IS NOT NULL
				THEN 'Included subreddit · r/' || m.subreddit END
	) AS reason OFFSET 0) fixed `

// The only variable evidence is the mode and the vocabulary it uses.
const contextReason = `CASE WHEN @all THEN 'Search term · ' || m.term ELSE coalesce(
	'Topic · ' || (regexp_match(m.text, @topics, 'i'))[1],
	'Product · ' || (regexp_match(m.text, @products, 'i'))[1]) END`

const evidence = candidates + ` CROSS JOIN LATERAL (SELECT coalesce(fixed.reason, ` + contextReason + `) AS reason OFFSET 0) ev `

const matchStatus = `CASE WHEN l.id IS NOT NULL OR fr.reason <> '' OR m.decision = 'hide' THEN 'hidden'
	WHEN ev.reason IS NOT NULL THEN 'relevant' ELSE 'possible' END`

// OFFSET 0 in the lateral expressions keeps PostgreSQL from evaluating
// every regular expression again for each reference in the outer query.
const classified = `SELECT m.id, m.network, m.posted_at, m.engagement, m.first_seen_at, m.author_handle,
		coalesce(l.label, '') AS left_out_as, fr.reason AS filtered_by,
		` + matchStatus + ` AS status, coalesce(ev.reason, 'Name only') AS reason` + evidence

const mentionColumns = `m.id, m.network, m.post_id, m.url, m.author_handle, m.author_name, m.text, m.posted_at, m.posted_approx,
	m.likes, m.replies, m.reposts, m.score, m.views, m.engagement, m.term, m.first_seen_at, m.subreddit,
	v.left_out_as, v.filtered_by, v.status, v.reason, m.decision, c.id, coalesce(c.route, ''), coalesce(c.treg_call_id, ''), c.cost_usd::float8`

func scanMention(r pgx.CollectableRow, extra ...any) (Mention, error) {
	var m Mention
	var callID *int64
	var route Route
	var tregID string
	var cost *float64
	e := &m.Engagement
	fields := []any{&m.ID, &m.Network, &m.PostID, &m.URL, &m.AuthorHandle, &m.AuthorName, &m.Text, &m.PostedAt, &m.PostedApprox,
		&e.Likes, &e.Replies, &e.Reposts, &e.Score, &e.Views, &e.Total, &m.Term, &m.FirstSeenAt, &m.Subreddit, &m.LeftOutAs, &m.FilteredBy,
		&m.Status, &m.Reason, &m.Decision, &callID, &route, &tregID, &cost}
	if r.RawValues()[0] == nil {
		// An empty page still carries the counts for all three views.
		clear(fields)
	}
	if err := r.Scan(append(fields, extra...)...); err != nil {
		return m, err
	}
	m.Hidden = m.Status != "relevant"
	if callID != nil {
		m.Call = &Call{ID: *callID, Route: route, TregCallID: tregID, CostUSD: cost, CostMissing: cost == nil}
	}
	return m, nil
}

type MentionQuery struct {
	Network       Network `json:"network,omitempty" jsonschema:"only this network: x, reddit, hackernews, linkedin, youtube, threads or bluesky"`
	Since         string  `json:"since,omitempty" jsonschema:"only posts from then on: a day such as 2026-11-01 (midnight in the instance's time zone) or a time such as 2026-11-01T09:00:00Z"`
	Status        string  `json:"status,omitempty" jsonschema:"relevant (default), possible (name only) or hidden (excluded or dismissed)"`
	Search        string  `json:"search,omitempty" jsonschema:"literal text to find in posts, author names, handles or subreddits"`
	Topic         string  `json:"topic,omitempty" jsonschema:"whole word or phrase in the post, using the same match as a topic filter"`
	Subreddit     string  `json:"subreddit,omitempty" jsonschema:"only this exact subreddit, with or without r/"`
	Author        string  `json:"author,omitempty" jsonschema:"only this exact handle or profile; also set network"`
	IncludeHidden bool    `json:"include_hidden,omitempty" jsonschema:"include all three statuses when status is omitted"`
	Limit         int     `json:"limit,omitempty" jsonschema:"at most this many, 1 to 500, default 100"`
	Offset        int     `json:"offset,omitempty" jsonschema:"skip this many matching posts"`
	Sort          string  `json:"sort,omitempty" jsonschema:"newest or engagement; defaults to newest"`
}

// Counts are for the entire selection before status and pagination. Hidden
// remains the complement of Total for callers using include_hidden.
type Counts struct {
	Total    int `json:"total" jsonschema:"relevant mentions"`
	Possible int `json:"possible" jsonschema:"name-only matches, a subset of hidden"`
	Hidden   int `json:"hidden" jsonschema:"all posts outside the feed including possible; hidden minus possible are excluded or dismissed"`
}

const countMentions = `count(*) FILTER (WHERE status = 'relevant'), count(*) FILTER (WHERE status = 'possible'),
	count(*) FILTER (WHERE status <> 'relevant')`

type MentionList struct {
	Mentions []Mention `json:"mentions"`
	Counts
}

type MatchingPreview struct {
	Counts
	Added    int              `json:"added" jsonschema:"name-only posts that would become relevant"`
	Removed  int              `json:"removed" jsonschema:"relevant posts that would become name-only matches"`
	Examples []PreviewExample `json:"examples" jsonschema:"up to two recent examples in each direction"`
}

type PreviewExample struct {
	ID      int64   `json:"id"`
	Network Network `json:"network"`
	Text    string  `json:"text" jsonschema:"excerpt from the post"`
	Status  string  `json:"status" jsonschema:"where this post would move: relevant or possible"`
	Reason  string  `json:"reason" jsonschema:"evidence gained or lost"`
}

// PreviewMatching compares saved and proposed matching over one snapshot.
// Show both directions: two entirely different feeds can have equal totals.
func (s *Service) PreviewMatching(ctx context.Context, in MatchingInput) (MatchingPreview, error) {
	if err := in.validate(); err != nil {
		return MatchingPreview{}, err
	}
	profile, err := s.matching(ctx)
	if err != nil {
		return MatchingPreview{}, err
	}
	out := MatchingPreview{Examples: []PreviewExample{}}
	if in.Mode == profile.Mode && slices.Equal(in.Topics, profile.Topics) {
		err := s.db.QueryRow(ctx, `SELECT `+countMentions+` FROM (`+classified+`) v`, profile.args()).Scan(&out.Total, &out.Possible, &out.Hidden)
		return out, err
	}
	current := profile.args()
	profile.MatchingInput = in
	args := profile.args()
	for _, k := range []string{"all", "products", "topics"} {
		args["saved_"+k] = current[k]
	}
	saved := strings.ReplaceAll(contextReason, "@", "@saved_")
	err = s.db.QueryRow(ctx, `WITH compared AS MATERIALIZED (
		SELECT m.id, m.posted_at, `+matchStatus+` AS status, ev.reason,
			coalesce(fixed.reason, `+saved+`) AS old_reason`+evidence+`),
		changes AS MATERIALIZED (
			SELECT * FROM compared WHERE (reason IS NULL) <> (old_reason IS NULL))
		SELECT `+countMentions+`,
			(SELECT count(*) FROM changes WHERE status = 'relevant'),
			(SELECT count(*) FROM changes WHERE status = 'possible'),
			(SELECT coalesce(jsonb_agg(jsonb_build_object('id', m.id, 'network', m.network,
				'text', left(m.text, 180), 'status', c.status, 'reason', coalesce(c.reason, c.old_reason))
				ORDER BY c.posted_at DESC, c.id DESC), '[]')
			 FROM ((SELECT * FROM changes WHERE status = 'relevant' ORDER BY posted_at DESC, id DESC LIMIT 2)
			       UNION ALL (SELECT * FROM changes WHERE status = 'possible' ORDER BY posted_at DESC, id DESC LIMIT 2)) c
			 JOIN social_mention m ON m.id = c.id)
		FROM compared`, args).Scan(&out.Total, &out.Possible, &out.Hidden, &out.Added, &out.Removed, &out.Examples)
	return out, err
}

// Mentions classifies before counting, sorting or paging. The page and
// its counts share one snapshot, even when a reviewer moves a post.
func (s *Service) Mentions(ctx context.Context, q MentionQuery) (MentionList, error) {
	if q.Limit == 0 {
		q.Limit = 100
	}
	if q.Limit < 1 || q.Limit > 500 {
		return MentionList{}, fmt.Errorf("%w: limit must be 1 to 500", core.ErrInvalid)
	}
	if q.Network != "" {
		if _, err := parseNetwork(string(q.Network)); err != nil {
			return MentionList{}, fmt.Errorf("%w: %v", core.ErrInvalid, err)
		}
	}
	switch q.Status {
	case "":
		if !q.IncludeHidden {
			q.Status = "relevant"
		}
	case "relevant", "possible", "hidden":
	default:
		return MentionList{}, fmt.Errorf("%w: status must be relevant, possible or hidden", core.ErrInvalid)
	}
	q.Search = strings.TrimSpace(q.Search)
	if utf8.RuneCountInString(q.Search) > 200 {
		return MentionList{}, fmt.Errorf("%w: search must be at most 200 characters", core.ErrInvalid)
	}
	// An inline exclusion preview must use the exact same match as the
	// resulting rule, including word boundaries and account normalization.
	var topicPattern string
	var err error
	if q.Topic != "" {
		if _, topicPattern, err = normalizeFilter(Topic, q.Topic); err != nil {
			return MentionList{}, fmt.Errorf("%w: %v", core.ErrInvalid, err)
		}
	}
	if q.Subreddit != "" {
		if q.Subreddit, _, err = normalizeFilter(Subreddit, q.Subreddit); err != nil {
			return MentionList{}, fmt.Errorf("%w: %v", core.ErrInvalid, err)
		}
	}
	if q.Author != "" {
		if q.Author, err = normalizeHandle(q.Network, q.Author); err != nil {
			return MentionList{}, fmt.Errorf("%w: %v", core.ErrInvalid, err)
		}
	}
	if q.Offset < 0 {
		return MentionList{}, fmt.Errorf("%w: offset must be nonnegative", core.ErrInvalid)
	}
	if q.Sort != "" && q.Sort != "newest" && q.Sort != "engagement" {
		return MentionList{}, fmt.Errorf("%w: sort must be newest or engagement", core.ErrInvalid)
	}
	var since *time.Time
	if q.Since != "" {
		st, err := s.settings(ctx)
		if err != nil {
			return MentionList{}, err
		}
		t, err := parseSince(q.Since, st.loc)
		if err != nil {
			return MentionList{}, err
		}
		since = &t
	}
	profile, err := s.matching(ctx)
	if err != nil {
		return MentionList{}, err
	}
	args := profile.args()
	args["network"], args["since"], args["search"] = q.Network, since, q.Search
	args["topic"], args["subreddit"], args["author"] = topicPattern, q.Subreddit, q.Author
	args["status"], args["limit"], args["offset"], args["engaged"] = q.Status, q.Limit, q.Offset, q.Sort == "engagement"
	const order = ` ORDER BY (CASE WHEN @engaged THEN v.engagement END) DESC NULLS LAST, v.posted_at DESC, v.id DESC`
	rows, err := s.db.Query(ctx, `WITH matches AS MATERIALIZED (`+classified+`
		WHERE (@network = '' OR m.network = @network) AND (@since::timestamptz IS NULL OR m.posted_at >= @since)
			AND (@topic = '' OR m.text ~* @topic) AND (@subreddit = '' OR m.subreddit = @subreddit)
			AND (@author = '' OR m.author_handle = @author)
			AND (@search = '' OR strpos(lower(m.text), lower(@search)) > 0 OR strpos(lower(m.author_name), lower(@search)) > 0
				OR (m.author_handle <> '' AND strpos(
					CASE WHEN m.network = 'reddit' THEN 'u/' WHEN m.network IN ('x','threads','bluesky') THEN '@' ELSE '' END
					|| m.author_handle, lower(@search)) > 0)
				OR (m.subreddit <> '' AND strpos('r/' || m.subreddit, lower(@search)) > 0))),
		counts AS (SELECT `+countMentions+` FROM matches)
		SELECT `+mentionColumns+`, counts.* FROM counts
		LEFT JOIN (SELECT * FROM matches v WHERE @status = '' OR v.status = @status `+order+` LIMIT @limit OFFSET @offset) v ON true
		LEFT JOIN social_mention m ON m.id = v.id LEFT JOIN social_call c ON c.id = m.call_id`+order, args)
	if err != nil {
		return MentionList{}, err
	}
	defer rows.Close()
	out := MentionList{Mentions: []Mention{}}
	for rows.Next() {
		m, err := scanMention(rows, &out.Total, &out.Possible, &out.Hidden)
		if err != nil {
			return MentionList{}, err
		}
		if m.ID != 0 {
			out.Mentions = append(out.Mentions, m)
		}
	}
	return out, rows.Err()
}

func parseSince(raw string, loc *time.Location) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	if d, err := time.ParseInLocation(time.DateOnly, raw, loc); err == nil {
		return d, nil
	}
	return time.Time{}, fmt.Errorf("%w: since must be a day such as 2026-11-01 or a time such as 2026-11-01T09:00:00Z, got %q", core.ErrInvalid, raw)
}

// period is one digest's span, from midnight to midnight in the
// instance's time zone.
type period struct {
	cadence    Cadence
	start, end time.Time
}

func midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// periodAt is the period, under the current cadence, that t falls in.
func (st settings) periodAt(t time.Time) period {
	day := midnight(t.In(st.loc))
	if st.cadence == Daily {
		return period{Daily, day, day.AddDate(0, 0, 1)}
	}
	start := day.AddDate(0, 0, -((int(day.Weekday()) - st.weekday + 7) % 7))
	return period{Weekly, start, start.AddDate(0, 0, 7)}
}

// latestFinished is the most recent period that has ended by now.
func (st settings) latestFinished(now time.Time) period {
	return st.periodAt(st.periodAt(now).start.AddDate(0, 0, -1))
}

func (p period) from() string { return p.start.Format(time.DateOnly) }
func (p period) to() string   { return p.end.AddDate(0, 0, -1).Format(time.DateOnly) }

// subject is the period's event subject, so each period's digest is
// stored and sent once: week/2026-11-16 or day/2026-11-21.
func (p period) subject() string {
	if p.cadence == Daily {
		return "day/" + p.from()
	}
	return "week/" + p.from()
}

// DigestQuery picks a digest's period.
type DigestQuery struct {
	Day string `json:"day,omitempty" jsonschema:"any day in the period, such as 2026-11-18; empty for the latest period that has ended"`
}

// NetworkDigest is one network's mentions in a period.
type NetworkDigest struct {
	Network  Network   `json:"network"`
	Title    string    `json:"title"`
	Mentions int       `json:"mentions"`
	Top      []Mention `json:"top" jsonschema:"the most engaged mentions, at most five"`
}

// Author is someone whose first shown mention fell in the period.
type Author struct {
	Network  Network `json:"network"`
	Handle   string  `json:"handle"`
	Name     string  `json:"name"`
	Profile  string  `json:"profile"`
	Mentions int     `json:"mentions" jsonschema:"their mentions in the period"`
}

// Digest counts relevant mentions first seen in the period.
type Digest struct {
	Cadence  Cadence   `json:"cadence" jsonschema:"daily or weekly"`
	From     string    `json:"from" jsonschema:"the period's first day, in the instance's time zone"`
	To       string    `json:"to" jsonschema:"the period's last day"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Finished bool      `json:"finished" jsonschema:"false while the period is still running"`
	Mentions int       `json:"mentions" jsonschema:"mentions first seen in the period, shown"`
	Hidden   int       `json:"hidden" jsonschema:"posts outside the feed, including possible matches"`
	Possible int       `json:"possible" jsonschema:"name-only matches, a subset of hidden"`
	// Networks has each network with a mention, most mentions first.
	Networks          []NetworkDigest `json:"networks"`
	NewAuthors        []Author        `json:"new_authors" jsonschema:"accounts whose first shown mention fell in the period, most mentions first"`
	Calls             int             `json:"calls" jsonschema:"Treg search calls made in the period"`
	SpendUSD          float64         `json:"spend_usd"`
	SpendMissingCalls int             `json:"spend_missing_calls" jsonschema:"Treg calls in the period that reported no cost, left out of spend_usd rather than counted as $0.00; direct calls are a known 0 and never counted here"`
}

const topPerNetwork = 5

// Digest is the digest for the period q names, or the latest one that has
// ended.
func (s *Service) Digest(ctx context.Context, q DigestQuery) (Digest, error) {
	st, err := s.settings(ctx)
	if err != nil {
		return Digest{}, err
	}
	p := st.latestFinished(s.now())
	if q.Day != "" {
		day, err := time.ParseInLocation(time.DateOnly, q.Day, st.loc)
		if err != nil {
			return Digest{}, fmt.Errorf("%w: day must be a day such as 2026-11-18, got %q", core.ErrInvalid, q.Day)
		}
		p = st.periodAt(day)
	}
	return s.digest(ctx, p)
}

func (s *Service) digest(ctx context.Context, p period) (Digest, error) {
	d := Digest{Cadence: p.cadence, From: p.from(), To: p.to(), StartsAt: p.start, EndsAt: p.end, Finished: !p.end.After(s.now()),
		Networks: []NetworkDigest{}, NewAuthors: []Author{}}
	profile, err := s.matching(ctx)
	if err != nil {
		return d, err
	}
	args := profile.args()
	args["start"], args["end"], args["top"] = p.start, p.end, topPerNetwork
	const periodMatches = `WITH period AS MATERIALIZED (` + classified + ` WHERE m.first_seen_at >= @start AND m.first_seen_at < @end) `
	// Only the top posts need their full text, engagement and call details.
	rows, err := s.db.Query(ctx, periodMatches+`, ranked AS (
			SELECT *, count(*) OVER (PARTITION BY network) AS n,
				row_number() OVER (PARTITION BY network ORDER BY engagement DESC, posted_at DESC, id DESC) AS rank
			FROM period WHERE status = 'relevant')
		SELECT `+mentionColumns+`, counts.*, coalesce(v.n, 0)
		FROM (SELECT `+countMentions+` FROM period) counts
		LEFT JOIN ranked v ON v.rank <= @top
		LEFT JOIN social_mention m ON m.id = v.id LEFT JOIN social_call c ON c.id = m.call_id
		ORDER BY v.rank`, args)
	if err != nil {
		return d, err
	}
	byNetwork := map[Network]*NetworkDigest{}
	for rows.Next() {
		var n int
		m, err := scanMention(rows, &d.Mentions, &d.Possible, &d.Hidden, &n)
		if err != nil {
			rows.Close()
			return d, err
		}
		if m.ID == 0 {
			continue
		}
		if byNetwork[m.Network] == nil {
			sp, _ := lookup(m.Network)
			byNetwork[m.Network] = &NetworkDigest{Network: m.Network, Title: sp.Title, Mentions: n}
		}
		nd := byNetwork[m.Network]
		nd.Top = append(nd.Top, m)
	}
	if err := rows.Err(); err != nil {
		return d, err
	}
	for _, n := range registry {
		if nd := byNetwork[n.Network]; nd != nil {
			d.Networks = append(d.Networks, *nd)
		}
	}
	slices.SortStableFunc(d.Networks, func(a, b NetworkDigest) int { return cmp.Compare(b.Mentions, a.Mentions) })

	// Someone's earlier unrelated or excluded post is not a prior mention.
	rows, err = s.db.Query(ctx, periodMatches+`, authors AS (
			SELECT v.network, v.author_handle, max(m.author_name) AS name, count(*) AS n
			FROM period v JOIN social_mention m ON m.id = v.id
			WHERE v.status = 'relevant' AND v.author_handle <> '' GROUP BY v.network, v.author_handle)
		SELECT a.* FROM authors a WHERE NOT EXISTS (
			SELECT 1 FROM (`+classified+` WHERE m.network = a.network AND m.author_handle = a.author_handle AND m.first_seen_at < @start) e
			WHERE e.status = 'relevant')
		ORDER BY a.n DESC, a.author_handle, a.network`, args)
	if err != nil {
		return d, err
	}
	authors, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Author, error) {
		var a Author
		err := r.Scan(&a.Network, &a.Handle, &a.Name, &a.Mentions)
		if sp, ok := lookup(a.Network); ok {
			a.Profile = sp.Profile + a.Handle
		}
		return a, err
	})
	if err != nil {
		return d, err
	}
	if len(authors) > 0 {
		d.NewAuthors = authors
	}
	if err := s.db.QueryRow(ctx, `SELECT count(*), coalesce(sum(cost_usd), 0)::float8, count(*) FILTER (WHERE status = 'ok' AND cost_usd IS NULL)
		FROM social_call WHERE called_at >= $1 AND called_at < $2`, p.start, p.end).Scan(&d.Calls, &d.SpendUSD, &d.SpendMissingCalls); err != nil {
		return d, err
	}
	return d, nil
}

// payload is the digest as the social_digest event carries it.
func (d Digest) payload() notify.SocialDigestPayload {
	p := notify.SocialDigestPayload{Cadence: string(d.Cadence), From: d.From, To: d.To, Mentions: d.Mentions, Hidden: d.Hidden, Possible: d.Possible,
		Networks: []notify.SocialNetworkDigest{}, NewAuthors: []string{}, NewAuthorsCount: len(d.NewAuthors), SpendUSD: d.SpendUSD, SpendMissingCalls: d.SpendMissingCalls}
	for _, n := range d.Networks {
		nd := notify.SocialNetworkDigest{Network: string(n.Network), Title: n.Title, Mentions: n.Mentions, Top: []notify.SocialPost{}}
		for _, m := range n.Top[:min(3, len(n.Top))] {
			nd.Top = append(nd.Top, notify.SocialPost{Author: authorLabel(m.Network, m.AuthorHandle, m.AuthorName), Text: excerpt(m.Text, 140), URL: m.URL, Engagement: m.Engagement.Total})
		}
		p.Networks = append(p.Networks, nd)
	}
	for _, a := range d.NewAuthors[:min(10, len(d.NewAuthors))] {
		p.NewAuthors = append(p.NewAuthors, authorLabel(a.Network, a.Handle, a.Name))
	}
	return p
}

// authorLabel is how a message names an author: @handle on X, u/handle on
// Reddit, the name on LinkedIn, whose handles are profile slugs.
func authorLabel(n Network, handle, name string) string {
	switch {
	case n == LinkedIn && name != "":
		return name
	case handle == "":
		return name
	case n == YouTube && name != "":
		return name
	case n == X, n == Threads, n == Bluesky:
		return "@" + handle
	case n == Reddit:
		return "u/" + handle
	}
	return handle
}

func excerpt(s string, n int) string {
	r := []rune(s)
	for i, c := range r {
		if c == '\n' {
			r = r[:i]
			break
		}
	}
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}
