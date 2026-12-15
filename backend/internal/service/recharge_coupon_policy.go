package service

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type RechargeCouponPolicy struct {
	SignupEnabled     bool `json:"signup_enabled"`
	SignupPercent     int  `json:"signup_percent"`
	SignupDays        int  `json:"signup_days"`
	InactiveEnabled   bool `json:"inactive_enabled"`
	InactiveDays      int  `json:"inactive_days"`
	InactivePercent   int  `json:"inactive_percent"`
	InactiveValidDays int  `json:"inactive_valid_days"`
	IssueEmail        bool `json:"issue_email"`
	ExpiryEmail       bool `json:"expiry_email"`
	MailPacing
}

func (s *AnnouncementMailService) CouponPolicy(ctx context.Context) (RechargeCouponPolicy, error) {
	var p RechargeCouponPolicy
	err := s.db.QueryRowContext(ctx, `SELECT signup_enabled,signup_percent,signup_days,inactive_enabled,inactive_days,
   inactive_percent,inactive_valid_days,issue_since IS NOT NULL,expiry_enabled,interval_seconds,batch_size,batch_pause_seconds
   FROM recharge_coupon_policy WHERE id=1`).Scan(&p.SignupEnabled, &p.SignupPercent, &p.SignupDays, &p.InactiveEnabled,
		&p.InactiveDays, &p.InactivePercent, &p.InactiveValidDays, &p.IssueEmail, &p.ExpiryEmail, &p.IntervalSeconds, &p.BatchSize, &p.BatchPauseSeconds)
	return p, err
}

func (s *AnnouncementMailService) SaveCouponPolicy(ctx context.Context, p RechargeCouponPolicy, actor int64) error {
	days := func(v int) bool { return v >= 1 && v <= 3650 }
	if p.SignupPercent < 1 || p.SignupPercent > 10000 || p.InactivePercent < 1 || p.InactivePercent > 10000 ||
		!days(p.SignupDays) || !days(p.InactiveDays) || !days(p.InactiveValidDays) || !p.MailPacing.valid() || p.IntervalSeconds < 1 {
		return infraerrors.BadRequest("INVALID_COUPON_POLICY", "Invalid coupon percentage, days or mail intervals")
	}
	_, err := s.db.ExecContext(ctx, `UPDATE recharge_coupon_policy SET
  signup_enabled=$1,signup_percent=$2,signup_days=$3,inactive_enabled=$4,inactive_days=$5,
  inactive_percent=$6,inactive_valid_days=$7,issue_since=CASE WHEN $8 THEN COALESCE(issue_since,NOW()) ELSE NULL END,
  expiry_enabled=$9,interval_seconds=$10,batch_size=$11,batch_pause_seconds=$12,updated_by=$13,
  next_inactive_scan=NOW(),next_mail_scan=NOW() WHERE id=1`,
		p.SignupEnabled, p.SignupPercent, p.SignupDays, p.InactiveEnabled, p.InactiveDays, p.InactivePercent, p.InactiveValidDays,
		p.IssueEmail, p.ExpiryEmail, p.IntervalSeconds, p.BatchSize, p.BatchPauseSeconds, actor)
	return err
}

// Called only after successful registration (including finalized OAuth signups).
// The partial unique index protects against duplicate finalization and retries.
const signupCouponSQL = `INSERT INTO recharge_bonus_grants(user_id,percent,total_uses,remaining_uses,expires_at,grant_source)
 SELECT u.id,p.signup_percent,1,1,NOW()+p.signup_days*INTERVAL '24 hours','signup'
 FROM users u CROSS JOIN recharge_coupon_policy p WHERE p.id=1 AND p.signup_enabled
 AND u.id=$1 AND u.role='user' AND u.deleted_at IS NULL AND u.status='active'
 ON CONFLICT (user_id) WHERE grant_source='signup' DO NOTHING`

