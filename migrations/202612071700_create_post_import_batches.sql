-- Stages CSV post-import previews so a confirm call can be retried without
-- creating duplicate posts. A batch is tied to a tenant and the exact file
-- content (sha256); the unique key makes repeated confirm requests idempotent.
CREATE TABLE post_import_batches (
    id           SERIAL PRIMARY KEY,
    tenant_id    INTEGER NOT NULL REFERENCES tenants(id),
    batch_key    VARCHAR(64) NOT NULL,
    file_hash    VARCHAR(64) NOT NULL,
    status       VARCHAR(20) NOT NULL DEFAULT 'pending',
    total_rows   INTEGER NOT NULL DEFAULT 0,
    created_by   INTEGER NOT NULL REFERENCES users(id),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    confirmed_at TIMESTAMPTZ NULL,
    UNIQUE (tenant_id, batch_key)
);

CREATE INDEX post_import_batches_tenant_idx ON post_import_batches (tenant_id, status);
