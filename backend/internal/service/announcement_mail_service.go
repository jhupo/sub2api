package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

type AnnouncementMailService struct {
	db       *sql.DB
	email    *EmailService
	settings *SettingService
	cancel   context.CancelFunc
	done     chan struct{}
	wake     chan struct{}
}

type MailPacing struct {
	IntervalSeconds   int `json:"interval_seconds"`
	BatchSize         int `json:"batch_size"`
	BatchPauseSeconds int `json:"batch_pause_seconds"`
}

func (p MailPacing) valid() bool {
	return p.IntervalSeconds >= 0 && p.IntervalSeconds <= 86400 && p.BatchSize >= 0 && p.BatchSize <= 10000 &&
		p.BatchPauseSeconds >= 0 && p.BatchPauseSeconds <= 604800 && (p.BatchSize == 0) == (p.BatchPauseSeconds == 0)
}

type AnnouncementMailRequest struct {
	MailPacing
	AnnouncementMailContent
	Audience       string     `json:"audience"`
	UserIDs        []int64    `json:"user_ids,omitempty"`
	AnnouncementID int64      `json:"announcement_id,omitempty"`
	UnreadOnly     bool       `json:"unread_only"`
	PerMinute      int        `json:"per_minute"`
	ScheduledAt    *time.Time `json:"scheduled_at,omitempty"`
}

type AnnouncementMailReview struct {
	RequestID   string `json:"request_id"`
	Fingerprint string `json:"fingerprint"`
	Total       int    `json:"total"`
	SMTPReady   bool   `json:"smtp_ready"`
	AnnouncementMailPreview
}

type mailSnapshot struct {
	CouponEvent string `json:"coupon_event,omitempty"`
	AnnouncementMailRequest
	Site           string `json:"site"`
	DisplaySubject string `json:"display_subject"`
}

type mailRecipients struct {
	ids    []int64
	hashes []string
}

func (s *AnnouncementMailService) prepared(ctx context.Context, req AnnouncementMailRequest) (mailSnapshot, AnnouncementMailReview, error) {
	snapshot := mailSnapshot{AnnouncementMailRequest: req, Site: s.settings.GetSiteName(ctx)}
	var review AnnouncementMailReview
	preview, err := req.render(snapshot.Site, "Alex")
	if err != nil {
		return snapshot, review, err
	}
	review.AnnouncementMailPreview = preview
	snapshot.DisplaySubject = req.subjectFor(snapshot.Site, "{{username}}")
	if !req.MailPacing.valid() || req.PerMinute < 1 || req.PerMinute > 120 || (req.ScheduledAt != nil && !req.ScheduledAt.After(time.Now())) {
		return snapshot, review, errMailSchedule
	}
	if req.AnnouncementID < 0 || (req.UnreadOnly && req.AnnouncementID == 0) || len(req.UserIDs) > 1000 || (req.Audience == "selected") != (len(req.UserIDs) > 0) {
		return snapshot, review, errMailAudience
	}
	config, err := s.email.GetSMTPConfig(ctx)
	if err != nil && !errors.Is(err, ErrEmailNotConfigured) {
		return snapshot, review, err
	}
	if config != nil {
		_, err = parseSMTPAddress(config.From, "from")
		review.SMTPReady = err == nil && config.Port > 0 && config.Port <= 65535
	}
	return snapshot, review, nil
}

