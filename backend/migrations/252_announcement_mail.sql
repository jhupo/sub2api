-- Independent, durable announcement delivery. Do not cascade deletion of
-- an announcement into a standalone broadcast: a missing source stops delivery.
CREATE TABLE IF NOT EXISTS announcement_mail_jobs (
    id BIGSERIAL PRIMARY KEY,
    request_id UUID NOT NULL UNIQUE,
    created_by BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    scheduled_at TIMESTAMPTZ NOT NULL,
    next_send_at TIMESTAMPTZ NOT NULL,
    per_minute INTEGER NOT NULL CHECK (per_minute BETWEEN 1 AND 120),
    message JSONB NOT NULL,
    status TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('running','paused','cancelled','completed')),
    total INTEGER NOT NULL CHECK (total > 0),
    sent INTEGER NOT NULL DEFAULT 0,
    failed INTEGER NOT NULL DEFAULT 0,
    uncertain INTEGER NOT NULL DEFAULT 0,
    skipped INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    in_flight BIGINT,
    lease_until TIMESTAMPTZ,
    CHECK ((in_flight IS NULL) = (lease_until IS NULL))
);
CREATE INDEX IF NOT EXISTS announcement_mail_due ON announcement_mail_jobs(next_send_at) WHERE status='running';
CREATE INDEX IF NOT EXISTS announcement_mail_leases ON announcement_mail_jobs(lease_until) WHERE in_flight IS NOT NULL;

-- Snapshot a fingerprint instead of retaining a second copy of user addresses.
CREATE TABLE IF NOT EXISTS announcement_mail_recipients (
    job_id BIGINT NOT NULL REFERENCES announcement_mail_jobs(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL,
    email_hash TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','sent','skipped','failed','uncertain')),
    attempts INTEGER NOT NULL DEFAULT 0,
    next_attempt TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (job_id,user_id),
    UNIQUE (job_id,email_hash)
);
CREATE INDEX IF NOT EXISTS announcement_mail_pending ON announcement_mail_recipients(job_id,next_attempt,user_id) WHERE status='pending';
