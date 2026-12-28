// Package results reads what checks recorded, shaped for the screens and
// for agents: runs with their spend and success rates, answers, run
// compare, a question's history, mention and citation rates, share of
// mentions, gaps, and a content brief per question.
//
// Everything is plotted by run, not by day. A series is one surface and
// model pair on one endpoint at one fidelity: changing the endpoint or the
// fidelity starts a new series, and no number here averages across series.
package results

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/engines"
	"github.com/unkeyed/byname/internal/panel"
)

type Service struct {
	db db.Pool

	sources     reads[rangeKey, Sources]
	prompts     reads[rangeKey, Prompts]
	engines     reads[engineKey, Engine]
	rates       reads[rangeKey, []RateSeries]
	share       reads[rangeKey, []ShareSeries]
	summary     reads[rangeKey, []RunSummary]
	competitors reads[rangeKey, Competitors]
	others      reads[rangeKey, OtherBrands]
	runs        reads[RunsQuery, []Run]
	gaps        reads[runKey, Gaps]
	questions   reads[runKey, QuestionTable]

	uncounted chan struct{}
}

func New(db db.Pool) *Service { return &Service{db: db, uncounted: make(chan struct{}, 1)} }

// Run is one check with what it cost and how each endpoint did.
type Run struct {
	ID                 int64      `json:"id"`
	Status             string     `json:"status"`
	Trigger            string     `json:"trigger"`
	QuestionSetID      int64      `json:"question_set_id"`
	QuestionSetVersion int        `json:"question_set_version"`
	QueuedAt           time.Time  `json:"queued_at"`
	StartedAt          *time.Time `json:"started_at"`
	FinishedAt         *time.Time `json:"finished_at"`
	SpendUSD           float64    `json:"spend_usd"`
	// SpendMissingCalls counts answered calls that reported no cost. Their
	// cost is unknown, not $0.
	SpendMissingCalls int `json:"spend_missing_calls"`
	Calls             int `json:"calls" jsonschema:"answers stored, failed ones included"`
	Succeeded         int `json:"succeeded" jsonschema:"answers that did not fail"`
	// Scored, Mentioned and Cited leave out answers that count in no
	// score, such as those to a question that names your brand.
	Scored      int             `json:"scored" jsonschema:"answers that did not fail and count in scores"`
	Mentioned   int             `json:"mentioned" jsonschema:"of the scored answers, those that named you"`
	Cited       int             `json:"cited" jsonschema:"of the scored answers, those that cited your domains"`
	Error       string          `json:"error" jsonschema:"why the run stopped early, if it did"`
	RefusalCode string          `json:"refusal_code" jsonschema:"Treg's error code when it refused a call"`
	Endpoints   []EndpointStats `json:"endpoints"`
}

// EndpointStats is one endpoint's calls in a run, so a flaky provider
// shows up as a provider problem, not a visibility drop.
type EndpointStats struct {
	Endpoint    string   `json:"endpoint"`
	Calls       int      `json:"calls"`
	Succeeded   int      `json:"succeeded"`
	SuccessRate float64  `json:"success_rate"`
	CostUSD     float64  `json:"cost_usd"`
	MissingCost int      `json:"missing_cost" jsonschema:"answered calls that reported no cost"`
	CostPerCall *float64 `json:"cost_per_call" jsonschema:"over calls that reported a cost; null when none did"`
}

// RunsQuery pages through runs newest first.
type RunsQuery struct {
	Limit int `json:"limit,omitempty" jsonschema:"1 to 200, default 50"`
	// Before lists runs older than this run id.
	Before int64 `json:"before,omitempty"`
}

