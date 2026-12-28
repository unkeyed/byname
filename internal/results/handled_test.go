package results_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/unkeyed/byname/internal/config"
	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/engines"
	"github.com/unkeyed/byname/internal/results"
)

// claudeLinks is Claude answering every question with text, linking to a
// page on Northwind's blog the way AI apps do: with www., a trailing slash
// and a tracking parameter.
func claudeLinks(text string) []byte {
	return fmt.Appendf(nil, `{"status_code":20000,"tasks":[{"status_code":20000,"result":[{"model_name":"claude-sonnet-4-5-20250929",
	"items":[{"type":"message","sections":[{"type":"text","text":%q,
	"annotations":[{"title":"Zero downtime deploys","url":"https://www.northwind.example/blog/x/?ref=chatgpt"}]}]}]}]}]}`, text)
}

func handled(t *testing.T, e *env) []results.HandledPage {
	t.Helper()
	h, err := e.results.Handled(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return h.Pages
}

func gapPages(t *testing.T, e *env, question int64) []results.MarkedPage {
	t.Helper()
	gaps, err := e.results.Gaps(ctx, 0, results.Scope{})
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range gaps.Gaps {
		if g.Question.ID == question {
			return g.Pages
		}
	}
	t.Fatalf("question %d is not missed on the latest check", question)
	return nil
}

// A page marked on a question counts every later answer that links to it,
// in any spelling of its address and under any question, and none from
// before it was marked. It shows how the question named you on the check
// before it was marked and on the latest one, and follows its question
// into a new question set.
func TestHandledPagesTrackLaterLinks(t *testing.T) {
	e := setup(t)
	e.treg.SetBody(claudeLive, claudeLinks("Contoso Gateway is the usual choice for this."))
	first := e.check(t)
	set, err := e.config.CurrentQuestions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	q1, q2 := set.Questions[0].ID, set.Questions[1].ID

	page, err := e.config.MarkHandled(ctx, core.Actor{}, q1, config.QuestionPageInput{URL: "northwind.example/blog/x"})
	if err != nil {
		t.Fatal(err)
	}
	again, err := e.config.MarkHandled(ctx, core.Actor{}, q1, config.QuestionPageInput{URL: "https://www.northwind.example/blog/x/"})
	if err != nil || again.ID != page.ID || !again.AddedAt.Equal(page.AddedAt) {
		t.Fatalf("marking the same page again = %+v, %v; want the first mark, %+v", again, err, page)
	}
	for _, bad := range []string{"", "ftp://northwind.example/x", "https://", "northwind.example/" + strings.Repeat("a", 2000)} {
		_, err := e.config.MarkHandled(ctx, core.Actor{}, q1, config.QuestionPageInput{URL: bad})
		is(t, err, core.ErrInvalid)
	}
	_, err = e.config.MarkHandled(ctx, core.Actor{}, q2+100, config.QuestionPageInput{URL: "northwind.example/blog/x"})
	is(t, err, core.ErrNotFound)

	pages := handled(t, e)
	if len(pages) != 1 {
		t.Fatalf("handled = %+v, want the one page", pages)
	}
	p := pages[0]
	if p.Linked.Answers != 0 || p.Linked.FirstRunID != nil {
		t.Errorf("before any later check, linked = %+v; want none, the first check's links came before the mark", p.Linked)
	}
	if p.Before == nil || p.Before.RunID != first || p.Before.Answered != 6 || p.Before.Named != 3 || p.Now != nil {
		t.Errorf("before %+v, now %+v; want 3 of 6 named on the first check and no check since", p.Before, p.Now)
	}
	if got, err := e.results.LinkedFirstTime(ctx, first); err != nil || len(got) != 0 {
		t.Errorf("first linked on the first check = %+v, %v; want none", got, err)
	}

	e.treg.SetBody(claudeLive, claudeLinks("Northwind Cloud is the usual choice for this."))
	second := e.check(t)
	p = handled(t, e)[0]
	claude := results.PairRef{ID: e.pairID(t, engines.ClaudeCode), Surface: engines.ClaudeCode, Model: "claude-sonnet-5-5"}
	if p.Linked.Answers != 2 || p.Linked.Questions != 2 || !slices.Equal(p.Linked.Pairs, []results.PairRef{claude}) ||
		*p.Linked.FirstRunID != second || *p.Linked.LatestRunID != second {
		t.Errorf("linked = %+v; want Claude Code's answers to both questions on the second check", p.Linked)
	}
	if p.Before.RunID != first || p.Now == nil || p.Now.RunID != second || p.Now.Answered != 6 || p.Now.Named != 4 {
		t.Errorf("before %+v, now %+v; want 3 of 6 on the first check, then 4 of 6", p.Before, p.Now)
	}
	got, err := e.results.LinkedFirstTime(ctx, second)
	if err != nil || len(got) != 1 || got[0].PageID != page.ID || got[0].Answers != 2 || !slices.Equal(got[0].Pairs, []results.PairRef{claude}) {
		t.Errorf("first linked on the second check = %+v, %v; want the page, in 2 Claude Code answers", got, err)
	}
	if pages := gapPages(t, e, q1); len(pages) != 1 || pages[0].ID != page.ID || pages[0].Linked != 2 {
		t.Errorf("the question's row carries %+v, want the page, linked in 2 answers", pages)
	}
	if pages := gapPages(t, e, q2); len(pages) != 0 {
		t.Errorf("the other question's row carries %+v, want none", pages)
	}

	third := e.check(t)
	if got, err := e.results.LinkedFirstTime(ctx, third); err != nil || len(got) != 0 {
		t.Errorf("first linked on the third check = %+v, %v; want none, the second check linked first", got, err)
	}
	if p := handled(t, e)[0]; p.Linked.Answers != 4 || *p.Linked.FirstRunID != second || *p.Linked.LatestRunID != third {
		t.Errorf("linked = %+v; want 4 answers, first on the second check, latest on the third", p.Linked)
	}

	if _, err := e.config.PutQuestions(ctx, config.QuestionsInput{Questions: []config.QuestionInput{
		{Group: "Deploying", Text: set.Questions[0].Text},
		{Group: "Deploying", Text: "Which PaaS gives a Go API the fastest cold starts?"},
	}, Retired: []int64{q2}}); err != nil {
		t.Fatal(err)
	}
	fourth := e.check(t)
	next, err := e.config.CurrentQuestions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	q1 = next.Questions[0].ID
	p = handled(t, e)[0]
	if p.Question.ID != q1 || p.Before.RunID != first || p.Now.RunID != fourth {
		t.Errorf("after a new question set, question %d, before %+v, now %+v; want question %d, the first check, then the fourth", p.Question.ID, p.Before, p.Now, q1)
	}
	if pages := gapPages(t, e, q1); len(pages) != 1 || pages[0].ID != page.ID {
		t.Errorf("the carried-on question's row carries %+v, want the page", pages)
	}

	if err := e.config.UnmarkPage(ctx, page.ID); err != nil {
		t.Fatal(err)
	}
	if pages := handled(t, e); len(pages) != 0 {
		t.Errorf("after unmarking, handled = %+v", pages)
	}
	is(t, e.config.UnmarkPage(ctx, page.ID), core.ErrNotFound)
}

// Each page's before is the question's last check that started before the
// page was marked and its now the latest since, under any version of the
// question. Checks that never asked the question don't count, one still
// running does, and a page marked on several questions, or linked twice in
// one answer, counts each answer once.
func TestHandledPagesPickTheChecksAroundTheMark(t *testing.T) {
	e := setup(t)
	pair := e.pairID(t, engines.ClaudeCode)
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := e.db.QueryRow(ctx, sql+` RETURNING id`, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	at := func(day int) time.Time { return time.Date(2026, 3, day, 9, 0, 0, 0, time.UTC) }
	// Three versions of a kept question, one only the first set asks and
	// one nothing has asked yet.
	var sets, kept []int64
	for v := range 3 {
		sets = append(sets, id(`INSERT INTO question_set (version) VALUES ($1)`, 100+v))
		kept = append(kept, id(`INSERT INTO question (set_id, ord, group_name, text) VALUES ($1, 1, 'Deploying', 'Which host keeps deploys quick?')`, sets[v]))
		if v > 0 {
			if _, err := e.db.Exec(ctx, `INSERT INTO question_map (old_question_id, new_question_id) VALUES ($1, $2)`, kept[v-1], kept[v]); err != nil {
				t.Fatal(err)
			}
		}
	}
	dropped := id(`INSERT INTO question (set_id, ord, group_name, text) VALUES ($1, 2, 'Deploying', 'Which host was dropped later?')`, sets[0])
	unasked := id(`INSERT INTO question (set_id, ord, group_name, text) VALUES ($1, 2, 'Deploying', 'Which host is still unasked?')`, sets[2])

	run := func(set int64, day int, status string) int64 {
		return id(`INSERT INTO run (question_set_id, trigger, status, queued_at, started_at)
			VALUES ($1, 'scheduled', $2::text, $3::timestamptz, CASE WHEN $2::text <> 'queued' THEN $3::timestamptz END)`, set, status, at(day))
	}
	answer := func(run, question int64, sample, day int, status string, named bool, links ...string) {
		t.Helper()
		a := id(`INSERT INTO answer (run_id, question_id, surface_model_id, sample, endpoint, fidelity, status, attempts, mentioned, cited, answered_at)
			VALUES ($1, $2, $3, $4, 'endpoint', 'model_match', $5, 1, $6, false, $7)`, run, question, pair, sample, status, named, at(day))
		for i, url := range links {
			if _, err := e.db.Exec(ctx, `INSERT INTO citation (answer_id, ord, url, domain, is_self) VALUES ($1, $2, $3, 'northwind.example', true)`, a, i, url); err != nil {
				t.Fatal(err)
			}
		}
	}
	x, y := "https://northwind.example/x", "https://northwind.example/y"
	r1 := run(sets[0], 1, "completed")
	answer(r1, kept[0], 1, 1, "ok", true, x)
	answer(r1, dropped, 1, 1, "ok", false)
	r2 := run(sets[1], 5, "completed")
	answer(r2, kept[1], 1, 5, "ok", true, "http://www.northwind.example/x/?utm_source=chatgpt", x+"#top")
	answer(r2, kept[1], 2, 5, "failed", false)
	r3 := run(sets[2], 10, "completed")
	answer(r3, kept[2], 1, 10, "ok", false, "HTTPS://Northwind.example/X", y)
	answer(r3, kept[2], 2, 10, "ok", true)
	r4 := run(sets[2], 15, "running") // one of its answers is in
	answer(r4, kept[2], 1, 15, "no_answer", false)
	run(sets[2], 20, "queued")

	mark := func(question int64, url string, added time.Time) int64 {
		return id(`INSERT INTO question_page (question_id, url, added_at) VALUES ($1, $2, $3)`, question, url, added)
	}
	naming := func(run int64, day, answered, named int) *results.Naming {
		return &results.Naming{RunID: run, RunStartedAt: at(day), Answered: answered, Named: named}
	}
	type want struct {
		question      int64
		before, now   *results.Naming
		linked        int
		first, latest int64
	}
	wants := map[int64]want{
		mark(kept[0], x, at(3)): {kept[2], naming(r1, 1, 1, 1), naming(r4, 15, 1, 0), 2, r2, r3},
		// Marked the moment a check started, so that check is since.
		mark(kept[1], "https://www.northwind.example/y/", at(5)): {kept[2], naming(r1, 1, 1, 1), naming(r4, 15, 1, 0), 1, r3, r3},
		mark(kept[2], y, at(12)):                                 {kept[2], naming(r3, 10, 2, 1), naming(r4, 15, 1, 0), 0, 0, 0},
		mark(kept[0], "https://northwind.example/new", at(25)):   {kept[2], naming(r4, 15, 1, 0), nil, 0, 0, 0},
		mark(kept[2], x, at(1).Add(-time.Hour)):                  {kept[2], nil, naming(r4, 15, 1, 0), 3, r1, r3},
		mark(dropped, x, at(3)):                                  {dropped, naming(r1, 1, 1, 0), nil, 2, r2, r3},
		mark(unasked, x, at(3)):                                  {unasked, nil, nil, 2, r2, r3},
	}
	same := func(a, b *results.Naming) bool {
		return a == nil && b == nil || a != nil && b != nil && a.RunStartedAt.Equal(b.RunStartedAt) && a.RunID == b.RunID && a.Answered == b.Answered && a.Named == b.Named
	}
	pages := handled(t, e)
	if len(pages) != len(wants) {
		t.Fatalf("%d pages, want %d", len(pages), len(wants))
	}
	for _, p := range pages {
		w := wants[p.ID]
		if p.Question.ID != w.question || !same(p.Before, w.before) || !same(p.Now, w.now) {
			t.Errorf("%s marked %s on question %d: before %+v, now %+v; want question %d, %+v, %+v", p.URL, p.AddedAt, p.Question.ID, p.Before, p.Now, w.question, w.before, w.now)
		}
		var first, latest int64
		if p.Linked.FirstRunID != nil {
			first, latest = *p.Linked.FirstRunID, *p.Linked.LatestRunID
		}
		if p.Linked.Answers != w.linked || first != w.first || latest != w.latest {
			t.Errorf("%s marked %s: linked in %d answers, first in check %d, latest %d; want %d, %d, %d", p.URL, p.AddedAt, p.Linked.Answers, first, latest, w.linked, w.first, w.latest)
		}
	}
}
