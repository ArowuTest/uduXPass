-- 039: Scanner offline validation support + audit-trail integrity
--
-- (1) Make ticket_validations.ticket_id NULLABLE.
--     The audit code records invalid scans that have NO ticket (bad JWT signature,
--     not-found, malformed claims) with a NULL ticket_id. The column was NOT NULL,
--     so those INSERTs failed and the most fraud-relevant scans were silently dropped
--     from the audit trail. Allow NULL so every scan attempt is recorded.
--
-- (2) Add provenance + idempotency columns for offline-synced validations:
--     - is_offline: marks validations that were captured offline and later synced.
--     - client_validation_id: device-generated id used to make offline sync idempotent
--       (re-syncing the same queued scan must never insert a duplicate row).
--
-- All statements are idempotent so the migration is safe to re-run.

ALTER TABLE ticket_validations ALTER COLUMN ticket_id DROP NOT NULL;

ALTER TABLE ticket_validations ADD COLUMN IF NOT EXISTS is_offline boolean NOT NULL DEFAULT false;
ALTER TABLE ticket_validations ADD COLUMN IF NOT EXISTS client_validation_id character varying(64);

-- Idempotent offline sync: the same device-generated validation id can only ever
-- produce one row. Partial index so online validations (NULL id) are unconstrained.
CREATE UNIQUE INDEX IF NOT EXISTS ux_ticket_validations_client_id
    ON ticket_validations (client_validation_id)
    WHERE client_validation_id IS NOT NULL;
