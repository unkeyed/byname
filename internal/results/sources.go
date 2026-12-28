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
	args := []any{since, string(sc.Surface), sc.Model}
	if err := s.db.QueryRow(ctx, `SELECT count(*) FILTER (WHERE a.status <> 'failed'),
			count(*) FILTER (WHERE EXISTS (SELECT 1 FROM citation c WHERE c.answer_id = a.id))`+answersFrom+scopedWhere, args...).
		Scan(&out.Answered, &out.Citing); err != nil {
		return out, err
	}
	// Read the brands once, before opening the page rows. Asking the pool
	// for another connection with rows outstanding can deadlock concurrent
	// reports and leave the first connection checked out on cancellation.
	brands, err := s.brands(ctx)
	if err != nil {
		return out, err
	}
	kinds, rivals := brandKinds(brands), rivalDomains(brands)
	domains := map[string]*SourceDomain{}
	citations := answersFrom + `JOIN citation c ON c.answer_id = a.id` + scopedWhere
	if since == nil && sc == (Scope{}) {
		citations, args = ` FROM citation c `, nil
	}
	// Group URL and domain identifiers bytewise. Sorting every citation
	// with linguistic collation is expensive. Keep the original collation
	// for the join to source_page and for ties in the displayed ranking.
	rows, err := s.db.Query(ctx, `WITH pages AS (
			SELECT c.url COLLATE "C" AS url, min(c.domain) AS domain, bool_or(c.is_self) AS is_self,
				count(*) AS citations, count(DISTINCT c.answer_id) AS answers`+citations+`GROUP BY 1
		)
		SELECT c.url, c.domain, c.is_self, c.citations, c.answers,
			p.status, p.fetched_at, p.self_present, coalesce(p.brands_present, '{}'), coalesce(p.error, ''), p.read_by
		FROM pages c LEFT JOIN source_page p ON p.url = c.url COLLATE "default"
		ORDER BY c.citations DESC, c.answers DESC, c.url COLLATE "default"`, args...)
	if err != nil {
		return out, err
	}
	// Reuse the scan targets. Every page contributes to the totals, but
	// only the top pages and per-domain counters need to stay in memory.
	var p SourcePage
	var status *string
	var fetched *time.Time
	var check PageCheck
	_, err = pgx.ForEachRow(rows, []any{&p.URL, &p.Domain, &p.IsSelf, &p.Citations, &p.Answers,
		&status, &fetched, &check.SelfPresent, &check.Brands, &check.Error, &check.ReadBy}, func() error {
		p.Check = nil
		if status != nil {
			check.Status, check.FetchedAt = *status, *fetched
			check.Competitors = competitorsIn(check.Brands, kinds)
			p.Check = &check
		}
		p.Outreach = outreach(p.Domain, p.IsSelf, p.Check, rivals)
		if len(out.Pages) < topPages {
			if p.Check != nil {
				p.Check = new(check)
				check = PageCheck{}
			}
			out.Pages = append(out.Pages, p)
		}
		out.PageCount++
		out.Citations += p.Citations
		d := domains[p.Domain]
		if d == nil {
			d = &SourceDomain{Domain: p.Domain}
			domains[p.Domain] = d
		}
		d.IsSelf = d.IsSelf || p.IsSelf
		d.Citations += p.Citations
		d.Pages++
		if p.Outreach {
			d.Outreach++
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	// An answer may cite several pages on one domain. Deduplicate the
	// pairs first so Postgres can use a hash aggregate instead of sorting
	// every citation for count(DISTINCT ...).
	answers, err := s.db.Query(ctx, `SELECT domain, count(*) FROM (
			SELECT c.domain COLLATE "C" AS domain, c.answer_id`+citations+`GROUP BY 1, 2
		) pairs GROUP BY domain`, args...)
	if err != nil {
		return out, err
	}
	var domain string
	var n int
	_, err = pgx.ForEachRow(answers, []any{&domain, &n}, func() error {
		if d := domains[domain]; d != nil {
			d.Answers = n
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	for _, d := range domains {
		out.Domains = append(out.Domains, *d)
	}
	slices.SortStableFunc(out.Domains, func(a, b SourceDomain) int {
		return cmp.Or(cmp.Compare(b.Citations, a.Citations), cmp.Compare(b.Answers, a.Answers), cmp.Compare(a.Domain, b.Domain))
	})
	out.DomainCount = len(out.Domains)
	if out.DomainCount > topDomains {
		out.Domains = slices.Clone(out.Domains[:topDomains])
	}
	return out, nil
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
