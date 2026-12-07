-- Optimistic concurrency revision for posts.
-- Every mutation of a post (title/description edit, staff response/status,
-- duplicate marking, tag assignment/removal) increments this value inside the
-- same transaction. Clients read it as `version` and may pass it back on
-- write; the UPDATE only proceeds when the stored version still matches.
ALTER TABLE posts ADD COLUMN version INTEGER NOT NULL DEFAULT 1;
