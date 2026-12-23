//go:build unit

package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/textproto"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAnnouncementMailPersonalization(t *testing.T) {
	m := AnnouncementMailContent{Subject: "{{site_name}} • {{username}}", Body: "**Hello {{username}}**\n[New site]({{new_url}})\n<script>unsafe()</script>", NewURL: "https://example.org/new"}
	p, err := m.render("A & B", "<img> [evil](https://evil.example)\r\nBcc:")
	require.NoError(t, err)
	require.Contains(t, p.HTML, "<strong>Hello &lt;img&gt;")
	require.Contains(t, p.HTML, "A &amp; B")
	require.Contains(t, p.HTML, `href="https://example.org/new"`)
	require.NotContains(t, p.HTML, `href="https://evil`)
	require.NotContains(t, p.HTML, "<script>")
	require.NotContains(t, p.Subject, "\n")
	for _, url := range []string{"", "javascript:alert(1)", "https://a@b.test", "https://a.test\n"} {
		m.NewURL = url
		_, err = m.render("My Site", "User")
		require.ErrorIs(t, err, errMailContent)
	}
	for _, address := range []string{"bad", "a@invalid", "user" + LinuxDoConnectSyntheticEmailDomain, "A <a@example.org>", "a@example.com\nBcc: b@example.org"} {
		require.Empty(t, mailAddress(address))
	}
	require.Equal(t, "Test@example.org", mailAddress(" Test@example.org "))
}

func TestAnnouncementMailTestRecipient(t *testing.T) {
	srv, port := startFakeSMTPServer(t, false, false)
	s := testAnnouncementMailer(nil, port)
	msg := AnnouncementMailContent{Subject: "Update", Body: "Hi {{username}}"}
	require.NoError(t, s.Test(context.Background(), msg, "review@example.org"))
	require.True(t, srv.sawCommand("RCPT TO:<REVIEW@EXAMPLE.ORG>"))
	require.Error(t, s.Test(context.Background(), msg, "x@oidc-connect.invalid"))
	require.Equal(t, int64(1), srv.conns.Load())
}

func testAnnouncementMailer(db *sql.DB, port int) *AnnouncementMailService {
	settings := newNotificationEmailMemorySettingRepo()
	settings.values = map[string]string{SettingKeySMTPHost: "127.0.0.1", SettingKeySMTPFrom: "admin@example.org", SettingKeySMTPPort: strconv.Itoa(port), SettingKeySiteName: "Example"}
	return &AnnouncementMailService{db: db, email: NewEmailService(settings, nil), settings: &SettingService{settingRepo: settings}}
}

