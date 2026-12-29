package notifier

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewEmailSender_Priority(t *testing.T) {
	t.Run("SMTP takes precedence over Resend", func(t *testing.T) {
		sender := NewEmailSender(EmailConfig{
			SMTPHost:     "smtp.example.com",
			SMTPPort:     "587",
			ResendAPIKey: "re_test",
			FromAddress:  "ops@example.com",
		}, zerolog.Nop())
		_, ok := sender.(*SMTPEmailSender)
		assert.True(t, ok)
	})

	t.Run("Resend used when SMTP unset", func(t *testing.T) {
		sender := NewEmailSender(EmailConfig{
			ResendAPIKey: "re_test",
			FromAddress:  "ops@example.com",
		}, zerolog.Nop())
		_, ok := sender.(*ResendEmailSender)
		assert.True(t, ok)
	})

	t.Run("Noop fallback when neither configured", func(t *testing.T) {
		sender := NewEmailSender(EmailConfig{}, zerolog.Nop())
		_, ok := sender.(*NoopEmailSender)
		assert.True(t, ok)
		assert.NoError(t, sender.SendEmail(context.Background(), "user@example.com", "Reset", "<p>hi</p>"))
	})
}

func TestSMTPEmailSender_RejectsCRLFInjection(t *testing.T) {
	sender := NewSMTPEmailSender("127.0.0.1", "2525", "", "", "from@example.com")

	err := sender.SendEmail(context.Background(), "victim@example.com\r\nBcc: evil@example.com", "Subject", "<p>hi</p>")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "CRLF")

	err = sender.SendEmail(context.Background(), "victim@example.com", "Subject\nX-Injected: 1", "<p>hi</p>")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "CRLF")
}

func TestResendEmailSender_SendEmail(t *testing.T) {
	var received resendEmailPayload
	var authHeader string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&received))
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	sender := NewResendEmailSender("re_secret_123", "noreply@sentinelix.id")
	sender.endpoint = srv.URL

	err := sender.SendEmail(context.Background(), "dev@example.com", "Reset Password", "<p>Link</p>")
	require.NoError(t, err)
	assert.Equal(t, "Bearer re_secret_123", authHeader)
	assert.Equal(t, "noreply@sentinelix.id", received.From)
	assert.Equal(t, []string{"dev@example.com"}, received.To)
	assert.Equal(t, "Reset Password", received.Subject)
	assert.Equal(t, "<p>Link</p>", received.Html)
}
