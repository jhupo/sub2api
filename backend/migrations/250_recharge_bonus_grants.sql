CREATE TABLE IF NOT EXISTS recharge_bonus_grants (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    percent INTEGER NOT NULL CHECK (percent > 0),
    total_uses INTEGER NOT NULL CHECK (total_uses > 0),
    remaining_uses INTEGER NOT NULL CHECK (remaining_uses BETWEEN 0 AND total_uses),
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS recharge_bonus_grants_user_expiry
    ON recharge_bonus_grants (user_id, expires_at);

ALTER TABLE payment_orders
    ADD COLUMN IF NOT EXISTS recharge_bonus_grant_id BIGINT REFERENCES recharge_bonus_grants(id),
    ADD COLUMN IF NOT EXISTS recharge_bonus_percent INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS recharge_bonus_amount NUMERIC(20,2) NOT NULL DEFAULT 0;