const runSelect = `SELECT r.id, r.status, r.trigger, r.question_set_id, qs.version, r.queued_at, r.started_at, r.finished_at,
		r.spend_usd::float8, r.spend_missing_calls, coalesce(r.error, ''), coalesce(r.refusal_code, ''),
		count(a.id), count(a.id) FILTER (WHERE a.status <> 'failed'),
		count(a.id) FILTER (WHERE a.status <> 'failed' AND q.counts_in_scores),
		count(a.id) FILTER (WHERE a.mentioned AND q.counts_in_scores), count(a.id) FILTER (WHERE a.cited AND q.counts_in_scores)
	FROM run r JOIN question_set qs ON qs.id = r.question_set_id LEFT JOIN answer a ON a.run_id = r.id
	LEFT JOIN question q ON q.id = a.question_id`

func scanRun(row pgx.CollectableRow) (Run, error) {
	var r Run
	err := row.Scan(&r.ID, &r.Status, &r.Trigger, &r.QuestionSetID, &r.QuestionSetVersion, &r.QueuedAt, &r.StartedAt, &r.FinishedAt,
		&r.SpendUSD, &r.SpendMissingCalls, &r.Error, &r.RefusalCode, &r.Calls, &r.Succeeded, &r.Scored, &r.Mentioned, &r.Cited)
	r.Endpoints = []EndpointStats{}
	return r, err
}

// Runs lists runs newest first.
func (s *Service) Runs(ctx context.Context, q RunsQuery) ([]Run, error) {
	return s.runs.do(ctx, q, func(ctx context.Context) ([]Run, error) {
		return s.readRuns(ctx, q)
	})
}

func (s *Service) readRuns(ctx context.Context, q RunsQuery) ([]Run, error) {
	if q.Limit == 0 {
		q.Limit = 50
	}
	if q.Limit < 1 || q.Limit > 200 {
		return nil, fmt.Errorf("%w: limit must be 1 to 200", core.ErrInvalid)
	}
	// Page the runs before aggregating their answers. The dashboard polls
	// this list while a check is in progress.
	rows, err := s.db.Query(ctx, runSelect+` WHERE r.id IN (
		SELECT id FROM run WHERE $1::bigint = 0 OR id < $1 ORDER BY id DESC LIMIT $2
	) GROUP BY r.id, qs.version ORDER BY r.id DESC`, q.Before, q.Limit)
	if err != nil {
		return nil, err
	}
	runs, err := pgx.CollectRows(rows, scanRun)
	if err != nil {
		return nil, err
	}
	return runs, s.addEndpoints(ctx, runs)
}

// Run is one run by id.
func (s *Service) Run(ctx context.Context, id int64) (Run, error) {
	rows, err := s.db.Query(ctx, runSelect+` WHERE r.id = $1 GROUP BY r.id, qs.version`, id)
	if err != nil {
		return Run{}, err
	}
	runs, err := pgx.CollectRows(rows, scanRun)
	if err != nil {
		return Run{}, err
	}
	if len(runs) == 0 {
		return Run{}, fmt.Errorf("%w: no run %d", core.ErrNotFound, id)
	}
	return runs[0], s.addEndpoints(ctx, runs)
}

// runSet validates a run without aggregating costs and endpoint statistics.
func (s *Service) runSet(ctx context.Context, id int64) (set int64, version int, err error) {
	err = s.db.QueryRow(ctx, `SELECT q.id, q.version FROM run r JOIN question_set q ON q.id = r.question_set_id WHERE r.id = $1`, id).Scan(&set, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		err = fmt.Errorf("%w: no run %d", core.ErrNotFound, id)
	}
	return set, version, err
}

func (s *Service) addEndpoints(ctx context.Context, runs []Run) error {
	if len(runs) == 0 {
		return nil
	}
	ids := make([]int64, len(runs))
	byID := map[int64]*Run{}
	for i := range runs {
		ids[i] = runs[i].ID
		byID[runs[i].ID] = &runs[i]
	}
	rows, err := s.db.Query(ctx, `SELECT run_id, endpoint, count(*), count(*) FILTER (WHERE status <> 'failed'),
			coalesce(sum(cost_usd), 0)::float8, count(*) FILTER (WHERE cost_usd IS NULL AND status <> 'failed'),
			(sum(cost_usd) / nullif(count(cost_usd), 0))::float8
		FROM answer WHERE run_id = ANY($1) GROUP BY run_id, endpoint ORDER BY run_id, endpoint`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var e EndpointStats
		if err := rows.Scan(&id, &e.Endpoint, &e.Calls, &e.Succeeded, &e.CostUSD, &e.MissingCost, &e.CostPerCall); err != nil {
			return err
		}
		e.SuccessRate = float64(e.Succeeded) / float64(e.Calls)
		byID[id].Endpoints = append(byID[id].Endpoints, e)
	}
	return rows.Err()
}

