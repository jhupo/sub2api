package service

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type AnnouncementMailJob struct {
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
  total,sent,failed,skipped,uncertain,last_error,in_flight IS NOT NULL
  FROM announcement_mail_jobs ORDER BY id DESC LIMIT $1 OFFSET $2`, size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]AnnouncementMailJob, 0)
	for rows.Next() {
		var j AnnouncementMailJob
		if err = rows.Scan(&j.ID, &j.Subject, &j.Audience, &j.UnreadOnly, &j.AnnouncementID, &j.ScheduledAt, &j.PerMinute, &j.Status,
			&j.Total, &j.Sent, &j.Failed, &j.Skipped, &j.Uncertain, &j.LastError, &j.InFlight); err != nil {
			return nil, 0, err
		}
		out = append(out, j)
	}
	return out, total, rows.Err()
}

func (s *AnnouncementMailService) Control(ctx context.Context, id int64, action string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var status string
	err = tx.QueryRowContext(ctx, "SELECT status FROM announcement_mail_jobs WHERE id=$1 FOR UPDATE", id).Scan(&status)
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
	case (action == "retry" || action == "retry_uncertain") && status == "completed":
		target := "failed"
		if action == "retry_uncertain" {
			target = "uncertain"
		}
		result, err := tx.ExecContext(ctx, `UPDATE announcement_mail_recipients SET status='pending',attempts=0,next_attempt=NOW()
    WHERE job_id=$1 AND status=$2`, id, target)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count == 0 {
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
	if _, err = tx.ExecContext(ctx, "UPDATE announcement_mail_jobs SET status=$2 WHERE id=$1", id, status); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.notify()
	return nil
}
