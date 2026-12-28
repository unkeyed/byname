package results

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// OtherBrands is every brand the answers in range named that you don't
// track, most named first. None of it counts in any score.
type OtherBrands struct {
	Answered int `json:"answered" jsonschema:"answers in range that did not fail, the N in named in M of N answers"`
	Read     int `json:"read" jsonschema:"of those, answers read for other brands; an unread answer names none here yet"`
	// LatestRun is the newest check in range, and PreviousRun the check
	// before it, which each brand's change is against.
	LatestRun   int64 `json:"latest_run" jsonschema:"the newest check in range, 0 when none"`
	PreviousRun int64 `json:"previous_run" jsonschema:"the check before latest_run on these AI apps, 0 when latest_run is the first"`
	Hidden      int   `json:"hidden" jsonschema:"brands someone marked as not a competitor; list them with GET /v1/other-brands/hidden"`
	// MinQuestions is how many different questions' answers must offer a
	// brand as a choice before it is listed.
	MinQuestions int          `json:"min_questions" jsonschema:"a brand is listed once answers to at least this many different questions offered it as a choice"`
	Brands       []OtherBrand `json:"brands"`
}

// OtherBrand is one brand you don't track and how often answers named it.
type OtherBrand struct {
	BrandID int64  `json:"brand_id"`
	Name    string `json:"name"`
	Domain  string `json:"domain"`
	Named   int    `json:"named" jsonschema:"answers in range that named it"`
	// Latest and Previous are the answers that named it in the latest
	// check and the one before; Change is their difference, null when
	// there is no check before.
	Latest    int             `json:"latest" jsonschema:"answers in the latest check that named it"`
	Previous  int             `json:"previous" jsonschema:"answers in the check before that named it"`
	Change    *int            `json:"change" jsonschema:"latest minus previous, null when the latest check is the first"`
	Questions []QuestionNamed `json:"questions" jsonschema:"the questions whose answers named it most, at most 3"`
}

// QuestionNamed is a question and how many of its answers named a brand.
type QuestionNamed struct {
	QuestionID int64  `json:"question_id"`
	Text       string `json:"text"`
	Named      int    `json:"named"`
}

// OtherBrands adds up the answers in range (since, nil for all time) on the
// AI apps in scope that named each untracked brand, counting only answers
// that count in scores, like Competitors.
func (s *Service) OtherBrands(ctx context.Context, since *time.Time, sc Scope) (OtherBrands, error) {
	if err := sc.check(); err != nil {
		return OtherBrands{}, err
	}
	return s.others.history(ctx, s.db, rangeKey{since: sinceKey(since), scope: sc}, func(ctx context.Context) (OtherBrands, error) {
		return s.readOtherBrands(ctx, since, sc)
	})
}

