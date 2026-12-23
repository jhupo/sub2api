-- Channel 1 references the existing system SMTP settings. No credential copy.
CREATE TABLE IF NOT EXISTS announcement_mail_channels (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(80) NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    host TEXT NOT NULL DEFAULT '',
    port INTEGER NOT NULL DEFAULT 587 CHECK (port BETWEEN 1 AND 65535),
    username TEXT NOT NULL DEFAULT '',
    password_cipher TEXT NOT NULL DEFAULT '',
    from_email TEXT NOT NULL DEFAULT '',
    from_name TEXT NOT NULL DEFAULT '',
    use_tls BOOLEAN NOT NULL DEFAULT TRUE,
    min_interval INTEGER NOT NULL DEFAULT 0 CHECK (min_interval BETWEEN 0 AND 86400),
    last_used TIMESTAMPTZ,
    reserved_until TIMESTAMPTZ,
    cooldown_until TIMESTAMPTZ,
    sent BIGINT NOT NULL DEFAULT 0,
    failures INTEGER NOT NULL DEFAULT 0,
    last_reason TEXT NOT NULL DEFAULT '',
    last_stage TEXT NOT NULL DEFAULT '',
    last_code INTEGER NOT NULL DEFAULT 0,
    revision BIGINT NOT NULL DEFAULT 1
);
INSERT INTO announcement_mail_channels(name)
SELECT 'SMTP' WHERE NOT EXISTS (SELECT 1 FROM announcement_mail_channels WHERE id=1);

ALTER TABLE announcement_mail_jobs
    ADD COLUMN IF NOT EXISTS consecutive_rejections INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS channel_wait_until TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS last_channel TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS last_stage TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS last_code INTEGER NOT NULL DEFAULT 0;
ALTER TABLE announcement_mail_recipients
    ADD COLUMN IF NOT EXISTS channel_attempts INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS channel_name TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS last_reason TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS last_stage TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS last_code INTEGER NOT NULL DEFAULT 0;
