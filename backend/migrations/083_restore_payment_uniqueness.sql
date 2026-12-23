-- Restore M033 invariants omitted from the canonical 000 snapshot.
-- Existing duplicate financial records require supervised reconciliation.
-- Never delete or silently reclassify them to make this migration succeed.
BEGIN;
CREATE UNIQUE INDEX IF NOT EXISTS idx_payments_one_pending_per_order
 ON public.payments (order_id) WHERE status = 'pending';
CREATE UNIQUE INDEX IF NOT EXISTS idx_payments_unique_provider_tx
 ON public.payments (provider, provider_transaction_id)
 WHERE provider_transaction_id IS NOT NULL;

DO $$
BEGIN
 IF NOT EXISTS (
  SELECT 1 FROM pg_index i
  WHERE i.indexrelid=to_regclass('public.idx_payments_one_pending_per_order')
    AND i.indrelid='public.payments'::regclass AND i.indisunique AND i.indisvalid AND i.indisready
    AND i.indnkeyatts=1 AND i.indnatts=1
    AND pg_get_indexdef(i.indexrelid,1,true)='order_id'
    AND pg_get_expr(i.indpred,i.indrelid) IN ('(status = ''pending''::payment_status)','(status = ''pending''::public.payment_status)')
 ) THEN RAISE EXCEPTION 'pending payment uniqueness index missing or invalid'; END IF;
 IF NOT EXISTS (
  SELECT 1 FROM pg_index i
  WHERE i.indexrelid=to_regclass('public.idx_payments_unique_provider_tx')
    AND i.indrelid='public.payments'::regclass AND i.indisunique AND i.indisvalid AND i.indisready
    AND i.indnkeyatts=2 AND i.indnatts=2
    AND pg_get_indexdef(i.indexrelid,1,true)='provider'
    AND pg_get_indexdef(i.indexrelid,2,true)='provider_transaction_id'
    AND pg_get_expr(i.indpred,i.indrelid)='(provider_transaction_id IS NOT NULL)'
 ) THEN RAISE EXCEPTION 'provider reference uniqueness index missing or invalid'; END IF;
END $$;
COMMIT;