func (s *Service) readOtherBrands(ctx context.Context, since *time.Time, sc Scope) (OtherBrands, error) {
	out := OtherBrands{Brands: []OtherBrand{}}
	runs, pairs, err := s.othersScope(ctx, since, sc)
	if err != nil {
		return out, err
	}
	err = s.db.QueryRow(ctx, `WITH t AS (SELECT count(*) FILTER (WHERE a.status <> 'failed') AS answered,
				count(*) FILTER (WHERE a.status <> 'failed' AND EXISTS (SELECT 1 FROM brand_call c WHERE c.purpose = 'find' AND c.answer_id = a.id AND c.status = 'ok')) AS read,
				coalesce(max(a.run_id), 0) AS latest`+othersFrom+othersWhere+`)
		SELECT answered, read, latest,
			coalesce((SELECT r.id FROM run r WHERE r.id < latest AND EXISTS (SELECT 1 FROM answer a WHERE a.run_id = r.id AND `+othersPairs+`)
				ORDER BY r.id DESC LIMIT 1), 0),
			(SELECT count(*) FROM brand WHERE kind = 'hidden'), (SELECT other_brands_min_questions FROM instance_settings)
		FROM t`, runs, pairs).
		Scan(&out.Answered, &out.Read, &out.LatestRun, &out.PreviousRun, &out.Hidden, &out.MinQuestions)
	if err != nil || out.LatestRun == 0 {
		return out, err
	}
	// A brand is listed once answers to enough different questions offered
	// it as a choice; one named only as a tool or an example never is. The
	// answers are counted once, by brand and question, and everything about
	// a brand adds up from its questions. Versions of a question can share
	// their words, so the id settles what the text leaves tied.
	const top = ` ORDER BY o.named DESC, q.text COLLATE "C", q.id))[1:3]`
	rows, err := s.db.Query(ctx, `WITH offered AS (
			SELECT d.brand_id, a.question_id, count(*) AS named, count(*) FILTER (WHERE a.run_id = $3) AS latest`+
		othersFrom+offeredIn+othersWhere+`AND a.status <> 'failed' GROUP BY 1, 2
		), previous AS (
			SELECT d.brand_id, count(*) AS named`+othersFrom+offeredIn+` WHERE a.run_id = $4 AND `+othersPairs+`AND a.status <> 'failed' GROUP BY 1
		)
		SELECT b.id, b.name, coalesce(b.domains[1], ''), sum(o.named)::bigint, sum(o.latest)::bigint, coalesce(max(p.named), 0),
			(array_agg(q.id`+top+`, (array_agg(q.text`+top+`, (array_agg(o.named`+top+`
		FROM offered o JOIN question q ON q.id = o.question_id JOIN brand b ON b.id = o.brand_id AND b.kind = 'untracked'
			LEFT JOIN previous p ON p.brand_id = b.id
		GROUP BY b.id HAVING count(*) >= $5 ORDER BY 4 DESC, lower(b.name)`,
		runs, pairs, out.LatestRun, out.PreviousRun, out.MinQuestions)
	if err != nil {
		return out, err
	}
	var b OtherBrand
	var ids []int64
	var texts []string
	var named []int
	_, err = pgx.ForEachRow(rows, []any{&b.BrandID, &b.Name, &b.Domain, &b.Named, &b.Latest, &b.Previous, &ids, &texts, &named}, func() error {
		if out.PreviousRun != 0 {
			b.Change = new(b.Latest - b.Previous)
		}
		b.Questions = make([]QuestionNamed, len(ids))
		for i := range ids {
			b.Questions[i] = QuestionNamed{QuestionID: ids[i], Text: texts[i], Named: named[i]}
		}
		out.Brands = append(out.Brands, b)
		return nil
	})
	return out, err
}

// othersFrom and othersWhere select the answers that count in scores, of
// the runs in $1 on the pairs in $2, each null for all. offeredIn, between
// them, joins the brands an answer offered as a choice.
const (
	othersFrom  = ` FROM answer a JOIN question q ON q.id = a.question_id AND q.counts_in_scores `
	offeredIn   = `JOIN discovered_mention d ON d.answer_id = a.id AND d.offered IS NOT FALSE `
	othersPairs = `($2::bigint[] IS NULL OR a.surface_model_id = ANY($2)) `
	othersWhere = ` WHERE ($1::bigint[] IS NULL OR a.run_id = ANY($1)) AND ` + othersPairs
)

// othersScope looks up the runs and pairs in scope, nil for all. Given a
// start time instead, Postgres guesses that a third of all answers match
// and reads the whole table to find a month of them.
func (s *Service) othersScope(ctx context.Context, since *time.Time, sc Scope) (runs, pairs []int64, err error) {
	if since == nil && sc == (Scope{}) {
		return nil, nil, nil
	}
	err = s.db.QueryRow(ctx, `SELECT CASE WHEN $1::timestamptz IS NOT NULL THEN ARRAY(SELECT id FROM run WHERE coalesce(started_at, queued_at) >= $1) END,
			CASE WHEN $2::text <> '' OR $3::text <> '' THEN ARRAY(SELECT m.id FROM surface_model m WHERE `+pairFilter+`) END`,
		since, string(sc.Surface), sc.Model).Scan(&runs, &pairs)
	return runs, pairs, err
}

// HiddenBrand is a found brand someone marked as not a competitor.
type HiddenBrand struct {
	BrandID int64  `json:"brand_id"`
	Name    string `json:"name"`
	Domain  string `json:"domain"`
	Named   int    `json:"named" jsonschema:"answers that named it, over all time"`
}

// HiddenBrands lists the brands marked as not a competitor, by name.
func (s *Service) HiddenBrands(ctx context.Context) ([]HiddenBrand, error) {
	rows, err := s.db.Query(ctx, `SELECT b.id, b.name, coalesce(b.domains[1], ''),
			(SELECT count(*) FROM discovered_mention d WHERE d.brand_id = b.id)
		FROM brand b WHERE b.kind = 'hidden' ORDER BY lower(b.name)`)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (HiddenBrand, error) {
		var h HiddenBrand
		return h, r.Scan(&h.BrandID, &h.Name, &h.Domain, &h.Named)
	})
	if errors.Is(err, pgx.ErrNoRows) || out == nil {
		out = []HiddenBrand{}
	}
	return out, err
}
