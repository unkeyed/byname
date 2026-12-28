package results

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/engines"
	"github.com/unkeyed/byname/internal/panel"
)

// Line names one chart line: a surface, or one of its pairs, on one
// endpoint at one fidelity. A surface line combines its models' answers,
// which all share the fidelity, so the engine view never mixes fidelity
// labels.
type Line struct {
	Surface  engines.Surface `json:"surface" jsonschema:"a surface key, such as claude_code"`
	PairID   int64           `json:"pair_id,omitempty" jsonschema:"one pair of the surface; omit for the surface line, which combines its models"`
	Endpoint string          `json:"endpoint" jsonschema:"the line's endpoint, as a series reports it"`
	Fidelity string          `json:"fidelity" jsonschema:"app, model_match or approximation"`
}

var fidelities = []string{"app", "model_match", "approximation"}

func (l Line) check() error {
	if _, ok := engines.Lookup(l.Surface); !ok {
		return fmt.Errorf("%w: surface %q is not a surface key; list them with GET /v1/surfaces", core.ErrInvalid, l.Surface)
	}
	if l.Endpoint == "" || !slices.Contains(fidelities, l.Fidelity) {
		return fmt.Errorf("%w: a line needs its endpoint and its fidelity (app, model_match or approximation), as a series reports them", core.ErrInvalid)
	}
	return nil
}

// EnginePrompt is one question on the line in the latest run.
type EnginePrompt struct {
	Question QuestionRef `json:"question"`
	// AnswerID is the answer to open: the best placed one when the line
	// combines models.
	AnswerID int64    `json:"answer_id"`
	Position *int     `json:"position" jsonschema:"your best position on the line, among pairs most answers named you on; null when there are none"`
	Cited    bool     `json:"cited" jsonschema:"most answers cited your domains on a pair of the line"`
	Instead  []string `json:"instead" jsonschema:"competitors named by answers that did not name you, most often first"`
}

// Engine is the engine drawer: one line's standing on its latest run in
// range, its visibility per run, and the brands it names.
type Engine struct {
	Series
	Models      []string `json:"models" jsonschema:"the models the line combines; none on an app surface"`
	Runs        int      `json:"runs" jsonschema:"runs in range with answers on the line"`
	LatestRunID int64    `json:"latest_run_id" jsonschema:"0 when the line has no answers in range"`
	Answered    int      `json:"answered" jsonschema:"answers on the latest run that did not fail"`
	Named       int      `json:"named" jsonschema:"of those, answers that named you"`
	// Visibility is named over answered on the latest run, the line's
	// mention rate; null when none answered.
	Visibility      *float64        `json:"visibility"`
	Prompts         int             `json:"prompts" jsonschema:"questions the line answered on the latest run"`
	VisiblePrompts  int             `json:"visible_prompts" jsonschema:"of those, questions most answers named you on, on a pair of the line"`
	AveragePosition *float64        `json:"average_position" jsonschema:"your mean position over the latest run's answers that named you; null when none did"`
	Points          []RatePoint     `json:"points" jsonschema:"visibility per run, oldest first"`
	Ranking         []BrandStanding `json:"ranking" jsonschema:"you and every competitor the line named over the range, most mentioned first; technologies left out"`
	NotMentioned    []EnginePrompt  `json:"not_mentioned" jsonschema:"latest run questions it did not name you on"`
	Visible         []EnginePrompt  `json:"visible" jsonschema:"latest run questions it named you on, best position first"`
}

// Engine reads one line over the runs started since (nil for all time).
// Answers that count in no score are left out of all of it.
func (s *Service) Engine(ctx context.Context, since *time.Time, l Line) (Engine, error) {
	if err := l.check(); err != nil {
		return Engine{}, err
	}
	return s.engines.history(ctx, s.db, engineKey{sinceKey(since), l}, func(ctx context.Context) (Engine, error) {
		return s.readEngine(ctx, since, l)
	})
}

