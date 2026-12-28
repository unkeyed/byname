-- What the answers of each check cited, as small numbers, so the sources
-- report adds up integers instead of sorting every cited URL.
--
-- cited_name numbers the URLs and domains answers cite.
CREATE TABLE cited_name (
    id int GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL UNIQUE
);

-- One row per check and pair. pages and domains hold one element per
-- citation, answer by answer: a citation of page pages[i] on domain
-- domains[i]. links holds how many of them each citing answer has, so
-- links {2,3} is an answer with the first two and one with the next three.
-- own is the pages that were on your domains.
CREATE TABLE run_sources (
    run_id bigint NOT NULL REFERENCES run (id) ON DELETE CASCADE,
    surface_model_id bigint NOT NULL,
    answered int NOT NULL,
    links int[] NOT NULL,
    pages int[] NOT NULL,
    domains int[] NOT NULL,
    own int[] NOT NULL,
    PRIMARY KEY (run_id, surface_model_id)
);

-- Whether a check's run_sources rows still say what its answers do. While
-- they don't, reports read the answers.
CREATE TABLE run_sources_state (
    run_id bigint PRIMARY KEY REFERENCES run (id) ON DELETE CASCADE,
    current boolean NOT NULL
);

-- Wait for the answer being stored, and take the tables in the order a
-- rescore does, so neither can deadlock with the triggers below.
LOCK TABLE run IN EXCLUSIVE MODE;
LOCK TABLE citation, answer IN SHARE ROW EXCLUSIVE MODE;

INSERT INTO run_sources_state (run_id, current) SELECT id, false FROM run;

-- Triggers rather than the code that writes, because a replica still on the
-- release before this one writes answers too. The upsert locks the row even
-- when it is already false, so a fill never misses a write in progress.
CREATE FUNCTION answer_changed() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    INSERT INTO run_sources_state AS s (run_id, current)
        SELECT id, false FROM run WHERE id IN (OLD.run_id, NEW.run_id) ORDER BY id
        ON CONFLICT (run_id) DO UPDATE SET current = false WHERE s.current;
    RETURN NULL;
END $$;

CREATE FUNCTION citation_changed() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    INSERT INTO run_sources_state AS s (run_id, current)
        SELECT id, false FROM run WHERE id IN (SELECT a.run_id FROM changed c JOIN answer a ON a.id = c.answer_id) ORDER BY id
        ON CONFLICT (run_id) DO UPDATE SET current = false WHERE s.current;
    RETURN NULL;
END $$;

CREATE TRIGGER answer_added AFTER INSERT OR DELETE ON answer FOR EACH ROW EXECUTE FUNCTION answer_changed();
CREATE TRIGGER answer_updated AFTER UPDATE ON answer FOR EACH ROW
    WHEN ((OLD.run_id, OLD.surface_model_id, OLD.status) IS DISTINCT FROM (NEW.run_id, NEW.surface_model_id, NEW.status))
    EXECUTE FUNCTION answer_changed();
CREATE TRIGGER citation_added AFTER INSERT ON citation REFERENCING NEW TABLE AS changed
    FOR EACH STATEMENT EXECUTE FUNCTION citation_changed();
CREATE TRIGGER citation_updated AFTER UPDATE ON citation REFERENCING NEW TABLE AS changed
    FOR EACH STATEMENT EXECUTE FUNCTION citation_changed();
CREATE TRIGGER citation_removed AFTER DELETE ON citation REFERENCING OLD TABLE AS changed
    FOR EACH STATEMENT EXECUTE FUNCTION citation_changed();
