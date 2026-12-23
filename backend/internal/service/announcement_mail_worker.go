package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// A single sender per process. The database serializes each job across replicas.
// No database locks are held during SMTP and no verification queue slots are used.
func NewAnnouncementMailService(db *sql.DB, email *EmailService, settings *SettingService, encryptor SecretEncryptor) *AnnouncementMailService {
	ctx, cancel := context.WithCancel(context.Background())
	s := &AnnouncementMailService{db: db, email: email, settings: settings, encryptor: encryptor, cancel: cancel, done: make(chan struct{}), wake: make(chan struct{}, 1)}
	go func() {
		defer close(s.done)
		var wg sync.WaitGroup
		wg.Go(func() { s.run(ctx) })
		wg.Go(func() { s.runCouponPolicy(ctx) })
		wg.Wait()
	}()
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
	channel       MailChannel
	outcome       smtpOutcome
	jobID, userID int64
	hash          string
	couponID      sql.NullInt64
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
  WHERE (status='running' AND in_flight IS NULL AND next_send_at<=NOW() AND (channel_wait_until IS NULL OR channel_wait_until<=NOW())
    AND (message->>'coupon_event' IS NULL OR (SELECT next_send_at<=NOW() FROM recharge_coupon_mail_pacing WHERE id=1)))
    OR lease_until<=NOW()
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
	err = tx.QueryRowContext(ctx, `SELECT user_id,email_hash,coupon_id,attempts-channel_attempts+1,next_attempt<=NOW()
   FROM announcement_mail_recipients WHERE job_id=$1 AND status='pending'
   ORDER BY next_attempt,user_id LIMIT 1`, d.jobID).Scan(&d.userID, &d.hash, &d.couponID, &d.attempts, &ready)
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
	// Multiple coupon jobs can be ready together. Lock and recheck the shared
	// clock before claiming, so splitting a mailing never multiplies its rate.
	var sharedCount sql.NullInt64
	if d.snapshot.CouponEvent != "" {
		err = tx.QueryRowContext(ctx, `SELECT batch_count FROM recharge_coupon_mail_pacing
          WHERE id=1 AND next_send_at<=NOW() FOR UPDATE`).Scan(&sharedCount)
		if err != nil {
			return nil, err
		}
	}
	reserved, err := d.reserveChannel(ctx, tx)
	if err != nil {
		return nil, err
	}
	if !reserved {
		return nil, tx.Commit()
	}
	var next time.Time
	var count int
	err = tx.QueryRowContext(ctx, `UPDATE announcement_mail_jobs SET channel_wait_until=NULL,in_flight=$2,lease_until=NOW()+INTERVAL '3 minutes',
  batch_count=CASE WHEN $3=0 OR COALESCE($6,batch_count)+1 >= $3 THEN 0 ELSE COALESCE($6,batch_count)+1 END,
  next_send_at=NOW()+GREATEST(INTERVAL '1 minute'/per_minute, $4 * INTERVAL '1 second',
     CASE WHEN $3>0 AND COALESCE($6,batch_count)+1 >= $3 THEN $5 * INTERVAL '1 second' ELSE INTERVAL '0' END)
  WHERE id=$1 RETURNING lease_until,next_send_at,batch_count`, d.jobID, d.userID, d.snapshot.BatchSize, d.snapshot.IntervalSeconds, d.snapshot.BatchPauseSeconds, sharedCount).Scan(&d.lease, &next, &count)
	if err != nil {
		return nil, err
	}
	if sharedCount.Valid {
		if _, err = tx.ExecContext(ctx, `UPDATE recharge_coupon_mail_pacing SET next_send_at=$1,batch_count=$2 WHERE id=1`, next, count); err != nil {
			return nil, err
		}
	}
	return d, tx.Commit()
}

func (d *mailDelivery) finish(ctx context.Context, tx *sql.Tx, state, reason string) error {
	if err := d.releaseChannel(ctx, tx, state); err != nil {
		return err
	}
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
    consecutive_rejections=CASE WHEN $5='mail_rcpt_unknown' THEN consecutive_rejections+1 ELSE 0 END,
    last_error=CASE WHEN $5='mail_rcpt_unknown' AND consecutive_rejections>=2 AND sent+failed+uncertain+skipped+1<total
      AND status='running' THEN 'mail_repeated' WHEN $5<>'' THEN $5 WHEN $4='sent' AND failed=0 AND uncertain=0 THEN '' ELSE last_error END,
    last_channel=CASE WHEN $5<>'' THEN $6 ELSE last_channel END,
    last_stage=CASE WHEN $5<>'' THEN $7 ELSE last_stage END,
    last_code=CASE WHEN $5<>'' THEN $8 ELSE last_code END,
    status=CASE WHEN status<>'cancelled' AND $4<>'pending' AND sent+failed+uncertain+skipped+1=total
      THEN 'completed' WHEN ($9 OR ($5='mail_rcpt_unknown' AND consecutive_rejections>=2)) AND status='running' THEN 'paused' ELSE status END
    WHERE id=$1 AND in_flight=$2 AND lease_until=$3`, d.jobID, d.userID, d.lease, state, reason, d.channel.Name, d.outcome.Stage, d.outcome.Code, d.outcome.pause)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE announcement_mail_recipients SET status=$3,attempts=attempts+1,channel_attempts=channel_attempts+($8::boolean)::int,
  channel_name=$4,last_reason=$5,last_stage=$6,last_code=$7,
  next_attempt=CASE WHEN $8 THEN next_attempt ELSE NOW()+CASE WHEN attempts=channel_attempts THEN INTERVAL '1 minute' ELSE INTERVAL '5 minutes' END END
  WHERE job_id=$1 AND user_id=$2`, d.jobID, d.userID, state, d.channel.Name, reason, d.outcome.Stage, d.outcome.Code, d.outcome.cooldown > 0 || d.outcome.pause)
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
	if m.CouponEvent != "" {
		content, eligible, err := s.couponMessage(ctx, d)
		if err != nil {
			return d.failure("lookup")
		}
		if !eligible {
			return "skipped", ""
		}
		m.AnnouncementMailContent = content
	}
	preview, err := m.render(m.Site, user)
	if err != nil {
		return "failed", "content"
	}
	cfg, err := s.channelSMTP(ctx, d.channel)
	if err != nil {
		err = &smtpStepError{"config", err}
	} else {
		err = s.email.SendEmailWithConfig(cfg, email, preview.Subject, preview.HTML)
	}
	if err == nil {
		return "sent", ""
	}
	d.outcome = classifySMTP(err)
	o := d.outcome
	switch {
	case o.uncertain:
		return "uncertain", o.Reason
	case o.cooldown > 0 || o.pause:
		// SMTP rejected the channel before acceptance. Keep this recipient
		// first in line and respect the original job and coupon pacing.
		return "pending", o.Reason
	case o.permanent:
		return "failed", o.Reason
	default:
		return d.failure(o.Reason)
	}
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
		err = s.db.QueryRowContext(claimCtx, `SELECT COALESCE(EXTRACT(EPOCH FROM min(`+mailNextAttemptSQL+`)-NOW()),5)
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
