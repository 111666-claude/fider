-- Optional capacity (committable workload) for a single roadmap stage, which is
-- modeled as a post status (planned / started / completed).
-- A missing row, or a NULL capacity, means the stage stays unlimited and keeps
-- the legacy behavior.
CREATE TABLE IF NOT EXISTS roadmap_stage_capacities (
    id          SERIAL PRIMARY KEY,
    tenant_id   INTEGER NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    status      SMALLINT NOT NULL,
    capacity    INTEGER NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT roadmap_stage_capacities_capacity_check CHECK (capacity IS NULL OR capacity >= 0),
    CONSTRAINT roadmap_stage_capacities_tenant_status_key UNIQUE (tenant_id, status)
);

-- Feedback posts that requested entry into a capped stage while it was full.
-- Ordering is FIFO by (enqueued_at, id); promoted_at is set when the post is
-- auto-admitted into the stage so the same queue entry can never promote twice.
-- The unique key allows a post to re-queue for the same stage later (the row is
-- reactivated instead of inserting a second history row).
CREATE TABLE IF NOT EXISTS post_waitlist (
    id           BIGSERIAL PRIMARY KEY,
    tenant_id     INTEGER NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    post_id       INTEGER NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    stage_status  SMALLINT NOT NULL,
    enqueued_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    promoted_at   TIMESTAMPTZ NULL,
    CONSTRAINT post_waitlist_tenant_post_stage_key UNIQUE (tenant_id, post_id, stage_status)
);

-- Active queue head lookup in stable time order (id is the tie-breaker).
CREATE INDEX IF NOT EXISTS post_waitlist_queue_idx
    ON post_waitlist (tenant_id, stage_status, enqueued_at, id)
    WHERE promoted_at IS NULL;

CREATE INDEX IF NOT EXISTS roadmap_stage_capacities_tenant_idx
    ON roadmap_stage_capacities (tenant_id);
