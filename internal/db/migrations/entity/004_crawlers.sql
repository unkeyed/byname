CREATE TABLE crawler_hit (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at timestamptz NOT NULL,
    crawler text NOT NULL,
    host text NOT NULL DEFAULT '',
    path text NOT NULL,
    status smallint NOT NULL DEFAULT 0,
    ip inet,
    user_agent text NOT NULL,
    -- The natural key: a drain that resends a batch adds nothing.
    CONSTRAINT crawler_hit_request UNIQUE NULLS NOT DISTINCT (at, crawler, host, path, status, ip)
);

CREATE INDEX crawler_hit_at ON crawler_hit (at DESC, id DESC);
CREATE INDEX crawler_hit_crawler ON crawler_hit (crawler, at DESC);

ALTER TABLE instance_settings
    ADD COLUMN crawler_token_hash bytea,
    ADD COLUMN crawler_token_hint text,
    ADD COLUMN crawler_lines bigint NOT NULL DEFAULT 0,
    ADD COLUMN crawler_last_received_at timestamptz;
