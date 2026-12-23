package service

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	errMailChannel        = infraerrors.BadRequest("MAIL_CHANNEL", "Check the sender, SMTP settings and minimum interval.")
	errMailChannelChanged = infraerrors.Conflict("MAIL_CHANNEL_CHANGED", "Channel changed or in use. Refresh and try again.")
	errMailPassword       = infraerrors.BadRequest("MAIL_CHANNEL_PASSWORD", "Enter a password for a new SMTP identity or server.")
)

type MailChannelConfig struct {
	ID          int64  `json:"id"`
	Revision    int64  `json:"revision"`
	Enabled     bool   `json:"enabled"`
	Name        string `json:"name"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	From        string `json:"from_email"`
	FromName    string `json:"from_name"`
	UseTLS      bool   `json:"use_tls"`
	MinInterval int    `json:"min_interval"`
}

type MailChannel struct {
	MailChannelConfig
	SMTPDiagnostic
	Configured    bool       `json:"configured"`
	Sent          int64      `json:"sent"`
	Failures      int        `json:"failures"`
	CooldownUntil *time.Time `json:"cooldown_until,omitempty"`
	LastUsed      *time.Time `json:"last_used,omitempty"`
	cipher        string
}

const channelColumns = `id,revision,enabled,name,host,port,username,from_email,from_name,use_tls,min_interval,
  sent,failures,cooldown_until,last_used,last_reason,last_stage,last_code,password_cipher`

func (ch *MailChannel) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&ch.ID, &ch.Revision, &ch.Enabled, &ch.Name, &ch.Host, &ch.Port, &ch.Username, &ch.From, &ch.FromName, &ch.UseTLS, &ch.MinInterval,
		&ch.Sent, &ch.Failures, &ch.CooldownUntil, &ch.LastUsed, &ch.Reason, &ch.Stage, &ch.Code, &ch.cipher)
}

func validSMTP(cfg *SMTPConfig) bool {
	if cfg == nil || cfg.Host == "" || cfg.Port < 1 || cfg.Port > 65535 {
		return false
	}
	_, err := parseSMTPAddress(cfg.From, "from")
	return err == nil
}

func (s *AnnouncementMailService) Channels(ctx context.Context) ([]MailChannel, error) {
	primary, err := s.email.GetSMTPConfig(ctx)
	if err != nil && !errors.Is(err, ErrEmailNotConfigured) {
		return nil, err
	}
	if s.db == nil {
		return []MailChannel{{MailChannelConfig: MailChannelConfig{ID: 1, Enabled: true}, Configured: validSMTP(primary)}}, nil
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+channelColumns+" FROM announcement_mail_channels ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]MailChannel, 0)
	for rows.Next() {
		var ch MailChannel
		if err = ch.scan(rows); err != nil {
			return nil, err
		}
		if ch.ID == 1 {
			ch.Configured = validSMTP(primary)
			if primary != nil {
				ch.Host, ch.Port, ch.Username, ch.From, ch.FromName, ch.UseTLS = primary.Host, primary.Port, primary.Username, primary.From, primary.FromName, primary.UseTLS
			}
		} else {
			// Verify a saved secret can still be read after a deployment or key change.
			_, configErr := s.channelSMTP(ctx, ch)
			ch.Configured = configErr == nil
			if !ch.Configured {
				ch.SMTPDiagnostic = SMTPDiagnostic{Stage: "config", Reason: "mail_config"}
			}
		}
		out = append(out, ch)
	}
	return out, rows.Err()
}

func (s *AnnouncementMailService) bulkReady(ctx context.Context) (bool, error) {
	channels, err := s.Channels(ctx)
	if err != nil {
		return false, err
	}
	for _, ch := range channels {
		if ch.Enabled && ch.Configured {
			return true, nil
		}
	}
	return false, nil
}

func (s *AnnouncementMailService) channelSMTP(ctx context.Context, ch MailChannel) (*SMTPConfig, error) {
	if ch.ID == 1 {
		cfg, err := s.email.GetSMTPConfig(ctx)
		if err != nil || !validSMTP(cfg) {
			return nil, ErrEmailNotConfigured
		}
		return cfg, nil
	}
	if s.encryptor == nil || ch.cipher == "" {
		return nil, ErrEmailNotConfigured
	}
	password, err := s.encryptor.Decrypt(ch.cipher)
	if err != nil || password == "" {
		return nil, ErrEmailNotConfigured
	}
	return &SMTPConfig{Host: ch.Host, Port: ch.Port, Username: ch.Username, Password: password, From: ch.From, FromName: ch.FromName, UseTLS: ch.UseTLS}, nil
}

func (s *AnnouncementMailService) SaveChannel(ctx context.Context, ch MailChannelConfig, password string) (int64, error) {
	ch.Name = strings.TrimSpace(ch.Name)
	ch.Host = strings.ToLower(strings.TrimSpace(ch.Host))
	ch.From = strings.TrimSpace(ch.From)
	ch.FromName = strings.TrimSpace(ch.FromName)
	ch.Username = strings.TrimSpace(ch.Username)
	if ch.ID < 0 || ch.Name == "" || utf8.RuneCountInString(ch.Name) > 80 || ch.MinInterval < 0 || ch.MinInterval > 86400 || strings.ContainsAny(ch.Name+ch.Username+ch.Host+ch.FromName+ch.From, "\r\n\x00") {
		return 0, errMailChannel
	}
	if ch.ID == 1 {
		// Never persist the system mailbox credentials in this table.
		ch.Host, ch.Port, ch.Username, ch.From, ch.FromName, ch.UseTLS, password = "", 587, "", "", "", true, ""
	} else if ch.Host == "" || len(ch.Host) > 253 || strings.ContainsAny(ch.Host, " /:@?#\\\t") || ch.Port < 1 || ch.Port > 65535 || ch.Username == "" || len(ch.Username) > 320 || mailAddress(ch.From) == "" || len(ch.FromName) > 320 || len(password) > 4096 {
		return 0, errMailChannel
	}
	var cipher string
	if password != "" {
		if s.encryptor == nil {
			return 0, errMailPassword
		}
		var err error
		cipher, err = s.encryptor.Encrypt(password)
		if err != nil {
			return 0, errMailPassword
		}
	}
	if ch.ID == 0 && cipher == "" {
		return 0, errMailPassword
	}
	args := []any{ch.Enabled, ch.Name, ch.Host, ch.Port, ch.Username, ch.From, ch.FromName, ch.UseTLS, ch.MinInterval, cipher}
	var id int64
	var err error
	if ch.ID == 0 {
		err = s.db.QueryRowContext(ctx, `INSERT INTO announcement_mail_channels(enabled,name,host,port,username,from_email,from_name,use_tls,min_interval,password_cipher)
   VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`, args...).Scan(&id)
	} else {
		// Do not forward a saved password to a newly supplied host/port or login.
		args = append(args, ch.ID, ch.Revision)
		err = s.db.QueryRowContext(ctx, `UPDATE announcement_mail_channels SET enabled=$1,name=$2,host=$3,port=$4,username=$5,
   from_email=$6,from_name=$7,use_tls=$8,min_interval=$9,password_cipher=COALESCE(NULLIF($10,''),password_cipher),
   revision=revision+1,cooldown_until=CASE WHEN $10<>'' AND last_reason IN ('mail_auth','mail_network','mail_config') THEN NULL ELSE cooldown_until END
   WHERE id=$11 AND revision=$12 AND (reserved_until IS NULL OR reserved_until<=NOW())
   AND ($10<>'' OR (host=$3 AND port=$4 AND username=$5 AND use_tls=$8)) RETURNING id`, args...).Scan(&id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errMailChannelChanged
	}
	if err != nil {
		return 0, err
	}
	s.wakeChannelJobs(ctx)
	return id, nil
}

func (s *AnnouncementMailService) DeleteChannel(ctx context.Context, id, revision int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM announcement_mail_channels WHERE id=$1 AND id>1 AND revision=$2
  AND (reserved_until IS NULL OR reserved_until<=NOW())`, id, revision)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count != 1 {
		return errMailChannelChanged
	}
	return nil
}

