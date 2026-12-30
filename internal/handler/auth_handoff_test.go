package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/middleware"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/token"
	authuc "github.com/dadiary/backend/internal/usecase/auth"
)

type handoffFixture struct {
	t        *testing.T
	app      *fiber.App
	db       *gorm.DB
	tok      *token.Service
	handoffs *authuc.Handoffs
	cfg      *config.Config
	counts   *handoffCounts
}

type handoffAccount struct {
	id              uuid.UUID
	access, refresh string
}

func newHandoffFixture(t *testing.T) *handoffFixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:handoff_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&domain.User{}, &domain.RefreshSession{}, &domain.AuthHandoffToken{}); err != nil {
		t.Fatal(err)
	}
	tok, err := token.NewService(config.JWTConfig{
		Secret:        handlerAuthSecret,
		AccessTTL:     24 * time.Hour,
		RefreshTTL:    7 * 24 * time.Hour,
		AppRefreshTTL: 90 * 24 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		AdminEmails:      []string{"boss@example.com"},
		SkinReviewEmails: []string{"reviewer@example.com"},
	}
	users := repository.NewUserRepository(db)
	uc := authuc.NewUsecase(repository.NewAuthRepository(db), tok)
	uc.AttachSessions(repository.NewRefreshSessionRepository(db))
	counts := &handoffCounts{}
	handoffs := authuc.NewHandoffs(uc, repository.NewAuthHandoffRepository(db), cfg.CanSkinReviewEmail, handlerAuthSecret)
	handoffs.AttachCounter(counts)

	app := fiber.New()
	jwt := middleware.RequireAccessJWT(tok, users.GetByID)
	authH := NewAuthHandler(uc, cfg)
	authH.RegisterRoutes(app, jwt)
	NewAuthHandoffHandler(authH, handoffs).Register(app, jwt, middleware.OptionalAccessJWT(tok, users.GetByID))
	return &handoffFixture{t: t, app: app, db: db, tok: tok, handoffs: handoffs, cfg: cfg, counts: counts}
}

func (f *handoffFixture) register(email string) handoffAccount {
	f.t.Helper()
	status, payload := doJSON(f.t, f.app, http.MethodPost, "/auth/register",
		`{"email":"`+email+`","password":"password1"}`, "", nil)
	if status != http.StatusCreated {
		f.t.Fatalf("register %d %+v", status, payload)
	}
	access, refresh := tokensFrom(f.t, payload)
	id, err := f.tok.ParseAccessToken(access)
	if err != nil {
		f.t.Fatal(err)
	}
	return handoffAccount{id: id, access: access, refresh: refresh}
}

// call sends a JSON POST from the given client address.
func (f *handoffFixture) call(path string, body any, access, ip string) (int, *http.Response, map[string]any) {
	f.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		f.t.Fatal(err)
	}
	if ip == "" {
		ip = "203.0.113.10"
	}
	return doJSONRes(f.t, f.app, http.MethodPost, path, string(raw), access, map[string]string{"X-Real-IP": ip})
}

func (f *handoffFixture) mint(a handoffAccount, returnPath string) string {
	f.t.Helper()
	status, _, payload := f.call("/auth/handoff",
		map[string]any{"refresh_token": a.refresh, "return_path": returnPath}, a.access, "")
	if status != http.StatusCreated {
		f.t.Fatalf("mint %d %+v", status, payload)
	}
	data := payload["data"].(map[string]any)
	if data["expires_in"].(float64) != 120 || data["return_path"].(string) != returnPath {
		f.t.Fatalf("mint data %+v", data)
	}
	return data["handoff_token"].(string)
}

func (f *handoffFixture) exchange(token, access string) (int, map[string]any) {
	f.t.Helper()
	status, _, payload := f.call("/auth/handoff/exchange", map[string]any{"token": token, "confirm": true}, access, "")
	return status, payload
}

func (f *handoffFixture) wantError(status int, payload map[string]any, wantStatus int, wantCode string) {
	f.t.Helper()
	body, _ := payload["error"].(map[string]any)
	if status != wantStatus || body["code"] != wantCode {
		f.t.Fatalf("got %d %+v, want %d %s", status, payload, wantStatus, wantCode)
	}
}

func (f *handoffFixture) rows() int64 {
	f.t.Helper()
	var n int64
	if err := f.db.Model(&domain.AuthHandoffToken{}).Count(&n).Error; err != nil {
		f.t.Fatal(err)
	}
	return n
}

