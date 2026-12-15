package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

// The policy row is locked by scanCoupons. Commit the enqueue markers together
// with the job and its recipients. Cancellation does not reset those markers.
func queueCouponMail(ctx context.Context, tx *sql.Tx, actor int64, site string, pace MailPacing, event string, since sql.NullTime) error {
	column := "issue_mail_job_id"
	subject := "{{site_name}} · 你收到了一张充值优惠券"
	condition := "g.created_at >= $1 AND g.issue_mail_job_id IS NULL"
	var args []any
	if event == "coupon_expiry" {
		column = "expiry_mail_job_id"
		subject = "{{site_name}} · 充值优惠券即将到期"
		// A short-lived coupon with an issue notification gets a single message.
		condition = `g.expiry_mail_job_id IS NULL AND g.expires_at<=NOW()+INTERVAL '24 hours'
    AND (g.expires_at>g.created_at+INTERVAL '24 hours' OR
        (g.issue_mail_job_id IS NULL AND ($1::timestamptz IS NULL OR g.created_at<$1)))`
		args = append(args, since)
	} else {
		args = append(args, since.Time)
	}
	rows, err := tx.QueryContext(ctx, `SELECT g.id,u.id,u.email FROM recharge_bonus_grants g JOIN users u ON u.id=g.user_id
  WHERE u.status='active' AND u.deleted_at IS NULL AND g.expires_at>NOW() AND g.remaining_uses>0
   AND u.email<>'' AND g.revoked_at IS NULL AND `+condition+` ORDER BY g.expires_at,g.id`, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var users, grants []int64
	var hashes []string
	seen := map[string]bool{}
	for rows.Next() {
		var id, uid int64
		var address string
		if err := rows.Scan(&id, &uid, &address); err != nil {
			return err
		}
		key := notificationEmailHash(mailAddress(address))
		// Leave additional coupons for the same address for a later scan.
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		grants = append(grants, id)
		users = append(users, uid)
		hashes = append(hashes, key)
		// Limit valid recipients, so invalid addresses cannot starve later rows.
		if len(users) == 5000 {
			if err := rows.Close(); err != nil {
				return err
			}
			break
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if len(users) == 0 {
		return nil
	}
	m := mailSnapshot{CouponEvent: event, Site: site, AnnouncementMailRequest: AnnouncementMailRequest{
		MailPacing: pace, PerMinute: 60, Audience: "selected", AnnouncementMailContent: AnnouncementMailContent{Subject: subject}}}
	m.DisplaySubject = m.subjectFor(site, "")
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	var jobID int64
	err = tx.QueryRowContext(ctx, `INSERT INTO announcement_mail_jobs(request_id,created_by,scheduled_at,next_send_at,per_minute,message,total)
  VALUES($1,$2,NOW(),NOW(),60,$3,$4) RETURNING id`, uuid.NewString(), actor, string(raw), len(users)).Scan(&jobID)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO announcement_mail_recipients(job_id,user_id,email_hash,coupon_id)
   SELECT $1,* FROM unnest($2::bigint[],$3::text[],$4::bigint[])`, jobID, pq.Array(users), pq.Array(hashes), pq.Array(grants))
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE recharge_bonus_grants SET "+column+"=$1 WHERE id=ANY($2::bigint[])", jobID, pq.Array(grants))
	return err
}

func (s *AnnouncementMailService) couponMessage(ctx context.Context, d *mailDelivery) (AnnouncementMailContent, bool, error) {
	m := d.snapshot.AnnouncementMailContent
	var percent, uses int
	var expires sql.NullTime
	err := s.db.QueryRowContext(ctx, `SELECT g.percent,g.remaining_uses,g.expires_at
  FROM recharge_bonus_grants g CROSS JOIN recharge_coupon_policy p
  WHERE p.id=1 AND g.id=$1 AND g.user_id=$2 AND g.revoked_at IS NULL AND g.expires_at>NOW() AND g.remaining_uses>0
    AND (($3='coupon_issue' AND g.issue_mail_job_id=$4 AND g.created_at>=p.issue_since)
      OR ($3='coupon_expiry' AND p.expiry_enabled AND g.expiry_mail_job_id=$4 AND g.expires_at<=NOW()+INTERVAL '24 hours'))`,
		d.couponID, d.userID, d.snapshot.CouponEvent, d.jobID).Scan(&percent, &uses, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return m, false, nil
	}
	if err != nil {
		return m, false, err
	}
	intro := "你在 {{site_name}} 收到了一张充值优惠券。"
	if d.snapshot.CouponEvent == "coupon_expiry" {
		intro = "你在 {{site_name}} 的充值优惠券将在 24 小时内到期。"
	}
	m.Body = fmt.Sprintf("{{username}}，你好！\n\n%s\n\n- 余额充值时，按原到账金额额外赠送 **%d%%**\n- 剩余可用次数 **%d 次**\n- 到期时间 **%s**\n\n请在到期前进入「充值 / 订阅」，选择余额充值并勾选这张券。购买套餐或续费时不可使用。", intro, percent, uses, expires.Time.In(timezone.Location()).Format("2006-01-02 15:04:05 MST (UTC-07:00)"))
	if s.settings.cfg != nil {
		url := strings.TrimRight(s.settings.GetFrontendURL(ctx), "/")
		if strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://") {
			m.NewURL = url + "/purchase"
			m.Body += "\n\n[查看充值优惠券]({{new_url}})"
		}
	}
	return m, true, nil
}
