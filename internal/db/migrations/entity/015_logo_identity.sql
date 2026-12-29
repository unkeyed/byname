-- Keep billed calls in spend and monthly totals after an identity change.
ALTER TABLE brand_call ADD COLUMN superseded boolean NOT NULL DEFAULT false;

CREATE FUNCTION invalidate_brand_logo() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    DELETE FROM brand_logo WHERE brand_id = NEW.id;
    UPDATE brand_call SET superseded = true
        WHERE purpose = 'lookup' AND brand_id = NEW.id AND NOT superseded;
    RETURN NEW;
END;
$$;

CREATE TRIGGER brand_logo_identity AFTER UPDATE OF name, domains ON brand
    FOR EACH ROW WHEN (OLD.name IS DISTINCT FROM NEW.name OR OLD.domains[1] IS DISTINCT FROM NEW.domains[1])
    EXECUTE FUNCTION invalidate_brand_logo();
