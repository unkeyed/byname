package search

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// spanSplit adds up the matched rows of search_query_stats per span of
// days, by brand: $1 is the provider, $2 the site and $5 the terms.
var spanSplit = `SELECT first_day, last_day, coalesce(sum(clicks) FILTER (WHERE ` + branded("$5") + `), 0)::bigint AS brand,
		coalesce(sum(clicks) FILTER (WHERE NOT ` + branded("$5") + `), 0)::bigint AS non_brand
	FROM search_query_stats WHERE provider = $1 AND site = $2 AND first_day >= $3 AND last_day <= $4`

// brandSplit is the clicks by brand of each span of days wholly inside $3
// to $4, from the stored split when there is one for this site and these
// terms, and from the queries themselves when there is not. Both halves
// read one snapshot, so a sync committing meanwhile cannot mix them.
var brandSplit = `SELECT d.* FROM search_brand_split s,
		unnest(s.first_days, s.last_days, s.brand_clicks, s.non_brand_clicks) AS d (first_day, last_day, brand, non_brand)
	WHERE s.provider = $1 AND s.site = $2 AND s.terms = $5::text[] AND d.first_day >= $3 AND d.last_day <= $4
	UNION ALL ` + spanSplit + `
		AND NOT EXISTS (SELECT 1 FROM search_brand_split WHERE provider = $1 AND site = $2 AND terms = $5::text[])
	GROUP BY first_day, last_day`

// missingBrandSplits is the shown site of each provider with no split
// stored for the terms in use, and those terms.
func (s *Service) missingBrandSplits(ctx context.Context) (map[Provider]string, []string, error) {
	terms, err := s.terms.BrandedTerms(ctx)
	if err != nil {
		return nil, nil, err
	}
	missing := map[Provider]string{}
	for _, sp := range registry {
		var site string
		err := s.db.QueryRow(ctx, `SELECT site FROM (`+dataSiteSQL+`) d WHERE site <> '' AND NOT EXISTS (
			SELECT 1 FROM search_brand_split b WHERE b.provider = $1 AND b.site = d.site AND b.terms = $2::text[])`, sp.Provider, terms).Scan(&site)
		switch {
		case err == nil:
			missing[sp.Provider] = site
		case !errors.Is(err, pgx.ErrNoRows):
			return nil, nil, err
		}
	}
	return missing, terms, nil
}

// storeBrandSplits stores each missing split. Reads never need it to have
// run.
func (s *Service) storeBrandSplits(ctx context.Context) error {
	missing, terms, err := s.missingBrandSplits(ctx)
	if err != nil {
		return err
	}
	for p, site := range missing {
		if err := s.storeBrandSplit(ctx, p, site, terms); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) storeBrandSplit(ctx context.Context, p Provider, site string, terms []string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// SHARE waits for every write under way and holds off new ones, but
		// not reads. Without it, a sync that had not committed yet could
		// drop the old split before this one, added up without its rows, is
		// stored. The sync lock alone is not enough: a process that lost
		// its lock connection may still be writing.
		if _, err := tx.Exec(ctx, `LOCK TABLE search_query_stats IN SHARE MODE`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO search_brand_split (provider, site, terms, first_days, last_days, brand_clicks, non_brand_clicks)
			SELECT $1, $2, $5::text[], coalesce(array_agg(first_day ORDER BY first_day, last_day), '{}'), coalesce(array_agg(last_day ORDER BY first_day, last_day), '{}'),
				coalesce(array_agg(brand ORDER BY first_day, last_day), '{}'), coalesce(array_agg(non_brand ORDER BY first_day, last_day), '{}')
			FROM (`+spanSplit+` GROUP BY first_day, last_day) q
			ON CONFLICT (provider) DO UPDATE SET site = excluded.site, terms = excluded.terms, first_days = excluded.first_days,
				last_days = excluded.last_days, brand_clicks = excluded.brand_clicks, non_brand_clicks = excluded.non_brand_clicks`,
			p, site, "-infinity", "infinity", terms)
		return err
	})
}
