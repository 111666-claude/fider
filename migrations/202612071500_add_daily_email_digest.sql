-- User-level optional daily email digest.
--
-- Preferences are stored in the existing user_settings table:
--   digest_enabled  : "1" opts the user into the daily digest email
--   digest_timezone : IANA timezone name (e.g. "America/New_York"), default UTC
--
-- digest_events is the per-user buffer of collected post events. The unique
-- event_key makes ingestion idempotent (duplicate deliveries are deduped).
CREATE TABLE IF NOT EXISTS digest_events (
    id           BIGSERIAL PRIMARY KEY,
    tenant_id    INTEGER NOT NULL REFERENCES tenants(id),
    user_id      INTEGER NOT NULL REFERENCES users(id),
    post_id      INTEGER NOT NULL REFERENCES posts(id),
    event_kind   VARCHAR(32) NOT NULL,
    event_key    VARCHAR(160) NOT NULL,
    actor_name   VARCHAR(100) NOT NULL DEFAULT '',
    title        VARCHAR(500) NOT NULL DEFAULT '',
    excerpt      TEXT NOT NULL DEFAULT '',
    event_at     TIMESTAMPTZ NOT NULL,
    window_date  DATE NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT digest_events_user_event_key_uq UNIQUE (tenant_id, user_id, event_key)
);

CREATE INDEX IF NOT EXISTS digest_events_window_idx
    ON digest_events (tenant_id, user_id, window_date, event_at, id);

CREATE INDEX IF NOT EXISTS digest_events_post_idx
    ON digest_events (post_id);

-- digest_deliveries is the per-user, per-local-window send ledger. The unique
-- constraint guarantees that a closed window can produce at most one digest
-- email; pending/failed rows are retried by the job.
CREATE TABLE IF NOT EXISTS digest_deliveries (
    id           BIGSERIAL PRIMARY KEY,
    tenant_id    INTEGER NOT NULL REFERENCES tenants(id),
    user_id      INTEGER NOT NULL REFERENCES users(id),
    window_date  DATE NOT NULL,
    status       VARCHAR(16) NOT NULL DEFAULT 'pending',
    attempts     INTEGER NOT NULL DEFAULT 0,
    event_count  INTEGER NOT NULL DEFAULT 0,
    last_error   TEXT NOT NULL DEFAULT '',
    sent_at      TIMESTAMPTZ NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT digest_deliveries_user_window_uq UNIQUE (tenant_id, user_id, window_date)
);

CREATE INDEX IF NOT EXISTS digest_deliveries_status_idx
    ON digest_deliveries (status, window_date);
