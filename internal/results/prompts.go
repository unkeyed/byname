package results

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/unkeyed/byname/internal/engines"
	"github.com/unkeyed/byname/internal/panel"
)

// RunRef is a run as a column header shows it.
type RunRef struct {
	ID        int64     `json:"id"`
	StartedAt time.Time `json:"started_at"`
}

// DotState is how a question did in one run, over the pairs in scope.
type DotState string

const (
	DotNamed    DotState = "named"     // most answers named you on at least one pair
	DotCited    DotState = "cited"     // on none, but most cited your domains on at least one
	DotNotNamed DotState = "not_named" // some pair answered, none named or cited you
	DotFailed   DotState = "failed"    // every call failed
)

// Dot is one question in one run. It counts pairs; it is not an average.
type Dot struct {
	RunID    int64    `json:"run_id"`
	State    DotState `json:"state"`
	Named    int      `json:"named" jsonschema:"pairs most answers named you on"`
	Answered int      `json:"answered" jsonschema:"pairs whose calls did not all fail"`
}

// PromptRow is one question on the Prompts page.
type PromptRow struct {
	Question QuestionRef `json:"question" jsonschema:"as the latest run asked it"`
	// Answered is how many pairs answered on the latest run, NamedBy the
	// ones most answers named you on.
	Answered     int      `json:"answered"`
	NamedBy      []Series `json:"named_by"`
	BestPosition *int     `json:"best_position" jsonschema:"your best position on the latest run, among the pairs most answers named you on; null when there are none"`
	Instead      []string `json:"instead" jsonschema:"competitors named on the latest run by answers that did not name you, most often first"`
	// Dots line up with Prompts.Runs, null where the question was not asked.
	Dots []*Dot `json:"dots"`
}

// Prompts is every question of the latest run in range with its standing
// there and a dot per run over the range, on the pairs in scope.
type Prompts struct {
	Runs        []RunRef    `json:"runs" jsonschema:"runs in range with answers on the pairs in scope, oldest first"`
	LatestRunID int64       `json:"latest_run_id" jsonschema:"0 when no run in range has answers"`
	Rows        []PromptRow `json:"rows" jsonschema:"in question order"`
}

// Prompts lists the latest run's questions over the runs started since
// (nil for all time) on the pairs in scope. Earlier runs' questions follow
// the question map onto the latest run's versions.
func (s *Service) Prompts(ctx context.Context, since *time.Time, sc Scope) (Prompts, error) {
	if err := sc.check(); err != nil {
		return Prompts{}, err
	}
	return s.prompts.history(ctx, s.db, rangeKey{since: sinceKey(since), scope: sc}, func(ctx context.Context) (Prompts, error) {
		return s.readPrompts(ctx, since, sc)
	})
}

