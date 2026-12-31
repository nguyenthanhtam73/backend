package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/middleware"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/service/email"
	"github.com/dadiary/backend/internal/token"
	authuc "github.com/dadiary/backend/internal/usecase/auth"
)

type codeMailer struct {
	mu   sync.Mutex
	off  bool
	err  error
	sent []email.Message
}

func (m *codeMailer) Configured() bool { return !m.off }

func (m *codeMailer) Send(_ context.Context, msg email.Message) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, msg)
	return "id", m.err
}

func (m *codeMailer) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sent)
}

var sentCodePattern = regexp.MustCompile(`(?m)^\d{6}$`)

func (m *codeMailer) lastCode(t *testing.T) string {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.sent) == 0 {
		t.Fatal("no email sent")
	}
	code := sentCodePattern.FindString(m.sent[len(m.sent)-1].Text)
	if code == "" {
		t.Fatal("email has no code line")
	}
	return code
}

type codeApp struct {
	t      *testing.T
	app    *fiber.App
	db     *gorm.DB
	codes  *authuc.EmailCodes
	mailer *codeMailer
	cfg    *config.Config
	mu     sync.Mutex
	skew   time.Duration
}

func newCodeApp(t *testing.T, dailyCap int) *codeApp {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:codes_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&domain.User{}, &domain.RefreshSession{}, &domain.AuthEmailCode{}, &domain.AuthEmailLimitHit{}); err != nil {
		t.Fatal(err)
	}
	a := &codeApp{
		t:      t,
		db:     db,
		mailer: &codeMailer{},
		cfg: &config.Config{
			AdminEmails:      []string{"admin@example.com"},
			SkinReviewEmails: []string{"reviewer@example.com"},
		},
	}
	a.mount(dailyCap)
	return a
}

// mount builds a fresh process over the same database.
func (a *codeApp) mount(dailyCap int) {
	a.t.Helper()
	tok, err := token.NewService(config.JWTConfig{
		Secret:        handlerAuthSecret,
		AccessTTL:     24 * time.Hour,
		RefreshTTL:    7 * 24 * time.Hour,
		AppRefreshTTL: 90 * 24 * time.Hour,
	})
	if err != nil {
		a.t.Fatal(err)
	}
	uc := authuc.NewUsecase(repository.NewAuthRepository(a.db), tok)
	uc.AttachSessions(repository.NewRefreshSessionRepository(a.db))
	a.codes = authuc.NewEmailCodes(uc, repository.NewAuthEmailCodeRepository(a.db), a.mailer,
		a.cfg.CanSkinReviewEmail, handlerAuthSecret, dailyCap)
	a.codes.SetClockForTest(func() time.Time {
		a.mu.Lock()
		defer a.mu.Unlock()
		return time.Now().Add(a.skew)
	})
	a.codes.SetSleeperForTest(func(context.Context, time.Duration) error { return nil })
	h := NewAuthHandler(uc, a.cfg)
	h.AttachEmailCodes(a.codes)
	a.app = fiber.New()
	h.RegisterRoutes(a.app, middleware.RequireAccessJWT(tok, repository.NewUserRepository(a.db).GetByID))
}

func (a *codeApp) advance(d time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.skew += d
}

func (a *codeApp) post(path, ip string, body map[string]string) (int, *http.Response, map[string]any) {
	a.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		a.t.Fatal(err)
	}
	status, res, payload := doJSONRes(a.t, a.app, http.MethodPost, path, string(raw), "", map[string]string{"X-Real-IP": ip})
	a.codes.Wait()
	return status, res, payload
}

const testIP = "203.0.113.7"

// register creates an account old enough that the new-account limits do not apply.
func (a *codeApp) register(addr, password string) (access, refresh string) {
	a.t.Helper()
	access, refresh = a.registerNew(addr, password)
	a.setUser(addr, "created_at", time.Now().UTC().Add(-48*time.Hour))
	return access, refresh
}

func (a *codeApp) registerNew(addr, password string) (access, refresh string) {
	a.t.Helper()
	status, _, payload := a.post("/auth/register", testIP, map[string]string{"email": addr, "password": password})
	if status != http.StatusCreated {
		a.t.Fatalf("register %d %+v", status, payload)
	}
	return tokensFrom(a.t, payload)
}

func (a *codeApp) setUser(addr, column string, value any) {
	a.t.Helper()
	if err := a.db.Model(&domain.User{}).Where("email = ?", addr).UpdateColumn(column, value).Error; err != nil {
		a.t.Fatal(err)
	}
}

// accepted requests a code and reports how many emails it caused. The response
// must be the ordinary success either way.
func (a *codeApp) accepted(path, addr, ip string) int {
	a.t.Helper()
	before := a.mailer.count()
	status, _, payload := a.post(path, ip, map[string]string{"email": addr})
	if status != http.StatusOK || payload["message"] != "code_requested" {
		a.t.Fatalf("request %s: %d %+v", addr, status, payload)
	}
	return a.mailer.count() - before
}

func (a *codeApp) requestCode(path, addr string) string {
	a.t.Helper()
	before := a.mailer.count()
	status, _, payload := a.post(path, testIP, map[string]string{"email": addr})
	if status != http.StatusOK {
		a.t.Fatalf("request %d %+v", status, payload)
	}
	if a.mailer.count() != before+1 {
		a.t.Fatalf("expected one email, got %d", a.mailer.count()-before)
	}
	return a.mailer.lastCode(a.t)
}

func (a *codeApp) userCount() int64 {
	a.t.Helper()
	var n int64
	if err := a.db.Model(&domain.User{}).Count(&n).Error; err != nil {
		a.t.Fatal(err)
	}
	return n
}

const (
	loginRequestPath = "/auth/email-code/request"
	loginPath        = "/auth/email-code/login"
	resetRequestPath = "/auth/password-reset/request"
	resetConfirmPath = "/auth/password-reset/confirm"
)

