package notifier

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/smtp"
	"strings"
	"time"

	"github.com/rs/zerolog"
)

// EmailSender sends transactional HTML emails (password reset, alerts, etc.).
type EmailSender interface {
	SendEmail(ctx context.Context, to, subject, htmlBody string) error
}

// EmailConfig configures the pluggable email driver priority:
// SMTP (when SMTPHost is set) -> Resend (when ResendAPIKey is set) -> Noop.
type EmailConfig struct {
	SMTPHost     string
	SMTPPort     string
	SMTPUser     string
	SMTPPass     string
	ResendAPIKey string
	FromAddress  string
}

// NewEmailSender selects an active EmailSender in priority order:
// Custom SMTP -> Resend -> NoopEmailSender. It never crashes the caller when
// email credentials are omitted.
func NewEmailSender(cfg EmailConfig, logger zerolog.Logger) EmailSender {
	from := strings.TrimSpace(cfg.FromAddress)
	if from == "" {
		from = "noreply@sentinelix.local"
	}

	if host := strings.TrimSpace(cfg.SMTPHost); host != "" {
		port := strings.TrimSpace(cfg.SMTPPort)
		if port == "" {
			port = "587"
		}
		logger.Info().Str("driver", "smtp").Str("smtp_host", host).Str("smtp_port", port).Msg("email sender initialized")
		return NewSMTPEmailSender(host, port, cfg.SMTPUser, cfg.SMTPPass, from)
	}

	if apiKey := strings.TrimSpace(cfg.ResendAPIKey); apiKey != "" {
		logger.Info().Str("driver", "resend").Msg("email sender initialized")
		return NewResendEmailSender(apiKey, from)
	}

	logger.Warn().Str("driver", "noop").Msg("no SMTP_HOST or RESEND_API_KEY configured; email delivery will be skipped")
	return NewNoopEmailSender(logger)
}

func sanitizeHeaderValue(v string) (string, error) {
	if strings.ContainsAny(v, "\r\n") {
		return "", errors.New("email header contains invalid CRLF characters")
	}
	return strings.TrimSpace(v), nil
}

// SMTPEmailSender delivers HTML emails over SMTP with STARTTLS (default) or
// implicit TLS when port is 465.
type SMTPEmailSender struct {
	host    string
	port    string
	user    string
	pass    string
	from    string
	timeout time.Duration
}

func NewSMTPEmailSender(host, port, user, pass, from string) *SMTPEmailSender {
	return &SMTPEmailSender{
		host:    host,
		port:    port,
		user:    user,
		pass:    pass,
		from:    from,
		timeout: 10 * time.Second,
	}
}

func (s *SMTPEmailSender) SendEmail(ctx context.Context, to, subject, htmlBody string) error {
	cleanFrom, err := sanitizeHeaderValue(s.from)
	if err != nil {
		return fmt.Errorf("smtp from: %w", err)
	}
	cleanTo, err := sanitizeHeaderValue(to)
	if err != nil {
		return fmt.Errorf("smtp to: %w", err)
	}
	cleanSubject, err := sanitizeHeaderValue(subject)
	if err != nil {
		return fmt.Errorf("smtp subject: %w", err)
	}

	addr := net.JoinHostPort(s.host, s.port)
	dialer := &net.Dialer{Timeout: s.timeout}
	tlsCfg := &tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}

	var conn net.Conn
	if s.port == "465" {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: tlsCfg}
		conn, err = tlsDialer.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("smtp dial: %w", err)
	}

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(s.timeout))
	}

	client, err := smtp.NewClient(conn, s.host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp client: %w", err)
	}
	defer func() { _ = client.Close() }()

	if s.port != "465" {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsCfg); err != nil {
				return fmt.Errorf("smtp starttls: %w", err)
			}
		}
	}

	if s.user != "" || s.pass != "" {
		auth := smtp.PlainAuth("", s.user, s.pass, s.host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}

	if err := client.Mail(cleanFrom); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	if err := client.Rcpt(cleanTo); err != nil {
		return fmt.Errorf("smtp rcpt to: %w", err)
	}

	wc, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}

	msg := strings.Join([]string{
		"From: " + cleanFrom,
		"To: " + cleanTo,
		"Subject: " + cleanSubject,
		"MIME-Version: 1.0",
		"Content-Type: text/html; charset=\"UTF-8\"",
		"",
		htmlBody,
	}, "\r\n")

	if _, err := wc.Write([]byte(msg)); err != nil {
		_ = wc.Close()
		return fmt.Errorf("smtp write: %w", err)
	}
	if err := wc.Close(); err != nil {
		return fmt.Errorf("smtp close data: %w", err)
	}

	return client.Quit()
}

// ResendEmailSender sends HTML emails via the Resend REST API.
type ResendEmailSender struct {
	apiKey     string
	from       string
	endpoint   string
	httpClient *http.Client
}

func NewResendEmailSender(apiKey, from string) *ResendEmailSender {
	return &ResendEmailSender{
		apiKey:     apiKey,
		from:       from,
		endpoint:   "https://api.resend.com/emails",
		httpClient: &http.Client{Timeout: 10 * time.Second},
	}
}

func (s *ResendEmailSender) SendEmail(ctx context.Context, to, subject, htmlBody string) error {
	body := resendEmailPayload{
		From:    s.from,
		To:      []string{to},
		Subject: subject,
		Html:    htmlBody,
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("resend API returned status %d", resp.StatusCode)
	}
	return nil
}

// NoopEmailSender skips delivery with a structured warning when no email
// backend is configured.
type NoopEmailSender struct {
	logger zerolog.Logger
}

func NewNoopEmailSender(logger zerolog.Logger) *NoopEmailSender {
	return &NoopEmailSender{logger: logger}
}

func (s *NoopEmailSender) SendEmail(_ context.Context, to, subject, _ string) error {
	s.logger.Warn().
		Str("to", to).
		Str("subject", subject).
		Msg("email delivery skipped: email driver not configured")
	return nil
}
