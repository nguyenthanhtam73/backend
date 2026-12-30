package email

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestResendClient_NotConfigured(t *testing.T) {
	c := NewResendClient("", "")
	if c.Configured() {
		t.Fatal("empty client should not be configured")
	}
	_, err := c.Send(context.Background(), Message{To: "a@b.com", Subject: "s", Text: "t"})
	if err != ErrNotConfigured {
		t.Fatalf("err=%v", err)
	}
}

func TestResendClient_SendPostsJSON(t *testing.T) {
	var gotAuth string
	var payload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &payload)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"re_test"}`))
	}))
	defer srv.Close()

	c := NewResendClient("re_test_key", "DaDiary <noreply@dadiary.vn>")
	c.endpoint = srv.URL
	id, err := c.Send(context.Background(), Message{
		To:          "user@example.com",
		Subject:     "Streak da chưa mở… trời đổi, chụp 1 tấm là xong ✨",
		Text:        "body",
		HTML:        "<p>body</p>",
		Unsubscribe: "https://api.example/unsub",
	})
	if err != nil {
		t.Fatal(err)
	}
	if id != "re_test" {
		t.Fatalf("resend id=%q", id)
	}
	if gotAuth != "Bearer re_test_key" {
		t.Fatalf("auth=%q", gotAuth)
	}
	if payload["from"] != "DaDiary <noreply@dadiary.vn>" {
		t.Fatalf("from=%v", payload["from"])
	}
	headers, _ := payload["headers"].(map[string]any)
	if headers["List-Unsubscribe"] != "<https://api.example/unsub>" {
		t.Fatalf("headers=%v", headers)
	}
}

func TestResendClient_ClassifiesHTTPStatus(t *testing.T) {
	cases := []struct {
		status int
		class  FailureClass
	}{
		{http.StatusUnprocessableEntity, FailurePermanent},
		{http.StatusBadRequest, FailurePermanent},
		{http.StatusInternalServerError, FailureTransient},
		{http.StatusTooManyRequests, FailureTransient},
		{http.StatusUnauthorized, FailureTransient},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(`{"name":"validation_error","message":"Invalid to field."}`))
		}))
		c := NewResendClient("re_test_key", "DaDiary <noreply@dadiary.vn>")
		c.endpoint = srv.URL
		c.sleep = func(context.Context, time.Duration) error { return nil }
		_, err := c.Send(context.Background(), Message{
			To:      "danghaiduong@1995",
			Subject: "subject",
			Text:    "body",
		})
		srv.Close()
		if !errors.Is(err, ErrSendFailed) {
			t.Fatalf("status %d err=%v", tc.status, err)
		}
		if Classify(err) != tc.class {
			t.Fatalf("status %d class=%v want %v", tc.status, Classify(err), tc.class)
		}
		if strings.Contains(err.Error(), "danghaiduong@1995") {
			t.Fatalf("error includes mailbox: %v", err)
		}
	}

	fromSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"name":"validation_error","message":"Invalid ` + "`from`" + ` field. The email address needs to follow the email@example.com format."}`))
	}))
	defer fromSrv.Close()
	fromClient := NewResendClient("re_test_key", "DaDiary <noreply@dadiary.vn>")
	fromClient.endpoint = fromSrv.URL
	_, fromErr := fromClient.Send(context.Background(), Message{To: "user@example.com", Subject: "s", Text: "t"})
	if Classify(fromErr) != FailureRejection {
		t.Fatalf("invalid from class=%v err=%v", Classify(fromErr), fromErr)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	endpoint := srv.URL
	srv.Close()
	c := NewResendClient("re_test_key", "DaDiary <noreply@dadiary.vn>")
	c.endpoint = endpoint
	_, err := c.Send(context.Background(), Message{To: "a@b.com", Subject: "s", Text: "t"})
	if Classify(err) != FailureTransient {
		t.Fatalf("transport class=%v err=%v", Classify(err), err)
	}
}

func TestResendClient_RetriesRateLimitOnly(t *testing.T) {
	const rate = `{"name":"rate_limit_exceeded","message":"Too many requests."}`
	cases := []struct {
		name       string
		status     int
		body       string
		retryAfter string
		okAfter    int // attempt that succeeds, 0 for never
		attempts   int
		waits      []time.Duration
	}{
		{"honours retry-after", 429, rate, "3", 2, 2, []time.Duration{3 * time.Second}},
		{"backs off without the header", 429, rate, "", 0, 3, []time.Duration{time.Second, 2 * time.Second}},
		{"backoff floor", 429, rate, "0", 3, 3, []time.Duration{time.Second, 2 * time.Second}},
		{"retry-after too long", 429, rate, "60", 0, 1, nil},
		{"daily quota", 429, `{"name":"daily_quota_exceeded","message":"x"}`, "1", 0, 1, nil},
		{"monthly quota", 429, `{"name":"monthly_quota_exceeded","message":"x"}`, "1", 0, 1, nil},
		{"server error", 500, `{"name":"application_error","message":"x"}`, "1", 0, 1, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var bodies []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				bodies = append(bodies, string(b))
				if len(bodies) == tc.okAfter {
					_, _ = w.Write([]byte(`{"id":"re_ok"}`))
					return
				}
				if tc.retryAfter != "" {
					w.Header().Set("Retry-After", tc.retryAfter)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			c := NewResendClient("re_test_key", "DaDiary <noreply@dadiary.vn>")
			c.endpoint = srv.URL
			var waits []time.Duration
			c.sleep = func(_ context.Context, d time.Duration) error {
				waits = append(waits, d)
				return nil
			}
			id, err := c.Send(context.Background(), Message{To: "a@b.com", Subject: "s", Text: "t"})
			if (tc.okAfter > 0) != (err == nil) || (err == nil && id != "re_ok") {
				t.Fatalf("id %q err %v", id, err)
			}
			if err != nil && StatusOf(err) != tc.status {
				t.Fatalf("status %d", StatusOf(err))
			}
			if len(bodies) != tc.attempts || !slices.Equal(waits, tc.waits) {
				t.Fatalf("attempts %d waits %v", len(bodies), waits)
			}
			for _, b := range bodies {
				if b != bodies[0] || b == "" {
					t.Fatalf("retry changed the body: %q", b)
				}
			}
		})
	}
}

func TestSleepContextGivesUpBeforeDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	if err := sleepContext(ctx, 5*time.Second); err == nil || time.Since(start) > 500*time.Millisecond {
		t.Fatalf("err %v after %v", err, time.Since(start))
	}
}

func TestResendQuotaHeadersLoggedHourly(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() {
		slog.SetDefault(previous)
		quotaLoggedAt = time.Time{}
	})
	quotaLoggedAt = time.Time{}
	now := time.Now()

	free := http.Header{}
	free.Set("x-resend-daily-quota", "57")
	free.Set("x-resend-monthly-quota", "900")
	logQuotaHeaders(free, now)
	logQuotaHeaders(free, now.Add(59*time.Minute))
	if got := strings.Count(logs.String(), "resend quota headers"); got != 1 {
		t.Fatalf("logged %d times within an hour", got)
	}
	if !strings.Contains(logs.String(), "daily_present=true daily_used=57 monthly_used=900") {
		t.Fatalf("log: %s", logs.String())
	}
	logs.Reset()
	logQuotaHeaders(http.Header{}, now.Add(time.Hour))
	if !strings.Contains(logs.String(), "daily_present=false") {
		t.Fatalf("log: %s", logs.String())
	}
}
