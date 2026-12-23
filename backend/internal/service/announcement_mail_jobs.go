package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

const mailNextAttemptSQL = `GREATEST(next_send_at,channel_wait_until, CASE WHEN message->>'coupon_event' IS NOT NULL
    THEN (SELECT next_send_at FROM recharge_coupon_mail_pacing WHERE id=1) END)`

type AnnouncementMailJob struct {
	ChannelWaitUntil *time.Time `json:"channel_wait_until,omitempty"`
	LastChannel      string     `json:"last_channel,omitempty"`
	LastStage        string     `json:"last_stage,omitempty"`
	LastCode         int        `json:"last_code,omitempty"`
	MailPacing
	NextSendAt     time.Time `json:"next_send_at"`
	CouponEvent    string    `json:"coupon_event,omitempty"`
	ID             int64     `json:"id"`
	Subject        string    `json:"subject"`
	Audience       string    `json:"audience"`
	UnreadOnly     bool      `json:"unread_only"`
	AnnouncementID int64     `json:"announcement_id"`
	ScheduledAt    time.Time `json:"scheduled_at"`
	PerMinute      int       `json:"per_minute"`
	Status         string    `json:"status"`
	Total          int       `json:"total"`
	Sent           int       `json:"sent"`
	Failed         int       `json:"failed"`
	Skipped        int       `json:"skipped"`
	Uncertain      int       `json:"uncertain"`
	LastError      string    `json:"last_error"`
	InFlight       bool      `json:"in_flight"`
}

func (s *AnnouncementMailService) Jobs(ctx context.Context, page, size int) ([]AnnouncementMailJob, int64, error) {
	var total int64
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM announcement_mail_jobs").Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,COALESCE(message->>'display_subject',message->>'subject'),message->>'audience',(message->>'unread_only')::boolean,
  COALESCE((message->>'announcement_id')::bigint,0),scheduled_at,per_minute,
  CASE WHEN status='running' AND scheduled_at>NOW() THEN 'scheduled' ELSE status END,
  total,sent,failed,skipped,uncertain,last_error,in_flight IS NOT NULL,`+mailNextAttemptSQL+`,COALESCE(message->>'coupon_event',''),
  COALESCE((message->>'interval_seconds')::int,0),COALESCE((message->>'batch_size')::int,0),COALESCE((message->>'batch_pause_seconds')::int,0)
  ,channel_wait_until,last_channel,last_stage,last_code FROM announcement_mail_jobs ORDER BY id DESC LIMIT $1 OFFSET $2`, size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]AnnouncementMailJob, 0)
	for rows.Next() {
		var j AnnouncementMailJob
		if err = rows.Scan(&j.ID, &j.Subject, &j.Audience, &j.UnreadOnly, &j.AnnouncementID, &j.ScheduledAt, &j.PerMinute, &j.Status,
			&j.Total, &j.Sent, &j.Failed, &j.Skipped, &j.Uncertain, &j.LastError, &j.InFlight, &j.NextSendAt, &j.CouponEvent, &j.IntervalSeconds, &j.BatchSize, &j.BatchPauseSeconds, &j.ChannelWaitUntil, &j.LastChannel, &j.LastStage, &j.LastCode); err != nil {
			return nil, 0, err
		}
		out = append(out, j)
	}
	return out, total, rows.Err()
}

func (s *AnnouncementMailService) Control(ctx context.Context, id int64, action string) error {
	return s.ControlWithPacing(ctx, id, action, nil)
}

func (s *AnnouncementMailService) ControlWithPacing(ctx context.Context, id int64, action string, pace *MailPacing) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var status string
	var inFlight bool
	var pending, failed int
	err = tx.QueryRowContext(ctx, `SELECT status,in_flight IS NOT NULL,total-sent-failed-skipped-uncertain,failed
   FROM announcement_mail_jobs WHERE id=$1 FOR UPDATE`, id).Scan(&status, &inFlight, &pending, &failed)
	if errors.Is(err, sql.ErrNoRows) {
		return errMailAction
	}
	if err != nil {
		return err
	}
	switch {
	case action == "pause" && status == "running":
		status = "paused"
	case action == "resume" && status == "paused":
		status = "running"
	case action == "cancel" && (status == "paused" || status == "running"):
		status = "cancelled"
	case action == "continue_pending" && status == "cancelled" && pending > 0 && !inFlight:
		status = "running"
	case action == "recover" && status == "cancelled" && pending+failed > 0 && !inFlight,
		(action == "retry" || action == "retry_uncertain") && (status == "completed" || status == "cancelled" && pending == 0 && !inFlight):
		target := "failed"
		if action == "retry_uncertain" {
			target = "uncertain"
		}
		result, err := tx.ExecContext(ctx, `UPDATE announcement_mail_recipients SET status='pending',attempts=0,channel_attempts=0,next_attempt=NOW()
    WHERE job_id=$1 AND status=$2`, id, target)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count == 0 && action != "recover" {
			return errMailAction
		}
		_, err = tx.ExecContext(ctx, `UPDATE announcement_mail_jobs SET last_error='',
    failed=CASE WHEN $2='failed' THEN 0 ELSE failed END, uncertain=CASE WHEN $2='uncertain' THEN 0 ELSE uncertain END
    WHERE id=$1`, id, target)
		if err != nil {
			return err
		}
		status = "running"
	default:
		return errMailAction
	}
	if pace != nil {
		if status != "running" || !pace.valid() || pace.IntervalSeconds < 1 {
			return errMailAction
		}
		raw, err := json.Marshal(pace)
		if err != nil {
			return err
		}
		// Explicit spacing replaces the former per-minute setting. Keep the next
		// scheduled time and any existing cooldown, including across restarts.
		_, err = tx.ExecContext(ctx, `UPDATE announcement_mail_jobs SET per_minute=60,
    message=message || $2::jsonb || '{"per_minute":60}'::jsonb,batch_count=0 WHERE id=$1`, id, string(raw))
		if err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE announcement_mail_jobs SET status=$2,
    consecutive_rejections=CASE WHEN $2='running' THEN 0 ELSE consecutive_rejections END,
    last_error=CASE WHEN $2='running' AND last_error IN ('mail_repeated','mail_policy') THEN '' ELSE last_error END
    WHERE id=$1`, id, status); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.notify()
	return nil
}

