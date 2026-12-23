package service

import (
	"bytes"
	"context"
	"html"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/yuin/goldmark"
	gmhtml "github.com/yuin/goldmark/renderer/html"
)

var (
	errMailContent  = infraerrors.BadRequest("MAIL_CONTENT", "Enter a subject, Markdown body and valid HTTP(S) addresses for any URL variables.")
	errMailAudience = infraerrors.BadRequest("MAIL_AUDIENCE", "Invalid recipient selection.")
	errMailSchedule = infraerrors.BadRequest("MAIL_SCHEDULE", "Select a future time within the active announcement period.")
	errMailChanged  = infraerrors.Conflict("MAIL_CHANGED", "Recipients or message changed. Review again before sending.")
	errMailAction   = infraerrors.Conflict("MAIL_ACTION", "This action is not available for this job.")
	mailMarkdown    = goldmark.New(goldmark.WithRendererOptions(gmhtml.WithHardWraps()))
)

type AnnouncementMailContent struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
	NewURL  string `json:"new_url"`
	APIURL  string `json:"api_url"`
}

type AnnouncementMailPreview struct {
	Subject string `json:"subject"`
	HTML    string `json:"html"`
}

func mailAddress(raw string) string {
	raw = strings.TrimSpace(raw)
	a, err := parseSMTPAddress(raw, "recipient")
	if err != nil || a.Address != raw || isReservedEmail(raw) || len(raw) > 254 {
		return ""
	}
	_, domain, _ := strings.Cut(raw, "@")
	if !strings.Contains(domain, ".") || strings.HasSuffix(strings.ToLower(domain), ".invalid") {
		return ""
	}
	return raw
}

func (m AnnouncementMailContent) subjectFor(site, username string) string {
	return strings.NewReplacer("{{username}}", sanitizeEmailHeader(username), "{{site_name}}", sanitizeEmailHeader(site),
		"{{new_url}}", m.NewURL, "{{api_url}}", m.APIURL).Replace(m.Subject)
}

func (m AnnouncementMailContent) render(site, username string) (AnnouncementMailPreview, error) {
	var out AnnouncementMailPreview
	if strings.TrimSpace(m.Subject) == "" || strings.ContainsAny(m.Subject, "\r\n") || utf8.RuneCountInString(m.Subject) > 200 || strings.TrimSpace(m.Body) == "" || len(m.Body) > 65536 {
		return out, errMailContent
	}
	for variable, value := range map[string]string{"{{new_url}}": m.NewURL, "{{api_url}}": m.APIURL} {
		if value == "" && !strings.Contains(m.Subject+m.Body, variable) {
			continue
		}
		u, err := url.Parse(value)
		if err != nil || len(value) > 2048 || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(value, "\r\n\t <>(){}\\\"") {
			return out, errMailContent
		}
	}
	site = sanitizeEmailHeader(site)
	username = sanitizeEmailHeader(username)
	urls := strings.NewReplacer("{{new_url}}", m.NewURL, "{{api_url}}", m.APIURL)
	out.Subject = m.subjectFor(site, username)
	// Goldmark strips unsafe links and raw HTML. Replace names only after Markdown
	// parsing, so a user-controlled display name cannot introduce links or markup.
	var content bytes.Buffer
	if err := mailMarkdown.Convert([]byte(urls.Replace(m.Body)), &content); err != nil {
		return out, err
	}
	escapedSite := html.EscapeString(site)
	body := strings.NewReplacer("{{username}}", html.EscapeString(username), "{{site_name}}", escapedSite).Replace(content.String())
	out.HTML = `<div style="max-width:600px;margin:0 auto;padding:22px;font:15px/1.75 -apple-system,BlinkMacSystemFont,Arial,sans-serif;color:#253047;overflow-wrap:anywhere;background:white"><div style="color:#2563eb;font-size:17px;font-weight:700;border-bottom:1px solid #e2e8f0;padding-bottom:14px">` + escapedSite + `</div>` + body + `</div>`
	return out, nil
}

func (s *AnnouncementMailService) Preview(ctx context.Context, m AnnouncementMailContent) (AnnouncementMailPreview, error) {
	return m.render(s.settings.GetSiteName(ctx), "Alex")
}

func (s *AnnouncementMailService) Test(ctx context.Context, m AnnouncementMailContent, address string) error {
	to := mailAddress(address)
	if to == "" {
		return errMailAudience
	}
	preview, err := s.Preview(ctx, m)
	if err != nil {
		return err
	}
	channels, err := s.Channels(ctx)
	if err != nil {
		return err
	}
	for _, ch := range channels {
		if ch.Enabled && ch.Configured && (ch.CooldownUntil == nil || !ch.CooldownUntil.After(time.Now())) {
			cfg, err := s.channelSMTP(ctx, ch)
			if err != nil {
				return err
			}
			if err = s.email.SendEmailWithConfig(cfg, to, "[TEST] "+preview.Subject, preview.HTML); err != nil {
				return infraerrors.BadRequest("MAIL_TEST_FAILED", "SMTP test failed: "+classifySMTP(err).Reason)
			}
			return nil
		}
	}
	return ErrEmailNotConfigured
}
