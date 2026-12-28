package results

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/unkeyed/byname/internal/db"
)

// KeepSources writes run_sources for every finished check whose rows are
// missing or out of date, at start and then every minute, until ctx ends.
// It never holds up a report: a check not written yet is read from its
// answers.
func (s *Service) KeepSources(ctx context.Context, log *slog.Logger) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		if n, err := s.FillSources(ctx); err != nil && ctx.Err() == nil {
			log.Warn("adding up the sources of past checks failed", "checks", n, "err", err)
		} else if n > 0 {
			log.Info("added up the sources of past checks", "checks", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// FillSources writes run_sources for the finished checks that need it,
// newest first, and returns how many it wrote. Each check commits on its
// own, so a restart carries on where this stopped, and replicas doing this
// together skip what the other has written. One check that fails does not
// keep the rest from being written.
func (s *Service) FillSources(ctx context.Context) (int, error) {
	rows, err := s.db.Query(ctx, `SELECT r.id FROM run r LEFT JOIN run_sources_state s ON s.run_id = r.id
		WHERE s.current IS NOT TRUE AND r.status NOT IN ('queued', 'running') ORDER BY r.id DESC`)
	if err != nil {
		return 0, err
	}
	due, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	var n int
	var failed error
	for _, id := range due {
		wrote, err := s.fillSources(ctx, id)
		if err != nil {
			failed = errors.Join(failed, err)
			if db.Unavailable(err) {
				break
			}
		}
		if wrote {
			n++
		}
	}
	return n, failed
}

func (s *Service) fillSources(ctx context.Context, run int64) (wrote bool, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// The run and then its state, the order storing an answer locks
		// them in. Anything that changes the run's answers holds its state
		// until it commits, so the statements after this one see it, and
		// anything later waits for this fill and then marks it out of date.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM run WHERE id = $1 FOR KEY SHARE`, run); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO run_sources_state AS s (run_id, current) VALUES ($1, true)
			ON CONFLICT (run_id) DO UPDATE SET current = true WHERE NOT s.current`, run)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		// Only names not numbered yet, since a conflict uses up a number.
		// In order, so two replicas adding the same ones cannot deadlock.
		if _, err := tx.Exec(ctx, `INSERT INTO cited_name (name)
			SELECT name FROM (
				SELECT c.url AS name FROM answer a JOIN citation c ON c.answer_id = a.id WHERE a.run_id = $1
				UNION SELECT c.domain FROM answer a JOIN citation c ON c.answer_id = a.id WHERE a.run_id = $1
			) cited WHERE (SELECT id FROM cited_name n WHERE n.name = cited.name) IS NULL
			ORDER BY name ON CONFLICT (name) DO NOTHING`, run); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM run_sources WHERE run_id = $1`, run); err != nil {
			return err
		}
		// Subqueries, not joins: a join reads all of cited_name for each run.
		_, err = tx.Exec(ctx, `WITH cited AS (
				SELECT a.surface_model_id AS pair, a.id, c.ord, c.is_self, (SELECT id FROM cited_name WHERE name = c.url) AS page,
					(SELECT id FROM cited_name WHERE name = c.domain) AS domain
				FROM answer a JOIN citation c ON c.answer_id = a.id WHERE a.run_id = $1
			)
			INSERT INTO run_sources (run_id, surface_model_id, answered, links, pages, domains, own)
			SELECT $1, a.surface_model_id, count(*) FILTER (WHERE a.status <> 'failed'),
				ARRAY(SELECT count(*)::int FROM cited WHERE pair = a.surface_model_id GROUP BY id ORDER BY id),
				ARRAY(SELECT page FROM cited WHERE pair = a.surface_model_id ORDER BY id, ord),
				ARRAY(SELECT domain FROM cited WHERE pair = a.surface_model_id ORDER BY id, ord),
				ARRAY(SELECT DISTINCT page FROM cited WHERE pair = a.surface_model_id AND is_self)
			FROM answer a WHERE a.run_id = $1 GROUP BY a.surface_model_id`, run)
		wrote = err == nil
		return err
	})
	return wrote && err == nil, err
}

// tally adds up what was cited under one cited_name number.
type tally struct {
	citations, answers int32
	// last is the answer that cited it last, so an answer counts once.
	last   int32
	domain int32
	own    bool
}

// tallies is indexed by cited_name number.
type tallies []tally

func (t *tallies) add(id, answer int32) *tally {
	if n := int(id) + 1; n > len(*t) {
		*t = append(*t, make(tallies, n-len(*t))...)
	}
	x := &(*t)[id]
	x.citations++
	if x.last != answer {
		x.answers, x.last = x.answers+1, answer
	}
	return x
}

func (t tallies) cited() (n int) {
	for _, x := range t {
		if x.citations > 0 {
			n++
		}
	}
	return n
}

// top is the n most cited, by citations and then answers, and every one
// that ties with the last of them.
func (t tallies) top(n int) []int32 {
	rank := func(x tally) int64 { return int64(x.citations)<<32 | int64(x.answers) }
	ranks := make([]int64, 0, len(t))
	for _, x := range t {
		if x.citations > 0 {
			ranks = append(ranks, rank(x))
		}
	}
	slices.Sort(ranks)
	cut := ranks[max(len(ranks)-n, 0)]
	out := make([]int32, 0, n)
	for id, x := range t {
		if x.citations > 0 && rank(x) >= cut {
			out = append(out, int32(id))
		}
	}
	return out
}

