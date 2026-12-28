package results

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/unkeyed/byname/internal/panel"
)

// PageCheck is what Byname found on a cited page the last time it read it.
type PageCheck struct {
	Status    string    `json:"status" jsonschema:"ok, failed, disallowed (robots.txt) or refused (not http(s), or a private address)"`
	FetchedAt time.Time `json:"fetched_at"`
	// ReadBy is null unless status is ok.
	ReadBy *string `json:"read_by" jsonschema:"direct when the page came from its own site; treg when the site did not serve it, or served almost no text, and Treg read it; null unless status is ok"`
	// SelfPresent is whether the page's text names you, null unless status
	// is ok. A page built in the browser can read as absent.
	SelfPresent *bool    `json:"self_present"`
	Brands      []string `json:"brands" jsonschema:"other brands the page names"`
	Competitors []string `json:"competitors" jsonschema:"the brands that are competitors"`
	Error       string   `json:"error"`
}

// SourcePage is one cited URL over the answers in range.
type SourcePage struct {
	URL       string `json:"url"`
	Domain    string `json:"domain"`
	IsSelf    bool   `json:"is_self" jsonschema:"on one of your domains"`
	Citations int    `json:"citations" jsonschema:"times answers cited it"`
	Answers   int    `json:"answers" jsonschema:"answers that cited it"`
	// Check is null until the page has been fetched.
	Check *PageCheck `json:"check"`
	// Outreach marks a page that names a competitor and not you, on a site
	// that is neither yours nor a competitor's.
	Outreach bool `json:"outreach"`
}

// SourceDomain is one cited domain over the answers in range.
type SourceDomain struct {
	Domain    string `json:"domain"`
	IsSelf    bool   `json:"is_self"`
	Citations int    `json:"citations"`
	Answers   int    `json:"answers"`
	Pages     int    `json:"pages"`
	Outreach  int    `json:"outreach" jsonschema:"pages flagged as outreach targets"`
}

// Sources is the most cited domains and pages over the runs in range on
// the pairs in scope.
type Sources struct {
	Answered    int            `json:"answered" jsonschema:"answers that did not fail"`
	Citing      int            `json:"citing" jsonschema:"answers that cited at least one page"`
	Citations   int            `json:"citations"`
	DomainCount int            `json:"domain_count"`
	PageCount   int            `json:"page_count"`
	Domains     []SourceDomain `json:"domains" jsonschema:"the 50 most cited"`
	Pages       []SourcePage   `json:"pages" jsonschema:"the 100 most cited"`
}

const (
	topDomains = 50
	topPages   = 100
)

// Sources counts what the answers started since (nil for all time) on the
// pairs in scope cited, with what each page says about you and your
// competitors.
func (s *Service) Sources(ctx context.Context, since *time.Time, sc Scope) (Sources, error) {
	if err := sc.check(); err != nil {
		return Sources{}, err
	}
	return s.sources.history(ctx, s.db, rangeKey{since: sinceKey(since), scope: sc}, func(ctx context.Context) (Sources, error) {
		return s.readSources(ctx, since, sc)
	})
}

