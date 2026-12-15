-- All automated coupon jobs share a clock, including across worker replicas.
CREATE TABLE IF NOT EXISTS recharge_coupon_mail_pacing (
    id SMALLINT PRIMARY KEY CHECK (id = 1),
    next_send_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    batch_count INTEGER NOT NULL DEFAULT 0
);
INSERT INTO recharge_coupon_mail_pacing(id) VALUES(1) ON CONFLICT DO NOTHING;