func (s *Service) readEngine(ctx context.Context, since *time.Time, l Line) (Engine, error) {
	out := Engine{Series: Series{Pair: PairRef{ID: l.PairID, Surface: l.Surface}, Endpoint: l.Endpoint, Fidelity: l.Fidelity},
		Models: []string{}, Points: []RatePoint{}, Ranking: []BrandStanding{}, NotMentioned: []EnginePrompt{}, Visible: []EnginePrompt{}}
	// Full answers, fan-out and mention lists are only needed for the
	// latest check. Fold older runs in Postgres so working memory scales
	// with runs and brands, even on a line with many models and samples.
	args := []any{l.Surface, l.PairID, l.Endpoint, l.Fidelity, since}
	latestWhere := "a.run_id = (SELECT max(a.run_id)" + scopedFrom + " WHERE " + engineRange + ") AND " + engineLine + counted
	answers, err := s.scoredAnswers(ctx, latestWhere, args...)
	if err != nil {
		return out, err
	}
	if len(answers) > 0 {
		out.LatestRunID = answers[0].runID
		if l.PairID != 0 {
			out.Pair = answers[0].series.Pair
		}
	}
	brands, counts, err := s.engineHistory(ctx, &out, append(args, out.LatestRunID))
	if err != nil {
		return out, err
	}
	for _, a := range answers {
		p := out.point(a.runID, a.started, a.series.Pair.Model)
		p.Calls++
		if a.scored.Status == engines.StatusFailed {
			continue
		}
		p.Answered++
		if a.scored.Mentioned {
			p.Mentioned++
		}
		if a.scored.Cited {
			p.Cited++
		}
		for _, m := range a.scored.Mentions {
			counts[m.Brand]++
		}
	}
	slices.Sort(out.Models)
	for i := range out.Points {
		p := &out.Points[i]
		if p.Answered > 0 {
			p.MentionRate = new(float64(p.Mentioned) / float64(p.Answered))
			p.CitationRate = new(float64(p.Cited) / float64(p.Answered))
		}
		p.MentionBand, p.CitationBand = panel.Wilson(p.Mentioned, p.Answered), panel.Wilson(p.Cited, p.Answered)
	}
	mentions := 0
	for _, b := range brands {
		n := counts[b.ID]
		if n > 0 || b.Kind == panel.KindSelf {
			out.Ranking = append(out.Ranking, BrandStanding{BrandID: int64(b.ID), Name: b.Name, Kind: b.Kind, Mentions: n})
			mentions += n
		}
	}
	if mentions > 0 {
		for i := range out.Ranking {
			out.Ranking[i].Share = float64(out.Ranking[i].Mentions) / float64(mentions)
		}
	}
	rankBrands(out.Ranking)
	out.Runs = len(out.Points)
	if out.Runs == 0 {
		return out, nil
	}

	latest := out.Points[len(out.Points)-1]
	out.Answered, out.Named, out.Visibility = latest.Answered, latest.Mentioned, latest.MentionRate
	byQuestion := map[panel.QuestionID][]scoredAnswer{}
	var order []panel.QuestionID
	positions, sum := 0, 0
	for _, a := range answers {
		if a.scored.Status == engines.StatusFailed {
			continue
		}
		if _, ok := byQuestion[a.question]; !ok {
			order = append(order, a.question)
		}
		byQuestion[a.question] = append(byQuestion[a.question], a)
		if a.scored.Position > 0 {
			positions++
			sum += a.scored.Position
		}
	}
	if positions > 0 {
		out.AveragePosition = new(float64(sum) / float64(positions))
	}
	refs, err := s.questionRefs(ctx, order)
	if err != nil {
		return out, err
	}
	out.Prompts = len(order)
	for _, q := range order {
		group := byQuestion[q]
		ep := EnginePrompt{Question: refs[q], AnswerID: group[0].id, Instead: namedInstead(group, brands)}
		for _, cell := range cellsBy(group, bySeries) {
			t := panel.TallyOf(scoredOf(cell))
			ep.Cited = ep.Cited || t.MostlyCited()
			if !t.Mentioned() {
				continue
			}
			for _, a := range cell {
				if p := a.scored.Position; p > 0 && (ep.Position == nil || p < *ep.Position) {
					ep.Position, ep.AnswerID = &p, a.id
				}
			}
		}
		if ep.Position != nil {
			out.VisiblePrompts++
			out.Visible = append(out.Visible, ep)
		} else {
			out.NotMentioned = append(out.NotMentioned, ep)
		}
	}
	slices.SortStableFunc(out.Visible, func(a, b EnginePrompt) int { return cmp.Compare(*a.Position, *b.Position) })
	slices.SortStableFunc(out.NotMentioned, func(a, b EnginePrompt) int { return cmp.Compare(len(b.Instead), len(a.Instead)) })
	return out, nil
}