func (s *Service) readSources(ctx context.Context, since *time.Time, sc Scope) (Sources, error) {
	out := Sources{Domains: []SourceDomain{}, Pages: []SourcePage{}}
	brands, err := s.brands(ctx)
	if err != nil {
		return out, err
	}
	kinds, rivals := brandKinds(brands), rivalDomains(brands)
	c, err := s.cited(ctx, since, sc)
	if err != nil {
		return out, err
	}
	out.Answered, out.Citing, out.Citations = c.answered, c.citing, c.citations
	out.DomainCount, out.PageCount = c.domains.cited(), c.pages.cited()
	if out.PageCount == 0 {
		return out, nil
	}

	// Postgres breaks ties between pages by URL, in the database's order.
	pageIDs := c.pages.top(topPages)
	citations, answers := make([]int32, len(pageIDs)), make([]int32, len(pageIDs))
	for i, id := range pageIDs {
		citations[i], answers[i] = c.pages[id].citations, c.pages[id].answers
	}
	rows, err := s.db.Query(ctx, named+`, best AS (
			SELECT n.id, n.name AS url, t.citations, t.answers
			FROM named n JOIN unnest($1::int[], $3::int[], $4::int[]) AS t (id, citations, answers) ON t.id = n.id
			ORDER BY t.citations DESC, t.answers DESC, n.name LIMIT $5
		)
		SELECT b.id, b.url, p.status, p.fetched_at, p.self_present, coalesce(p.brands_present, '{}'), coalesce(p.error, ''), p.read_by
		FROM best b LEFT JOIN source_page p ON p.url = b.url
		ORDER BY b.citations DESC, b.answers DESC, b.url`, pageIDs, c.unnumbered(pageIDs), citations, answers, topPages)
	if err != nil {
		return out, err
	}
	domainIDs := c.domains.top(topDomains)
	need := slices.Clone(domainIDs)
	var id int32
	for rows.Next() {
		var p SourcePage
		var status *string
		var fetched *time.Time
		var check PageCheck
		if err := rows.Scan(&id, &p.URL, &status, &fetched, &check.SelfPresent, &check.Brands, &check.Error, &check.ReadBy); err != nil {
			return out, err
		}
		if status != nil {
			check.Status, check.FetchedAt, check.Competitors = *status, *fetched, competitorsIn(check.Brands, kinds)
			p.Check = &check
		}
		t := c.pages[id]
		p.IsSelf, p.Citations, p.Answers = t.own, int(t.citations), int(t.answers)
		out.Pages = append(out.Pages, p)
		need = append(need, t.domain)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}

	names := map[int32]string{}
	rows, err = s.db.Query(ctx, named+`SELECT id, name FROM named`, need, c.unnumbered(need))
	if err != nil {
		return out, err
	}
	var name string
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { names[id] = name; return nil }); err != nil {
		return out, err
	}
	for i, domain := range need[len(domainIDs):] {
		p := &out.Pages[i]
		p.Domain = names[domain]
		p.Outreach = outreach(p.Domain, p.IsSelf, p.Check, rivals)
	}
	slices.SortFunc(domainIDs, func(a, b int32) int {
		x, y := c.domains[a], c.domains[b]
		return cmp.Or(cmp.Compare(y.citations, x.citations), cmp.Compare(y.answers, x.answers), cmp.Compare(names[a], names[b]))
	})
	out.Domains = make([]SourceDomain, min(len(domainIDs), topDomains))
	listed := map[int32]*SourceDomain{}
	for i := range out.Domains {
		id := domainIDs[i]
		t := c.domains[id]
		out.Domains[i] = SourceDomain{Domain: names[id], IsSelf: t.own, Citations: int(t.citations), Answers: int(t.answers)}
		listed[id] = &out.Domains[i]
	}

	// A listed domain counts the outreach on all its pages, listed or not.
	var others []int32
	for id, t := range c.pages {
		if d := listed[t.domain]; t.citations > 0 && d != nil {
			d.Pages++
			if !t.own && !onDomains(d.Domain, rivals) {
				others = append(others, int32(id))
			}
		}
	}
	rows, err = s.db.Query(ctx, named+`SELECT id, (SELECT p.brands_present FROM source_page p WHERE p.url = n.name AND NOT p.self_present) FROM named n`,
		others, c.unnumbered(others))
	if err != nil {
		return out, err
	}
	var present []string
	_, err = pgx.ForEachRow(rows, []any{&id, &present}, func() error {
		if len(competitorsIn(present, kinds)) > 0 {
			listed[c.pages[id].domain].Outreach++
		}
		return nil
	})
	return out, err
}

// brandKinds maps each brand's lowercased name to its kind, to read
// source_page.brands_present, which stores names.
func brandKinds(brands []panel.Brand) map[string]panel.BrandKind {
	out := map[string]panel.BrandKind{}
	for _, b := range brands {
		out[strings.ToLower(b.Name)] = b.Kind
	}
	return out
}

func competitorsIn(names []string, kinds map[string]panel.BrandKind) []string {
	out := []string{}
	for _, n := range names {
		if kinds[strings.ToLower(n)] == panel.KindCompetitor {
			out = append(out, n)
		}
	}
	return out
}

func rivalDomains(brands []panel.Brand) []string {
	var out []string
	for _, b := range brands {
		if b.Kind == panel.KindCompetitor {
			out = append(out, b.Domains...)
		}
	}
	return out
}

// outreach reports whether a cited page names a competitor and not you, on
// a site that is neither yours nor a competitor's.
func outreach(domain string, isSelf bool, check *PageCheck, rivals []string) bool {
	return check != nil && !isSelf && !onDomains(domain, rivals) && check.SelfPresent != nil && !*check.SelfPresent && len(check.Competitors) > 0
}

// onDomains reports whether host is one of domains or a subdomain of one.
// Citations store their host lowercased and without "www.".
func onDomains(host string, domains []string) bool {
	for _, d := range domains {
		d = strings.TrimPrefix(strings.ToLower(d), "www.")
		if d != "" && (host == d || strings.HasSuffix(host, "."+d)) {
			return true
		}
	}
	return false
}
