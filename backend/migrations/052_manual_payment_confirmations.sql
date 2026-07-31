-- 052_manual_payment_confirmations.sql
-- Immutable evidence for the privileged manual-payment bypass. The unique
-- order and reference constraints make retries safe and prevent one reference
-- from being used to mint tickets for multiple orders.
CREATE TABLE IF NOT EXISTS manual_payment_confirmations (
    id UUID PRIMARY KEY,
    order_id UUID NOT NULL REFERENCES orders(id) ON DELETE RESTRICT,
    admin_id UUID NOT NULL REFERENCES admin_users(id) ON DELETE RESTRICT,
    payment_reference VARCHAR(128) NOT NULL,
    amount NUMERIC(18,2) NOT NULL CHECK (amount > 0),
    currency VARCHAR(3) NOT NULL,
    reason VARCHAR(500) NOT NULL,
    ip_address VARCHAR(64) NOT NULL DEFAULT '',
    user_agent VARCHAR(512) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_manual_payment_confirmations_order UNIQUE (order_id),
    CONSTRAINT uq_manual_payment_confirmations_reference UNIQUE (payment_reference),
    CONSTRAINT chk_manual_payment_reason_length CHECK (char_length(reason) BETWEEN 10 AND 500)
);

CREATE INDEX IF NOT EXISTS idx_manual_payment_confirmations_admin_created
    ON manual_payment_confirmations(admin_id, created_at DESC);
