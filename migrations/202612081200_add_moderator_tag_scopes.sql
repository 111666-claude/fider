-- Tag-scoped moderator permissions.
-- A row here limits a collaborator (moderator) to moderating only posts/comments
-- carrying one of the given tags. Collaborators with no row keep tenant-wide
-- access (the historical behaviour). Administrators are never scoped.
CREATE TABLE IF NOT EXISTS moderator_tag_scopes (
    id SERIAL PRIMARY KEY,
    tenant_id INTEGER NOT NULL REFERENCES tenants(id),
    user_id INTEGER NOT NULL,
    tag_id INTEGER NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, user_id, tag_id),
    FOREIGN KEY (user_id, tenant_id) REFERENCES users(id, tenant_id) ON DELETE CASCADE,
    FOREIGN KEY (tag_id, tenant_id) REFERENCES tags(id, tenant_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_moderator_tag_scopes_user ON moderator_tag_scopes(tenant_id, user_id);
