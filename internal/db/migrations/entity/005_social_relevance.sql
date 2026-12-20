-- A search finds candidates. Relevance is evaluated on reads, so the same
-- rules apply to posts from before the upgrade and newly fetched ones.
ALTER TABLE instance_settings
    ADD COLUMN social_match_mode text NOT NULL DEFAULT 'focused'
        CHECK (social_match_mode IN ('focused', 'custom', 'all')),
    ADD COLUMN social_topics text[] NOT NULL DEFAULT '{}'
        CHECK (cardinality(social_topics) <= 40);

-- A decision belongs to the post, across searches and engagement updates.
-- Linked hosts come from the destination of a story or an expanded link,
-- distinct from the social permalink (which can contain an author's name).
ALTER TABLE social_mention
    ADD COLUMN decision text NOT NULL DEFAULT 'auto'
        CHECK (decision IN ('auto', 'keep', 'hide')),
    ADD COLUMN linked_hosts text[] NOT NULL DEFAULT '{}';