func emailCodeError(payload map[string]any) string {
	e, _ := payload["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

func wrongCode(code string) string {
	n, _ := strconv.Atoi(code)
	s := strconv.Itoa((n + 1) % 1000000)
	return strings.Repeat("0", 6-len(s)) + s
}

func wantError(t *testing.T, status int, payload map[string]any, wantStatus int, wantCode string) {
	t.Helper()
	if status != wantStatus || emailCodeError(payload) != wantCode {
		t.Fatalf("got %d %+v, want %d %s", status, payload, wantStatus, wantCode)
	}
}

func TestEmailCodeLoginReturnsPasswordSession(t *testing.T) {
	a := newCodeApp(t, 0)
	a.register("lan@example.com", "password1")
	_, _, byPassword := a.post("/auth/login", testIP, map[string]string{"email": "lan@example.com", "password": "password1"})

	status, _, requested := a.post(loginRequestPath, testIP, map[string]string{"email": " LAN@Example.com "})
	if status != http.StatusOK || requested["message"] != "code_requested" {
		t.Fatalf("request %d %+v", status, requested)
	}
	data := requested["data"].(map[string]any)
	if data["expires_in"] != float64(600) || data["resend_after"] != float64(60) {
		t.Fatalf("request data %+v", data)
	}
	msg := a.mailer.sent[0]
	code := a.mailer.lastCode(t)
	if msg.To != "lan@example.com" || !msg.Quiet || strings.Contains(msg.Subject, code) {
		t.Fatalf("message to=%q quiet=%v subject=%q", msg.To, msg.Quiet, msg.Subject)
	}
	var stored domain.AuthEmailCode
	if err := a.db.First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored.CodeHash, code) || len(stored.CodeHash) != 64 || stored.EmailHash != email.AddressHash("lan@example.com") {
		t.Fatalf("stored row is not hashed: %+v", stored)
	}

	status, res, byCode := a.post(loginPath, testIP, map[string]string{
		"email": "lan@example.com", "code": code[:3] + " " + code[3:],
	})
	if status != http.StatusOK || byCode["message"] != "logged_in" {
		t.Fatalf("code login %d %+v", status, byCode)
	}
	access, refresh := tokensFrom(t, byCode)
	assertAccessCookie(t, mustAccessCookie(t, res), access, time.Now().UTC().Add(24*time.Hour))
	for _, key := range []string{"tokens", "user"} {
		want := byPassword["data"].(map[string]any)[key].(map[string]any)
		got := byCode["data"].(map[string]any)[key].(map[string]any)
		if len(want) != len(got) {
			t.Fatalf("%s shape differs: %v vs %v", key, got, want)
		}
		for field := range want {
			if _, ok := got[field]; !ok {
				t.Fatalf("%s lacks %s", key, field)
			}
		}
	}
	if status, _, me := doJSONRes(t, a.app, http.MethodGet, "/me", "", access, nil); status != http.StatusOK {
		t.Fatalf("me %d %+v", status, me)
	}
	if status, _, out := a.post("/auth/refresh", testIP, map[string]string{"refresh_token": refresh}); status != http.StatusOK {
		t.Fatalf("refresh %d %+v", status, out)
	}

	status, _, again := a.post(loginPath, testIP, map[string]string{"email": "lan@example.com", "code": code})
	wantError(t, status, again, http.StatusBadRequest, "invalid_code")
}

func TestEmailCodeAndroidClientGetsAppSession(t *testing.T) {
	a := newCodeApp(t, 0)
	a.register("app@example.com", "password1")
	code := a.requestCode(loginRequestPath, "app@example.com")
	status, _, payload := a.post(loginPath, testIP, map[string]string{
		"email": "app@example.com", "code": code, "client": domain.RefreshClientAndroid,
	})
	if status != http.StatusOK {
		t.Fatalf("login %d %+v", status, payload)
	}
	var n int64
	a.db.Model(&domain.RefreshSession{}).Where("client_kind = ?", domain.RefreshClientAndroid).Count(&n)
	if n != 1 {
		t.Fatalf("android sessions %d", n)
	}
}

// Unknown, admin, skin-reviewer and inactive addresses must look like a member
// at every step, and get no email and no account.
func TestEmailCodeDoesNotRevealAccounts(t *testing.T) {
	a := newCodeApp(t, 0)
	for _, addr := range []string{"member@example.com", "admin@example.com", "reviewer@example.com", "off@example.com"} {
		a.register(addr, "password1")
	}
	if err := a.db.Model(&domain.User{}).Where("email = ?", "off@example.com").Update("is_active", false).Error; err != nil {
		t.Fatal(err)
	}
	users := a.userCount()

	flows := []struct{ request, confirm string }{
		{loginRequestPath, loginPath},
		{resetRequestPath, resetConfirmPath},
	}
	addresses := []string{"member@example.com", "nobody@example.com", "admin@example.com", "reviewer@example.com", "off@example.com"}
	for _, flow := range flows {
		var want []string
		for i, addr := range addresses {
			ip := "198.51.100." + strconv.Itoa(i+1)
			mailed := a.mailer.count()
			var got []string
			record := func(path string, body map[string]string) {
				status, res, payload := a.post(path, ip, body)
				raw, _ := json.Marshal(payload)
				got = append(got, strconv.Itoa(status)+" "+string(raw)+" "+cookieHeader(res))
			}
			record(flow.request, map[string]string{"email": addr})
			sent := a.mailer.count() - mailed
			if wantSent := boolInt(addr == "member@example.com"); sent != wantSent {
				t.Fatalf("%s %s: sent %d emails", flow.request, addr, sent)
			}
			guess := "123456"
			if sent == 1 {
				guess = wrongCode(a.mailer.lastCode(t))
			}
			record(flow.request, map[string]string{"email": addr}) // cooldown
			for range authuc.EmailCodeMaxAttempts + 1 {
				record(flow.confirm, map[string]string{"email": addr, "code": guess, "new_password": "password2"})
			}
			got[1] = regexp.MustCompile(`"retry_after_seconds":\d+`).ReplaceAllString(got[1], "")
			if want == nil {
				want = got
				continue
			}
			for step := range want {
				if got[step] != want[step] {
					t.Fatalf("%s %s step %d differs:\n%s\n%s", flow.request, addr, step, got[step], want[step])
				}
			}
		}
	}
	if a.userCount() != users {
		t.Fatal("the flow created an account")
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// A code that was mailed before the account became an admin, or for a
// non-password account, does not work.
func TestEmailCodeEligibilityIsRecheckedOnRedeem(t *testing.T) {
	a := newCodeApp(t, 0)
	a.register("later@example.com", "password1")
	a.register("google@example.com", "password1")

	code := a.requestCode(loginRequestPath, "later@example.com")
	a.cfg.AdminEmails = append(a.cfg.AdminEmails, "later@example.com")
	status, res, payload := a.post(loginPath, testIP, map[string]string{"email": "later@example.com", "code": code})
	wantError(t, status, payload, http.StatusBadRequest, "invalid_code")
	if cookieHeader(res) != "" {
		t.Fatal("admin got a cookie")
	}
	if status, _, out := a.post("/auth/login", testIP, map[string]string{"email": "later@example.com", "password": "password1"}); status != http.StatusOK {
		t.Fatalf("admin password login %d %+v", status, out)
	}

	code = a.requestCode(resetRequestPath, "google@example.com")
	a.db.Model(&domain.User{}).Where("email = ?", "google@example.com").Update("provider", "google")
	status, _, payload = a.post(resetConfirmPath, testIP, map[string]string{
		"email": "google@example.com", "code": code, "new_password": "password2",
	})
	wantError(t, status, payload, http.StatusBadRequest, "invalid_code")
}

func TestEmailCodeExpiryPurposeAndReplacement(t *testing.T) {
	a := newCodeApp(t, 0)
	a.register("lan@example.com", "password1")

	loginCode := a.requestCode(loginRequestPath, "lan@example.com")
	status, _, payload := a.post(resetConfirmPath, testIP, map[string]string{
		"email": "lan@example.com", "code": loginCode, "new_password": "password2",
	})
	wantError(t, status, payload, http.StatusBadRequest, "invalid_code")

	resetCode := a.requestCode(resetRequestPath, "lan@example.com")
	if resetCode != loginCode {
		status, _, payload = a.post(loginPath, testIP, map[string]string{"email": "lan@example.com", "code": resetCode})
		wantError(t, status, payload, http.StatusBadRequest, "invalid_code")
	}

	a.advance(2 * time.Minute)
	newer := a.requestCode(loginRequestPath, "lan@example.com")
	if newer != loginCode {
		status, _, payload = a.post(loginPath, testIP, map[string]string{"email": "lan@example.com", "code": loginCode})
		wantError(t, status, payload, http.StatusBadRequest, "invalid_code")
	}
	a.advance(authuc.EmailCodeTTL + time.Second)
	status, _, payload = a.post(loginPath, testIP, map[string]string{"email": "lan@example.com", "code": newer})
	wantError(t, status, payload, http.StatusBadRequest, "invalid_code")

	fresh := a.requestCode(loginRequestPath, "lan@example.com")
	a.advance(authuc.EmailCodeTTL - time.Minute)
	if status, _, out := a.post(loginPath, testIP, map[string]string{"email": "lan@example.com", "code": fresh}); status != http.StatusOK {
		t.Fatalf("code within its lifetime: %d %+v", status, out)
	}
}

func TestEmailCodeAttemptCap(t *testing.T) {
	a := newCodeApp(t, 0)
	a.register("lan@example.com", "password1")
	code := a.requestCode(loginRequestPath, "lan@example.com")

	for i := 1; i <= authuc.EmailCodeMaxAttempts; i++ {
		status, _, payload := a.post(loginPath, testIP, map[string]string{"email": "lan@example.com", "code": wrongCode(code)})
		if i < authuc.EmailCodeMaxAttempts {
			wantError(t, status, payload, http.StatusBadRequest, "invalid_code")
		} else {
			wantError(t, status, payload, http.StatusTooManyRequests, "code_attempts_exceeded")
		}
	}
	status, _, payload := a.post(loginPath, testIP, map[string]string{"email": "lan@example.com", "code": code})
	wantError(t, status, payload, http.StatusTooManyRequests, "code_attempts_exceeded")

	a.advance(2 * time.Minute)
	fresh := a.requestCode(loginRequestPath, "lan@example.com")
	if status, _, out := a.post(loginPath, testIP, map[string]string{"email": "lan@example.com", "code": fresh}); status != http.StatusOK {
		t.Fatalf("new code after lockout: %d %+v", status, out)
	}
}

func assertRetryAfter(t *testing.T, res *http.Response, payload map[string]any, atMost int) {
	t.Helper()
	e, _ := payload["error"].(map[string]any)
	seconds, _ := e["retry_after_seconds"].(float64)
	if seconds < 1 || int(seconds) > atMost || res.Header.Get("Retry-After") != strconv.Itoa(int(seconds)) {
		t.Fatalf("retry_after %v header %q", seconds, res.Header.Get("Retry-After"))
	}
	if msg, _ := e["message"].(string); !strings.Contains(msg, "Bạn") && !strings.Contains(msg, "Hôm nay") &&
		!strings.Contains(msg, "Chưa gửi") && !strings.Contains(msg, "couldn't") {
		t.Fatalf("message was replaced: %q", msg)
	}
}

func TestEmailCodeSendLimitsSurviveRestart(t *testing.T) {
	a := newCodeApp(t, 500)
	request := func(path, addr, ip string) (int, *http.Response, map[string]any) {
		return a.post(path, ip, map[string]string{"email": addr})
	}
	mustOK := func(path, addr, ip string) {
		t.Helper()
		if status, _, payload := request(path, addr, ip); status != http.StatusOK {
			t.Fatalf("%s %s: %d %+v", path, addr, status, payload)
		}
	}

	mustOK(loginRequestPath, "one@example.com", testIP)
	status, res, payload := request(loginRequestPath, "one@example.com", testIP)
	wantError(t, status, payload, http.StatusTooManyRequests, "code_cooldown")
	assertRetryAfter(t, res, payload, 60)
	a.mount(500)
	status, _, payload = request(loginRequestPath, "one@example.com", testIP)
	wantError(t, status, payload, http.StatusTooManyRequests, "code_cooldown")

	// Per address: five an hour across both purposes and any IP.
	mustOK(resetRequestPath, "one@example.com", testIP)
	for i := range 3 {
		a.advance(61 * time.Second)
		mustOK(loginRequestPath, "one@example.com", "192.0.2."+strconv.Itoa(i+1))
	}
	a.advance(61 * time.Second)
	a.mount(500)
	status, res, payload = request(loginRequestPath, "one@example.com", "192.0.2.99")
	wantError(t, status, payload, http.StatusTooManyRequests, "code_rate_limited")
	assertRetryAfter(t, res, payload, 3600)

	// Ten a day.
	a.advance(time.Hour)
	for range 5 {
		mustOK(loginRequestPath, "one@example.com", "192.0.2.50")
		a.advance(61 * time.Second)
	}
	a.advance(time.Hour)
	status, res, payload = request(loginRequestPath, "one@example.com", "192.0.2.51")
	wantError(t, status, payload, http.StatusTooManyRequests, "code_rate_limited")
	assertRetryAfter(t, res, payload, 24*3600)

	// Per IP: fifteen an hour.
	for i := range authuc.EmailCodePerIPHourly {
		mustOK(loginRequestPath, "ip"+strconv.Itoa(i)+"@example.com", "198.51.100.9")
	}
	a.mount(500)
	status, res, payload = request(loginRequestPath, "ip-over@example.com", "198.51.100.9")
	wantError(t, status, payload, http.StatusTooManyRequests, "code_rate_limited")
	assertRetryAfter(t, res, payload, 3600)

	// IPv6 addresses in one /64 share a bucket.
	for i := range authuc.EmailCodePerIPHourly {
		mustOK(loginRequestPath, "v6-"+strconv.Itoa(i)+"@example.com", "2001:db8:1:2::"+strconv.Itoa(i+1))
	}
	status, _, payload = request(loginRequestPath, "v6-over@example.com", "2001:db8:1:2:ffff::1")
	wantError(t, status, payload, http.StatusTooManyRequests, "code_rate_limited")
}

// The per-address limits count every accepted request, so an address that is
// sent nothing reaches the 429 at the same point as one that gets each email.
func TestEmailCodePerAddressLimitCountsEveryRequest(t *testing.T) {
	a := newCodeApp(t, 500)
	a.register("member@example.com", "password1")
	a.register("admin@example.com", "password1")
	a.registerNew("new@example.com", "password1")

	for i, tc := range []struct {
		addr   string
		emails int
	}{
		{"member@example.com", authuc.EmailCodePerEmailDaily},
		{"new@example.com", authuc.EmailCodeNewAccountDaily},
		{"admin@example.com", 0},
		{"nobody@example.com", 0},
	} {
		ip := "198.51.100." + strconv.Itoa(i+1)
		before := a.mailer.count()
		request := func() (int, *http.Response, map[string]any) {
			a.advance(61 * time.Second)
			return a.post(loginRequestPath, ip, map[string]string{"email": tc.addr})
		}
		accept := func(n int) {
			t.Helper()
			for range n {
				if status, _, payload := request(); status != http.StatusOK {
					t.Fatalf("%s: %d %+v", tc.addr, status, payload)
				}
			}
		}
		limited := func(atMost int) {
			t.Helper()
			status, res, payload := request()
			wantError(t, status, payload, http.StatusTooManyRequests, "code_rate_limited")
			assertRetryAfter(t, res, payload, atMost)
		}

		accept(authuc.EmailCodePerEmailHourly)
		limited(3600)
		a.advance(time.Hour)
		accept(authuc.EmailCodePerEmailDaily - authuc.EmailCodePerEmailHourly)
		a.advance(time.Hour)
		limited(24 * 3600)
		if got := a.mailer.count() - before; got != tc.emails {
			t.Fatalf("%s: %d emails, want %d", tc.addr, got, tc.emails)
		}
	}
}

func TestEmailCodeDailySendCap(t *testing.T) {
	// Cap 5: 2 login codes, the other 3 only for password reset, 1 per IP.
	a := newCodeApp(t, 5)
	names := []string{"ann", "bob", "cat", "dan", "eve", "fay"}
	for _, name := range names {
		a.register(name+"@example.com", "password1")
	}
	send := func(path, name, ip string) {
		t.Helper()
		if n := a.accepted(path, name+"@example.com", ip); n != 1 {
			t.Fatalf("%s: %d emails", name, n)
		}
	}
	refused := func(path, addr string) {
		t.Helper()
		status, res, payload := a.post(path, "192.0.2.200", map[string]string{"email": addr})
		wantError(t, status, payload, http.StatusTooManyRequests, "code_daily_limit")
		assertRetryAfter(t, res, payload, 24*3600)
	}

	send(loginRequestPath, "ann", "192.0.2.1")
	send(loginRequestPath, "bob", "192.0.2.2")
	a.mount(5)
	refused(loginRequestPath, "cat@example.com")
	refused(loginRequestPath, "nobody@example.com")

	send(resetRequestPath, "cat", "192.0.2.3")
	send(resetRequestPath, "dan", "192.0.2.4")
	send(resetRequestPath, "eve", "192.0.2.5")
	refused(resetRequestPath, "fay@example.com")
	refused(resetRequestPath, "nobody@example.com")

	if status, _, out := a.post("/auth/login", testIP, map[string]string{"email": "fay@example.com", "password": "password1"}); status != http.StatusOK {
		t.Fatalf("password login at the cap: %d %+v", status, out)
	}
	a.advance(24*time.Hour + time.Second)
	send(loginRequestPath, "fay", "192.0.2.6")
}

func TestEmailCodeSlotIsReleasedWhenNothingIsSent(t *testing.T) {
	a := newCodeApp(t, 1)
	a.register("lan@example.com", "password1")
	a.register("admin@example.com", "password1")
	for i, addr := range []string{"nobody@example.com", "admin@example.com", "other@example.com"} {
		if n := a.accepted(loginRequestPath, addr, "192.0.2."+strconv.Itoa(i+1)); n != 0 {
			t.Fatalf("%s: %d emails", addr, n)
		}
	}
	if n := a.accepted(loginRequestPath, "lan@example.com", testIP); n != 1 {
		t.Fatalf("member after unknown addresses: %d emails", n)
	}
}

func TestEmailCodeFreshAccountGetsThreeCodes(t *testing.T) {
	a := newCodeApp(t, 0)
	a.registerNew("fresh@example.com", "password1")
	a.requestCode(loginRequestPath, "fresh@example.com")
	a.requestCode(resetRequestPath, "fresh@example.com")
	a.advance(61 * time.Second)
	third := a.requestCode(loginRequestPath, "fresh@example.com")
	a.advance(61 * time.Second)
	if n := a.accepted(loginRequestPath, "fresh@example.com", testIP); n != 0 {
		t.Fatalf("fourth code: %d emails", n)
	}
	if status, _, out := a.post(loginPath, testIP, map[string]string{"email": "fresh@example.com", "code": third}); status != http.StatusOK {
		t.Fatalf("third code after the dropped fourth: %d %+v", status, out)
	}
}

func TestEmailCodeNewAccountLimits(t *testing.T) {
	// Default cap 20: 3 a day per new account, 8 for all new accounts together.
	a := newCodeApp(t, 0)
	for _, name := range []string{"new1", "new2", "new3", "new4"} {
		a.registerNew(name+"@example.com", "password1")
	}
	a.register("old@example.com", "password1")
	ip := 0
	want := func(name string, emails int) {
		t.Helper()
		ip++
		a.advance(61 * time.Second)
		if n := a.accepted(resetRequestPath, name+"@example.com", "192.0.2."+strconv.Itoa(ip)); n != emails {
			t.Fatalf("request %d %s: %d emails, want %d", ip, name, n, emails)
		}
	}
	for _, name := range []string{"new1", "new2"} {
		for range authuc.EmailCodeNewAccountDaily {
			want(name, 1)
		}
		want(name, 0)
	}
	want("new3", 1)
	want("new3", 1)
	want("new3", 0)
	want("new4", 0)
	want("old", 1)

	// A day later nothing counts and the accounts are no longer new.
	a.advance(24 * time.Hour)
	for range 4 {
		want("new4", 1)
	}
}

// A request that sends nothing must not invalidate the code already received.
func TestEmailCodeUnsentRequestKeepsPreviousCode(t *testing.T) {
	cases := []struct {
		name  string
		setup func(a *codeApp) (code, ip string)
	}{
		{"per-IP limit", func(a *codeApp) (string, string) {
			code := a.requestCode(loginRequestPath, "lan@example.com")
			for i := range 4 {
				other := "other" + strconv.Itoa(i) + "@example.com"
				a.register(other, "password1")
				a.requestCode(loginRequestPath, other)
			}
			return code, testIP
		}},
		{"per-address limit", func(a *codeApp) (string, string) {
			var code string
			for range authuc.EmailCodePerEmailHourly {
				a.advance(61 * time.Second)
				code = a.requestCode(loginRequestPath, "lan@example.com")
			}
			return code, "192.0.2.9"
		}},
		{"failed send", func(a *codeApp) (string, string) {
			code := a.requestCode(loginRequestPath, "lan@example.com")
			a.mailer.err = errors.New("provider down")
			return code, testIP
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// At cap 20 one IP can cause 5 emails.
			dailyCap := 500
			if tc.name == "per-IP limit" {
				dailyCap = 20
			}
			a := newCodeApp(t, dailyCap)
			a.register("lan@example.com", "password1")
			code, ip := tc.setup(a)
			a.advance(61 * time.Second)
			want := http.StatusOK
			if tc.name == "per-address limit" {
				want = http.StatusTooManyRequests
			}
			before := a.mailer.count()
			status, _, payload := a.post(loginRequestPath, ip, map[string]string{"email": "lan@example.com"})
			sent := a.mailer.count() - before
			switch tc.name {
			case "failed send":
				if status != http.StatusOK || sent != 1 || payload["message"] != "code_requested" {
					t.Fatalf("request: %d %+v, %d emails", status, payload, sent)
				}
			default:
				if status != want || sent != 0 {
					t.Fatalf("request: %d %+v, %d emails", status, payload, sent)
				}
			}
			if status, _, out := a.post(loginPath, testIP, map[string]string{"email": "lan@example.com", "code": code}); status != http.StatusOK {
				t.Fatalf("previous code: %d %+v", status, out)
			}
		})
	}
}

// Failed provider sends must not consume cooldown or new-account email allowance.
func TestEmailCodeFailedSendsKeepNewAccountAllowance(t *testing.T) {
	a := newCodeApp(t, 0)
	a.registerNew("lan@example.com", "password1")
	failRequest := func() {
		t.Helper()
		a.advance(61 * time.Second)
		status, _, payload := a.post(loginRequestPath, testIP, map[string]string{"email": "lan@example.com"})
		if status != http.StatusOK || payload["message"] != "code_requested" {
			t.Fatalf("failed send request: %d %+v", status, payload)
		}
	}
	a.mailer.err = errors.New("provider down")
	for range authuc.EmailCodePerEmailHourly - authuc.EmailCodeNewAccountDaily {
		failRequest()
	}
	a.mailer.err = nil
	a.advance(email.TransactionalSendRetryDefault + time.Second)
	for i := range authuc.EmailCodeNewAccountDaily {
		a.advance(61 * time.Second)
		if n := a.accepted(loginRequestPath, "lan@example.com", testIP); n != 1 {
			t.Fatalf("code %d after failed sends: %d emails", i+1, n)
		}
	}
	a.advance(61 * time.Second)
	if n := a.accepted(loginRequestPath, "lan@example.com", testIP); n != 0 {
		t.Fatalf("new-account allowance exhausted: %d emails", n)
	}
}

// Members whose email was not sent must answer like addresses with no account,
// through requests and wrong guesses alike.
func TestEmailCodeUnsentLooksLikeNoAccount(t *testing.T) {
	a := newCodeApp(t, 0)
	// Fill the new-account pool, so the new target is dropped from its first request.
	for i := range 3 {
		name := "filler" + strconv.Itoa(i) + "@example.com"
		a.registerNew(name, "password1")
		for range authuc.EmailCodeNewAccountDaily {
			a.advance(61 * time.Second)
			a.accepted(resetRequestPath, name, "203.0.113."+strconv.Itoa(20+i))
		}
	}
	a.registerNew("new@example.com", "password1")
	a.register("member@example.com", "password1")

	transcript := func(addr, ip string) (out []string) {
		record := func(path string, body map[string]string) {
			status, _, payload := a.post(path, ip, body)
			raw, _ := json.Marshal(payload)
			out = append(out, strconv.Itoa(status)+" "+string(raw))
		}
		for range 4 {
			record(loginRequestPath, map[string]string{"email": addr})
			for range authuc.EmailCodeMaxAttempts + 1 {
				record(loginPath, map[string]string{"email": addr, "code": "000000"})
			}
			a.advance(61 * time.Second)
		}
		return out
	}
	want := transcript("nobody@example.com", "198.51.100.1")
	for i, addr := range []string{"new@example.com", "member@example.com"} {
		got := transcript(addr, "198.51.100."+strconv.Itoa(i+2))
		for step := range want {
			if got[step] != want[step] {
				t.Fatalf("%s step %d differs:\n%s\n%s", addr, step, got[step], want[step])
			}
		}
	}
}

// Asking again resets the error the caller sees, not the guesses left on the code.
func TestEmailCodeGuessedOutCodeStaysDead(t *testing.T) {
	a := newCodeApp(t, 0)
	a.registerNew("lan@example.com", "password1")
	var code string
	for range authuc.EmailCodeNewAccountDaily {
		a.advance(61 * time.Second)
		code = a.requestCode(loginRequestPath, "lan@example.com")
	}
	for range authuc.EmailCodeMaxAttempts {
		a.post(loginPath, testIP, map[string]string{"email": "lan@example.com", "code": wrongCode(code)})
	}
	a.advance(61 * time.Second)
	if n := a.accepted(loginRequestPath, "lan@example.com", testIP); n != 0 {
		t.Fatalf("over the new-account limit: %d emails", n)
	}
	status, _, payload := a.post(loginPath, testIP, map[string]string{"email": "lan@example.com", "code": code})
	wantError(t, status, payload, http.StatusBadRequest, "invalid_code")
}

func TestEmailCodeShareOfCapPerIP(t *testing.T) {
	a := newCodeApp(t, 0)
	for i := range 7 {
		a.register("user"+strconv.Itoa(i)+"@example.com", "password1")
	}
	for i := range 5 {
		if n := a.accepted(resetRequestPath, "user"+strconv.Itoa(i)+"@example.com", testIP); n != 1 {
			t.Fatalf("u%d: %d emails", i, n)
		}
	}
	if n := a.accepted(resetRequestPath, "user5@example.com", testIP); n != 0 {
		t.Fatalf("sixth from one IP: %d emails", n)
	}
	if n := a.accepted(resetRequestPath, "user6@example.com", "192.0.2.77"); n != 1 {
		t.Fatalf("another IP: %d emails", n)
	}
}

func TestEmailCodeSkipsOnlyRejectedAddresses(t *testing.T) {
	a := newCodeApp(t, 0)
	cases := []struct {
		name  string
		fails int
		hash  string
		unsub bool
		want  int
	}{
		{name: "invalid-address", fails: 1, want: 0},
		{name: "soft-failures", fails: domain.ReminderSuppressAfterRejections, want: 1},
		{name: "old-mailbox", fails: 1, hash: "another-address", want: 1},
		{name: "unsubscribed", unsub: true, want: 1},
	}
	for i, tc := range cases {
		addr := tc.name + "@example.com"
		a.register(addr, "password1")
		if tc.unsub {
			a.setUser(addr, "email_unsubscribed_at", time.Now().UTC())
		} else {
			hash := tc.hash
			if hash == "" {
				hash = email.AddressHash(addr)
			}
			a.setUser(addr, "email_reminder_suppressed_at", time.Now().UTC())
			a.setUser(addr, "email_reminder_hash", hash)
			a.setUser(addr, "email_reminder_fail_count", tc.fails)
		}
		if n := a.accepted(resetRequestPath, addr, "192.0.2."+strconv.Itoa(i+1)); n != tc.want {
			t.Fatalf("%s: %d emails", tc.name, n)
		}
	}
}

func TestEmailCodeWarnsOnceAtHalfOfCap(t *testing.T) {
	var logs bytes.Buffer
	var mu sync.Mutex
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(lockedWriter{&mu, &logs}, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	a := newCodeApp(t, 8)
	for i := range 6 {
		a.register("user"+strconv.Itoa(i)+"@example.com", "password1")
	}
	warnings := func() int {
		mu.Lock()
		defer mu.Unlock()
		return strings.Count(logs.String(), "half of daily cap used")
	}
	for i := range 6 {
		a.accepted(resetRequestPath, "user"+strconv.Itoa(i)+"@example.com", "192.0.2."+strconv.Itoa(i+1))
		if want := boolInt(i >= 3); warnings() != want {
			t.Fatalf("after send %d: %d warnings", i+1, warnings())
		}
	}
}

// A refresh session that slips in while a reset is revoking the others still
// carries the old password version.
func TestRefreshFromBeforePasswordResetIsRejected(t *testing.T) {
	a := newCodeApp(t, 0)
	_, refresh := a.register("lan@example.com", "password1")
	a.setUser("lan@example.com", "password_version", 1)
	status, _, payload := a.post("/auth/refresh", testIP, map[string]string{"refresh_token": refresh})
	wantError(t, status, payload, http.StatusUnauthorized, "invalid_refresh")
}

func TestEmailCodeVerifyLimitPerIP(t *testing.T) {
	a := newCodeApp(t, 0)
	for i := range authuc.EmailCodeVerifyPerIP {
		status, _, payload := a.post(loginPath, testIP, map[string]string{"email": "x" + strconv.Itoa(i) + "@example.com", "code": "000000"})
		wantError(t, status, payload, http.StatusBadRequest, "invalid_code")
	}
	status, res, payload := a.post(loginPath, testIP, map[string]string{"email": "x@example.com", "code": "000000"})
	wantError(t, status, payload, http.StatusTooManyRequests, "code_rate_limited")
	assertRetryAfter(t, res, payload, 15*60)
}

func TestPasswordResetByCode(t *testing.T) {
	a := newCodeApp(t, 0)
	access, refresh := a.register("lan@example.com", "old-password")
	_, otherRefresh := a.register("other@example.com", "password1")
	loginCode := a.requestCode(loginRequestPath, "lan@example.com")
	code := a.requestCode(resetRequestPath, "lan@example.com")
	confirm := func(password string) (int, *http.Response, map[string]any) {
		return a.post(resetConfirmPath, testIP, map[string]string{"email": "lan@example.com", "code": code, "new_password": password})
	}
	for _, bad := range []string{"short", "   1234567   ", strings.Repeat("a", 73)} {
		for range authuc.EmailCodeMaxAttempts + 1 {
			status, _, payload := confirm(bad)
			wantError(t, status, payload, http.StatusBadRequest, "invalid_password")
		}
	}
	status, res, payload := confirm(" new-password ")
	if status != http.StatusOK || payload["message"] != "password_reset" ||
		payload["data"].(map[string]any)["password_reset"] != true {
		t.Fatalf("reset %d %+v", status, payload)
	}
	if _, ok := payload["data"].(map[string]any)["tokens"]; ok || !cookieCleared(mustAccessCookie(t, res)) {
		t.Fatal("reset must not sign in")
	}

	status, _, payload = confirm("third-password")
	wantError(t, status, payload, http.StatusBadRequest, "invalid_code")
	status, _, payload = a.post(loginPath, testIP, map[string]string{"email": "lan@example.com", "code": loginCode})
	wantError(t, status, payload, http.StatusBadRequest, "invalid_code")

	status, _, payload = a.post("/auth/login", testIP, map[string]string{"email": "lan@example.com", "password": "old-password"})
	wantError(t, status, payload, http.StatusUnauthorized, "invalid_credentials")
	status, _, payload = a.post("/auth/refresh", testIP, map[string]string{"refresh_token": refresh})
	wantError(t, status, payload, http.StatusUnauthorized, "invalid_refresh")
	status, _, payload = doJSONRes(t, a.app, http.MethodGet, "/me", "", access, nil)
	wantError(t, status, payload, http.StatusUnauthorized, "invalid_token")

	status, _, payload = a.post("/auth/login", testIP, map[string]string{"email": "lan@example.com", "password": "new-password"})
	if status != http.StatusOK {
		t.Fatalf("new password %d %+v", status, payload)
	}
	newAccess, _ := tokensFrom(t, payload)
	if status, _, me := doJSONRes(t, a.app, http.MethodGet, "/me", "", newAccess, nil); status != http.StatusOK {
		t.Fatalf("me after reset %d %+v", status, me)
	}
	if status, _, out := a.post("/auth/refresh", testIP, map[string]string{"refresh_token": otherRefresh}); status != http.StatusOK {
		t.Fatalf("another account was signed out: %d %+v", status, out)
	}
}

func TestEmailCodeOffWithoutEmailProvider(t *testing.T) {
	a := newCodeApp(t, 0)
	a.register("lan@example.com", "password1")
	methods := func() map[string]any {
		status, _, payload := doJSONRes(t, a.app, http.MethodGet, "/auth/methods", "", "", nil)
		if status != http.StatusOK {
			t.Fatalf("methods %d %+v", status, payload)
		}
		return payload["data"].(map[string]any)
	}
	if on := methods(); on["password"] != true || on["email_code"] != true || on["password_reset"] != true || on["code_length"] != float64(6) {
		t.Fatalf("methods on: %+v", on)
	}

	a.mailer.off = true
	if off := methods(); off["password"] != true || off["email_code"] != false || off["password_reset"] != false {
		t.Fatalf("methods off: %+v", off)
	}
	for _, path := range []string{loginRequestPath, loginPath, resetRequestPath, resetConfirmPath} {
		status, _, payload := a.post(path, testIP, map[string]string{"email": "lan@example.com", "code": "123456", "new_password": "password2"})
		wantError(t, status, payload, http.StatusServiceUnavailable, "email_code_unavailable")
	}
	var hits, codes int64
	a.db.Model(&domain.AuthEmailLimitHit{}).Count(&hits)
	a.db.Model(&domain.AuthEmailCode{}).Count(&codes)
	if hits != 0 || codes != 0 || a.mailer.count() != 0 {
		t.Fatalf("off state wrote hits=%d codes=%d mail=%d", hits, codes, a.mailer.count())
	}
	if status, _, out := a.post("/auth/login", testIP, map[string]string{"email": "lan@example.com", "password": "password1"}); status != http.StatusOK {
		t.Fatalf("password login %d %+v", status, out)
	}
}

func TestEmailCodeRejectsBadInput(t *testing.T) {
	a := newCodeApp(t, 0)
	status, _, payload := doJSONRes(t, a.app, http.MethodPost, loginRequestPath, "{", "", nil)
	wantError(t, status, payload, http.StatusBadRequest, "invalid_json")
	for _, path := range []string{loginRequestPath, resetRequestPath} {
		status, _, payload = a.post(path, testIP, map[string]string{"email": "not-an-email"})
		wantError(t, status, payload, http.StatusBadRequest, "invalid_email")
	}
	for _, code := range []string{"", "12345", "1234567", "12a456"} {
		status, _, payload = a.post(loginPath, testIP, map[string]string{"email": "lan@example.com", "code": code})
		wantError(t, status, payload, http.StatusBadRequest, "invalid_code")
	}
}

func TestEmailCodeProviderSendFailed(t *testing.T) {
	a := newCodeApp(t, 0)
	a.register("member@example.com", "password1")

	a.mailer.err = &email.Failure{Status: http.StatusTooManyRequests, Body: `{"name":"daily_quota_exceeded"}`}
	status, _, payload := a.post(loginRequestPath, testIP, map[string]string{"email": "member@example.com"})
	if status != http.StatusOK || payload["message"] != "code_requested" {
		t.Fatalf("quota first: %d %+v", status, payload)
	}

	before := a.mailer.count()
	status, res, payload := a.post(loginRequestPath, "192.0.2.50", map[string]string{"email": "nobody@example.com"})
	wantError(t, status, payload, http.StatusServiceUnavailable, "email_send_failed")
	assertRetryAfter(t, res, payload, int(email.TransactionalSendRetryQuota/time.Second))
	if a.mailer.count() != before {
		t.Fatal("unknown address must not call mailer while provider is down")
	}

	a.advance(email.TransactionalSendRetryQuota + time.Second)
	a.mailer.err = errors.New("transport down")
	status, _, payload = a.post(loginRequestPath, testIP, map[string]string{"email": "member@example.com"})
	if status != http.StatusOK || payload["message"] != "code_requested" {
		t.Fatalf("transport first: %d %+v", status, payload)
	}
	status, res, payload = a.post(loginRequestPath, testIP, map[string]string{"email": "member@example.com"})
	wantError(t, status, payload, http.StatusServiceUnavailable, "email_send_failed")
	assertRetryAfter(t, res, payload, int(email.TransactionalSendRetryDefault/time.Second))

	a.advance(email.TransactionalSendRetryDefault + time.Second)
	a.mailer.err = nil
	if n := a.accepted(loginRequestPath, "member@example.com", testIP); n != 1 {
		t.Fatalf("after outage window: %d emails", n)
	}

	a.advance(61 * time.Second)
	a.mailer.err = &email.Failure{Status: http.StatusTooManyRequests, Body: `{"name":"monthly_quota_exceeded"}`}
	status, _, payload = a.post(resetRequestPath, testIP, map[string]string{"email": "member@example.com"})
	if status != http.StatusOK || payload["message"] != "code_requested" {
		t.Fatalf("monthly quota first: %d %+v", status, payload)
	}

	a.advance(email.TransactionalSendRetryQuota + time.Second)
	a.mailer.err = nil
	if n := a.accepted(resetRequestPath, "member@example.com", testIP); n != 1 {
		t.Fatalf("reset after outage: %d emails", n)
	}

	a.advance(61 * time.Second)
	a.mailer.err = errors.New("provider down")
	status, _, payload = a.post(loginRequestPath, testIP, map[string]string{"email": "member@example.com", "locale": "en"})
	if status != http.StatusOK || payload["message"] != "code_requested" {
		t.Fatalf("en first failure: %d %+v", status, payload)
	}
	status, _, payload = a.post(loginRequestPath, testIP, map[string]string{"email": "member@example.com", "locale": "en"})
	wantError(t, status, payload, http.StatusServiceUnavailable, "email_send_failed")
	msg, _ := payload["error"].(map[string]any)["message"].(string)
	if msg != authuc.EmailSendFailedMessageEN {
		t.Fatalf("en locale message=%q", msg)
	}
}

func TestEmailCodeFailedSendDoesNotBurnCooldown(t *testing.T) {
	a := newCodeApp(t, 0)
	a.register("lan@example.com", "password1")
	a.requestCode(loginRequestPath, "lan@example.com")
	a.advance(61 * time.Second)
	a.mailer.err = errors.New("provider down")
	status, _, payload := a.post(loginRequestPath, testIP, map[string]string{"email": "lan@example.com"})
	if status != http.StatusOK || payload["message"] != "code_requested" {
		t.Fatalf("failed send: %d %+v", status, payload)
	}
	a.mailer.err = nil
	a.advance(email.TransactionalSendRetryDefault + time.Second)
	if n := a.accepted(loginRequestPath, "lan@example.com", testIP); n != 1 {
		t.Fatalf("cooldown refunded: %d emails", n)
	}
}

func TestEmailCodeNeverLogged(t *testing.T) {
	var logs bytes.Buffer
	var mu sync.Mutex
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(lockedWriter{&mu, &logs}, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	a := newCodeApp(t, 50)
	a.register("lan@example.com", "password1")
	a.register("bob@example.com", "password1")
	code := a.requestCode(loginRequestPath, "lan@example.com")
	a.advance(61 * time.Second)
	a.mailer.err = errors.New("provider down")
	status, _, payload := a.post(loginRequestPath, testIP, map[string]string{"email": "lan@example.com"})
	if status != http.StatusOK || payload["message"] != "code_requested" {
		t.Fatalf("failed send: %d %+v", status, payload)
	}
	a.post(loginPath, testIP, map[string]string{"email": "lan@example.com", "code": wrongCode(code)})
	a.post(loginPath, testIP, map[string]string{"email": "lan@example.com", "code": code})

	mu.Lock()
	defer mu.Unlock()
	out := logs.String()
	if !strings.Contains(out, "send failed") {
		t.Fatalf("send failure not logged: %s", out)
	}
	for _, secret := range []string{code, wrongCode(code), "lan@example.com"} {
		if strings.Contains(out, secret) {
			t.Fatalf("logs contain %q:\n%s", secret, out)
		}
	}
}

type lockedWriter struct {
	mu  *sync.Mutex
	buf *bytes.Buffer
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func TestDeleteAccountRemovesEmailCodeRows(t *testing.T) {
	app, db, _ := newAccountApp(t)
	const addr = "gone@dadiary.test"
	access, _, _ := registerAccount(t, app, addr, "password1")
	now := time.Now().UTC()
	hash := email.AddressHash(addr)
	for _, row := range []any{
		&domain.AuthEmailCode{Purpose: domain.AuthEmailPurposeLogin, EmailHash: hash, CodeHash: "x", ExpiresAt: now.Add(time.Minute), CreatedAt: now},
		&domain.AuthEmailCode{Purpose: domain.AuthEmailPurposeReset, EmailHash: "someone-else", CodeHash: "y", ExpiresAt: now.Add(time.Minute), CreatedAt: now},
		&domain.AuthEmailLimitHit{ID: uuid.New(), Scope: domain.AuthEmailHitRequestEmail, Purpose: "login", KeyHash: hash, CreatedAt: now},
		&domain.AuthEmailLimitHit{ID: uuid.New(), Scope: domain.AuthEmailHitSendAccount, Purpose: "login", KeyHash: hash, CreatedAt: now},
		&domain.AuthEmailLimitHit{ID: uuid.New(), Scope: domain.AuthEmailHitWrongGuess, Purpose: "login", KeyHash: hash, CreatedAt: now},
		&domain.AuthEmailLimitHit{ID: uuid.New(), Scope: domain.AuthEmailHitSend, Purpose: "login", CreatedAt: now},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	status, raw := callJSON(t, app, http.MethodDelete, "/api/v1/me", access, `{"password":"password1"}`)
	if status != http.StatusNoContent {
		t.Fatalf("delete %d %s", status, raw)
	}
	var codes []domain.AuthEmailCode
	var hits []domain.AuthEmailLimitHit
	db.Find(&codes)
	db.Find(&hits)
	if len(codes) != 1 || codes[0].EmailHash != "someone-else" {
		t.Fatalf("codes left: %+v", codes)
	}
	if len(hits) != 1 || hits[0].Scope != domain.AuthEmailHitSend {
		t.Fatalf("hits left: %+v", hits)
	}
}