// Reuse the site's targeting rules for the initial snapshot and the final
// eligibility check. No subscription query is needed for a general broadcast.
func (s *AnnouncementMailService) recipients(ctx context.Context, req AnnouncementMailRequest, onlyID int64, visit func(int64, string, string)) error {
	var targeting AnnouncementTargeting
	if req.AnnouncementID != 0 {
		at := time.Now()
		if onlyID == 0 && req.ScheduledAt != nil {
			at = *req.ScheduledAt
		}
		var raw []byte
		err := s.db.QueryRowContext(ctx, `SELECT targeting FROM announcements WHERE id=$1 AND status='active'
   AND (starts_at IS NULL OR starts_at<=$2) AND (ends_at IS NULL OR ends_at>$2)`, req.AnnouncementID, at).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return errMailSchedule
		}
		if err != nil {
			return err
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &targeting); err != nil {
				return err
			}
		}
	}
	plans := "ARRAY[]::bigint[]"
	if len(targeting.AnyOf) > 0 || req.Audience == "subscribed" {
		plans = `ARRAY(SELECT plan_id FROM user_subscriptions WHERE user_id=u.id AND status='active'
    AND deleted_at IS NULL AND starts_at<=NOW() AND expires_at>NOW())`
	}
	query := `SELECT u.id,u.email,COALESCE(u.username,''),u.balance,` + plans + ` FROM users u
  WHERE u.status='active' AND u.deleted_at IS NULL AND u.email<>''`
	var args []any
	if onlyID > 0 {
		args = append(args, onlyID)
		query += " AND u.id=$1"
	}
	switch req.Audience {
	case "all", "subscribed":
	case "balance":
		query += " AND u.balance>0"
	case "active7", "active30", "active90":
		days := map[string]int{"active7": 7, "active30": 30, "active90": 90}[req.Audience]
		query += fmt.Sprintf(" AND GREATEST(u.last_active_at,u.last_login_at)>=NOW()-INTERVAL '%d days'", days)
	case "selected":
		// At dispatch, onlyID already comes from the confirmed recipient list.
		if onlyID == 0 {
			args = append(args, pq.Array(req.UserIDs))
			query += " AND u.id=ANY($1::bigint[])"
		}
	default:
		return errMailAudience
	}
	if req.UnreadOnly {
		args = append(args, req.AnnouncementID)
		query += fmt.Sprintf(" AND NOT EXISTS (SELECT 1 FROM announcement_reads WHERE announcement_id=$%d AND user_id=u.id)", len(args))
	}
	rows, err := s.db.QueryContext(ctx, query+" ORDER BY u.id", args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		var email, name string
		var balance float64
		var ids pq.Int64Array
		if err := rows.Scan(&id, &email, &name, &balance, &ids); err != nil {
			return err
		}
		if req.Audience == "subscribed" && len(ids) == 0 {
			continue
		}
		if len(targeting.AnyOf) > 0 {
			active := make(map[int64]struct{}, len(ids))
			for _, plan := range ids {
				active[plan] = struct{}{}
			}
			if !targeting.Matches(balance, active) {
				continue
			}
		}
		if address := mailAddress(email); address != "" {
			visit(id, address, name)
		}
	}
	return rows.Err()
}

func (s *AnnouncementMailService) review(ctx context.Context, req AnnouncementMailRequest) (AnnouncementMailReview, mailRecipients, []byte, error) {
	snapshot, review, err := s.prepared(ctx, req)
	var recipients mailRecipients
	if err != nil {
		return review, recipients, nil, err
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return review, recipients, nil, err
	}
	// Bind confirmation to both the exact message and the ordered set of addresses.
	digest := sha256.New()
	_, _ = digest.Write(raw)
	seen := make(map[string]bool)
	err = s.recipients(ctx, req, 0, func(id int64, address, _ string) {
		hash := notificationEmailHash(address)
		if seen[hash] {
			return
		}
		seen[hash] = true
		recipients.ids = append(recipients.ids, id)
		recipients.hashes = append(recipients.hashes, hash)
		fmt.Fprintf(digest, "/%d/%s", id, hash)
	})
	review.Total = len(recipients.ids)
	review.Fingerprint = fmt.Sprintf("%x", digest.Sum(nil))
	return review, recipients, raw, err
}

func (s *AnnouncementMailService) Review(ctx context.Context, req AnnouncementMailRequest) (AnnouncementMailReview, error) {
	review, _, _, err := s.review(ctx, req)
	review.RequestID = uuid.NewString()
	return review, err
}

func (s *AnnouncementMailService) Create(ctx context.Context, actor int64, req AnnouncementMailRequest, requestID, fingerprint string) (int64, error) {
	if _, err := uuid.Parse(requestID); err != nil || fingerprint == "" {
		return 0, errMailChanged
	}
	var id int64
	err := s.db.QueryRowContext(ctx, "SELECT id FROM announcement_mail_jobs WHERE request_id=$1 AND created_by=$2", requestID, actor).Scan(&id)
	if !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	review, recipients, raw, err := s.review(ctx, req)
	if err != nil {
		return 0, err
	}
	if !review.SMTPReady {
		return 0, ErrEmailNotConfigured
	}
	if review.Total == 0 || review.Fingerprint != fingerprint {
		return 0, errMailChanged
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	err = tx.QueryRowContext(ctx, `INSERT INTO announcement_mail_jobs
  (request_id,created_by,scheduled_at,next_send_at,per_minute,message,total)
  VALUES($1,$2,COALESCE($3,NOW()),COALESCE($3,NOW()),$4,$5,$6)
  ON CONFLICT(request_id) DO NOTHING RETURNING id`, requestID, actor, req.ScheduledAt, req.PerMinute, string(raw), review.Total).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, "SELECT id FROM announcement_mail_jobs WHERE request_id=$1 AND created_by=$2", requestID, actor).Scan(&id)
		return id, err
	}
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO announcement_mail_recipients(job_id,user_id,email_hash)
  SELECT $1,* FROM unnest($2::bigint[],$3::text[])`, id, pq.Array(recipients.ids), pq.Array(recipients.hashes))
	if err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	s.notify()
	return id, nil
}