type QuestionRef struct {
	ID    int64  `json:"id"`
	Group string `json:"group"`
	Text  string `json:"text"`
	// CountsInScores is false for a question that names your brand, unless
	// someone counted it anyway. Its answers are shown, and left out of
	// every score.
	CountsInScores bool `json:"counts_in_scores" jsonschema:"false when its answers are left out of scores, as for a question that names your brand"`
}

// PairRef names a surface and model pair. Model is empty on app surfaces.
type PairRef struct {
	ID      int64           `json:"id"`
	Surface engines.Surface `json:"surface"`
	Model   string          `json:"model"`
}

type Mention struct {
	BrandID int64           `json:"brand_id"`
	Name    string          `json:"name"`
	Kind    panel.BrandKind `json:"kind"`
	// Position is the order of first mention among non-technology brands,
	// null for a technology.
	Position *int `json:"position"`
}

// AnswerSummary is one answer as the answers list shows it.
type AnswerSummary struct {
	ID            int64       `json:"id"`
	RunID         int64       `json:"run_id"`
	Question      QuestionRef `json:"question"`
	Pair          PairRef     `json:"pair"`
	Sample        int         `json:"sample" jsonschema:"which of the times the check asked this question on this pair, from 1"`
	Endpoint      string      `json:"endpoint"`
	Fidelity      string      `json:"fidelity"`
	ReportedModel string      `json:"reported_model"`
	Status        string      `json:"status" jsonschema:"ok, no_answer (the surface showed no AI answer) or failed"`
	Error         string      `json:"error"`
	Attempts      int         `json:"attempts"`
	Mentioned     bool        `json:"mentioned"`
	Cited         bool        `json:"cited"`
	Position      *int        `json:"position"`
	CostUSD       *float64    `json:"cost_usd" jsonschema:"null when the call reported no cost"`
	CitationCount int         `json:"citation_count"`
	Mentions      []Mention   `json:"mentions"`
	// Others are the brands the answer named that you don't track, in the
	// order it named them. They count in no score.
	Others     []OtherMention `json:"others" jsonschema:"brands the answer named that you don't track, in answer order; they count in no score"`
	AnsweredAt time.Time      `json:"answered_at"`
}

// OtherMention is a brand an answer named that you don't track.
type OtherMention struct {
	BrandID int64  `json:"brand_id"`
	Name    string `json:"name"`
}

// Answer is one answer with its text, raw response and citations.
type Answer struct {
	AnswerSummary
	Text      string          `json:"text"`
	Raw       json.RawMessage `json:"raw" jsonschema:"the provider's response body, null once past raw_retention_days"`
	FanOut    []string        `json:"fan_out" jsonschema:"the engine's own web searches, where the endpoint exposes them"`
	Citations []Citation      `json:"citations"`
	CallID    string          `json:"call_id"`
}

type Citation struct {
	URL    string `json:"url"`
	Domain string `json:"domain"`
	IsSelf bool   `json:"is_self"`
	// Page is what the cited page said the last time Byname read it, null
	// until it has been fetched.
	Page *PageCheck `json:"page"`
}

const answerSelect = `SELECT a.id, a.run_id, q.id, q.group_name, q.text, q.counts_in_scores, m.id, m.surface_key, coalesce(m.model, ''),
		a.sample, a.endpoint, a.fidelity, a.reported_model, a.status, a.error, a.attempts, a.mentioned, a.cited, a.position,
		a.cost_usd::float8, (SELECT count(*) FROM citation c WHERE c.answer_id = a.id), a.answered_at
	FROM answer a JOIN question q ON q.id = a.question_id JOIN surface_model m ON m.id = a.surface_model_id`