func (s *AnnouncementMailService) wakeChannelJobs(ctx context.Context) {
	if _, err := s.db.ExecContext(ctx, `UPDATE announcement_mail_jobs SET channel_wait_until=NULL WHERE status='running' AND channel_wait_until IS NOT NULL`); err != nil {
		slog.Warn("could not wake mail jobs after channel update", "error", err)
	}
	s.notify()
}

// A connection test authenticates without transmitting mail or resetting a sending quota.
func (s *AnnouncementMailService) TestChannel(ctx context.Context, id int64) (SMTPDiagnostic, error) {
	var ch MailChannel
	err := ch.scan(s.db.QueryRowContext(ctx, "SELECT "+channelColumns+" FROM announcement_mail_channels WHERE id=$1", id))
	if errors.Is(err, sql.ErrNoRows) {
		return SMTPDiagnostic{}, errMailChannel
	}
	if err != nil {
		return SMTPDiagnostic{}, err
	}
	cfg, err := s.channelSMTP(ctx, ch)
	if err != nil {
		return SMTPDiagnostic{Stage: "config", Reason: "mail_config"}, nil
	}
	if err = s.email.TestSMTPConnectionWithConfig(cfg); err != nil {
		return classifySMTP(err).SMTPDiagnostic, nil
	}
	if _, err = s.db.ExecContext(ctx, `UPDATE announcement_mail_channels SET cooldown_until=NULL,last_reason='',last_code=0,last_stage='',failures=0
  WHERE id=$1 AND revision=$2 AND last_reason IN ('mail_auth','mail_network','mail_config') AND (reserved_until IS NULL OR reserved_until<=NOW())`, id, ch.Revision); err != nil {
		return SMTPDiagnostic{}, err
	}
	s.wakeChannelJobs(ctx)
	return SMTPDiagnostic{}, nil
}

