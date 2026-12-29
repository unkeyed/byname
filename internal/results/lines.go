package results

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/unkeyed/byname/internal/db"
)

// Past checks rarely change, so what each one's answers add up to is
// stored in run_line and run_line_brand. Reports read the views
// run_line_now and run_line_brand_now, which count a run without stored
// rows from its answers. Triggers on the answers delete a run's rows when
// its count changes, so a run is at worst slower to read, never wrong.

// linesLock keeps a writer's trigger and StoreLines apart: see
// run_line_clear in 013_run_line.sql, which spells out the same key.
var linesLock = db.EntityLock("byname.run_line")

// linesBatch is how many runs one transaction stores. A check saving an
// answer waits for it, so it stays small.
const linesBatch = 20

const (
	linesTries = 10
	linesPause = time.Second
)

// Rescored makes KeepLines count again now rather than within the minute.
func (s *Service) Rescored() {
	select {
	case s.uncounted <- struct{}{}:
	default:
	}
}

// KeepLines keeps finished runs' lines stored until ctx ends: at start, after
// Rescored, and every minute for checks that finished and for edits made
// on another replica.
func (s *Service) KeepLines(ctx context.Context, log *slog.Logger) {
	ctx = db.Background(ctx)
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		if err := s.StoreAllLines(ctx); err != nil && ctx.Err() == nil {
			log.Warn("storing what checks add up to failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.uncounted:
		}
	}
}

// StoreAllLines stores the lines of every finished run that has none: each
// new check, and past ones a brand edit or an upgrade left uncounted.
// Another replica may do the same at once; each run is stored once.
func (s *Service) StoreAllLines(ctx context.Context) error {
	for busy := 0; busy < linesTries; {
		n, ok, err := s.StoreLines(ctx)
		if err != nil || ok && n == 0 {
			return err
		}
		if ok {
			continue
		}
		busy++
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(linesPause):
		}
	}
	return nil
}

// StoreLines stores the lines of up to linesBatch finished runs without
// any, newest first, and returns how many it found. ok is false when an
// uncommitted write to the answers kept it from counting.
func (s *Service) StoreLines(ctx context.Context) (n int, ok bool, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// A check locks its run and then waits for linesLock in the trigger.
		// Locking runs first, skipping taken ones, and only trying for
		// linesLock means this never waits, so the two cannot deadlock.
		rows, err := tx.Query(ctx, `SELECT id FROM run r WHERE status NOT IN ('queued', 'running')
				AND NOT EXISTS (SELECT 1 FROM run_line l WHERE l.run_id = r.id)
				AND EXISTS (SELECT 1 FROM answer a WHERE a.run_id = r.id)
			ORDER BY id DESC LIMIT $1 FOR KEY SHARE SKIP LOCKED`, linesBatch)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		if n = len(ids); n == 0 {
			ok = true
			return nil
		}
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(`+linesLock+`)`).Scan(&ok); err != nil || !ok {
			return err
		}
		// Another replica may have stored some since. run_line marks a run as
		// stored, so it goes last.
		const missing = ` WHERE v.run_id = ANY($1) AND NOT EXISTS (SELECT 1 FROM run_line l WHERE l.run_id = v.run_id)`
		if _, err := tx.Exec(ctx, `INSERT INTO run_line_brand (run_id, surface_model_id, endpoint, fidelity, brand_id, mentions, answered_mentions)
			SELECT run_id, surface_model_id, endpoint, fidelity, brand_id, mentions, answered_mentions FROM run_line_brand_live v`+missing, ids); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO run_line (run_id, surface_model_id, endpoint, fidelity,
				calls, answered, mentioned, cited, all_calls, all_answered, cost_usd, cost_calls, missing_cost)
			SELECT run_id, surface_model_id, endpoint, fidelity,
				calls, answered, mentioned, cited, all_calls, all_answered, cost_usd, cost_calls, missing_cost FROM run_line_live v`+missing, ids)
		return err
	})
	return n, ok, err
}
