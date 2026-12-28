package instance_test

import (
	"context"
	"math"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/checks/checkstest"
	"github.com/unkeyed/byname/internal/config"
	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/discovery"
	"github.com/unkeyed/byname/internal/engines/tregtest"
	"github.com/unkeyed/byname/internal/instance"
	"github.com/unkeyed/byname/internal/secretbox"
	"github.com/unkeyed/byname/internal/social"
	"github.com/unkeyed/byname/internal/testdb"
)

type env struct {
	*testing.T
	db     db.Pool
	config *config.Service
	brands *discovery.Service
	svc    *instance.Service
}

func open(t *testing.T, pool db.Pool, treg string) *env {
	cfg := config.New(pool, config.Options{Secrets: secretbox.ForTest(), TregBaseURL: treg})
	brands := discovery.New(pool, cfg, discovery.Options{})
	return &env{T: t, db: pool, config: cfg, brands: brands, svc: instance.New("test", pool, cfg, social.New(pool, cfg, social.Options{}), brands)}
}

func setup(t *testing.T, pool db.Pool) *env {
	treg := tregtest.New(t)
	e := open(t, pool, treg.URL)
	checkstest.Seed(t, e.config, treg, nil)
	return e
}

func (e *env) exec(sql string, args ...any) {
	e.Helper()
	if _, err := e.db.Exec(e.Context(), sql, args...); err != nil {
		e.Fatal(err)
	}
}