// citedSums is what the answers in range cited.
type citedSums struct {
	answered, citing, citations int
	pages, domains              tallies
	// answers numbers the answers added so far, for tally.last.
	answers int32
	// names are the URLs and domains cited_name has no number for, numbered
	// here from first.
	names []string
	first int32
}

func (c *citedSums) add(page, domain, answer int32) {
	c.citations++
	c.pages.add(page, answer).domain = domain
	c.domains.add(domain, answer)
}

func (c *citedSums) own(page int32) {
	c.pages[page].own = true
	c.domains[c.pages[page].domain].own = true
}

// unnumbered is $2 of named for ids.
func (c *citedSums) unnumbered(ids []int32) []*string {
	out := make([]*string, len(ids))
	for i, id := range ids {
		if at := int(id - c.first); len(c.names) > 0 && at >= 0 {
			out[i] = &c.names[at]
		}
	}
	return out
}

// named is the URL or domain of each number in $1. $2 lines up with it and
// holds the names cited_name has no number for.
const named = `WITH named AS (
	SELECT t.id, coalesce(t.name, (SELECT n.name FROM cited_name n WHERE n.id = t.id)) AS name
	FROM unnest($1::int[], $2::text[]) AS t (id, name)
) `

// cited adds up the answers of the runs started since on the pairs in
// scope: from run_sources where it is current, and from the answers
// themselves for every other run, such as the one in progress.
func (s *Service) cited(ctx context.Context, since *time.Time, sc Scope) (*citedSums, error) {
	c := &citedSums{}
	// One statement both decides which runs are current and reads them, so
	// a run that changes meanwhile still counts once.
	rows, err := s.db.Query(ctx, `SELECT r.id, s.current IS TRUE, coalesce(x.answered, 0), x.links, x.pages, x.domains, x.own
		FROM run r LEFT JOIN run_sources_state s ON s.run_id = r.id
		LEFT JOIN (run_sources x JOIN surface_model m ON m.id = x.surface_model_id AND `+pairFilter+`) ON x.run_id = r.id AND s.current
		WHERE $1::timestamptz IS NULL OR coalesce(r.started_at, r.queued_at) >= $1`, since, string(sc.Surface), sc.Model)
	if err != nil {
		return nil, err
	}
	var run int64
	var current bool
	var answered int
	var links, pages, domains, own []int32
	var stale []int64
	if _, err := pgx.ForEachRow(rows, []any{&run, &current, &answered, &links, &pages, &domains, &own}, func() error {
		if !current {
			stale = append(stale, run)
			return nil
		}
		c.answered += answered
		c.citing += len(links)
		at := 0
		for _, n := range links {
			c.answers++
			for range n {
				c.add(pages[at], domains[at], c.answers)
				at++
			}
		}
		for _, page := range own {
			c.own(page)
		}
		return nil
	}); err != nil || len(stale) == 0 {
		return c, err
	}
	return c, s.citedByAnswers(ctx, c, stale, sc)
}

// citedByAnswers adds the answers of runs to c.
func (s *Service) citedByAnswers(ctx context.Context, c *citedSums, runs []int64, sc Scope) error {
	// A name numbered from here on counts as having no number, since its
	// number may be one given out below.
	var last int32
	if err := s.db.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM cited_name`).Scan(&last); err != nil {
		return err
	}
	c.first = last + 1
	// Planned each time for the runs it is given. A cached plan assumes a
	// few of them and looks up a million links one by one.
	rows, err := s.db.Query(ctx, `SELECT a.id, a.status <> 'failed', c.is_self, u.id, CASE WHEN u.id IS NULL THEN c.url END, d.id, CASE WHEN d.id IS NULL THEN c.domain END
		FROM answer a JOIN surface_model m ON m.id = a.surface_model_id LEFT JOIN citation c ON c.answer_id = a.id
		LEFT JOIN cited_name u ON u.name = c.url AND u.id <= $4 LEFT JOIN cited_name d ON d.name = c.domain AND d.id <= $4
		WHERE a.run_id = ANY($1) AND `+pairFilter+`ORDER BY a.id`, pgx.QueryExecModeCacheDescribe, runs, string(sc.Surface), sc.Model, last)
	if err != nil {
		return err
	}
	given := map[string]int32{}
	number := func(id *int32, name *string) int32 {
		if id != nil {
			return *id
		}
		n, ok := given[*name]
		if !ok {
			n = c.first + int32(len(c.names))
			given[*name], c.names = n, append(c.names, *name)
		}
		return n
	}
	var id, prev int64
	var ok bool
	var self *bool
	var page, domain *int32
	var url, host *string
	_, err = pgx.ForEachRow(rows, []any{&id, &ok, &self, &page, &url, &domain, &host}, func() error {
		if id != prev {
			prev = id
			c.answers++
			if ok {
				c.answered++
			}
			if self != nil {
				c.citing++
			}
		}
		if self == nil {
			return nil
		}
		p := number(page, url)
		c.add(p, number(domain, host), c.answers)
		if *self {
			c.own(p)
		}
		return nil
	})
	return err
}