func (s *AuthService) issueSignupCoupon(ctx context.Context, userID int64) {
	if s.entClient == nil || userID <= 0 {
		return
	}
	if _, err := s.entClient.ExecContext(ctx, signupCouponSQL, userID); err != nil {
		slog.Error("signup coupon grant failed", "user_id", userID, "error", err)
	}
}

// Update and issue in a single statement. Only one replica wins the hourly scan.
// Include usage records for removed keys and last-used timestamps for keys
// whose usage logs have already been pruned. Inactive rewards do not refresh
// until a newer login or use starts another period of inactivity.
const inactiveCouponSQL = `WITH policy AS (
 UPDATE recharge_coupon_policy SET next_inactive_scan=NOW()+INTERVAL '1 hour'
 WHERE id=1 AND inactive_enabled AND next_inactive_scan<=NOW()
 RETURNING inactive_percent,inactive_valid_days,NOW()-inactive_days*INTERVAL '24 hours' AS cutoff
)
INSERT INTO recharge_bonus_grants(user_id,percent,total_uses,remaining_uses,expires_at,grant_source)
SELECT u.id,p.inactive_percent,1,1,NOW()+p.inactive_valid_days*INTERVAL '24 hours','inactive'
FROM policy p CROSS JOIN users u
CROSS JOIN LATERAL (
 SELECT GREATEST(u.created_at,u.last_login_at,u.last_active_at,
   (SELECT max(k.last_used_at) FROM api_keys k WHERE k.user_id=u.id),
   (SELECT l.created_at FROM usage_logs l WHERE l.user_id=u.id ORDER BY l.created_at DESC LIMIT 1)
 ) AS last_activity
) a
WHERE u.deleted_at IS NULL AND u.status='active' AND u.role='user'
 AND GREATEST(u.created_at,u.last_login_at,u.last_active_at)<p.cutoff
 AND a.last_activity<p.cutoff AND NOT EXISTS (
 SELECT 1 FROM recharge_bonus_grants g WHERE g.user_id=u.id AND g.grant_source='inactive'
 AND g.created_at>=a.last_activity)`

func (s *AnnouncementMailService) runCouponPolicy(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		task, stop := context.WithTimeout(ctx, 50*time.Second)
		if err := s.scanCoupons(task); err != nil && ctx.Err() == nil {
			slog.Error("recharge coupon automation", "error", err)
		}
		stop()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *AnnouncementMailService) scanCoupons(ctx context.Context) error {
	var grants, mail bool
	err := s.db.QueryRowContext(ctx, `SELECT inactive_enabled AND next_inactive_scan<=NOW(),
   (issue_since IS NOT NULL OR expiry_enabled) AND next_mail_scan<=NOW() FROM recharge_coupon_policy WHERE id=1`).Scan(&grants, &mail)
	if err != nil {
		return err
	}
	if grants {
		if _, err = s.db.ExecContext(ctx, inactiveCouponSQL); err != nil {
			return err
		}
	}
	if !mail {
		return nil
	}
	config, err := s.email.GetSMTPConfig(ctx)
	if errors.Is(err, ErrEmailNotConfigured) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := parseSMTPAddress(config.From, "from"); err != nil {
		return err
	}
	site := s.settings.GetSiteName(ctx)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var actor int64
	var issueSince sql.NullTime
	var expiry bool
	var pace MailPacing
	err = tx.QueryRowContext(ctx, `UPDATE recharge_coupon_policy SET next_mail_scan=NOW()+INTERVAL '55 seconds'
  WHERE id=1 AND next_mail_scan<=NOW()
  RETURNING updated_by,issue_since,expiry_enabled,interval_seconds,batch_size,batch_pause_seconds`).
		Scan(&actor, &issueSince, &expiry, &pace.IntervalSeconds, &pace.BatchSize, &pace.BatchPauseSeconds)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if issueSince.Valid {
		if err = queueCouponMail(ctx, tx, actor, site, pace, "coupon_issue", issueSince); err != nil {
			return err
		}
	}
	if expiry {
		if err = queueCouponMail(ctx, tx, actor, site, pace, "coupon_expiry", issueSince); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.notify()
	return nil
}
