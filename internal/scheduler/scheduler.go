// Package scheduler runs Byname's jobs inside the one process: every
// minute it refreshes the model lists when a day has passed, claims the
// AI check when it is due, and executes queued runs. It holds no state
// that matters across restarts: the schedule, the claim and the run all
// live in Postgres, so a restart, a redeploy or a second replica never
// starts a check twice.
package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/unkeyed/byname/internal/checks"
	"github.com/unkeyed/byname/internal/config"
)

// modelWait is how long a tick waits for the model lists before it goes on
// to the checks without them. A healthy provider answers well within it.
var modelWait = 5 * time.Second

type Scheduler struct {
	checks    *checks.Service
	config    *config.Service
	search    SearchSync
	searching sync.WaitGroup
	busy      atomic.Bool
	log       *slog.Logger
	ticks     <-chan time.Time
	now       func() time.Time
	sources   Sources
	changes   SiteChanges
	social    Social
	socialing sync.WaitGroup
	fetching  atomic.Bool
	brands    []Ticker
	branding  sync.WaitGroup
	finding   atomic.Bool
	review    Ticker
	crawlers  Pruner
	reviews   sync.WaitGroup
	reviewing atomic.Bool
	// upkeep waits for the model list refresh, pruning and cited sources.
	upkeep     sync.WaitGroup
	refreshing atomic.Bool
	pruning    atomic.Bool
	// lastPrune belongs to whoever set pruning.
	lastPrune time.Time
	sourcing  atomic.Bool
	// refetch asks for a round straight after the running one.
	refetch atomic.Bool
	// woken is whether Run now queued a run for the coming tick.
	woken bool
}

type Options struct {
	// Ticks replaces the one-minute ticker, for tests.
	Ticks <-chan time.Time
	Now   func() time.Time
	Log   *slog.Logger
	// Sources fetches the pages answers cite; nil skips it.
	Sources Sources
	// Search is the daily search engine sync, nil when not wired.
	Search SearchSync
	// Changes is site changes, nil when not wired.
	Changes SiteChanges
	// Social is social mentions, nil when not wired.
	Social Social
	// OtherBrands reads past answers for other brands and looks up
	// logos, in order; empty when not wired.
	OtherBrands []Ticker
	MCPReview   Ticker
	Crawlers    Pruner
}

// Sources is internal/sources: one round of fetching cited pages. It holds
// its own advisory lock.
type Sources interface {
	Run(ctx context.Context) (int, error)
}

type Pruner interface {
	Prune(ctx context.Context) (int64, error)
}

// Ticker is a job that decides itself what is due on each tick and holds
// its own advisory lock.
type Ticker interface {
	Tick(ctx context.Context) error
}

// SearchSync is internal/search's daily sync: it does nothing until a
// provider is due and holds its own advisory lock.
type SearchSync interface {
	SyncIfDue(ctx context.Context) error
}

// SiteChanges is internal/changes: the hourly GitHub poll, and recrawl
// watch and verdicts once a Google sync has completed. It decides
// itself what is due and holds its own advisory locks.
type SiteChanges interface {
	Tick(ctx context.Context) error
}

// Social is internal/social: the fetch every few hours and the digest
// when a period ends. It decides itself what is due and holds its own
// advisory lock.
type Social interface {
	Tick(ctx context.Context) error
}

func New(c *checks.Service, cfg *config.Service, o Options) *Scheduler {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Scheduler{checks: c, config: cfg, log: o.Log, ticks: o.Ticks, now: o.Now, sources: o.Sources, search: o.Search, changes: o.Changes, social: o.Social, brands: o.OtherBrands, review: o.MCPReview, crawlers: o.Crawlers}
}

// Run ticks once at start, which resumes a run a previous process left
// running and catches up a check missed while nothing was running, then on
// every tick and whenever Run now queues a run, until ctx ends. A run in
// progress when ctx ends stays running for the next start to resume, and
// Run returns once every job in flight has stopped.
func (s *Scheduler) Run(ctx context.Context) {
	defer s.searching.Wait()
	defer s.socialing.Wait()
	defer s.branding.Wait()
	defer s.reviews.Wait()
	defer s.upkeep.Wait()
	ticks := s.ticks
	if ticks == nil {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		ticks = t.C
	}
	for {
		s.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticks:
		case <-s.checks.Wake():
			s.woken = true
		}
	}
}

