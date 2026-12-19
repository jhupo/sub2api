-- A due time doubles as the cross-process lease for a single account.
ALTER TABLE accounts
    ADD COLUMN IF NOT EXISTS balance_probe_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS balance_probe_model TEXT;
CREATE INDEX IF NOT EXISTS accounts_balance_probe_due ON accounts(balance_probe_at, id)
    WHERE balance_probe_at IS NOT NULL AND status = 'error' AND schedulable AND deleted_at IS NULL;