func (s *Service) readPrompts(ctx context.Context, since *time.Time, sc Scope) (Prompts, error) {
	out := Prompts{Runs: []RunRef{}, Rows: []PromptRow{}}
	// Only the latest run needs full answers with brand mentions. Older
	// runs contribute one tally per question and series.
	latest := `a.run_id = (SELECT max(a.run_id)` + answersFrom + scopedWhere + `) AND ` + pairFilter
	answers, err := s.scoredAnswers(ctx, latest, since, string(sc.Surface), sc.Model)
	if err != nil || len(answers) == 0 {
		return out, err
	}
	brands, err := s.brands(ctx)
	if err != nil {
		return out, err
	}
	out.LatestRunID = answers[0].runID
	current := map[panel.QuestionID][]scoredAnswer{}
	for _, a := range answers {
		current[a.question] = append(current[a.question], a)
	}
	ids := slices.Collect(maps.Keys(current))
	refs, err := s.orderedQuestions(ctx, ids)
	if err != nil {
		return out, err
	}
	runs, history, err := s.promptHistory(ctx, since, sc, ids, out.LatestRunID)
	if err != nil {
		return out, err
	}
	out.Runs = append(runs, RunRef{ID: out.LatestRunID, StartedAt: answers[0].started})
	for _, ref := range refs {
		q := panel.QuestionID(ref.ID)
		row := PromptRow{Question: ref, NamedBy: []Series{}, Dots: make([]*Dot, len(out.Runs))}
		for i, run := range runs {
			row.Dots[i] = history[q][run.ID]
		}
		dot := &Dot{RunID: out.LatestRunID}
		for _, cell := range cellsBy(current[q], bySeries) {
			t := panel.TallyOf(scoredOf(cell))
			dot.add(t)
			if t.Mentioned() {
				row.NamedBy = append(row.NamedBy, cell[0].series)
			}
			if p := t.Position; p > 0 && (row.BestPosition == nil || p < *row.BestPosition) {
				row.BestPosition = &p
			}
		}
		row.Dots[len(runs)] = dot
		row.Answered = dot.Answered
		row.Instead = namedInstead(current[q], brands)
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

// add incorporates one series. A mention wins over a citation, which
// wins over an ordinary answer. Failed calls do not vote.
func (d *Dot) add(t panel.Tally) {
	if t.Answered > 0 {
		d.Answered++
	}
	if t.Mentioned() {
		d.Named++
	}
	switch {
	case d.Named > 0:
		d.State = DotNamed
	case t.MostlyCited() || d.State == DotCited:
		d.State = DotCited
	case d.Answered > 0:
		d.State = DotNotNamed
	default:
		d.State = DotFailed
	}
}

// Follow all the current questions back through edits in one pass. The
// left join keeps a column even for a run where every question was retired.
func (s *Service) promptHistory(ctx context.Context, since *time.Time, sc Scope, ids []panel.QuestionID, latest int64) ([]RunRef, map[panel.QuestionID]map[int64]*Dot, error) {
	rows, err := s.db.Query(ctx, `WITH RECURSIVE lineage (origin, qid) AS (
			SELECT id, id FROM question WHERE id = ANY($4)
			UNION
			SELECT l.origin, m.old_question_id FROM lineage l JOIN `+questionLinks+` m ON m.new_question_id = l.qid
		)
		SELECT a.run_id, coalesce(r.started_at, r.queued_at), coalesce(l.origin, 0),
			count(*) FILTER (WHERE a.status <> 'failed'),
			count(*) FILTER (WHERE a.status <> 'failed' AND a.mentioned),
			count(*) FILTER (WHERE a.status <> 'failed' AND a.cited)`+
		answersFrom+`LEFT JOIN lineage l ON l.qid = a.question_id`+scopedWhere+`AND a.run_id < $5
		GROUP BY 1, 2, 3, a.surface_model_id, a.endpoint, a.fidelity ORDER BY 1`, since, string(sc.Surface), sc.Model, ids, latest)
	if err != nil {
		return nil, nil, err
	}
	var runs []RunRef
	history := map[panel.QuestionID]map[int64]*Dot{}
	var r RunRef
	var q panel.QuestionID
	var tally panel.Tally
	_, err = pgx.ForEachRow(rows, []any{&r.ID, &r.StartedAt, &q, &tally.Answered, &tally.Named, &tally.Cited}, func() error {
		if len(runs) == 0 || runs[len(runs)-1].ID != r.ID {
			runs = append(runs, r)
		}
		if q == 0 {
			return nil
		}
		if history[q] == nil {
			history[q] = map[int64]*Dot{}
		}
		if history[q][r.ID] == nil {
			history[q][r.ID] = &Dot{RunID: r.ID}
		}
		history[q][r.ID].add(tally)
		return nil
	})
	return runs, history, err
}

// namedInstead is the competitors named by the answers that did not name
// you, most often first, then by name.
func namedInstead(answers []scoredAnswer, brands []panel.Brand) []string {
	byID := map[panel.BrandID]panel.Brand{}
	for _, b := range brands {
		byID[b.ID] = b
	}
	seen := map[panel.BrandID]int{}
	for _, a := range answers {
		if a.scored.Mentioned || a.scored.Status == engines.StatusFailed {
			continue
		}
		for _, m := range a.scored.Mentions {
			if byID[m.Brand].Kind == panel.KindCompetitor {
				seen[m.Brand]++
			}
		}
	}
	ids := slices.Collect(maps.Keys(seen))
	slices.SortFunc(ids, func(a, b panel.BrandID) int {
		return cmp.Or(cmp.Compare(seen[b], seen[a]), cmp.Compare(byID[a].Name, byID[b].Name))
	})
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = byID[id].Name
	}
	return out
}