// Tick is one round of every job. Only checks run on the caller's
// goroutine: anything else that is slow or stuck must not hold one up.
func (s *Scheduler) Tick(ctx context.Context) {
	s.refreshModels(ctx)
	if s.pruning.CompareAndSwap(false, true) {
		s.upkeep.Go(func() {
			defer s.pruning.Store(false)
			s.prune(ctx)
		})
	}
	// Search engines: the daily sync, then site changes, which follow it,
	// on their own goroutine so a long backfill never holds up checks.
	if (s.search != nil || s.changes != nil) && s.busy.CompareAndSwap(false, true) {
		s.searching.Go(func() {
			defer s.busy.Store(false)
			if s.search != nil {
				if err := s.search.SyncIfDue(ctx); err != nil && ctx.Err() == nil {
					s.log.Warn("search sync failed", "err", err)
				}
			}
			if s.changes != nil {
				if err := s.changes.Tick(ctx); err != nil && ctx.Err() == nil {
					s.log.Warn("site changes failed", "err", err)
				}
			}
		})
	}
	// Social mentions: a fetch calls slow search APIs, so it too runs on
	// its own goroutine.
	if s.social != nil && s.fetching.CompareAndSwap(false, true) {
		s.socialing.Go(func() {
			defer s.fetching.Store(false)
			if err := s.social.Tick(ctx); err != nil && ctx.Err() == nil {
				s.log.Warn("social mentions failed", "err", err)
			}
		})
	}
	// Other brands: reading past answers and looking up logos call slow
	// paid tools, so they too run on their own goroutine.
	if len(s.brands) > 0 && s.finding.CompareAndSwap(false, true) {
		s.branding.Go(func() {
			defer s.finding.Store(false)
			for _, t := range s.brands {
				if err := t.Tick(ctx); err != nil && ctx.Err() == nil {
					s.log.Warn("other brands failed", "err", err)
				}
			}
		})
	}
	if s.review != nil && s.reviewing.CompareAndSwap(false, true) {
		s.reviews.Go(func() {
			defer s.reviewing.Store(false)
			if err := s.review.Tick(ctx); err != nil && ctx.Err() == nil {
				s.log.Warn("MCP tool review failed", "err", err)
			}
		})
	}
	checked := s.woken
	s.woken = false
	if id, err := s.checks.ClaimDue(ctx); err != nil && ctx.Err() == nil {
		s.log.Error("claiming the scheduled check failed", "err", err)
	} else if id != 0 {
		s.log.Info("scheduled check queued", "run", id)
		checked = true
	}
	if err := s.checks.Work(ctx); err != nil && ctx.Err() == nil {
		s.log.Error("running checks failed", "err", err)
	}
	// Cited sources: after the checks above, fetch the pages they newly
	// cited and refresh stale ones.
	if s.sources != nil {
		s.fetchSources(ctx, checked)
	}
}

// refreshModels starts the daily model list refresh and gives it a moment to
// finish, so a check started by the same tick skips a model that has left.
// The provider's reply has no deadline, so the tick does not wait for it.
func (s *Scheduler) refreshModels(ctx context.Context) {
	if !s.refreshing.CompareAndSwap(false, true) {
		return
	}
	done := make(chan struct{})
	s.upkeep.Go(func() {
		defer close(done)
		defer s.refreshing.Store(false)
		if err := s.config.RefreshModelsIfDue(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("model list refresh failed", "err", err)
		}
	})
	select {
	case <-done:
	case <-time.After(modelWait):
	}
}

// prune drops what is past its retention, once a day.
func (s *Scheduler) prune(ctx context.Context) {
	now := s.now()
	if now.Sub(s.lastPrune) < 24*time.Hour {
		return
	}
	n, err := s.checks.PruneRaw(ctx)
	if err != nil && ctx.Err() == nil {
		s.log.Warn("raw response pruning failed", "err", err)
	} else if n > 0 {
		s.log.Info("pruned raw responses past their retention", "answers", n)
	}
	if s.crawlers != nil {
		hits, cerr := s.crawlers.Prune(ctx)
		if cerr != nil && ctx.Err() == nil {
			s.log.Warn("AI crawler hit pruning failed", "err", cerr)
		} else if hits > 0 {
			s.log.Info("pruned AI crawler hits past their retention", "hits", hits)
		}
		err = errors.Join(err, cerr)
	}
	if err == nil {
		s.lastPrune = now
	}
}

// fetchSources starts a round of cited sources unless one is running. A
// round picks its pages when it begins, so when a check ran beside it,
// another follows straight after for what the check cited. A tick with no
// check waits for the next one instead: back-to-back rounds would keep a
// small pool's only lock connection from the other jobs.
func (s *Scheduler) fetchSources(ctx context.Context, checked bool) {
	if checked {
		s.refetch.Store(true)
	}
	if !s.sourcing.CompareAndSwap(false, true) {
		return
	}
	s.upkeep.Go(func() {
		for {
			s.refetch.Store(false)
			s.fetchRound(ctx)
			s.sourcing.Store(false)
			// Read after sourcing is cleared, so a check that just asked
			// either is seen here or starts its own round.
			if ctx.Err() != nil || !s.refetch.Load() || !s.sourcing.CompareAndSwap(false, true) {
				return
			}
		}
	})
}

// fetchRound is one round. A panic in it is logged, so later rounds and the
// checks go on.
func (s *Scheduler) fetchRound(ctx context.Context) {
	defer func() {
		if p := recover(); p != nil {
			s.log.Error("fetching cited sources panicked", "panic", p, "stack", string(debug.Stack()))
		}
	}()
	if n, err := s.sources.Run(ctx); err != nil && ctx.Err() == nil {
		s.log.Warn("fetching cited sources failed", "err", err)
	} else if n > 0 {
		s.log.Info("fetched cited sources", "pages", n)
	}
}