func TestHandoffPreviewThenExchangeStartsIndependentSession(t *testing.T) {
	f := newHandoffFixture(t)
	owner := f.register("nguyenlan@example.com")
	raw := f.mint(owner, "/check-in?from=zalo")

	var row domain.AuthHandoffToken
	if err := f.db.First(&row).Error; err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(raw))
	if len(raw) != 43 || row.TokenHash != hex.EncodeToString(sum[:]) {
		t.Fatalf("token len=%d stored hash=%q", len(raw), row.TokenHash)
	}

	status, res, preview := f.call("/auth/handoff/preview", map[string]any{"token": raw}, "", "")
	if status != http.StatusOK || res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Set-Cookie") != "" {
		t.Fatalf("preview %d %+v", status, preview)
	}
	data := preview["data"].(map[string]any)
	if data["email_masked"] != "ng***n@example.com" || data["return_path"] != "/check-in?from=zalo" ||
		data["current_account"] != "none" || data["same_network"] != true {
		t.Fatalf("preview data %+v", data)
	}
	if left := data["expires_in"].(float64); left < 100 || left > 120 {
		t.Fatalf("expires_in %v", left)
	}

	_, _, elsewhere := f.call("/auth/handoff/preview", map[string]any{"token": raw}, "", "198.51.100.7")
	if elsewhere["data"].(map[string]any)["same_network"] != false {
		t.Fatalf("other network %+v", elsewhere)
	}

	status, res, payload := f.call("/auth/handoff/exchange", map[string]any{"token": raw, "confirm": true}, "", "198.51.100.7")
	if status != http.StatusOK || payload["message"] != "logged_in" {
		t.Fatalf("exchange %d %+v", status, payload)
	}
	access, refresh := tokensFrom(t, payload)
	body := payload["data"].(map[string]any)
	tokens := body["tokens"].(map[string]any)
	if tokens["token_type"] != "Bearer" || tokens["expires_in"].(float64) != 86400 ||
		body["user"].(map[string]any)["email"] != "nguyenlan@example.com" || body["return_path"] != "/check-in?from=zalo" {
		t.Fatalf("exchange body %+v", body)
	}
	if refresh == owner.refresh {
		t.Fatal("exchange reused the source refresh token")
	}
	assertAccessCookie(t, mustAccessCookie(t, res), access, time.Now().UTC().Add(24*time.Hour))
	if f.rows() != 0 {
		t.Fatal("used token row kept")
	}

	// The two sessions rotate and log out independently.
	status, again := doJSON(t, f.app, http.MethodPost, "/auth/logout", `{"refresh_token":"`+owner.refresh+`"}`, owner.access, nil)
	if status != http.StatusOK {
		t.Fatalf("source logout %d %+v", status, again)
	}
	status, refreshed := doJSON(t, f.app, http.MethodPost, "/auth/refresh", `{"refresh_token":"`+refresh+`"}`, "", nil)
	if status != http.StatusOK {
		t.Fatalf("new session after source logout %d %+v", status, refreshed)
	}

	status, payload = f.exchange(raw, "")
	f.wantError(status, payload, http.StatusBadRequest, "handoff_invalid")
	if f.counts.created != 1 || f.counts.completed != 1 {
		t.Fatalf("counts %+v", f.counts)
	}
}

func TestHandoffExchangeNeedsConfirmation(t *testing.T) {
	f := newHandoffFixture(t)
	sender := f.register("sender@example.com")
	other := f.register("receiver@example.com")
	raw := f.mint(sender, "")

	status, _, payload := f.call("/auth/handoff/exchange", map[string]any{"token": raw}, "", "")
	f.wantError(status, payload, http.StatusBadRequest, "handoff_confirmation_required")

	_, _, preview := f.call("/auth/handoff/preview", map[string]any{"token": raw}, other.access, "")
	if preview["data"].(map[string]any)["current_account"] != "other" {
		t.Fatalf("preview as other %+v", preview)
	}
	_, _, preview = f.call("/auth/handoff/preview", map[string]any{"token": raw}, sender.access, "")
	if preview["data"].(map[string]any)["current_account"] != "same" {
		t.Fatalf("preview as same %+v", preview)
	}

	status, payload = f.exchange(raw, other.access)
	f.wantError(status, payload, http.StatusConflict, "handoff_account_mismatch")

	// A token that no longer verifies must not count as "nobody signed in".
	status, payload = f.exchange(raw, "expired.or.garbage")
	f.wantError(status, payload, http.StatusUnauthorized, "invalid_token")
	status, _, payload = f.call("/auth/handoff/preview", map[string]any{"token": raw}, "expired.or.garbage", "")
	f.wantError(status, payload, http.StatusUnauthorized, "invalid_token")

	status, _, payload = f.call("/auth/handoff/exchange",
		map[string]any{"token": raw, "confirm": true, "replace_account": true}, other.access, "")
	if status != http.StatusOK {
		t.Fatalf("replace %d %+v", status, payload)
	}
	access, _ := tokensFrom(t, payload)
	if id, _ := f.tok.ParseAccessToken(access); id != sender.id {
		t.Fatalf("signed in as %s", id)
	}

	status, payload = f.exchange(f.mint(sender, ""), sender.access)
	if status != http.StatusOK {
		t.Fatalf("same account %d %+v", status, payload)
	}
}

