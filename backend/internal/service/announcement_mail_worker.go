package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/textproto"
	"strings"
	"time"
)

// A single sender per process. The database serializes each job across replicas.
// No database locks are held during SMTP and no verification queue slots are used.
func NewAnnouncementMailService(db *sql.DB, email *EmailService, settings *SettingService) *AnnouncementMailService {
	ctx, cancel := context.WithCancel(context.Background())
	s := &AnnouncementMailService{db: db, email: email, settings: settings, cancel: cancel, done: make(chan struct{}), wake: make(chan struct{}, 1)}
	go s.run(ctx)
	return s
}

func (s *AnnouncementMailService) Stop() {
	if s == nil || s.cancel == nil {
		return
	}
	s.cancel()
	<-s.done
}

func (s *AnnouncementMailService) notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *AnnouncementMailService) run(ctx context.Context) {
	defer close(s.done)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-timer.C:
		}
		wait, err := s.step(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Error("announcement mail worker", "error", err)
			wait = 5 * time.Second
		}
		timer.Reset(wait)
	}
}

type mailDelivery struct {
	jobID, userID int64
	hash          string
	attempts      int
	lease         time.Time
	snapshot      mailSnapshot
}

// A lease also identifies the attempt. If the previous process died after DATA,
// delivery is unknown and requires a separate, explicit retry.
func (s *AnnouncementMailService) claim(ctx context.Context) (*mailDelivery, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	d := new(mailDelivery)
	var raw []byte
	var expired sql.NullInt64
	var lease sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT id,message,in_flight,lease_until FROM announcement_mail_jobs
  WHERE (status='running' AND in_flight IS NULL AND next_send_at<=NOW()) OR lease_until<=NOW()
  ORDER BY next_send_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&d.jobID, &raw, &expired, &lease)
	if err != nil {
		return nil, err
	}
	if expired.Valid {
		d.userID = expired.Int64
		d.lease = lease.Time
		if err := d.finish(ctx, tx, "uncertain", "unconfirmed"); err != nil {
			return nil, err
		}
		return nil, tx.Commit()
	}
	if err = json.Unmarshal(raw, &d.snapshot); err != nil {
		return nil, err
	}
	var ready bool
	err = tx.QueryRowContext(ctx, `SELECT user_id,email_hash,attempts+1,next_attempt<=NOW()
   FROM announcement_mail_recipients WHERE job_id=$1 AND status='pending'
   ORDER BY next_attempt,user_id LIMIT 1`, d.jobID).Scan(&d.userID, &d.hash, &d.attempts, &ready)
	if err != nil {
		return nil, err
	}
	if !ready {
		_, err = tx.ExecContext(ctx, `UPDATE announcement_mail_jobs SET next_send_at=
   (SELECT next_attempt FROM announcement_mail_recipients WHERE job_id=$1 AND user_id=$2) WHERE id=$1`, d.jobID, d.userID)
		if err != nil {
			return nil, err
		}
		return nil, tx.Commit()
	}
	err = tx.QueryRowContext(ctx, `UPDATE announcement_mail_jobs SET in_flight=$2,lease_until=NOW()+INTERVAL '3 minutes',
  next_send_at=NOW()+INTERVAL '1 minute'/per_minute WHERE id=$1 RETURNING lease_until`, d.jobID, d.userID).Scan(&d.lease)
	if err != nil {
		return nil, err
	}
	return d, tx.Commit()
}

