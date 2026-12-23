-- Existing sessions have no gate label. This metadata never grants admission.
BEGIN;
ALTER TABLE scanner_sessions ADD COLUMN location varchar(120);
COMMIT;