func TestHandoffRefusesFormPosts(t *testing.T) {
	f := newHandoffFixture(t)
	raw := f.mint(f.register("form@example.com"), "")
	form := "token=" + raw + "&confirm=true"
	multipartForm := "--x\r\nContent-Disposition: form-data; name=\"token\"\r\n\r\n" + raw + "\r\n--x--\r\n"
	for contentType, body := range map[string]string{
		"application/x-www-form-urlencoded": form,
		"text/plain":                        `{"token":"` + raw + `","confirm":true}`,
		"multipart/form-data; boundary=x":   multipartForm,
		"":                                  form,
	} {
		req := httptest.NewRequest(http.MethodPost, "/auth/handoff/exchange", strings.NewReader(body))
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		res, err := f.app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusUnsupportedMediaType || res.Header.Get("Set-Cookie") != "" {
			t.Fatalf("%q: %d", contentType, res.StatusCode)
		}
	}
	if f.rows() != 1 {
		t.Fatal("form post spent the token")
	}
}

func TestHandoffTokenExpiresAndNewMintReplacesOld(t *testing.T) {
	f := newHandoffFixture(t)
	owner := f.register("expiry@example.com")

	first := f.mint(owner, "")
	second := f.mint(owner, "")
	status, payload := f.exchange(first, "")
	f.wantError(status, payload, http.StatusBadRequest, "handoff_invalid")
	if f.rows() != 1 {
		t.Fatalf("rows=%d", f.rows())
	}

	f.handoffs.SetClockForTest(func() time.Time { return time.Now().Add(authuc.HandoffTTL + time.Second) })
	status, payload = f.exchange(second, "")
	f.wantError(status, payload, http.StatusBadRequest, "handoff_invalid")
	status, _, payload = f.call("/auth/handoff/preview", map[string]any{"token": second}, "", "")
	f.wantError(status, payload, http.StatusBadRequest, "handoff_invalid")

	repo := repository.NewAuthHandoffRepository(f.db)
	n, err := repo.DeleteExpired(t.Context(), time.Now().Add(authuc.HandoffTTL+time.Second))
	if err != nil || n != 1 || f.rows() != 0 {
		t.Fatalf("sweep n=%d rows=%d err=%v", n, f.rows(), err)
	}

	for _, bad := range []string{"", "short", strings.Repeat("A", 43), strings.Repeat("A", 4000)} {
		status, payload = f.exchange(bad, "")
		f.wantError(status, payload, http.StatusBadRequest, "handoff_invalid")
	}
}

func TestHandoffMintNeedsLiveRefreshSession(t *testing.T) {
	f := newHandoffFixture(t)
	owner := f.register("owner@example.com")
	stranger := f.register("stranger@example.com")

	status, _, payload := f.call("/auth/handoff", map[string]any{"refresh_token": owner.refresh}, "", "")
	f.wantError(status, payload, http.StatusUnauthorized, "unauthorized")

	// An access token alone, someone else's refresh token and an access token
	// in the refresh field cannot be turned into a new refresh session.
	for _, refresh := range []string{"", stranger.refresh, owner.access} {
		status, _, payload = f.call("/auth/handoff", map[string]any{"refresh_token": refresh}, owner.access, "")
		f.wantError(status, payload, http.StatusForbidden, "handoff_session_required")
	}

	status, out := doJSON(t, f.app, http.MethodPost, "/auth/logout", `{"refresh_token":"`+owner.refresh+`"}`, owner.access, nil)
	if status != http.StatusOK {
		t.Fatalf("logout %d %+v", status, out)
	}
	status, _, payload = f.call("/auth/handoff", map[string]any{"refresh_token": owner.refresh}, owner.access, "")
	f.wantError(status, payload, http.StatusForbidden, "handoff_session_required")
	if f.rows() != 0 {
		t.Fatalf("rows=%d", f.rows())
	}
}

