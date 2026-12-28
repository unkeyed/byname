-- What the matching patterns found in each post, so a read of the feed
-- does not run them over every stored post again. It is a cache: a row
-- counts only while rules is the fingerprint of today's patterns and
-- seen_at is the post's last_seen_at. Reads judge every other post
-- themselves, so the table can be stale, partial or empty.
-- Anything that changes a post's text or linked_hosts must therefore
-- change its last_seen_at too, or delete its row here.
CREATE TABLE social_verdict (
    -- No foreign key: posts are never deleted, their ids never reused, and
    -- checking one would lock every post each time the rules change.
    mention_id bigint PRIMARY KEY,
    rules bytea NOT NULL,
    seen_at timestamptz NOT NULL,
    excluded text,
    off_topic boolean NOT NULL,
    direct text,
    context text
);