type MailRecipient struct {
	SMTPDiagnostic
	Channel  string `json:"channel,omitempty"`
	UserID   int64  `json:"user_id"`
	Email    string `json:"email"`
	Status   string `json:"status"`
	Attempts int    `json:"attempts"`
}

func (s *AnnouncementMailService) MailRecipients(ctx context.Context, jobID int64, state string, page, size int) ([]MailRecipient, int64, error) {
	if state != "sent" && state != "pending" && state != "failed" && state != "uncertain" && state != "skipped" {
		return nil, 0, errMailAction
	}
	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM announcement_mail_recipients WHERE job_id=$1 AND status=$2`, jobID, state).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT r.user_id,COALESCE(u.email,''),r.email_hash,r.attempts,r.channel_name,r.last_reason,r.last_stage,r.last_code,
    CASE WHEN j.in_flight=r.user_id AND r.status='pending' THEN 'sending' ELSE r.status END
    FROM announcement_mail_recipients r JOIN announcement_mail_jobs j ON j.id=r.job_id
    LEFT JOIN users u ON u.id=r.user_id AND u.deleted_at IS NULL
    WHERE r.job_id=$1 AND r.status=$2 ORDER BY r.user_id LIMIT $3 OFFSET $4`, jobID, state, size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]MailRecipient, 0)
	for rows.Next() {
		var m MailRecipient
		var hash string
		if err = rows.Scan(&m.UserID, &m.Email, &hash, &m.Attempts, &m.Channel, &m.Reason, &m.Stage, &m.Code, &m.Status); err != nil {
			return nil, 0, err
		}
		if notificationEmailHash(m.Email) != hash {
			m.Email = ""
		}
		items = append(items, m)
	}
	return items, total, rows.Err()
}
