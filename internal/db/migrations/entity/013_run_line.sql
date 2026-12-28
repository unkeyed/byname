-- What a finished check's answers add up to, so a report over past checks
-- does not count every answer again. The answers stay the truth: a run
-- without rows in run_line is counted live by the _now views, and the
-- triggers below delete a run's rows in the transaction that changes what
-- they add up to, whichever release or tool makes the change.

-- Taken up front in the order a check and a brand edit write, so neither
-- can deadlock with this file. Reads go on; writes wait a moment.
LOCK TABLE question, answer, brand_mention, run IN SHARE ROW EXCLUSIVE MODE;

-- calls, answered, mentioned and cited leave out questions that count in
-- no score. The rest covers every answer.
CREATE TABLE run_line (
    run_id bigint NOT NULL REFERENCES run (id) ON DELETE CASCADE,
    surface_model_id bigint NOT NULL,
    endpoint text NOT NULL,
    fidelity text NOT NULL,
    calls integer NOT NULL,
    answered integer NOT NULL,
    mentioned integer NOT NULL,
    cited integer NOT NULL,
    all_calls integer NOT NULL,
    all_answered integer NOT NULL,
    cost_usd numeric,
    cost_calls integer NOT NULL,
    missing_cost integer NOT NULL,
    PRIMARY KEY (run_id, surface_model_id, endpoint, fidelity)
);

-- How many of a line's scored answers named each tracked brand, and how
-- many of those did not fail.
CREATE TABLE run_line_brand (
    run_id bigint NOT NULL REFERENCES run (id) ON DELETE CASCADE,
    surface_model_id bigint NOT NULL,
    endpoint text NOT NULL,
    fidelity text NOT NULL,
    brand_id bigint NOT NULL,
    mentions integer NOT NULL,
    answered_mentions integer NOT NULL,
    PRIMARY KEY (run_id, surface_model_id, endpoint, fidelity, brand_id)
);

CREATE VIEW run_line_live AS
SELECT r.id AS run_id, coalesce(r.started_at, r.queued_at) AS started, l.*
FROM run r CROSS JOIN LATERAL (
    SELECT a.surface_model_id, a.endpoint, a.fidelity,
        (count(*) FILTER (WHERE q.counts_in_scores))::integer AS calls,
        (count(*) FILTER (WHERE q.counts_in_scores AND a.status <> 'failed'))::integer AS answered,
        (count(*) FILTER (WHERE q.counts_in_scores AND a.mentioned))::integer AS mentioned,
        (count(*) FILTER (WHERE q.counts_in_scores AND a.cited))::integer AS cited,
        count(*)::integer AS all_calls,
        (count(*) FILTER (WHERE a.status <> 'failed'))::integer AS all_answered,
        sum(a.cost_usd) AS cost_usd,
        count(a.cost_usd)::integer AS cost_calls,
        (count(*) FILTER (WHERE a.cost_usd IS NULL AND a.status <> 'failed'))::integer AS missing_cost
    FROM answer a JOIN question q ON q.id = a.question_id
    WHERE a.run_id = r.id
    GROUP BY a.surface_model_id, a.endpoint, a.fidelity
) l;

CREATE VIEW run_line_brand_live AS
SELECT r.id AS run_id, coalesce(r.started_at, r.queued_at) AS started, l.*
FROM run r CROSS JOIN LATERAL (
    SELECT a.surface_model_id, a.endpoint, a.fidelity, bm.brand_id, count(*)::integer AS mentions,
        (count(*) FILTER (WHERE a.status <> 'failed'))::integer AS answered_mentions
    FROM answer a JOIN question q ON q.id = a.question_id JOIN brand_mention bm ON bm.answer_id = a.id
    WHERE a.run_id = r.id AND q.counts_in_scores
    GROUP BY a.surface_model_id, a.endpoint, a.fidelity, bm.brand_id
) l;

-- The runs to count live are an array because the planner then expects
-- few. Joined, it expects half of all runs, and compiles (JIT) a plan for
-- them that takes longer than the read.
CREATE VIEW run_line_now AS
SELECT l.run_id, coalesce(r.started_at, r.queued_at) AS started, l.surface_model_id, l.endpoint, l.fidelity,
    l.calls, l.answered, l.mentioned, l.cited, l.all_calls, l.all_answered, l.cost_usd, l.cost_calls, l.missing_cost
FROM run_line l JOIN run r ON r.id = l.run_id
UNION ALL
SELECT * FROM run_line_live WHERE run_id = ANY (ARRAY(SELECT id FROM run u WHERE NOT EXISTS (SELECT 1 FROM run_line l WHERE l.run_id = u.id)));

CREATE VIEW run_line_brand_now AS
SELECT l.run_id, coalesce(r.started_at, r.queued_at) AS started, l.surface_model_id, l.endpoint, l.fidelity, l.brand_id, l.mentions, l.answered_mentions
FROM run_line_brand l JOIN run r ON r.id = l.run_id
UNION ALL
SELECT * FROM run_line_brand_live WHERE run_id = ANY (ARRAY(SELECT id FROM run u WHERE NOT EXISTS (SELECT 1 FROM run_line l WHERE l.run_id = u.id)));