func scanAnswer(row pgx.CollectableRow) (AnswerSummary, error) {
	var a AnswerSummary
	err := row.Scan(&a.ID, &a.RunID, &a.Question.ID, &a.Question.Group, &a.Question.Text, &a.Question.CountsInScores, &a.Pair.ID, &a.Pair.Surface, &a.Pair.Model,
		&a.Sample, &a.Endpoint, &a.Fidelity, &a.ReportedModel, &a.Status, &a.Error, &a.Attempts, &a.Mentioned, &a.Cited, &a.Position,
		&a.CostUSD, &a.CitationCount, &a.AnsweredAt)
	a.Mentions, a.Others = []Mention{}, []OtherMention{}
	return a, err
}

// RunAnswers lists a run's answers in question order, then pair, then sample.
func (s *Service) RunAnswers(ctx context.Context, runID int64) ([]AnswerSummary, error) {
	rows, err := s.db.Query(ctx, answerSelect+` WHERE a.run_id = $1 ORDER BY q.ord, m.id, a.sample`, runID)
	if err != nil {
		return nil, err
	}
	answers, err := pgx.CollectRows(rows, scanAnswer)
	if err != nil {
		return nil, err
	}
	if len(answers) == 0 {
		_, _, err := s.runSet(ctx, runID)
		return answers, err
	}
	return answers, s.addMentions(ctx, answers)
}

func (s *Service) addMentions(ctx context.Context, answers []AnswerSummary) error {
	ids := make([]int64, len(answers))
	byID := map[int64]*AnswerSummary{}
	for i := range answers {
		ids[i] = answers[i].ID
		byID[answers[i].ID] = &answers[i]
	}
	rows, err := s.db.Query(ctx, `SELECT bm.answer_id, b.id, b.name, b.kind, bm.position
		FROM brand_mention bm JOIN brand b ON b.id = bm.brand_id
		WHERE bm.answer_id = ANY($1) ORDER BY bm.answer_id, bm.position NULLS LAST, b.name`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var m Mention
		if err := rows.Scan(&id, &m.BrandID, &m.Name, &m.Kind, &m.Position); err != nil {
			return err
		}
		byID[id].Mentions = append(byID[id].Mentions, m)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = s.db.Query(ctx, `SELECT d.answer_id, b.id, b.name FROM discovered_mention d JOIN brand b ON b.id = d.brand_id
		WHERE d.answer_id = ANY($1) AND b.kind = 'untracked' ORDER BY d.answer_id, d.ord`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var o OtherMention
		if err := rows.Scan(&id, &o.BrandID, &o.Name); err != nil {
			return err
		}
		byID[id].Others = append(byID[id].Others, o)
	}
	return rows.Err()
}

// Answer is one answer in full.
func (s *Service) Answer(ctx context.Context, id int64) (Answer, error) {
	return s.answer(ctx, id, true)
}

// AnswerWithoutRaw skips reading the provider response from storage.
func (s *Service) AnswerWithoutRaw(ctx context.Context, id int64) (Answer, error) {
	return s.answer(ctx, id, false)
}

func (s *Service) answer(ctx context.Context, id int64, includeRaw bool) (Answer, error) {
	rows, err := s.db.Query(ctx, answerSelect+` WHERE a.id = $1`, id)
	if err != nil {
		return Answer{}, err
	}
	found, err := pgx.CollectRows(rows, scanAnswer)
	if err != nil {
		return Answer{}, err
	}
	if len(found) == 0 {
		return Answer{}, fmt.Errorf("%w: no answer %d", core.ErrNotFound, id)
	}
	if err := s.addMentions(ctx, found); err != nil {
		return Answer{}, err
	}
	a := Answer{AnswerSummary: found[0], Citations: []Citation{}}
	var raw []byte
	detail := `SELECT text, raw, fan_out, call_id FROM answer WHERE id = $1`
	if !includeRaw {
		detail = `SELECT text, NULL, fan_out, call_id FROM answer WHERE id = $1`
	}
	if err := s.db.QueryRow(ctx, detail, id).Scan(&a.Text, &raw, &a.FanOut, &a.CallID); err != nil {
		return Answer{}, err
	}
	if raw != nil {
		a.Raw = raw
	}
	brands, err := s.brands(ctx)
	if err != nil {
		return Answer{}, err
	}
	kinds := brandKinds(brands)
	rows, err = s.db.Query(ctx, `SELECT c.url, c.domain, c.is_self, p.status, p.fetched_at, p.self_present, coalesce(p.brands_present, '{}'), coalesce(p.error, ''), p.read_by
		FROM citation c LEFT JOIN source_page p ON p.url = c.url WHERE c.answer_id = $1 ORDER BY c.ord`, id)
	if err != nil {
		return Answer{}, err
	}
	a.Citations, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Citation, error) {
		var c Citation
		var status *string
		var fetched *time.Time
		var check PageCheck
		if err := r.Scan(&c.URL, &c.Domain, &c.IsSelf, &status, &fetched, &check.SelfPresent, &check.Brands, &check.Error, &check.ReadBy); err != nil {
			return c, err
		}
		if status != nil {
			check.Status, check.FetchedAt, check.Competitors = *status, *fetched, competitorsIn(check.Brands, kinds)
			c.Page = &check
		}
		return c, nil
	})
	return a, err
}