func (d *mailDelivery) finish(ctx context.Context, tx *sql.Tx, state, reason string) error {
	// An archived, deleted or expired announcement invalidates every remaining
	// delivery. Do not spend a rate-limit interval per recipient to skip them.
	if reason == "inactive" {
		result, err := tx.ExecContext(ctx, `UPDATE announcement_mail_jobs
   SET in_flight=NULL,lease_until=NULL,skipped=total-sent-failed-uncertain,last_error='inactive',
   status=CASE WHEN status='cancelled' THEN status ELSE 'completed' END
   WHERE id=$1 AND in_flight=$2 AND lease_until=$3`, d.jobID, d.userID, d.lease)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n == 0 {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE announcement_mail_recipients SET status='skipped' WHERE job_id=$1 AND status='pending'`, d.jobID)
		return err
	}
	// Same lock order as claim and admin controls. Conditional update rejects a
	// delayed response for an old lease even after a manual retry.
	result, err := tx.ExecContext(ctx, `UPDATE announcement_mail_jobs SET
    in_flight=NULL, lease_until=NULL,
    sent=sent+($4='sent')::int, failed=failed+($4='failed')::int,
    uncertain=uncertain+($4='uncertain')::int, skipped=skipped+($4='skipped')::int,
    last_error=CASE WHEN $5<>'' THEN $5 ELSE last_error END,
    status=CASE WHEN status<>'cancelled' AND $4<>'pending' AND sent+failed+uncertain+skipped+1=total
      THEN 'completed' ELSE status END
    WHERE id=$1 AND in_flight=$2 AND lease_until=$3`, d.jobID, d.userID, d.lease, state, reason)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE announcement_mail_recipients SET status=$3,attempts=attempts+1,
  next_attempt=NOW()+CASE WHEN attempts=0 THEN INTERVAL '1 minute' ELSE INTERVAL '5 minutes' END
  WHERE job_id=$1 AND user_id=$2`, d.jobID, d.userID, state)
	return err
}

func (s *AnnouncementMailService) deliver(ctx context.Context, d *mailDelivery) (string, string) {
	m := d.snapshot
	var email, user string
	err := s.recipients(ctx, m.AnnouncementMailRequest, d.userID, func(_ int64, address, name string) {
		if notificationEmailHash(address) == d.hash {
			email = address
			user = strings.TrimSpace(name)
			if user == "" {
				user = emailRecipientName(address)
			}
		}
	})
	if errors.Is(err, errMailSchedule) {
		return "skipped", "inactive"
	}
	if err == nil && email == "" {
		return "skipped", ""
	}
	if err != nil {
		return d.failure("lookup")
	}
	preview, err := m.render(m.Site, user)
	if err != nil {
		return "failed", "content"
	}
	err = s.email.SendEmail(ctx, email, preview.Subject, preview.HTML)
	if err == nil {
		return "sent", ""
	}
	// Do not store a provider's raw response, which can include user data.
	var reply *textproto.Error
	if errors.As(err, &reply) {
		if reply.Code >= 500 {
			return "failed", "rejected"
		}
	} else if errors.Is(err, errSMTPDataClose) {
		return "uncertain", "unconfirmed"
	}
	return d.failure("smtp")
}

func (d *mailDelivery) failure(reason string) (string, string) {
	if d.attempts < 3 {
		return "pending", reason
	}
	return "failed", reason
}

func (s *AnnouncementMailService) step(ctx context.Context) (time.Duration, error) {
	claimCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	d, err := s.claim(claimCtx)
	if errors.Is(err, sql.ErrNoRows) {
		var delay float64
		err = s.db.QueryRowContext(claimCtx, `SELECT COALESCE(EXTRACT(EPOCH FROM min(next_send_at)-NOW()),5)
   FROM announcement_mail_jobs WHERE status='running' AND in_flight IS NULL`).Scan(&delay)
		if delay < 0.05 {
			delay = 0.05
		}
		return min(5*time.Second, time.Duration(delay*float64(time.Second))), err
	}
	if err != nil || d == nil {
		return 0, err
	}
	// Finish a claimed delivery even on graceful shutdown.
	workCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 90*time.Second)
	defer stop()
	state, reason := s.deliver(workCtx, d)
	tx, err := s.db.BeginTx(workCtx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if err = d.finish(workCtx, tx, state, reason); err != nil {
		return 0, err
	}
	return 0, tx.Commit()
}
