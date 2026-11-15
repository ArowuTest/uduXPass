-- Admin-controlled operational gate. New Paystack refunds remain OFF until
-- independent source, browser, provider sandbox and financial acceptance.
BEGIN;
INSERT INTO system_settings(key,value,description) VALUES
 ('paystack_refund_enabled','false','Provider-verified asynchronous Paystack refunds, disabled until acceptance'),
 ('paystack_refund_reconcile_seconds','120','Seconds between provider refund status checks'),
 ('paystack_refund_review_after_minutes','30','Lost initiation ACK review period; never re-POST automatically'),
 ('paystack_refund_batch_size','50','Bounded provider refund operations per poll')
ON CONFLICT(key) DO NOTHING;
COMMIT;
