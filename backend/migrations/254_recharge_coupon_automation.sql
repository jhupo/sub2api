CREATE TABLE IF NOT EXISTS recharge_coupon_policy (
    id SMALLINT PRIMARY KEY CHECK (id = 1),
    signup_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    signup_percent INTEGER NOT NULL DEFAULT 10,
    signup_days INTEGER NOT NULL DEFAULT 7,
    inactive_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    inactive_days INTEGER NOT NULL DEFAULT 30,
    inactive_percent INTEGER NOT NULL DEFAULT 15,
    inactive_valid_days INTEGER NOT NULL DEFAULT 7,
    issue_since TIMESTAMPTZ,
    expiry_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    interval_seconds INTEGER NOT NULL DEFAULT 10,
    batch_size INTEGER NOT NULL DEFAULT 20,
    batch_pause_seconds INTEGER NOT NULL DEFAULT 120,
    next_inactive_scan TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    next_mail_scan TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by BIGINT NOT NULL DEFAULT 0
);
INSERT INTO recharge_coupon_policy(id) VALUES(1) ON CONFLICT DO NOTHING;

ALTER TABLE recharge_bonus_grants
    ADD COLUMN IF NOT EXISTS grant_source TEXT NOT NULL DEFAULT 'manual',
    ADD COLUMN IF NOT EXISTS issue_mail_job_id BIGINT,
    ADD COLUMN IF NOT EXISTS expiry_mail_job_id BIGINT;
CREATE UNIQUE INDEX IF NOT EXISTS recharge_bonus_signup_once ON recharge_bonus_grants(user_id) WHERE grant_source='signup';
CREATE INDEX IF NOT EXISTS recharge_bonus_inactive_user ON recharge_bonus_grants(user_id,created_at DESC) WHERE grant_source='inactive';
CREATE INDEX IF NOT EXISTS recharge_bonus_issue_mail ON recharge_bonus_grants(created_at,id)
    WHERE issue_mail_job_id IS NULL AND revoked_at IS NULL AND remaining_uses>0;
CREATE INDEX IF NOT EXISTS recharge_bonus_expiry_mail ON recharge_bonus_grants(expires_at,id)
    WHERE expiry_mail_job_id IS NULL AND revoked_at IS NULL AND remaining_uses>0;