const (
	engineLine    = `m.surface_key = $1 AND ($2::bigint = 0 OR m.id = $2) AND a.endpoint = $3 AND a.fidelity = $4`
	engineRange   = engineLine + ` AND ($5::timestamptz IS NULL OR coalesce(r.started_at, r.queued_at) >= $5)` + counted
	earlierOnLine = ` WHERE ` + engineRange + ` AND a.run_id < $6 `
)

// point combines the models of a surface line. Rows arrive in run order.
func (e *Engine) point(id int64, started time.Time, model string) *RatePoint {
	if model != "" && !slices.Contains(e.Models, model) {
		e.Models = append(e.Models, model)
	}
	if n := len(e.Points); n == 0 || e.Points[n-1].RunID != id {
		e.Points = append(e.Points, RatePoint{RunID: id, RunStartedAt: started})
	}
	return &e.Points[len(e.Points)-1]
}

// engineHistory excludes the latest run so a check writing new answers
// can't make its headline disagree with the questions shown underneath.
func (s *Service) engineHistory(ctx context.Context, out *Engine, args []any) ([]panel.Brand, map[panel.BrandID]int, error) {
	rows, err := s.db.Query(ctx, `SELECT a.run_id, coalesce(r.started_at, r.queued_at), coalesce(m.model, ''),
			count(*), count(*) FILTER (WHERE a.status <> 'failed'),
			count(*) FILTER (WHERE a.status <> 'failed' AND a.mentioned),
			count(*) FILTER (WHERE a.status <> 'failed' AND a.cited)`+
		scopedFrom+earlierOnLine+`GROUP BY 1, 2, 3 ORDER BY 1`, args...)
	if err != nil {
		return nil, nil, err
	}
	var model string
	var v RatePoint
	_, err = pgx.ForEachRow(rows, []any{&v.RunID, &v.RunStartedAt, &model, &v.Calls, &v.Answered, &v.Mentioned, &v.Cited}, func() error {
		p := out.point(v.RunID, v.RunStartedAt, model)
		p.Calls += v.Calls
		p.Answered += v.Answered
		p.Mentioned += v.Mentioned
		p.Cited += v.Cited
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	rows, err = s.db.Query(ctx, `SELECT b.id, b.name, b.kind, coalesce(n.mentions, 0)
		FROM tracked_brand b LEFT JOIN (
			SELECT bm.brand_id, count(*) AS mentions`+scopedFrom+`JOIN brand_mention bm ON bm.answer_id = a.id`+
		earlierOnLine+`AND a.status <> 'failed' GROUP BY bm.brand_id
		) n ON n.brand_id = b.id WHERE b.kind <> 'technology'`, args...)
	if err != nil {
		return nil, nil, err
	}
	counts := map[panel.BrandID]int{}
	brands, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (panel.Brand, error) {
		var b panel.Brand
		var n int
		err := row.Scan(&b.ID, &b.Name, &b.Kind, &n)
		counts[b.ID] = n
		return b, err
	})
	return brands, counts, err
}

// rankBrands sorts brands most mentioned first and ranks them: 1 for the
// most mentioned, shared by brands with equal mentions, 0 for one never
// named.
func rankBrands(brands []BrandStanding) {
	slices.SortFunc(brands, func(a, b BrandStanding) int {
		return cmp.Or(cmp.Compare(b.Mentions, a.Mentions), cmp.Compare(a.Name, b.Name))
	})
	for i := range brands {
		switch b := &brands[i]; {
		case b.Mentions == 0:
		case i > 0 && brands[i-1].Mentions == b.Mentions:
			b.Rank = brands[i-1].Rank
		default:
			b.Rank = i + 1
		}
	}
}