// Job is one entry of the jobs log.
type Job struct {
	ID         int64      `json:"id"`
	Job        string     `json:"job" jsonschema:"ai_check, model_refresh, source_fetch, search_sync, site_changes, recrawl_watch, verdicts, social_fetch, other_brands (reading answers for other brands), brand_logos or mcp_review (reviewing MCP tool documentation)"`
	Provider   string     `json:"provider" jsonschema:"the search engine a search_sync synced, such as google or bing; empty for other jobs"`
	Trigger    string     `json:"trigger"`
	RunID      *int64     `json:"run_id"`
	Status     string     `json:"status"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	Error      string     `json:"error"`
	SpendUSD   *float64   `json:"spend_usd" jsonschema:"what the job spent: an AI check's answers and its reads for other brands, a job's calls for other brands, an MCP tool review's calls, or the cited pages a source_fetch read through Treg; null for a job that spends nothing"`
}

// Jobs lists the jobs log newest first.
func (s *Service) Jobs(ctx context.Context, limit int) ([]Job, error) {
	if limit == 0 {
		limit = 50
	}
	if limit < 1 || limit > 200 {
		return nil, fmt.Errorf("%w: limit must be 1 to 200", core.ErrInvalid)
	}
	rows, err := s.db.Query(ctx, `SELECT j.id, j.job, coalesce(j.provider, ''), j.trigger, j.run_id, j.status, j.started_at, j.finished_at,
			coalesce(j.error, ''), (CASE WHEN r.id IS NOT NULL THEN r.spend_usd + coalesce((SELECT sum(c.cost_usd) FROM brand_call c WHERE c.run_id = r.id), 0)
				WHEN j.job IN ('other_brands', 'brand_logos') THEN coalesce((SELECT sum(c.cost_usd) FROM brand_call c WHERE c.job_run_id = j.id), 0)
				WHEN j.job = 'mcp_review' THEN coalesce((SELECT sum(c.cost_usd) FROM mcp_review c WHERE c.job_run_id = j.id), 0)
				WHEN j.job = 'source_fetch' THEN (SELECT nullif(sum(c.cost_usd), 0) FROM source_call c WHERE c.job_run_id = j.id) END)::float8
		FROM job_run j LEFT JOIN run r ON r.id = j.run_id ORDER BY j.started_at DESC, j.id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Job, error) {
		var j Job
		return j, r.Scan(&j.ID, &j.Job, &j.Provider, &j.Trigger, &j.RunID, &j.Status, &j.StartedAt, &j.FinishedAt, &j.Error, &j.SpendUSD)
	})
}