// Optional Postgres end-to-end test. Only connection-local temporary tables and
// a loopback SMTP receiver are used, even if the database has real site settings.
func TestAnnouncementMailPostgres(t *testing.T) {
	dsn := os.Getenv("SUB2API_FEATURE_TEST_DSN")
	if dsn == "" {
		t.Skip("SUB2API_FEATURE_TEST_DSN is required")
	}
	ctx := context.Background()
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.Exec(query, args...)
		require.NoError(t, err)
	}
	exec(`CREATE TEMP TABLE users(id bigint PRIMARY KEY, email text,username text,balance numeric,status text DEFAULT 'active',deleted_at timestamptz,last_active_at timestamptz,last_login_at timestamptz);
 CREATE TEMP TABLE announcements(id bigint,status text,starts_at timestamptz,ends_at timestamptz,targeting jsonb);
 CREATE TEMP TABLE announcement_reads(announcement_id bigint,user_id bigint);
 CREATE TEMP TABLE user_subscriptions(user_id bigint,plan_id bigint,status text,starts_at timestamptz,expires_at timestamptz,deleted_at timestamptz);
 INSERT INTO users(id,email,balance) VALUES (1,'a@example.org',10),(2,'b@example.org',1),(3,'A@example.org',0),(4,'user@linuxdo-connect.invalid',5),(5,'bad',1),(6,'disabled@example.org',10),(7,'c@example.org',-1),(8,'deleted@example.org',2);
 UPDATE users SET status='disabled' WHERE id=6;
 UPDATE users SET deleted_at=NOW() WHERE id=8;
 UPDATE users SET last_login_at=NOW()-INTERVAL '10 days' WHERE id=1;
 INSERT INTO user_subscriptions VALUES(1,2,'active',NOW()-INTERVAL '1 hour',NOW()+INTERVAL '1 day',NULL),(7,2,'active',NOW()-INTERVAL '2 days',NOW()-INTERVAL '1 hour',NULL);
 INSERT INTO announcements VALUES(1,'active',NULL,NULL,'{"any_of":[{"all_of":[{"type":"balance","operator":"gt","value":0}]}]}');
 INSERT INTO announcement_reads VALUES(1,2);`)
	migration, err := os.ReadFile("../../migrations/252_announcement_mail.sql")
	require.NoError(t, err)
	exec(strings.ReplaceAll(string(migration), "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE"))
	applyMailPacingMigration(t, db)
	srv, port := startFakeSMTPServer(t, false, false)
	s := testAnnouncementMailer(db, port)
	req := AnnouncementMailRequest{AnnouncementMailContent: AnnouncementMailContent{Subject: "Notice", Body: "Hello {{username}}"}, PerMinute: 30}
	for audience, n := range map[string]int{"all": 3, "balance": 2, "active7": 0, "active30": 1, "active90": 1, "subscribed": 1, "selected": 1} {
		req.Audience = audience
		req.UserIDs = nil
		if audience == "selected" {
			req.UserIDs = []int64{7, 8}
		}
		review, err := s.Review(ctx, req)
		require.NoError(t, err)
		require.Equal(t, n, review.Total, audience)
	}
	req.UserIDs = nil
	req.Audience = "all"
	req.AnnouncementID = 1
	req.UnreadOnly = true
	review, err := s.Review(ctx, req)
	require.NoError(t, err)
	require.Equal(t, 1, review.Total)
	create := func() int64 {
		t.Helper()
		r, err := s.Review(ctx, req)
		require.NoError(t, err)
		id, err := s.Create(ctx, 1, req, r.RequestID, r.Fingerprint)
		require.NoError(t, err)
		same, err := s.Create(ctx, 1, req, r.RequestID, r.Fingerprint)
		require.NoError(t, err)
		require.Equal(t, id, same)
		return id
	}
	step := func() { t.Helper(); _, err := s.step(ctx); require.NoError(t, err) }
	job := func() AnnouncementMailJob {
		t.Helper()
		jobs, _, err := s.Jobs(ctx, 1, 10)
		require.NoError(t, err)
		return jobs[0]
	}
	id := create()
	require.NoError(t, s.Control(ctx, id, "pause"))
	step()
	require.Equal(t, "paused", job().Status)
	exec("INSERT INTO announcement_reads VALUES(1,1)")
	require.NoError(t, s.Control(ctx, id, "resume"))
	step()
	require.Equal(t, 1, job().Skipped)
	require.Equal(t, "completed", job().Status)
	require.Zero(t, srv.conns.Load())
	req.UnreadOnly = false
	req.Subject = "{{site_name}} Update"
	id = create()
	require.Equal(t, "Example Update", job().Subject)
	exec("UPDATE announcements SET status='archived' WHERE id=1")
	step()
	require.Equal(t, 2, job().Skipped)
	require.Equal(t, "completed", job().Status)
	require.Zero(t, srv.conns.Load())
	req.AnnouncementID = 0
	later := time.Now().Add(time.Hour)
	req.ScheduledAt = &later
	id = create()
	step()
	require.Equal(t, "scheduled", job().Status)
	require.NoError(t, s.Control(ctx, id, "cancel"))
	require.Error(t, s.Control(ctx, id, "resume"))
	req.ScheduledAt = nil
	review, err = s.Review(ctx, req)
	require.NoError(t, err)
	req.Subject = "Changed"
	_, err = s.Create(ctx, 1, req, review.RequestID, review.Fingerprint)
	require.ErrorIs(t, err, errMailChanged)
	id = create()
	step()
	step()
	require.Equal(t, 1, job().Sent)
	require.True(t, srv.sawCommand("RCPT TO:<A@EXAMPLE.ORG>"))
	due := func() { exec("UPDATE announcement_mail_jobs SET next_send_at=NOW() WHERE id=$1", id) }
	due()
	d, err := s.claim(ctx)
	require.NoError(t, err)
	require.NotNil(t, d)
	_, err = s.claim(ctx)
	require.ErrorIs(t, err, sql.ErrNoRows)
	exec("UPDATE announcement_mail_jobs SET lease_until=NOW()-interval '1 second' WHERE id=$1", id)
	exec("UPDATE announcement_mail_channels SET reserved_until=NOW()-interval '1 second'")
	step()
	require.Equal(t, 1, job().Uncertain)
	due()
	s.email = testAnnouncementMailer(db, 0).email
	// The only SMTP channel is broken. The job should wait instead of
	// burning attempts for the rest of the recipient list.
	step()
	due()
	step()
	require.Equal(t, 0, job().Failed)
	require.Equal(t, "running", job().Status)
	require.NotNil(t, job().ChannelWaitUntil)
	require.Equal(t, "mail_config", job().LastError)
	pending, _, err := s.MailRecipients(ctx, id, "pending", 1, 5)
	require.NoError(t, err)
	require.Len(t, pending, 1)
	require.Equal(t, 1, pending[0].Attempts)
	require.Equal(t, "config", pending[0].Stage)
	s = testAnnouncementMailer(db, port)
	s.encryptor = reversibleEncryptor{}
	cfg := MailChannelConfig{Enabled: true, Name: "backup", Host: "127.0.0.1", Port: port, Username: "backup", From: "backup@example.org"}
	channelID, err := s.SaveChannel(ctx, cfg, "hidden-password")
	require.NoError(t, err)
	require.Greater(t, channelID, int64(1))
	channels, err := s.Channels(ctx)
	require.NoError(t, err)
	require.Len(t, channels, 2)
	raw, err := json.Marshal(channels)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "hidden-password")
	changed := channels[1].MailChannelConfig
	changed.Host = "different.example.org"
	_, err = s.SaveChannel(ctx, changed, "")
	require.ErrorIs(t, err, errMailChannelChanged)
	step()
	require.True(t, srv.sawCommand("MAIL FROM:<BACKUP@EXAMPLE.ORG>"))
	sent, _, err := s.MailRecipients(ctx, id, "sent", 1, 5)
	require.NoError(t, err)
	require.Len(t, sent, 2)
	require.Equal(t, "backup", sent[1].Channel)
	require.Equal(t, 2, job().Sent)
	require.Equal(t, 1, job().Uncertain)
	require.Equal(t, int64(2), srv.conns.Load())
	require.NoError(t, s.Control(ctx, id, "retry_uncertain"))
	exec("UPDATE users SET email='changed@example.org' WHERE id=2")
	due()
	step()
	require.Equal(t, 1, job().Skipped)
	require.Equal(t, "completed", job().Status)
	require.Equal(t, int64(2), srv.conns.Load())

	// Two separate loopback SMTP servers. Connection tests must never issue
	// MAIL FROM. The queue rotates senders and honors their minimum interval.
	other, otherPort := startFakeSMTPServer(t, false, false)
	cfg = channels[1].MailChannelConfig
	cfg.Port, cfg.MinInterval = otherPort, 90
	_, err = s.SaveChannel(ctx, cfg, "new-password")
	require.NoError(t, err)
	diagnostic, err := s.TestChannel(ctx, channelID)
	require.NoError(t, err)
	require.Empty(t, diagnostic)
	require.False(t, other.sawCommand("MAIL FROM:"))
	exec("UPDATE announcement_mail_channels SET cooldown_until=NULL,last_used=NULL,min_interval=90")
	id = create()
	step()
	due()
	step()
	require.Equal(t, int64(3), srv.conns.Load())
	require.True(t, srv.sawCommand("MAIL FROM:<ADMIN@EXAMPLE.ORG>"))
	require.True(t, other.sawCommand("MAIL FROM:<BACKUP@EXAMPLE.ORG>"))
	require.True(t, other.sawCommand("RCPT TO:<CHANGED@EXAMPLE.ORG>"))
	require.Equal(t, 2, job().Sent)
	due()
	step()
	require.NotNil(t, job().ChannelWaitUntil)
	pending, _, err = s.MailRecipients(ctx, id, "pending", 1, 5)
	require.NoError(t, err)
	require.Len(t, pending, 1)
	require.Zero(t, pending[0].Attempts)
	exec("UPDATE announcement_mail_channels SET min_interval=0")
	s.wakeChannelJobs(ctx)
	step()
	require.Equal(t, 3, job().Sent)

	// Repeated ambiguous RCPT errors must stop before burning through the list.
	exec("INSERT INTO users(id,email,balance) VALUES(9,'d@example.org',0)")
	id = create()
	for range 3 {
		due()
		attempt, err := s.claim(ctx)
		require.NoError(t, err)
		require.NotNil(t, attempt)
		attempt.outcome = classifySMTP(&smtpStepError{"rcpt", &textproto.Error{Code: 550, Msg: "Rejected"}})
		require.Equal(t, "mail_rcpt_unknown", attempt.outcome.Reason)
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		require.NoError(t, attempt.finish(ctx, tx, "failed", attempt.outcome.Reason))
		require.NoError(t, tx.Commit())
	}
	require.Equal(t, "paused", job().Status)
	require.Equal(t, "mail_repeated", job().LastError)
	require.Equal(t, 550, job().LastCode)
	require.Equal(t, 3, job().Failed)
	require.NoError(t, s.Control(ctx, id, "resume"))
	due()
	step()
	require.Equal(t, 1, job().Sent)
	require.Equal(t, "completed", job().Status)
	require.NoError(t, s.Control(ctx, id, "retry"))
	for range 3 {
		due()
		step()
	}
	require.Equal(t, 4, job().Sent)
	require.Equal(t, 0, job().Failed)

	// Reload the same database and key. A broken secret should be visible
	// before another job is created and must never trigger a connection.
	restarted := testAnnouncementMailer(db, port)
	restarted.encryptor = reversibleEncryptor{}
	channels, err = restarted.Channels(ctx)
	require.NoError(t, err)
	require.True(t, channels[1].Configured)
	exec("UPDATE announcement_mail_channels SET password_cipher='unreadable' WHERE id=$1", channelID)
	channels, err = restarted.Channels(ctx)
	require.NoError(t, err)
	require.False(t, channels[1].Configured)
	require.Equal(t, "mail_config", channels[1].Reason)
	before := other.conns.Load()
	diagnostic, err = restarted.TestChannel(ctx, channelID)
	require.NoError(t, err)
	require.Equal(t, "mail_config", diagnostic.Reason)
	require.Equal(t, before, other.conns.Load())
}

func applyMailPacingMigration(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, file := range []string{"253_announcement_mail_pacing", "255_coupon_mail_pacing", "259_bulk_smtp_channels"} {
		migration, err := os.ReadFile("../../migrations/" + file + ".sql")
		require.NoError(t, err)
		_, err = db.Exec(strings.ReplaceAll(string(migration), "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE"))
		require.NoError(t, err)
	}
}
