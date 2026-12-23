package service

import (
	"errors"
	"net/textproto"
	"strings"
	"time"
)

// Preserve the SMTP command separately from the provider reply. Raw responses
// can contain addresses, server names or other data and must not reach job logs.
type smtpStepError struct {
	stage string
	err   error
}

func (e *smtpStepError) Error() string { return e.err.Error() }
func (e *smtpStepError) Unwrap() error { return e.err }

type SMTPDiagnostic struct {
	Reason string `json:"reason,omitempty"`
	Stage  string `json:"stage,omitempty"`
	Code   int    `json:"code,omitempty"`
}

type smtpOutcome struct {
	SMTPDiagnostic
	cooldown  time.Duration
	uncertain bool
	permanent bool
	pause     bool
}

func classifySMTP(err error) smtpOutcome {
	var result smtpOutcome
	if err == nil {
		return result
	}
	var step *smtpStepError
	if errors.As(err, &step) {
		result.Stage = step.stage
	}
	var reply *textproto.Error
	var msg string
	if errors.As(err, &reply) {
		result.Code = reply.Code
		msg = strings.ToLower(reply.Msg)
	} else if errors.Is(err, errSMTPDataClose) {
		result.Stage = "ack"
		result.Reason = "unconfirmed"
		result.uncertain = true
		return result
	}
	result.permanent = result.Code >= 500
	switch {
	case result.Stage == "config" || result.Stage == "message":
		result.Reason = "mail_config"
		result.cooldown = 10 * time.Minute
	case result.Stage == "rcpt" && (strings.HasPrefix(msg, "5.1.") || strings.HasPrefix(msg, "5.2.") || strings.Contains(msg, "user unknown") || strings.Contains(msg, "no such user") || strings.Contains(msg, "mailbox full")):
		result.Reason = "mail_recipient"
	case result.Code == 421 || strings.Contains(msg, "rate limit") || strings.Contains(msg, "too many emails") || strings.Contains(msg, "too many messages") || strings.Contains(msg, "sending limit") || strings.Contains(msg, "daily limit") || strings.Contains(msg, "too frequently") || strings.Contains(msg, "频率") || strings.Contains(msg, "发送上限"):
		result.Reason = "mail_limit"
		result.cooldown = 15 * time.Minute
	case result.Code == 535 || result.Code == 530 || result.Stage == "auth" && result.permanent:
		result.Reason = "mail_auth"
		result.cooldown = 30 * time.Minute
	case result.Stage == "mail" && result.permanent:
		result.Reason = "mail_sender"
		result.cooldown = 30 * time.Minute
	case result.Stage == "rcpt" && !strings.HasPrefix(msg, "5.7.") && !strings.HasPrefix(msg, "4.7.") && result.Code != 0:
		result.Reason = "mail_recipient"
		if result.permanent {
			result.Reason = "mail_rcpt_unknown"
		}
	case result.permanent && (result.Stage == "ack" || result.Stage == "data" || result.Stage == "rcpt"):
		// The message or domain may have been rejected by a policy. Stop this
		// campaign for review instead of resubmitting it via other senders.
		result.Reason = "mail_policy"
		result.pause = true
	default:
		result.Reason = "mail_server"
		if result.Code == 0 {
			result.Reason = "mail_network"
		}
		result.cooldown = 5 * time.Minute
	}
	return result
}
