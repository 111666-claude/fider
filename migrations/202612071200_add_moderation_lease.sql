-- Moderation lease (claim) and audit trail.
--
-- Every pending post/comment can be claimed by at most one staff member at a
-- time. The claim has an expiring lease: while it is active only the claimant
-- (presenting the opaque claim token) may approve or decline the item. Once the
-- lease expires another moderator may take the item over. The unique key
-- (tenant_id, item_type, item_id) guarantees there is never more than one
-- current claim per item, and every statement is tenant scoped so claims can
-- never cross tenants.

CREATE TABLE IF NOT EXISTS moderation_claims (
    id                 BIGSERIAL    PRIMARY KEY,
    tenant_id          INTEGER      NOT NULL REFERENCES tenants(id),
    item_type          VARCHAR(16)  NOT NULL CHECK (item_type IN ('post', 'comment')),
    item_id            INTEGER      NOT NULL,
    claimant_user_id   INTEGER      NOT NULL REFERENCES users(id),
    token              VARCHAR(64)  NOT NULL,
    status             VARCHAR(16)  NOT NULL DEFAULT 'active'
                                     CHECK (status IN ('active', 'released', 'completed')),
    decision           VARCHAR(16)  NULL CHECK (decision IS NULL OR decision IN ('approved', 'declined')),
    claimed_at         TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    expires_at         TIMESTAMPTZ  NOT NULL,
    released_at        TIMESTAMPTZ  NULL,
    completed_at       TIMESTAMPTZ  NULL,
    created_at         TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_moderation_claims_item UNIQUE (tenant_id, item_type, item_id)
);

CREATE INDEX IF NOT EXISTS idx_moderation_claims_claimant
    ON moderation_claims (tenant_id, claimant_user_id);

CREATE INDEX IF NOT EXISTS idx_moderation_claims_active_expiry
    ON moderation_claims (expires_at) WHERE status = 'active';

-- Append-only record of every coordination event and every moderation decision.
-- One row per state-changing event; duplicate submit retries do not add a
-- second decision row.
CREATE TABLE IF NOT EXISTS moderation_audit_events (
    id             BIGSERIAL    PRIMARY KEY,
    tenant_id      INTEGER      NOT NULL REFERENCES tenants(id),
    item_type      VARCHAR(16)  NOT NULL CHECK (item_type IN ('post', 'comment')),
    item_id        INTEGER      NOT NULL,
    actor_user_id  INTEGER      NULL REFERENCES users(id),
    action         VARCHAR(32)  NOT NULL,
    result         VARCHAR(32)  NULL,
    detail         JSONB        NOT NULL DEFAULT '{}'::jsonb,
    created_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_moderation_audit_item
    ON moderation_audit_events (tenant_id, item_type, item_id, id);

CREATE INDEX IF NOT EXISTS idx_moderation_audit_actor
    ON moderation_audit_events (tenant_id, actor_user_id, id);
