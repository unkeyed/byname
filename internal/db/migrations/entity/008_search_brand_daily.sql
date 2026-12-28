-- Each provider's clicks split by brand, added up per span of days, so a
-- read does not match every stored query against the branded terms again.
-- The arrays are parallel, one entry per span. A row answers only for its
-- site and terms. No row means the split is read from search_query_stats,
-- so losing one is slow, never wrong.
CREATE TABLE search_brand_split (
    provider text PRIMARY KEY,
    site text NOT NULL,
    terms text[] NOT NULL,
    first_days date[] NOT NULL,
    last_days date[] NOT NULL,
    brand_clicks bigint[] NOT NULL,
    non_brand_clicks bigint[] NOT NULL
);

-- Any write to the rows a split was added up from drops it in the same
-- transaction. A trigger does it, so a replica on an earlier release that
-- syncs during a deploy drops it too. The table is found through the
-- trigger's own schema, never the writer's search_path.
CREATE FUNCTION search_brand_split_drop() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    EXECUTE format('DELETE FROM %I.search_brand_split', TG_TABLE_SCHEMA);
    RETURN NULL;
END
$$;

CREATE TRIGGER search_brand_split_drop
    AFTER INSERT OR UPDATE OR DELETE OR TRUNCATE ON search_query_stats
    FOR EACH STATEMENT EXECUTE FUNCTION search_brand_split_drop();