func TestHandoffExcludesAdminAndSkinReviewAccounts(t *testing.T) {
	f := newHandoffFixture(t)
	for _, email := range []string{"boss@example.com", "reviewer@example.com"} {
		a := f.register(email)
		status, _, payload := f.call("/auth/handoff", map[string]any{"refresh_token": a.refresh}, a.access, "")
		f.wantError(status, payload, http.StatusForbidden, "handoff_not_allowed")
	}

	// Promoted after minting: the outstanding token is dead.
	later := f.register("promoted@example.com")
	raw := f.mint(later, "")
	f.cfg.AdminEmails = append(f.cfg.AdminEmails, "promoted@example.com")
	status, payload := f.exchange(raw, "")
	f.wantError(status, payload, http.StatusBadRequest, "handoff_invalid")
}

func TestHandoffVoidedByAccountChanges(t *testing.T) {
	f := newHandoffFixture(t)
	for name, change := range map[string]func(handoffAccount){
		"logout one session": func(a handoffAccount) {
			status, out := doJSON(t, f.app, http.MethodPost, "/auth/logout", `{"refresh_token":"`+a.refresh+`"}`, a.access, nil)
			if status != http.StatusOK {
				t.Fatalf("logout %d %+v", status, out)
			}
		},
		"logout all": func(a handoffAccount) {
			status, out := doJSON(t, f.app, http.MethodPost, "/auth/logout-all", "", a.access, nil)
			if status != http.StatusOK {
				t.Fatalf("logout-all %d %+v", status, out)
			}
		},
		// A password reset rewrites the hash without going through logout.
		"password change": func(a handoffAccount) {
			if err := f.db.Model(&domain.User{}).Where("id = ?", a.id).Update("password_hash", "new-hash").Error; err != nil {
				t.Fatal(err)
			}
		},
		"deactivated": func(a handoffAccount) {
			if err := f.db.Model(&domain.User{}).Where("id = ?", a.id).Update("is_active", false).Error; err != nil {
				t.Fatal(err)
			}
		},
	} {
		a := f.register(strings.ReplaceAll(name, " ", "-") + "@example.com")
		raw := f.mint(a, "")
		change(a)
		status, payload := f.exchange(raw, "")
		body, _ := payload["error"].(map[string]any)
		if status != http.StatusBadRequest || body["code"] != "handoff_invalid" {
			t.Fatalf("%s: %d %+v", name, status, payload)
		}
	}
}

func TestHandoffReturnPath(t *testing.T) {
	f := newHandoffFixture(t)
	owner := f.register("paths@example.com")
	for _, good := range []string{"/", "/check-in", "/en/routine?tab=am#top", "/be-da/phong/ABC234", "/tools/x?next=https%3A%2F%2Fevil.com"} {
		f.mint(owner, good)
	}
	// Every attempt counts against the mint limit, so change users often.
	bad := []string{
		"https://evil.com", "//evil.com", "/\\evil.com", "\\\\evil.com", "evil.com", "javascript:alert(1)",
		"/%2F%2Fevil.com", "/%5Cevil.com", "/a/../../x", "/a/%2e%2e/x", "/check-in\r\nSet-Cookie: a=b",
		"/a%0d%0a", "/%zz", "/" + strings.Repeat("a", 600),
	}
	var minter handoffAccount
	for i, path := range bad {
		if i%handoffMintRateMax == 0 {
			minter = f.register("bad" + strings.Repeat("x", i) + "@example.com")
		}
		status, _, payload := f.call("/auth/handoff",
			map[string]any{"refresh_token": minter.refresh, "return_path": path}, minter.access, "")
		body, _ := payload["error"].(map[string]any)
		if status != http.StatusBadRequest || body["code"] != "invalid_return_path" {
			t.Fatalf("%q: %d %+v", path, status, payload)
		}
	}
}

