-- Track which moderator declined a post during moderation, so the decision
-- stays on record and the post becomes eligible for exactly one appeal.
ALTER TABLE posts ADD COLUMN moderation_declined_by INTEGER REFERENCES users(id);

CREATE TABLE post_appeals (
    id SERIAL PRIMARY KEY,
    tenant_id INTEGER NOT NULL REFERENCES tenants(id),
    post_id INTEGER NOT NULL REFERENCES posts(id),
    user_id INTEGER NOT NULL REFERENCES users(id),
    reason TEXT NOT NULL,
    status VARCHAR(16) NOT NULL DEFAULT 'pending',
    -- Snapshot of the original moderation decision; never updated after insert.
    original_response TEXT,
    declined_by INTEGER REFERENCES users(id),
    declined_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at TIMESTAMPTZ,
    resolved_by INTEGER REFERENCES users(id)
);

-- One appeal per post, ever: the appeal row is the trackable record of the process.
CREATE UNIQUE INDEX post_appeals_tenant_post_uidx ON post_appeals(tenant_id, post_id);
CREATE INDEX post_appeals_tenant_status_idx ON post_appeals(tenant_id, status);
