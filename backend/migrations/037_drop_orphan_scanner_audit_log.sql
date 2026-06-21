-- Migration 037: drop the orphan scanner_audit_log (singular) table.
-- Schema drift: migration 003 created scanner_audit_log (singular), but the code
-- exclusively reads/writes scanner_audit_logs (plural, created in migration 017).
-- The singular table is dead. Guarded drop: only remove it if it is empty, so we
-- never destroy data on the off chance a historical row exists — in that case it
-- is left in place and a notice is raised for manual review.
DO $$
DECLARE
    cnt BIGINT;
BEGIN
    IF EXISTS (SELECT 1 FROM information_schema.tables
               WHERE table_schema = 'public' AND table_name = 'scanner_audit_log') THEN
        EXECUTE 'SELECT count(*) FROM scanner_audit_log' INTO cnt;
        IF cnt = 0 THEN
            DROP TABLE scanner_audit_log;
            RAISE NOTICE 'Dropped empty orphan table scanner_audit_log';
        ELSE
            RAISE NOTICE 'scanner_audit_log has % row(s); left in place for manual review', cnt;
        END IF;
    END IF;
END $$;