// Serialize only the reservation. SMTP runs outside the transaction. Prefer the
// least recently used eligible sender, independently of the claiming worker.
const channelReadyAt = `GREATEST(cooldown_until,reserved_until,last_used+min_interval*INTERVAL '1 second')`

func (d *mailDelivery) reserveChannel(ctx context.Context, tx *sql.Tx) (bool, error) {
	err := d.channel.scan(tx.QueryRowContext(ctx, `WITH chosen AS (
 SELECT id FROM announcement_mail_channels WHERE enabled AND COALESCE(`+channelReadyAt+`<=NOW(),TRUE)
 ORDER BY last_used NULLS FIRST,id LIMIT 1 FOR UPDATE SKIP LOCKED)
 UPDATE announcement_mail_channels SET last_used=NOW(),reserved_until=NOW()+INTERVAL '3 minutes'
 WHERE id=(SELECT id FROM chosen) RETURNING `+channelColumns))
	if !errors.Is(err, sql.ErrNoRows) {
		return err == nil, err
	}
	// Leave all recipients, attempt counts and batch clocks untouched while the
	// whole pool is busy, disabled or cooling down. A config edit wakes the job.
	_, err = tx.ExecContext(ctx, `UPDATE announcement_mail_jobs SET channel_wait_until=(
 SELECT GREATEST(NOW()+INTERVAL '2 seconds',COALESCE(MIN(
 CASE WHEN reserved_until>NOW() THEN LEAST(`+channelReadyAt+`,NOW()+INTERVAL '5 seconds') ELSE `+channelReadyAt+` END
 ),NOW()+INTERVAL '1 minute'))
 FROM announcement_mail_channels WHERE enabled) WHERE id=$1`, d.jobID)
	return false, err
}

func (d *mailDelivery) releaseChannel(ctx context.Context, tx *sql.Tx, state string) error {
	if d.channel.ID == 0 {
		return nil
	}
	o := d.outcome
	_, err := tx.ExecContext(ctx, `UPDATE announcement_mail_channels SET reserved_until=NULL,
 sent=sent+($3='sent')::int,
 failures=CASE WHEN $3='sent' THEN 0 WHEN $4>0 THEN failures+1 ELSE failures END,
 cooldown_until=CASE WHEN $4>0 THEN NOW()+$4*INTERVAL '1 second' ELSE NULL END,
 last_reason=$5,last_stage=$6,last_code=$7
 WHERE id=$1 AND reserved_until=$2`, d.channel.ID, d.lease, state, int(o.cooldown.Seconds()), o.Reason, o.Stage, o.Code)
	return err
}
