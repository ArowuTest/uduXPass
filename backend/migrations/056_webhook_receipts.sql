-- Durable provider-event inbox. A provider event is claimed once; failed or
-- abandoned claims may be retried safely because payment completion is also
-- protected by row locks and unique constraints.
CREATE TABLE IF NOT EXISTS webhook_receipts (
    id uuid PRIMARY KEY,
    provider varchar(32) NOT NULL,
    event_key varchar(255) NOT NULL,
    event_type varchar(100) NOT NULL,
    body_sha256 char(64) NOT NULL,
    status varchar(16) NOT NULL CHECK (status IN ('processing', 'processed', 'failed')),
    attempts integer NOT NULL DEFAULT 1 CHECK (attempts > 0),
    locked_until timestamptz,
    last_error varchar(500),
    received_at timestamptz NOT NULL DEFAULT NOW(),
    processed_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT NOW(),
    UNIQUE (provider, event_key)
);

CREATE INDEX IF NOT EXISTS idx_webhook_receipts_status_updated
    ON webhook_receipts (status, updated_at);

REVOKE UPDATE, DELETE, TRUNCATE ON TABLE webhook_receipts FROM PUBLIC;
