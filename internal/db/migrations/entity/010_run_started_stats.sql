-- Reports filter checks on this expression. Without statistics on it
-- Postgres assumes a third of all checks match and reads every answer.
CREATE STATISTICS run_started ON (coalesce(started_at, queued_at)) FROM run;

-- The statistics are empty until the table is next analyzed.
ANALYZE run;
