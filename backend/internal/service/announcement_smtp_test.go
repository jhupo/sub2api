//go:build unit

package service

import (
	"encoding/json"
	"errors"
	"net/textproto"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBulkMailSMTPDiagnosis(t *testing.T) {
	for _, tc := range []struct {
		stage           string
		code            int
		message, reason string
		wait, pause     bool
	}{
		{"auth", 535, "Login denied", "mail_auth", true, false},
		{"connect", 421, "Service unavailable", "mail_limit", true, false},
		{"rcpt", 550, "5.1.1 no such user", "mail_recipient", false, false},
		{"rcpt", 450, "4.2.0 user busy", "mail_recipient", false, false},
		{"rcpt", 550, "5.7.1 sender policy", "mail_policy", false, true},
		{"mail", 553, "unauthorized sender", "mail_sender", true, false},
		{"ack", 554, "5.7.1 content blocked", "mail_policy", false, true},
		{"ack", 550, "daily limit exceeded", "mail_limit", true, false},
		{"data", 451, "temporarily unavailable", "mail_server", true, false},
	} {
		err := &smtpStepError{tc.stage, &textproto.Error{Code: tc.code, Msg: tc.message + " private@example.org"}}
		o := classifySMTP(err)
		require.Equal(t, tc.reason, o.Reason)
		require.Equal(t, tc.wait, o.cooldown > 0)
		require.Equal(t, tc.pause, o.pause)
		require.Equal(t, tc.code, o.Code)
		require.Equal(t, tc.stage, o.Stage)
		raw, e := json.Marshal(o.SMTPDiagnostic)
		require.NoError(t, e)
		require.NotContains(t, string(raw), "private@")
	}
	require.True(t, classifySMTP(&smtpStepError{"ack", errSMTPDataClose}).uncertain)
	require.Equal(t, "mail_network", classifySMTP(&smtpStepError{"connect", errors.New("timeout")}).Reason)
}
