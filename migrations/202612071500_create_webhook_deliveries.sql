-- Bounded, durable record of outbound webhook delivery attempts.
-- Each row is one business event dispatched to one webhook subscription.
-- The rendered request is snapshotted so a replay never re-runs (or creates)
-- a business event: it only resends the exact same HTTP request.
CREATE TABLE IF NOT EXISTS webhook_deliveries (
  id SERIAL PRIMARY KEY,
  -- Stable event identifier exposed to administrators (never reused).
  event_id VARCHAR(40) NOT NULL,
  webhook_id INT NOT NULL REFERENCES webhooks (id) ON DELETE CASCADE,
  tenant_id INT NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
  type SMALLINT NOT NULL,
  -- Snapshot of the request as rendered from the event props at trigger time.
  request_url TEXT NOT NULL,
  request_content TEXT NULL,
  http_method VARCHAR(50) NOT NULL,
  -- Original request headers; serialized as redacted when sent to the UI.
  http_headers JSONB NULL,
  -- pending: awaiting (re)delivery; success: accepted; failed: retries exhausted;
  -- cancelled: subscription disabled while the delivery was still pending.
  status SMALLINT NOT NULL,
  attempts INT NOT NULL DEFAULT 0,
  max_attempts INT NOT NULL,
  -- Redacted, length-capped view of the last failure (never raw secrets/bodies wholesale).
  last_status_code INT NOT NULL DEFAULT 0,
  last_error TEXT NOT NULL DEFAULT '',
  next_attempt_at TIMESTAMPTZ NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Retry scheduler hot path: due pending deliveries, oldest first.
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_due
  ON webhook_deliveries (status, next_attempt_at);

-- History view per subscription, newest first.
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_webhook
  ON webhook_deliveries (webhook_id, id DESC);

-- Event IDs are unique identifiers of a delivery.
CREATE UNIQUE INDEX IF NOT EXISTS uq_webhook_deliveries_event_id
  ON webhook_deliveries (event_id);
