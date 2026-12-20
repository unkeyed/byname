package social

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/unkeyed/byname/internal/core"
)

// A review changes specific posts only. Different decisions in one batch
// let a reviewer undo the whole selection, including any earlier choices.
type Review struct {
	ID       int64  `json:"id" jsonschema:"the stored mention id, not the network's post id"`
	Decision string `json:"decision" jsonschema:"keep, hide or auto to use matching again"`
}

type ReviewInput struct {
	Reviews []Review `json:"reviews" jsonschema:"1 to 100 distinct posts in this entity"`
}

type ReviewResult struct {
	Reviewed int `json:"reviewed"`
}

func (s *Service) ReviewMentions(ctx context.Context, in ReviewInput) (ReviewResult, error) {
	if len(in.Reviews) < 1 || len(in.Reviews) > 100 {
		return ReviewResult{}, fmt.Errorf("%w: review 1 to 100 posts at a time", core.ErrInvalid)
	}
	var ids []int64
	var decisions []string
	seen := map[int64]bool{}
	for _, r := range in.Reviews {
		if r.ID < 1 || seen[r.ID] {
			return ReviewResult{}, fmt.Errorf("%w: give each positive mention id once", core.ErrInvalid)
		}
		if r.Decision != "auto" && r.Decision != "keep" && r.Decision != "hide" {
			return ReviewResult{}, fmt.Errorf("%w: decision must be keep, hide or auto", core.ErrInvalid)
		}
		seen[r.ID] = true
		ids = append(ids, r.ID)
		decisions = append(decisions, r.Decision)
	}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE social_mention m SET decision = r.decision
			FROM unnest($1::bigint[], $2::text[]) r(id, decision) WHERE m.id = r.id`, ids, decisions)
		if err != nil {
			return err
		}
		if int(tag.RowsAffected()) != len(ids) {
			return fmt.Errorf("%w: one or more social mentions do not exist", core.ErrNotFound)
		}
		return nil
	})
	if err != nil {
		return ReviewResult{}, err
	}
	return ReviewResult{Reviewed: len(ids)}, nil
}