func (e *env) costs() instance.Costs {
	e.Helper()
	c, err := e.svc.Costs(e.Context())
	if err != nil {
		e.Fatal(err)
	}
	return c
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// Each acquisition is one batch, so one round trip.
func TestCostsTakeTwoRoundTrips(t *testing.T) {
	pool := testdb.New(t)
	e := setup(t, pool)
	for name, read := range map[string]func() error{
		"costs":                 func() error { _, err := e.svc.Costs(t.Context()); return err },
		"other brands settings": func() error { _, err := e.brands.Settings(t.Context()); return err },
	} {
		before := pool.Stat().AcquireCount()
		if err := read(); err != nil {
			t.Fatal(err)
		}
		if n := pool.Stat().AcquireCount() - before; n != 2 {
			t.Errorf("%s asked for %d connections, want 2", name, n)
		}
	}
}

// Nothing is kept from one read to the next: every change shows at once.
func TestCostsFollowEveryChange(t *testing.T) {
	e := setup(t, testdb.New(t))
	c := e.costs()
	pairs := len(checkstest.Pairs)
	if est := c.Checks.Check; est.Questions != 2 || est.Pairs != pairs || est.Calls != 2*pairs || est.FindBrands == nil {
		t.Fatalf("one check = %+v, want 2 questions on %d pairs, read for other brands", est, pairs)
	}
	if !c.OtherBrands.HasToken || c.Social.TregNetworks == 0 || c.Social.Terms != 2 || c.Month.CapUSD == nil || *c.Month.CapUSD != c.DefaultMonthCapUSD {
		t.Fatalf("costs = %+v, want a token, two default social terms and the default cap", c)
	}

	// A read's price is the mean of past reads, in both places that show it.
	e.exec(`INSERT INTO brand_call (purpose, tool, status, cost_usd, called_at) VALUES ('find', 'tool', 'ok', 0.01, now()), ('find', 'tool', 'ok', 0.03, now())`)
	e.exec(`UPDATE surface_model SET paused_reason = 'gone' WHERE id = (SELECT min(id) FROM surface_model)`)
	e.exec(`UPDATE instance_settings SET social_terms = '{one,two,three}', samples = 2`)
	e.exec(`UPDATE social_network SET enabled = network = 'bluesky'`)
	set, err := e.config.CurrentQuestions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.config.PutQuestions(t.Context(), config.QuestionsInput{Questions: checkstest.Questions[:1], Retired: []int64{set.Questions[1].ID}}); err != nil {
		t.Fatal(err)
	}
	c = e.costs()
	if est := c.Checks.Check; est.Questions != 1 || est.Pairs != pairs-1 || est.Samples != 2 || est.Calls != 2*(pairs-1) {
		t.Errorf("one check = %+v, want the newest questions on the pairs not paused, twice", est)
	}
	if f := c.Checks.Check.FindBrands; f == nil || !near(f.CostPerAnswerUSD, 0.02) || !near(c.OtherBrands.Find.CostPerAnswerUSD, 0.02) {
		t.Errorf("reading an answer costs %+v in a check and %+v in settings, want $0.02", f, c.OtherBrands.Find)
	}
	if s := c.Social; s.Terms != 3 || s.TregNetworks != 0 || !s.BlueskyOn || s.TregMonthUSD != 0 {
		t.Errorf("social = %+v, want three terms on Bluesky alone", s)
	}

	in := checkstest.Settings()
	in.SpendCapMonthUSD = nil
	if _, err := e.config.PutSettings(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if c = e.costs(); c.Month.CapUSD != nil {
		t.Errorf("cap = %v, want none", *c.Month.CapUSD)
	}

	// A token that cannot be opened is an error here, as before, but not
	// where only its presence counts.
	e.exec(`UPDATE credential SET ciphertext = 'broken'`)
	if _, err := e.svc.Costs(t.Context()); err == nil {
		t.Error("costs with a token that does not open returned no error")
	}
	if est, err := e.config.Estimate(t.Context()); err != nil || est.FindBrands == nil {
		t.Errorf("estimate = %+v, %v; want it priced with reading answers", est, err)
	}

	e.exec(`DELETE FROM credential`)
	if c = e.costs(); c.OtherBrands.HasToken || c.Checks.Check.FindBrands != nil || c.Social.TregNetworks != 0 {
		t.Errorf("costs without a token = %+v, want nothing through Treg", c)
	}
}

// The month starts at midnight in the instance's zone, for spend and for
// the logo limit alike.
func TestCostsMonthFollowsTheTimeZone(t *testing.T) {
	e := setup(t, testdb.New(t))
	e.exec(`INSERT INTO job_run (job, trigger, status, started_at) VALUES ('brand_logos', 'scheduled', 'completed', now())`)
	for _, zone := range []string{"UTC", "Pacific/Kiritimati", "Pacific/Pago_Pago"} {
		e.exec(`UPDATE instance_settings SET time_zone = $1`, zone)
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now().In(loc)
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
		e.exec(`DELETE FROM brand_call`)
		for at, usd := range map[time.Time]*float64{start.Add(-time.Second): new(0.5), start: new(0.25), start.Add(time.Second): nil} {
			e.exec(`INSERT INTO brand_call (purpose, brand_id, job_run_id, tool, status, cost_usd, treg_call_id, called_at)
				SELECT 'lookup', (SELECT min(id) FROM brand), max(id), 'tool', 'ok', $1, $2, $2::text::timestamptz FROM job_run`, usd, at.Format(time.RFC3339))
		}
		c := e.costs()
		if !c.Month.Start.Equal(start) || c.OtherBrands.Logos.ThisMonth != 2 || !near(c.Month.BrandsUSD, 0.25) || !near(c.Month.SpentUSD, 0.25) || c.Month.MissingCostCalls != 1 {
			t.Errorf("in %s the month = %+v with %d lookups, want 2 since %v, one of $0.25 and one without a price", zone, c.Month, c.OtherBrands.Logos.ThisMonth, start)
		}
		if !near(c.OtherBrands.Logos.CostPerBrandUSD, 0.375) {
			t.Errorf("a logo costs %v, want the mean of every lookup", c.OtherBrands.Logos.CostPerBrandUSD)
		}
	}
}

func TestCostsStayInTheirEntity(t *testing.T) {
	pool := testdb.New(t)
	home := setup(t, pool)
	want := home.costs()
	other := open(t, testdb.Entity(t, pool), "").costs()
	if other.Checks.Check.Questions != 0 || other.Checks.Check.Pairs != 0 || !other.OtherBrands.HasToken {
		t.Errorf("a new entity's costs = %+v, want no questions or pairs, and the shared token", other)
	}
	if got := home.costs(); !reflect.DeepEqual(got, want) {
		t.Errorf("the first entity's costs = %+v, want %+v as before", got, want)
	}
}

// Readers at the same moment share one read, and one connection.
func TestCostsShareARead(t *testing.T) {
	base := testdb.New(t)
	ctx := t.Context()
	setup(t, base)
	cfg := base.Config()
	cfg.MaxConns = 2
	web, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer web.Close()
	e := open(t, db.In(db.Lanes{Web: web, Jobs: base, Locks: base}.WithReportLimit(), db.Home), "")

	held, err := base.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Rollback(context.WithoutCancel(ctx))
	if _, err := held.Exec(ctx, `LOCK TABLE surface`); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if _, err := e.svc.Costs(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	time.Sleep(200 * time.Millisecond)
	if s := web.Stat(); s.AcquireCount() != 1 || s.AcquiredConns() != 1 {
		t.Errorf("20 readers took %d connections, %d still held, want 1", s.AcquireCount(), s.AcquiredConns())
	}
	if err := held.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if n := web.Stat().AcquireCount(); n != 2 {
		t.Errorf("20 readers took %d connections in all, want the 2 of one read", n)
	}
}
