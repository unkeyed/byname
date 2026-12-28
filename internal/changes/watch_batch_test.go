package changes

import (
	"slices"
	"testing"
	"time"

	"github.com/unkeyed/byname/internal/search"
	"github.com/unkeyed/byname/internal/testdb"
)

func TestReadControlPages(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	_, err := db.Exec(ctx, `INSERT INTO search_site_daily VALUES ('google','s','2026-10-04',1,10,2,true);
		INSERT INTO search_page_stats (provider,site,first_day,last_day,page,clicks,impressions,position,is_final) VALUES
		('google','s','2026-10-04','2026-10-04','z',9,90,10,false),
		('google','s','2026-10-03','2026-10-03','z',2,20,3,true),
		('google','s','2026-10-03','2026-10-03','a',1,10,8,true),
		('google','s','2026-10-03','2026-10-03','target',3,30,5,true),
		('google','s','2026-09-30','2026-09-30','z',1,10,6,true)`)
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{search: search.New(db, search.Options{})}
	merge := time.Date(2026, 10, 1, 17, 0, 0, 0, time.UTC)
	crawl := merge.AddDate(0, 0, 1)
	final := crawl.AddDate(0, 0, 2)
	controls := []string{"z", "target", "missing", "a", "z"}
	from := merge.AddDate(0, 0, -2)
	batch, err := s.search.GooglePagesDaily(ctx, controls, from, final)
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range controls {
		want, err := s.search.GooglePageDaily(ctx, page, from, final)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(batch[page], want) {
			t.Fatalf("%s: got %v, want %v", page, batch[page], want)
		}
	}
	c := Change{URL: "target", MergedAt: merge, FirstCrawlAt: &crawl}
	r, err := s.read(ctx, c, Final, 2, controls, instanceSettings{}, searchData{latestFinal: final}, "2026-10-05")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.Controls, []string{"z", "missing", "a", "z"}) || r.Before.Control != side(2, 20, 6) ||
		r.After.Control != side(5, 50, 4) || r.After.Page != side(3, 30, 5) {
		t.Fatalf("unexpected read: %+v", r)
	}
}
