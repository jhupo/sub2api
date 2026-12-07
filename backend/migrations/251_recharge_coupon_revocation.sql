ALTER TABLE recharge_bonus_grants ADD COLUMN IF NOT EXISTS revoked_at TIMESTAMPTZ;