func TestHandoffRateLimits(t *testing.T) {
	f := newHandoffFixture(t)
	owner := f.register("limited@example.com")
	neighbour := f.register("neighbour@example.com")
	for range handoffMintRateMax {
		f.mint(owner, "")
	}
	status, res, payload := f.call("/auth/handoff", map[string]any{"refresh_token": owner.refresh}, owner.access, "")
	f.wantError(status, payload, http.StatusTooManyRequests, "rate_limited")
	if res.Header.Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}
	f.mint(neighbour, "")

	guess := map[string]any{"token": strings.Repeat("A", 43), "confirm": true}
	for path, max := range map[string]int{
		"/auth/handoff/exchange": handoffExchangeRateMax,
		"/auth/handoff/preview":  handoffPreviewRateMax,
	} {
		for range max {
			status, _, payload = f.call(path, guess, "", "2001:db8:1:2::1")
			f.wantError(status, payload, http.StatusBadRequest, "handoff_invalid")
		}
		// Same IPv6 /64 is one bucket. A signed-in caller does not get its own.
		status, _, payload = f.call(path, guess, neighbour.access, "2001:db8:1:2:ffff::9")
		f.wantError(status, payload, http.StatusTooManyRequests, "rate_limited")
		status, _, payload = f.call(path, guess, "", "2001:db8:1:3::1")
		f.wantError(status, payload, http.StatusBadRequest, "handoff_invalid")
	}
}

func TestHandoffExchangeIgnoresAndroidMarker(t *testing.T) {
	f := newHandoffFixture(t)
	owner := f.register("droid@example.com")
	raw := f.mint(owner, "")
	status, _, payload := doJSONRes(t, f.app, http.MethodPost, "/auth/handoff/exchange",
		`{"token":"`+raw+`","confirm":true,"client":"android"}`, "",
		map[string]string{authuc.ClientHeader: "android-app"})
	if status != http.StatusOK {
		t.Fatalf("exchange %d %+v", status, payload)
	}
	var sessions []domain.RefreshSession
	if err := f.db.Where("user_id = ?", owner.id).Find(&sessions).Error; err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 2 {
		t.Fatalf("sessions=%d", len(sessions))
	}
	for _, s := range sessions {
		if s.ClientKind != domain.RefreshClientWeb || time.Until(s.ExpiresAt) > 8*24*time.Hour {
			t.Fatalf("session %s until %s", s.ClientKind, s.ExpiresAt)
		}
	}
}

type handoffCounts struct{ created, completed int }

func (c *handoffCounts) RecordHandoff(_ context.Context, completed bool) {
	if completed {
		c.completed++
		return
	}
	c.created++
}

// The emailed-code password reset rewrites the hash, bumps password_version and
// revokes sessions. A token minted before it must die, and one minted after it
// must yield tokens that pass the version checks.
func TestHandoffAfterPasswordReset(t *testing.T) {
	f := newHandoffFixture(t)
	if err := f.db.AutoMigrate(&domain.AuthEmailCode{}); err != nil {
		t.Fatal(err)
	}
	owner := f.register("reset@example.com")
	before := f.mint(owner, "")

	var user domain.User
	if err := f.db.First(&user, "id = ?", owner.id).Error; err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("password2"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.ApplyPasswordResetTx(f.db, owner.id, string(hash), "unused", time.Now()); err != nil {
		t.Fatal(err)
	}

	status, payload := f.exchange(before, "")
	f.wantError(status, payload, http.StatusBadRequest, "handoff_invalid")
	status, _, payload = f.call("/auth/handoff", map[string]any{"refresh_token": owner.refresh}, owner.access, "")
	f.wantError(status, payload, http.StatusUnauthorized, "invalid_token")

	status, payload = doJSON(t, f.app, http.MethodPost, "/auth/login",
		`{"email":"reset@example.com","password":"password2"}`, "", nil)
	if status != http.StatusOK {
		t.Fatalf("login %d %+v", status, payload)
	}
	access, refresh := tokensFrom(t, payload)
	status, payload = f.exchange(f.mint(handoffAccount{id: owner.id, access: access, refresh: refresh}, ""), "")
	if status != http.StatusOK {
		t.Fatalf("exchange %d %+v", status, payload)
	}
	newAccess, newRefresh := tokensFrom(t, payload)
	if _, version, err := f.tok.ParseAccessTokenVersion(newAccess); err != nil || version != user.PasswordVersion+1 {
		t.Fatalf("password version %d err=%v", version, err)
	}
	if status, payload = doJSON(t, f.app, http.MethodGet, "/me", "", newAccess, nil); status != http.StatusOK {
		t.Fatalf("me %d %+v", status, payload)
	}
	if status, payload = doJSON(t, f.app, http.MethodPost, "/auth/refresh", `{"refresh_token":"`+newRefresh+`"}`, "", nil); status != http.StatusOK {
		t.Fatalf("refresh %d %+v", status, payload)
	}
}
