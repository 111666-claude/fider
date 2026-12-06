-- One-time scheduled status changes for individual posts.
-- A background job (ScheduledPostStatusJob) picks due rows, re-validates the post
-- and tenant, applies the status change and notifies subscribers exactly once.
CREATE TABLE post_status_schedules (
    id             SERIAL PRIMARY KEY,
    tenant_id      INTEGER NOT NULL REFERENCES tenants(id),
    post_id        INTEGER NOT NULL,
    target_status  INTEGER NOT NULL,
    -- status the post had when the schedule was created; a different live status at
    -- execution time means a human changed it first and the schedule must conflict
    snapshot_status INTEGER NOT NULL,
    response_text  TEXT NOT NULL DEFAULT '',
    execute_at     TIMESTAMPTZ NOT NULL,
    requested_by   INTEGER NOT NULL,
    -- lifecycle: 'pending' (default), 'completed', 'cancelled', 'conflict', 'failed'
    status         VARCHAR(20) NOT NULL DEFAULT 'pending',
    -- the post status observed at execution when it no longer matches expected_status
    conflict_status INTEGER NULL,
    processed_at   TIMESTAMPTZ NULL,
    error_message  TEXT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (post_id, tenant_id) REFERENCES posts(id, tenant_id),
    FOREIGN KEY (requested_by, tenant_id) REFERENCES users(id, tenant_id)
);

-- The job scans for due, still-pending schedules.
CREATE INDEX idx_post_status_schedules_due
    ON post_status_schedules (execute_at)
    WHERE status = 'pending';

-- At most one pending schedule per post: re-scheduling must replace or be
-- explicitly rejected, never silently stack two timers on the same post.
CREATE UNIQUE INDEX uq_post_status_schedules_one_pending_per_post
    ON post_status_schedules (post_id, tenant_id)
    WHERE status = 'pending';
