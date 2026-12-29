-- Preserve comparisons after request details expire. The cutoff prevents
-- replayed batches from adding the same expired hits back to the counts.
ALTER TABLE instance_settings ADD COLUMN crawler_pruned_before timestamptz;

CREATE TABLE crawler_count (
    at timestamptz NOT NULL,
    crawler text NOT NULL,
    hits bigint NOT NULL,
    PRIMARY KEY (at, crawler)
);