-- The shared lock is what keeps results.StoreLines, which takes the same
-- key exclusively, from storing a count made before this transaction
-- commits: this DELETE could not see those rows. The DELETE runs on a
-- snapshot taken after the lock, so it needs READ COMMITTED, which every
-- writer uses. The key is db.EntityLock("byname.run_line"). False means no
-- run has rows left, and none can get any before this transaction ends.
CREATE FUNCTION run_line_clear(runs bigint[]) RETURNS boolean LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    PERFORM pg_advisory_xact_lock_shared(hashtext(CASE WHEN current_schema() ~ '^entity_[0-9]+$'
        THEN 'byname.run_line:' || current_schema() ELSE 'byname.run_line' END));
    DELETE FROM run_line WHERE run_id = ANY (runs);
    DELETE FROM run_line_brand WHERE run_id = ANY (runs);
    RETURN EXISTS (SELECT 1 FROM run_line);
END $$;

-- A brand edit can change every answer there is. A transition table would
-- copy each one, text and all, so this works by row, and the setting names
-- the run cleared last, for the update trigger to skip its other answers:
-- they come together. The setting rolls back with the DELETE it stands
-- for, at a savepoint too.
CREATE FUNCTION run_line_answer() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    run bigint := CASE WHEN TG_OP = 'DELETE' THEN OLD.run_id ELSE NEW.run_id END;
BEGIN
    EXECUTE format('SELECT %I.run_line_clear($1)', TG_TABLE_SCHEMA)
        USING ARRAY[run, CASE WHEN TG_OP = 'UPDATE' THEN OLD.run_id END];
    PERFORM set_config('byname.run_line_cleared', TG_RELID || '.' || run, true);
    RETURN CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END;
END $$;

-- Mentions are short, so these see all of a statement's at once. Mentions
-- deleted along with their answer find no answer here; the answer's own
-- trigger clears its run. Past a thousand it is quicker to count every run
-- again than to find which ones they belong to.
CREATE FUNCTION run_line_mentions(answers bigint[]) RETURNS void LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF NOT run_line_clear('{}') THEN
        RETURN;
    END IF;
    IF cardinality(answers) > 1000 THEN
        DELETE FROM run_line;
        DELETE FROM run_line_brand;
    ELSE
        PERFORM run_line_clear(ARRAY(SELECT DISTINCT run_id FROM answer WHERE id = ANY (answers)));
    END IF;
END $$;

CREATE FUNCTION run_line_mention() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    PERFORM run_line_mentions(ARRAY(SELECT answer_id FROM changed LIMIT 1001));
    RETURN NULL;
END $$;

CREATE FUNCTION run_line_mention_update() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    PERFORM run_line_mentions(ARRAY(SELECT answer_id FROM (SELECT answer_id FROM was UNION ALL SELECT answer_id FROM changed) c LIMIT 1001));
    RETURN NULL;
END $$;

CREATE FUNCTION run_line_question() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    PERFORM run_line_clear(ARRAY(SELECT DISTINCT a.run_id
        FROM was o JOIN changed n ON n.id = o.id JOIN answer a ON a.question_id = n.id
        WHERE o.counts_in_scores <> n.counts_in_scores));
    RETURN NULL;
END $$;

CREATE TRIGGER run_line_question AFTER UPDATE ON question
    REFERENCING OLD TABLE AS was NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION run_line_question();
CREATE TRIGGER run_line_answer BEFORE INSERT OR DELETE ON answer
    FOR EACH ROW EXECUTE FUNCTION run_line_answer();
-- An update of anything else, such as dropping old raw responses, keeps
-- the rows.
CREATE TRIGGER run_line_answer_update BEFORE UPDATE ON answer FOR EACH ROW
    WHEN ((OLD.run_id, OLD.question_id, OLD.surface_model_id, OLD.endpoint, OLD.fidelity, OLD.status, OLD.mentioned, OLD.cited, OLD.cost_usd)
        IS DISTINCT FROM (NEW.run_id, NEW.question_id, NEW.surface_model_id, NEW.endpoint, NEW.fidelity, NEW.status, NEW.mentioned, NEW.cited, NEW.cost_usd)
        AND (OLD.run_id <> NEW.run_id OR current_setting('byname.run_line_cleared', true) IS DISTINCT FROM OLD.tableoid || '.' || OLD.run_id))
    EXECUTE FUNCTION run_line_answer();
CREATE TRIGGER run_line_insert AFTER INSERT ON brand_mention
    REFERENCING NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION run_line_mention();
CREATE TRIGGER run_line_update AFTER UPDATE ON brand_mention
    REFERENCING OLD TABLE AS was NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION run_line_mention_update();
CREATE TRIGGER run_line_delete AFTER DELETE ON brand_mention
    REFERENCING OLD TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION run_line_mention();
