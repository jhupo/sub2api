//go:build unit

package service

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRechargeCouponAutomationAndRecovery(t *testing.T) {
	dsn := os.Getenv("SUB2API_FEATURE_TEST_DSN")
	if dsn == "" {
		t.Skip("SUB2API_FEATURE_TEST_DSN is required")
	}
	ctx := context.Background()
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	exec := func(q string, args ...any) { t.Helper(); _, err := db.Exec(q, args...); require.NoError(t, err) }
	count := func(q string) int { t.Helper(); var n int; require.NoError(t, db.QueryRow(q).Scan(&n)); return n }
	exec(`CREATE TEMP TABLE users(id bigint PRIMARY KEY,email text,username text,balance numeric DEFAULT 0,role text DEFAULT 'user',status text DEFAULT 'active',
   created_at timestamptz DEFAULT NOW()-INTERVAL '40 days',deleted_at timestamptz,last_active_at timestamptz,last_login_at timestamptz);
 CREATE TEMP TABLE api_keys(user_id bigint,last_used_at timestamptz);
 CREATE TEMP TABLE usage_logs(user_id bigint,created_at timestamptz);
 CREATE TEMP TABLE recharge_bonus_grants(id bigserial PRIMARY KEY,user_id bigint,created_at timestamptz DEFAULT NOW(),
   percent int,total_uses int,remaining_uses int,expires_at timestamptz,revoked_at timestamptz);
 INSERT INTO users(id,email) SELECT n,'demo'||n||'@example.org' FROM generate_series(1,8) n;
 UPDATE users SET created_at=NOW() WHERE id=1;
 UPDATE users SET last_login_at=NOW() WHERE id=2;
 UPDATE users SET last_active_at=NOW() WHERE id=3;
 INSERT INTO api_keys VALUES(4,NOW());
 INSERT INTO usage_logs VALUES(5,NOW());
 UPDATE users SET role='admin' WHERE id=6;
 UPDATE users SET status='disabled' WHERE id=7;`)
	for _, file := range []string{"252_announcement_mail", "253_announcement_mail_pacing", "254_recharge_coupon_automation", "255_coupon_mail_pacing", "259_bulk_smtp_channels"} {
		raw, err := os.ReadFile("../../migrations/" + file + ".sql")
		require.NoError(t, err)
		exec(strings.ReplaceAll(string(raw), "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE"))
	}
	srv, port := startFakeSMTPServer(t, false, false)
	s := testAnnouncementMailer(db, port)
	scan := func() {
		t.Helper()
		exec("UPDATE recharge_coupon_policy SET next_inactive_scan=NOW(),next_mail_scan=NOW()")
		require.NoError(t, s.scanCoupons(ctx))
	}
	step := func() { t.Helper(); _, err := s.step(ctx); require.NoError(t, err) }
	p, err := s.CouponPolicy(ctx)
	require.NoError(t, err)
	exec(signupCouponSQL, 1)
	scan()
	require.Equal(t, 0, count("SELECT count(*) FROM recharge_bonus_grants"))
	p.SignupEnabled = true
	p.SignupPercent = 22
	p.SignupDays = 5
	p.InactiveEnabled = true
	p.IssueEmail = true
	p.ExpiryEmail = true
	p.BatchSize = 2
	p.IntervalSeconds = 7
	p.BatchPauseSeconds = 80
	require.NoError(t, s.SaveCouponPolicy(ctx, p, 1))
	saved, err := s.CouponPolicy(ctx)
	require.NoError(t, err)
	require.Equal(t, p, saved)
	exec(signupCouponSQL, 1)
	exec(signupCouponSQL, 1)
	scan()
	scan()
	require.Equal(t, 2, count("SELECT count(*) FROM recharge_bonus_grants"))
	require.Equal(t, 1, count("SELECT count(*) FROM recharge_bonus_grants WHERE user_id=1 AND percent=22 AND remaining_uses=1 AND expires_at-created_at=interval '120 hours'"))
	require.Equal(t, 1, count("SELECT count(*) FROM recharge_bonus_grants WHERE user_id=8 AND grant_source='inactive'"))
	require.Equal(t, 1, count("SELECT count(*) FROM announcement_mail_jobs"))
	step()
	require.Equal(t, 1, count("SELECT count(*) FROM announcement_mail_jobs WHERE sent=1 AND batch_count=1 AND next_send_at>NOW()+interval '5 seconds'"))
	exec("UPDATE recharge_bonus_grants SET revoked_at=NOW() WHERE user_id=8")
	advanceCouponClock := func() {
		t.Helper()
		exec("UPDATE recharge_coupon_mail_pacing SET next_send_at=NOW(); UPDATE announcement_mail_jobs SET next_send_at=NOW()")
	}
	advanceCouponClock()
	step()
	require.Equal(t, 1, count("SELECT count(*) FROM announcement_mail_jobs WHERE status='completed' AND skipped=1 AND next_send_at>NOW()+interval '75 seconds'"))
	require.Equal(t, int64(1), srv.conns.Load())
	exec(`UPDATE recharge_bonus_grants SET created_at=NOW()-INTERVAL '5 days',expires_at=NOW()+INTERVAL '23 hours' WHERE user_id=1;
 INSERT INTO recharge_bonus_grants(user_id,percent,remaining_uses,total_uses,expires_at)
 VALUES(2,10,1,1,NOW()+INTERVAL '1 day'),(3,20,0,1,NOW()+INTERVAL '1 day'),(4,40,1,1,NOW()-INTERVAL '1 second');`)
	scan()
	scan()
	require.Equal(t, 1, count("SELECT count(*) FROM recharge_bonus_grants WHERE expiry_mail_job_id IS NOT NULL"))
	require.Equal(t, 3, count("SELECT count(*) FROM announcement_mail_jobs"))
	exec("UPDATE recharge_bonus_grants SET remaining_uses=0 WHERE user_id=2")
	advanceCouponClock()
	step()
	// Two jobs for different events still have to share one batch and cooldown.
	step()
	require.Equal(t, 1, count("SELECT count(*) FROM announcement_mail_jobs WHERE status='running'"))
	advanceCouponClock()
	step()
	require.Equal(t, 1, count("SELECT count(*) FROM recharge_coupon_mail_pacing WHERE next_send_at>NOW()+interval '75 seconds' AND batch_count=0"))
	require.Equal(t, int64(2), srv.conns.Load())
	exec(`UPDATE users SET last_login_at=NOW()-INTERVAL '33 days' WHERE id=8;
 UPDATE recharge_bonus_grants SET created_at=NOW()-INTERVAL '39 days' WHERE user_id=8;`)
	scan()
	require.Equal(t, 2, count("SELECT count(*) FROM recharge_bonus_grants WHERE user_id=8"))
	p.IssueEmail = false
	require.NoError(t, s.SaveCouponPolicy(ctx, p, 1))
	advanceCouponClock()
	step()
	require.Equal(t, int64(2), srv.conns.Load())

	// A cancelled legacy job has no pacing metadata. Retain successes and
	// unconfirmed deliveries, and only release confirmed misses on recovery.
	exec(`INSERT INTO announcement_mail_jobs(id,request_id,created_by,scheduled_at,next_send_at,per_minute,message,total,status,sent,failed,uncertain)
 VALUES(101,'00000000-0000-4000-8000-000000000001',1,NOW(),NOW(),30,
 '{"subject":"Old","body":"Hi","audience":"all","per_minute":30,"unread_only":false}',5,'cancelled',1,1,1)`)
	for i, status := range []string{"sent", "failed", "pending", "pending", "uncertain"} {
		exec("INSERT INTO announcement_mail_recipients(job_id,user_id,status,email_hash) VALUES(101,$1,$2,$3)", i+1, status, notificationEmailHash("demo"+string(rune('1'+i))+"@example.org"))
	}
	list, n, err := s.MailRecipients(ctx, 101, "failed", 1, 10)
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
	require.Equal(t, "demo2@example.org", list[0].Email)
	pace := MailPacing{IntervalSeconds: 8, BatchSize: 2, BatchPauseSeconds: 120}
	require.NoError(t, s.ControlWithPacing(ctx, 101, "recover", &pace))
	require.Error(t, s.ControlWithPacing(ctx, 101, "recover", &pace))
	require.Equal(t, 3, count("SELECT count(*) FROM announcement_mail_recipients WHERE job_id=101 AND status='pending'"))
	for i := 0; i < 3; i++ {
		exec("UPDATE announcement_mail_jobs SET next_send_at=NOW() WHERE id=101")
		step()
		var next time.Time
		require.NoError(t, db.QueryRow("SELECT next_send_at FROM announcement_mail_jobs WHERE id=101").Scan(&next))
		if i == 1 {
			require.Greater(t, time.Until(next), 115*time.Second)
		} else {
			require.Greater(t, time.Until(next), 5*time.Second)
		}
		step()
	}
	require.Equal(t, 1, count("SELECT count(*) FROM announcement_mail_jobs WHERE id=101 AND sent=4 AND failed=0 AND uncertain=1 AND status='completed'"))
	require.Equal(t, int64(5), srv.conns.Load())

	// A legacy cancelled job may also continue without touching failed rows.
	exec(`INSERT INTO announcement_mail_jobs(id,request_id,created_by,scheduled_at,next_send_at,per_minute,message,total,status,failed)
 VALUES(102,'00000000-0000-4000-8000-000000000002',1,NOW(),NOW(),30,
 '{"subject":"Old","body":"Hi","audience":"all","per_minute":30}',2,'cancelled',1);
 INSERT INTO announcement_mail_recipients(job_id,user_id,status,email_hash,attempts)
 VALUES (102,1,'failed','old',3),(102,2,'pending','changed',0)`)
	require.NoError(t, s.ControlWithPacing(ctx, 102, "continue_pending", &pace))
	step()
	require.Equal(t, 1, count("SELECT count(*) FROM announcement_mail_jobs WHERE id=102 AND status='completed' AND failed=1 AND skipped=1"))
	require.Equal(t, 1, count("SELECT count(*) FROM announcement_mail_recipients WHERE job_id=102 AND status='failed' AND attempts=3"))

	// Invalid addresses at the front must not consume an entire scan quota.
	p.IssueEmail, p.InactiveEnabled = true, false
	require.NoError(t, s.SaveCouponPolicy(ctx, p, 1))
	exec(`INSERT INTO users(id,email) SELECT n,'test'||n||'@placeholder.invalid' FROM generate_series(10,5009) n;
 INSERT INTO recharge_bonus_grants(user_id,percent,remaining_uses,total_uses,expires_at)
 SELECT id,10,1,1,NOW()+INTERVAL '2 days' FROM users WHERE id>=10;
 INSERT INTO recharge_bonus_grants(user_id,percent,remaining_uses,total_uses,expires_at)
 VALUES(2,10,1,1,NOW()+INTERVAL '3 days')`)
	scan()
	require.Equal(t, 1, count("SELECT count(*) FROM recharge_bonus_grants WHERE user_id=2 AND remaining_uses=1 AND issue_mail_job_id IS NOT NULL"))
	require.Zero(t, count("SELECT count(*) FROM recharge_bonus_grants WHERE user_id>=10 AND issue_mail_job_id IS NOT NULL"))
	require.Equal(t, int64(5), srv.conns.Load())
}
