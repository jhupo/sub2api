-- Existing cancelled jobs still own the original recipients and message.
ALTER TABLE announcement_mail_jobs
    ADD COLUMN IF NOT EXISTS batch_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE announcement_mail_recipients
    ADD COLUMN IF NOT EXISTS coupon_id BIGINT;
CREATE INDEX IF NOT EXISTS announcement_mail_status_users ON announcement_mail_recipients(job_id,status,user_id);
