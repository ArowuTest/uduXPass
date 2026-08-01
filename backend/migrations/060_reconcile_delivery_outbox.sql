-- Reconcile the durable ticket-delivery outbox on legacy/incremental databases.
--
-- Some deployed databases can have migration 051 recorded while the physical
-- delivery_jobs relation is absent. Payment confirmation enqueues the ticket
-- email inside the same transaction that marks the order paid and creates its
-- tickets, so the missing relation is transaction-critical rather than merely
-- an email-delivery problem. This new migration gives the strict ledger a fresh,
-- checksum-tracked version with which to recreate the relation safely.

CREATE TABLE IF NOT EXISTS delivery_jobs (
    id UUID PRIMARY KEY,
    kind VARCHAR(64) NOT NULL,
    aggregate_id UUID NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    status VARCHAR(16) NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'processing', 'completed', 'dead')),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    max_attempts INTEGER NOT NULL DEFAULT 10 CHECK (max_attempts > 0),
    available_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    locked_at TIMESTAMP WITH TIME ZONE,
    locked_by VARCHAR(128),
    last_error TEXT,
    completed_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_delivery_jobs_kind_aggregate UNIQUE (kind, aggregate_id)
);

CREATE INDEX IF NOT EXISTS idx_delivery_jobs_claim
    ON delivery_jobs (status, available_at, created_at)
    WHERE status IN ('pending', 'processing');

CREATE INDEX IF NOT EXISTS idx_delivery_jobs_processing_lease
    ON delivery_jobs (locked_at)
    WHERE status = 'processing';
