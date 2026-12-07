-- Merge ledger: every successful "merge into main post" records one row per
-- source (old/duplicate) post. The unique constraint on (tenant_id, source_post_id)
-- is the database-level guard against merging the same post twice.
CREATE TABLE IF NOT EXISTS post_merges (
    id              SERIAL PRIMARY KEY,
    tenant_id       INT NOT NULL REFERENCES tenants(id),
    source_post_id  INT NOT NULL REFERENCES posts(id),
    target_post_id  INT NOT NULL REFERENCES posts(id),
    merged_by_id    INT NOT NULL REFERENCES users(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, source_post_id)
);

CREATE INDEX IF NOT EXISTS post_merges_target_idx
    ON post_merges (tenant_id, target_post_id);

-- Comments moved by a merge keep the id of the post they were originally
-- written on, so the merged discussion can always trace a comment back to
-- the old post (whose link redirects to the main post).
ALTER TABLE comments ADD COLUMN IF NOT EXISTS origin_post_id INT NULL;

ALTER TABLE comments ADD CONSTRAINT comments_origin_post_id_fkey
    FOREIGN KEY (origin_post_id, tenant_id) REFERENCES posts(id, tenant_id);

CREATE INDEX IF NOT EXISTS comments_origin_post_id_idx
    ON comments (tenant_id, origin_post_id)
    WHERE origin_post_id IS NOT NULL;
