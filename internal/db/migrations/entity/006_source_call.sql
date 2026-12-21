-- A cited page its own site would not serve is read through Treg, one row
-- per paid call.
CREATE TABLE source_call (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    url text NOT NULL,
    job_run_id bigint REFERENCES job_run (id) ON DELETE SET NULL,
    tool text NOT NULL,
    status text NOT NULL CHECK (status IN ('ok', 'failed', 'refused')),
    cost_usd numeric(12,6),
    treg_call_id text NOT NULL DEFAULT '',
    error text,
    called_at timestamptz NOT NULL,
    CHECK ((status IN ('failed', 'refused')) = (error IS NOT NULL))
);

CREATE INDEX source_call_url ON source_call (url);
CREATE INDEX source_call_called_at ON source_call (called_at);

ALTER TABLE source_page ADD COLUMN read_by text CHECK (read_by IN ('direct', 'treg'));

UPDATE source_page SET read_by = 'direct' WHERE status = 'ok';

CREATE OR REPLACE VIEW spend AS
 SELECT 'checks'::text AS source,
    run.id AS run_id,
    run.started_at AS at,
    run.spend_usd AS usd
   FROM run
  WHERE (run.started_at IS NOT NULL)
UNION ALL
 SELECT 'social'::text AS source,
    NULL::bigint AS run_id,
    social_call.called_at AS at,
    social_call.cost_usd AS usd
   FROM social_call
  WHERE (social_call.cost_usd IS NOT NULL)
UNION ALL
 SELECT 'brands'::text AS source,
    brand_call.run_id,
    brand_call.called_at AS at,
    brand_call.cost_usd AS usd
   FROM brand_call
  WHERE (brand_call.cost_usd IS NOT NULL)
UNION ALL
 SELECT 'mcp_review'::text AS source,
    NULL::bigint AS run_id,
    mcp_review.called_at AS at,
    mcp_review.cost_usd AS usd
   FROM mcp_review
  WHERE (mcp_review.cost_usd IS NOT NULL)
UNION ALL
 SELECT 'sources'::text AS source,
    NULL::bigint AS run_id,
    source_call.called_at AS at,
    source_call.cost_usd AS usd
   FROM source_call
  WHERE (source_call.cost_usd IS NOT NULL);
