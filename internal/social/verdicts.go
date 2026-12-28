package social

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
)

// judge runs every pattern over a post m under the filters f. It is all a
// read does that is slow, so social_verdict stores its results. What is
// cheap, or what one click changes (accounts left out, decisions,
// subreddits), stays in the read. A post its topics hide needs no
// evidence, and one with direct evidence needs no vocabulary. OFFSET 0
// keeps PostgreSQL from running a pattern again for each reference.
const judge = `SELECT t.excluded, t.off_topic, d.direct, CASE WHEN d.direct IS NULL AND t.excluded IS NULL AND NOT t.off_topic THEN ` + contextReason + ` END AS context
	FROM (SELECT
		CASE WHEN f.excluded_topics IS NOT NULL THEN
			(SELECT 'topic ' || t.label FROM unnest(f.excluded_labels, f.excluded_topics) t(label, pattern)
				WHERE m.text ~* t.pattern LIMIT 1) END AS excluded,
		coalesce(m.text !~* ALL(f.required_topics), false) AS off_topic OFFSET 0) t
	CROSS JOIN LATERAL (SELECT CASE WHEN t.excluded IS NULL AND NOT t.off_topic THEN coalesce(
		CASE WHEN strpos(m.text, '.') > 0 OR cardinality(m.linked_hosts) > 0
			THEN 'Domain · ' || (regexp_match(m.text || ' ' || array_to_string(m.linked_hosts, ' '), @domains, 'i'))[1] END,
		CASE WHEN strpos(m.text, '@') > 0 THEN 'Tagged · ' || (regexp_match(m.text, @handles, 'i'))[1] END,
		'Name · ' || (regexp_match(m.text, @phrases, 'i'))[1]) END AS direct OFFSET 0) d`

// contextReason is the only evidence that varies with the matching mode.
const contextReason = `coalesce(
	'Topic · ' || (regexp_match(m.text, @topics, 'i'))[1],
	'Product · ' || (regexp_match(m.text, @products, 'i'))[1])`

// storedVerdict joins the stored results that still hold: made by the
// same patterns, from the post as it is now. A fetch sets last_seen_at
// whenever it writes a post, also in a release without this table.
const storedVerdict = `
	LEFT JOIN social_verdict v ON v.mention_id = m.id AND v.rules = f.rules AND v.seen_at = m.last_seen_at`

// verdict is judge's results as j, taken from the stored verdict where it
// holds, so a read never depends on a refresh having run. Without OFFSET 0
// the condition is checked only after the patterns have run.
const verdict = storedVerdict + `
	LEFT JOIN LATERAL (SELECT * FROM (` + judge + `) p WHERE v.mention_id IS NULL OFFSET 0) n ON true
	CROSS JOIN LATERAL (SELECT coalesce(v.excluded, n.excluded) AS excluded, coalesce(v.off_topic, n.off_topic) AS off_topic,
		coalesce(v.direct, n.direct) AS direct, coalesce(v.context, n.context) AS context) j`

// fingerprint identifies the patterns in args and the SQL that applies
// them, so a release that changes either never uses the other's results.
func fingerprint(args pgx.NamedArgs) string {
	h := sha256.New()
	fmt.Fprintf(h, "%q", judge)
	for _, k := range []string{"domains", "handles", "phrases", "topics", "products"} {
		if p := args[k].(*string); p != nil {
			fmt.Fprintf(h, "%s=%q", k, *p)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// verdictBatch keeps each statement of a refresh short.
const verdictBatch = 1000

// refreshVerdicts stores the results that reads would otherwise work out
// each time. Each batch stands alone: a refresh cut off, or overtaken by
// an edit or a fetch, leaves rows that hold and rows that reads ignore,
// and the next tick finishes the work.
func (s *Service) refreshVerdicts(ctx context.Context) error {
	profile, err := s.matching(ctx)
	if err != nil {
		return err
	}
	args := profile.args()
	rows, err := s.db.Query(ctx, `SELECT m.id FROM social_mention m CROSS JOIN (`+filterSet+`) f`+storedVerdict+`
		WHERE v.mention_id IS NULL ORDER BY m.id DESC`, args)
	if err != nil {
		return err
	}
	stale, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for ids := range slices.Chunk(stale, verdictBatch) {
		args["ids"] = ids
		if _, err := s.db.Exec(ctx, `INSERT INTO social_verdict (mention_id, rules, seen_at, excluded, off_topic, direct, context)
			SELECT m.id, f.rules, m.last_seen_at, j.excluded, j.off_topic, j.direct, j.context
			FROM social_mention m CROSS JOIN (`+filterSet+`) f CROSS JOIN LATERAL (`+judge+`) j
			WHERE m.id = ANY(@ids)
			ON CONFLICT (mention_id) DO UPDATE SET rules = excluded.rules, seen_at = excluded.seen_at,
				excluded = excluded.excluded, off_topic = excluded.off_topic, direct = excluded.direct, context = excluded.context`, args); err != nil {
			return err
		}
	}
	return nil
}
