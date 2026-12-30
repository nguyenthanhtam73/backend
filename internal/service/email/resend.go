// Package email sends transactional mail via Resend (or no-ops when unconfigured).
package email

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	// ErrNotConfigured means the ESP key or From address is missing.
	ErrNotConfigured = errors.New("email sender not configured")
	// ErrSendFailed means Resend rejected or failed the delivery.
	ErrSendFailed = errors.New("email send failed")
)

const resendAPIURL = "https://api.resend.com/emails"

// Message is one outbound email.
type Message struct {
	To          string
	Subject     string
	Text        string
	HTML        string
	Headers     map[string]string
	Tags        []string
	Unsubscribe string // List-Unsubscribe URL
	// Quiet keeps the recipient address out of logs.
	Quiet bool
}

// Sender delivers a single transactional email.
// Send returns Resend's email id on success (empty when the ESP omits it).
type Sender interface {
	Configured() bool
	Send(ctx context.Context, msg Message) (providerID string, err error)
}

// ResendClient POSTs to api.resend.com. Safe to construct with empty credentials
// — Send then returns ErrNotConfigured (API can boot without an ESP).
type ResendClient struct {
	apiKey     string
	from       string
	endpoint   string
	httpClient *http.Client
	// sleep waits between rate-limit retries; tests replace it.
	sleep func(context.Context, time.Duration) error
}

// NewResendClient builds a client. Empty apiKey/from → Configured() false.
func NewResendClient(apiKey, from string) *ResendClient {
	return &ResendClient{
		apiKey:   strings.TrimSpace(apiKey),
		from:     strings.TrimSpace(from),
		endpoint: resendAPIURL,
		httpClient: &http.Client{
			Timeout: 20 * time.Second,
		},
	}
}

// Configured reports whether both API key and From are set.
func (c *ResendClient) Configured() bool {
	return c != nil && c.apiKey != "" && c.from != ""
}

type resendRequest struct {
	From    string            `json:"from"`
	To      []string          `json:"to"`
	Subject string            `json:"subject"`
	Text    string            `json:"text,omitempty"`
	HTML    string            `json:"html,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// Send delivers one message. No-ops with ErrNotConfigured when ESP is missing.
// It does not read users.reminder_enabled. Reminder jobs call
// reminder.ExcludeMuted on their candidate queries. Password reset, verify,
// and account mail stay on this path.
func (c *ResendClient) Send(ctx context.Context, msg Message) (string, error) {
	if !c.Configured() {
		slog.Info("email: skipped — ESP not configured (set RESEND_API_KEY and EMAIL_FROM)")
		return "", ErrNotConfigured
	}
	to := strings.TrimSpace(msg.To)
	if to == "" {
		return "", fmt.Errorf("%w: missing to", ErrSendFailed)
	}
	if strings.TrimSpace(msg.Subject) == "" || strings.TrimSpace(msg.Text) == "" {
		return "", fmt.Errorf("%w: subject and text required", ErrSendFailed)
	}

	headers := map[string]string{}
	for k, v := range msg.Headers {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			headers[k] = v
		}
	}
	if u := strings.TrimSpace(msg.Unsubscribe); u != "" {
		headers["List-Unsubscribe"] = "<" + u + ">"
		headers["List-Unsubscribe-Post"] = "List-Unsubscribe=One-Click"
	}

	body := resendRequest{
		From:    c.from,
		To:      []string{to},
		Subject: msg.Subject,
		Text:    msg.Text,
		HTML:    msg.HTML,
	}
	if len(headers) > 0 {
		body.Headers = headers
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("marshal resend body: %w", err)
	}

	resp, respBody, err := c.post(ctx, raw)
	if err != nil {
		if msg.Quiet {
			slog.Error("email: resend transport failed", "err", err)
		} else {
			slog.Error("email: resend transport failed", "to", maskEmail(to), "err", err)
		}
		return "", &Failure{cause: err}
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var parsed struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(respBody, &parsed)
		id := strings.TrimSpace(parsed.ID)
		if msg.Quiet {
			slog.Info("email: sent", "status", resp.StatusCode, "resend_email_id", id)
		} else {
			slog.Info("email: sent",
				"to", maskEmail(to),
				"subject", msg.Subject,
				"status", resp.StatusCode,
				"resend_email_id", id,
			)
		}
		return id, nil
	}
	if msg.Quiet {
		name, _ := parseResendBody(string(respBody))
		slog.Error("email: resend rejected", "status", resp.StatusCode, "resend_error", name)
	} else {
		slog.Error("email: resend rejected",
			"to", maskEmail(to),
			"status", resp.StatusCode,
			"body", string(respBody),
		)
	}
	return "", &Failure{Status: resp.StatusCode, Body: string(respBody)}
}

// post sends one email, retrying while Resend says the request rate is too
// high. The returned response body has already been read and closed.
func (c *ResendClient) post(ctx context.Context, raw []byte) (*http.Response, []byte, error) {
	endpoint := c.endpoint
	if endpoint == "" {
		endpoint = resendAPIURL
	}
	sleep := c.sleep
	if sleep == nil {
		sleep = sleepContext
	}
	for attempt := 1; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
		req.Header.Set("Content-Type", "application/json")

		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, nil, err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		_ = resp.Body.Close()
		logQuotaHeaders(resp.Header, time.Now())

		wait, retry := rateLimitWait(resp, body, attempt)
		if !retry {
			return resp, body, nil
		}
		slog.Warn("email: resend rate limited, retrying", "attempt", attempt, "wait", wait.String())
		if sleep(ctx, wait) != nil {
			return resp, body, nil
		}
	}
}

const (
	sendAttempts = 3
	// maxRetryWait is the longest Retry-After worth holding a send for.
	maxRetryWait = 10 * time.Second
)

// rateLimitWait says whether this response is worth sending again, and after how
// long. Only a request-rate 429 is: a daily or monthly quota error (also 429)
// will not clear for hours.
func rateLimitWait(resp *http.Response, body []byte, attempt int) (time.Duration, bool) {
	if resp.StatusCode != http.StatusTooManyRequests || attempt >= sendAttempts {
		return 0, false
	}
	if name, _ := parseResendBody(string(body)); strings.Contains(strings.ToLower(name), "quota") {
		return 0, false
	}
	wait := time.Duration(1<<(attempt-1)) * time.Second
	if seconds, err := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After"))); err == nil {
		wait = max(wait, time.Duration(seconds)*time.Second)
	}
	return wait, wait <= maxRetryWait
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= d {
		return context.DeadlineExceeded
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

const quotaLogEvery = time.Hour

// quotaLoggedAt is shared by every client in the process.
var (
	quotaLogMu    sync.Mutex
	quotaLoggedAt time.Time
)

// logQuotaHeaders records, at most hourly, how much quota Resend says is used.
// Resend sends x-resend-daily-quota only to Free plan accounts, so its presence
// tells the plan apart.
func logQuotaHeaders(h http.Header, now time.Time) {
	quotaLogMu.Lock()
	defer quotaLogMu.Unlock()
	if now.Sub(quotaLoggedAt) < quotaLogEvery {
		return
	}
	quotaLoggedAt = now
	daily := h.Get("x-resend-daily-quota")
	slog.Info("email: resend quota headers",
		"daily_present", daily != "",
		"daily_used", daily,
		"monthly_used", h.Get("x-resend-monthly-quota"),
	)
}

func maskEmail(addr string) string {
	at := strings.Index(addr, "@")
	if at <= 1 {
		return "***"
	}
	return addr[:1] + "***" + addr[at:]
}
