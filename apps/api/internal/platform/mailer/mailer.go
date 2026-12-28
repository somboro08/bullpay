// Package mailer sends transactional e-mails through an HTTPS API (hosts often
// block SMTP).
package mailer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// MailerSend and Resend endpoints.
const (
	MailerSendURL = "https://api.mailersend.com/v1/email"
	ResendURL     = "https://api.resend.com/emails"
)

// Client sends plain-text e-mails with MailerSend or Resend.
type Client struct {
	URL, Key, From, FromName string
	Resend                   bool
}

// New prefers MailerSend when both keys are set.
func New(mailerSendKey, resendKey, from, fromName string) Client {
	if mailerSendKey != "" {
		return Client{URL: MailerSendURL, Key: mailerSendKey, From: from, FromName: fromName}
	}
	return Client{URL: ResendURL, Key: resendKey, From: from, FromName: fromName, Resend: true}
}

// Send delivers one message.
func (c Client) Send(ctx context.Context, to, subject, text string) error {
	var body any = map[string]any{
		"from": map[string]string{"email": c.From, "name": c.FromName},
		"to":   []map[string]string{{"email": to}}, "subject": subject, "text": text,
	}
	if c.Resend {
		body = map[string]any{"from": c.FromName + " <" + c.From + ">", "to": []string{to}, "subject": subject, "text": text}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Key)
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= 300 {
		// The provider explains refusals (unverified domain, quota): keep it for the logs.
		reason, _ := io.ReadAll(io.LimitReader(res.Body, 500))
		return fmt.Errorf("mail provider returned %d: %s", res.StatusCode, reason)
	}
	return nil
}
