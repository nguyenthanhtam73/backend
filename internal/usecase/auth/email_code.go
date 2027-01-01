package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/service/email"
)

// Emailed-code policy. The limits are enforced in the database, so a restart
// does not reset them.
const (
	EmailCodeLength         = 6
	EmailCodeTTL            = 10 * time.Minute
	EmailCodeResendCooldown = time.Minute
	EmailCodeMaxAttempts    = 5

	EmailCodePerEmailHourly = 5
	EmailCodePerEmailDaily  = 10
	EmailCodePerIPHourly    = 15
	EmailCodePerIPDaily     = 40

	EmailCodeVerifyPerIP  = 30
	EmailCodeVerifyWindow = 15 * time.Minute

	// DefaultEmailCodeDailyCap is small because reminder email shares the same
	// Resend account. Override with DADIARY_AUTH_EMAIL_DAILY_CAP.
	DefaultEmailCodeDailyCap = 20

	// Shares of the daily cap, in percent. Registration is open and does not
	// verify addresses, so no one group may use all of it.
	emailCodeResetPercent   = 60 // kept for password reset
	emailCodeIPPercent      = 25 // most one IP can cause
	emailCodeNewPoolPercent = 40 // most all new accounts can use together

	EmailCodeNewAccountAge   = 24 * time.Hour
	EmailCodeNewAccountDaily = 3

	// bcrypt refuses longer passwords.
	maxPasswordBytes = 72

	emailCodeDeliveryTimeout = 30 * time.Second
	// emailCodeMinResponse pads successful code requests so send latency does not
	// reveal whether an address has an account.
	emailCodeMinResponse = 1500 * time.Millisecond
)

var (
	ErrEmailCodeUnavailable = errors.New("email code unavailable")
	ErrInvalidCode          = errors.New("invalid or expired code")
	ErrCodeAttempts         = errors.New("code attempts exceeded")
	ErrInvalidPassword      = errors.New("invalid password")
	ErrCodeCooldown         = errors.New("code requested too recently")
	ErrCodeRateLimited      = errors.New("code rate limited")
	ErrCodeDailyLimit       = errors.New("code daily limit reached")
	ErrEmailSendFailed      = errors.New("email send failed")
)

const (
	EmailSendFailedMessageVI = "Chưa gửi được mã, thử lại sau ít phút nhé."
	EmailSendFailedMessageEN = "We couldn't send the code. Please try again in a few minutes."
)

// RetryAfterError is a limit error that says how long to wait.
type RetryAfterError struct {
	Err   error
	After time.Duration
}

func (e *RetryAfterError) Error() string { return e.Err.Error() }

func (e *RetryAfterError) Unwrap() error { return e.Err }

func codeUnavailable() error {
	return domain.Wrap(ErrEmailCodeUnavailable, http.StatusServiceUnavailable, "email_code_unavailable",
		"Gửi mã qua email đang tạm ngưng. Bạn đăng nhập bằng mật khẩu nhé.")
}

func invalidCode() error {
	return domain.Wrap(ErrInvalidCode, http.StatusBadRequest, "invalid_code",
		"Mã chưa đúng hoặc đã hết hạn. Bạn kiểm tra lại hoặc gửi mã mới nhé.")
}

func codeLimitError(sentinel error, after time.Duration) error {
	code, message := "code_rate_limited", "Bạn thử nhiều lần quá. Đợi một lúc rồi thử lại nhé."
	switch sentinel {
	case ErrCodeCooldown:
		code, message = "code_cooldown", "Bạn vừa yêu cầu mã. Đợi một chút rồi gửi lại nhé."
	case ErrCodeDailyLimit:
		code, message = "code_daily_limit", "Hôm nay hệ thống đã gửi hết lượt mã. Bạn đăng nhập bằng mật khẩu hoặc thử lại sau nhé."
	}
	return &RetryAfterError{Err: domain.Wrap(sentinel, http.StatusTooManyRequests, code, message), After: after}
}

func emailSendFailed(locale string, after time.Duration) error {
	msg := EmailSendFailedMessageVI
	if EmailCodeLocale(locale) == "en" {
		msg = EmailSendFailedMessageEN
	}
	return &RetryAfterError{
		Err:   domain.Wrap(ErrEmailSendFailed, http.StatusServiceUnavailable, "email_send_failed", msg),
		After: after,
	}
}

// EmailCodeLocale normalises the request locale for emailed-code API copy.
func EmailCodeLocale(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "en":
		return "en"
	default:
		return "vi"
	}
}

// EmailCodes is the passwordless login and password reset flow. It only ever
// acts on existing accounts and never creates one.
type EmailCodes struct {
	auth   *Service
	store  *repository.AuthEmailCodeRepository
	mailer email.Sender
	// excluded reports accounts that keep password-only login (admins).
	excluded func(email string) bool
	key      []byte
	limits   repository.AuthEmailLimits
	now      func() time.Time
	sleeper  func(context.Context, time.Duration) error

	warnMu     sync.Mutex
	halfWarned time.Time

	// providerDownUntil blocks every code request after an ESP failure for the
	// same duration as retry_after. That way a failure for a known account looks
	// like a failure for an unknown address, and the service stops hammering
	// Resend until the window expires or a send succeeds.
	providerMu        sync.Mutex
	providerDownUntil time.Time
}

// NewEmailCodes wires the flow. secret is the server secret the code HMAC key
// is derived from. dailyCap <= 0 uses DefaultEmailCodeDailyCap.
func NewEmailCodes(
	auth *Service,
	store *repository.AuthEmailCodeRepository,
	mailer email.Sender,
	excluded func(email string) bool,
	secret string,
	dailyCap int,
) *EmailCodes {
	if dailyCap <= 0 {
		dailyCap = DefaultEmailCodeDailyCap
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("dadiary/auth-email-code/v1"))
	return &EmailCodes{
		auth:     auth,
		store:    store,
		mailer:   mailer,
		excluded: excluded,
		key:      mac.Sum(nil),
		limits:   emailCodeLimits(dailyCap),
		now:      time.Now,
		sleeper:  emailCodeSleep,
	}
}

func emailCodeSleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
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

func (e *EmailCodes) waitMinResponse(ctx context.Context, started time.Time) error {
	if e == nil || e.sleeper == nil {
		return nil
	}
	elapsed := e.now().Sub(started)
	if remain := emailCodeMinResponse - elapsed; remain > 0 {
		return e.sleeper(ctx, remain)
	}
	return nil
}

func emailCodeLimits(dailyCap int) repository.AuthEmailLimits {
	share := func(percent int) int { return max(1, dailyCap*percent/100) }
	return repository.AuthEmailLimits{
		Cooldown:        EmailCodeResendCooldown,
		EmailHourly:     EmailCodePerEmailHourly,
		EmailDaily:      EmailCodePerEmailDaily,
		IPHourly:        EmailCodePerIPHourly,
		IPDaily:         EmailCodePerIPDaily,
		DailySends:      dailyCap,
		LoginSends:      dailyCap - dailyCap*emailCodeResetPercent/100,
		IPSends:         share(emailCodeIPPercent),
		NewAccountSends: EmailCodeNewAccountDaily,
		NewPoolSends:    share(emailCodeNewPoolPercent),
	}
}

// SetClockForTest replaces the clock.
func (e *EmailCodes) SetClockForTest(now func() time.Time) { e.now = now }

// SetSleeperForTest replaces the min-response wait (use a no-op in handler tests).
func (e *EmailCodes) SetSleeperForTest(sleep func(context.Context, time.Duration) error) {
	if e != nil && sleep != nil {
		e.sleeper = sleep
	}
}

// Enabled reports whether codes can be emailed.
func (e *EmailCodes) Enabled() bool {
	return e != nil && e.auth != nil && e.auth.repo != nil && e.auth.tokens != nil &&
		e.store != nil && e.excluded != nil && e.mailer != nil && e.mailer.Configured()
}

// Wait is kept for router shutdown; sends are synchronous on Request.
func (e *EmailCodes) Wait() {}

// Request accepts a code request. Unknown or ineligible addresses and provider-side
// send failures on the first attempt return 200 after a minimum wait. While the
// shared outage window is open, every address gets 503 without calling the provider.
func (e *EmailCodes) Request(ctx context.Context, purpose, rawEmail, locale, clientIP string) error {
	started := e.now()
	if !e.Enabled() {
		return codeUnavailable()
	}
	if after, down := e.providerDown(); down {
		return emailSendFailed(locale, after)
	}
	addr, err := codeEmail(rawEmail)
	if err != nil {
		return err
	}
	ipHash := e.ipHash(clientIP)
	requestedAt := e.now().UTC()
	slot, retryAfter, err := e.store.ReserveRequest(ctx, purpose, email.AddressHash(addr), ipHash, e.limits, requestedAt)
	switch {
	case errors.Is(err, repository.ErrAuthEmailCooldown):
		return codeLimitError(ErrCodeCooldown, retryAfter)
	case errors.Is(err, repository.ErrAuthEmailRateLimited):
		return codeLimitError(ErrCodeRateLimited, retryAfter)
	case errors.Is(err, repository.ErrAuthEmailDailyCap):
		slog.Warn("auth email code: daily cap reached, request refused", "purpose", purpose, "cap", e.limits.DailySends)
		return codeLimitError(ErrCodeDailyLimit, retryAfter)
	case err != nil:
		return appDatabase(err)
	}
	attempted, sendErr := e.fulfill(ctx, purpose, addr, locale, ipHash, slot, requestedAt)
	if sendErr != nil {
		if email.OpensAuthCodeProviderBreaker(sendErr) {
			e.setProviderDown(email.ProviderBreakerRetryAfter(sendErr))
			slog.Error("auth email code: provider send failed",
				"purpose", purpose,
				"status", email.StatusOf(sendErr),
				"resend_error", email.ResendName(sendErr),
			)
		} else if email.AuthCodeSendFailureRecipient(sendErr) {
			slog.Info("auth email code: send rejected",
				"purpose", purpose,
				"status", email.StatusOf(sendErr),
				"resend_error", email.ResendName(sendErr),
			)
		} else {
			slog.Warn("auth email code: send rejected (unknown client error, treating as recipient)",
				"purpose", purpose,
				"status", email.StatusOf(sendErr),
				"resend_error", email.ResendName(sendErr),
			)
		}
		if err := e.waitMinResponse(ctx, started); err != nil {
			return err
		}
		if err := e.store.Purge(ctx, e.now()); err != nil {
			slog.Warn("auth email code: purge failed", "err_type", fmt.Sprintf("%T", err))
		}
		return nil
	}
	if !attempted {
		if err := e.store.ReleaseSend(ctx, slot); err != nil {
			slog.Warn("auth email code: release failed", "purpose", purpose, "err_type", fmt.Sprintf("%T", err))
		}
	}
	if err := e.store.Purge(ctx, e.now()); err != nil {
		slog.Warn("auth email code: purge failed", "err_type", fmt.Sprintf("%T", err))
	}
	if err := e.waitMinResponse(ctx, started); err != nil {
		return err
	}
	return nil
}

func (e *EmailCodes) fulfill(ctx context.Context, purpose, addr, locale, ipHash string, slot uuid.UUID, requestedAt time.Time) (attempted bool, sendErr error) {
	ctx, cancel := context.WithTimeout(ctx, emailCodeDeliveryTimeout)
	defer cancel()
	return e.sendCode(ctx, purpose, addr, locale, ipHash, slot, requestedAt)
}

// sendCode emails a new code when the address belongs to an eligible account and
// no limit is reached. The stored code is replaced only after the provider
// accepts the email, so a request that sends nothing leaves the previous code
// working. attempted is true when the provider was called. sendErr is set only
// on a provider failure. The code is never logged.
func (e *EmailCodes) sendCode(ctx context.Context, purpose, addr, locale, ipHash string, slot uuid.UUID, requestedAt time.Time) (attempted bool, sendErr error) {
	user, err := e.auth.repo.GetByEmail(ctx, addr)
	if err != nil {
		slog.Error("auth email code: user lookup failed", "purpose", purpose, "err_type", fmt.Sprintf("%T", err))
		return false, nil
	}
	if !e.eligible(user) {
		return false, nil
	}
	emailHash := email.AddressHash(addr)
	if user.EmailAddressRejected(emailHash) {
		slog.Info("auth email code: address was rejected as invalid, not sent", "purpose", purpose)
		return false, nil
	}
	code, err := newEmailCode()
	if err != nil {
		slog.Error("auth email code: random source failed", "purpose", purpose)
		return false, nil
	}
	now := e.now()
	claim, err := e.store.ClaimSend(ctx, repository.AuthEmailClaim{
		Slot: slot, Purpose: purpose, EmailHash: emailHash, IPHash: ipHash,
		NewAccount: requestedAt.Sub(user.CreatedAt) < EmailCodeNewAccountAge,
	}, e.limits, now)
	if err != nil {
		slog.Error("auth email code: claim send failed", "purpose", purpose, "err_type", fmt.Sprintf("%T", err))
		return false, nil
	}
	if claim.Refused != "" {
		slog.Warn("auth email code: send limit reached, not sent", "purpose", purpose, "limit", claim.Refused)
		return false, nil
	}
	e.warnHalfCap(claim.Used, now)

	if sendErr = e.send(ctx, purpose, locale, user.Email, code); sendErr != nil {
		if err := e.store.ReleaseFailedSend(ctx, purpose, emailHash, ipHash, requestedAt, slot, claim); err != nil {
			slog.Warn("auth email code: release failed", "purpose", purpose, "err_type", fmt.Sprintf("%T", err))
		}
		return true, sendErr
	}
	e.clearProviderDown()
	if err := e.store.SaveCode(ctx, &domain.AuthEmailCode{
		Purpose:   purpose,
		EmailHash: emailHash,
		CodeHash:  e.codeHash(purpose, emailHash, code),
		ExpiresAt: requestedAt.Add(EmailCodeTTL),
		CreatedAt: requestedAt,
	}); err != nil {
		slog.Error("auth email code: sent code could not be stored", "purpose", purpose, "err_type", fmt.Sprintf("%T", err))
	}
	return true, nil
}

func (e *EmailCodes) providerDown() (time.Duration, bool) {
	if e == nil {
		return 0, false
	}
	e.providerMu.Lock()
	until := e.providerDownUntil
	e.providerMu.Unlock()
	if until.IsZero() {
		return 0, false
	}
	now := e.now()
	if !now.Before(until) {
		return 0, false
	}
	return until.Sub(now), true
}

func (e *EmailCodes) setProviderDown(after time.Duration) {
	if e == nil || after <= 0 {
		return
	}
	e.providerMu.Lock()
	e.providerDownUntil = e.now().Add(after)
	e.providerMu.Unlock()
}

func (e *EmailCodes) clearProviderDown() {
	if e == nil {
		return
	}
	e.providerMu.Lock()
	e.providerDownUntil = time.Time{}
	e.providerMu.Unlock()
}

// warnHalfCap warns once a day when half the daily cap is taken.
func (e *EmailCodes) warnHalfCap(used int, now time.Time) {
	if used*2 < e.limits.DailySends {
		return
	}
	e.warnMu.Lock()
	defer e.warnMu.Unlock()
	if now.Sub(e.halfWarned) < 24*time.Hour {
		return
	}
	e.halfWarned = now
	slog.Warn("auth email code: half of daily cap used", "used", used, "cap", e.limits.DailySends)
}

func (e *EmailCodes) send(ctx context.Context, purpose, locale, to, code string) error {
	tpl := email.BuildCodeTemplate(email.CodeKind(purpose), locale, code, int(EmailCodeTTL/time.Minute))
	_, err := e.mailer.Send(ctx, email.Message{
		To:      to,
		Subject: tpl.Subject,
		Text:    tpl.Text,
		HTML:    tpl.HTML,
		// A unique reference keeps mail apps from folding a new code under an
		// older message in the same thread.
		Headers: map[string]string{"X-Entity-Ref-ID": uuid.NewString(), "Auto-Submitted": "auto-generated"},
		Quiet:   true,
	})
	return err
}

// Login exchanges a login code for the same session a password login returns.
func (e *EmailCodes) Login(ctx context.Context, rawEmail, code, clientKind, clientIP string) (Result, error) {
	if !e.Enabled() {
		return Result{}, codeUnavailable()
	}
	var user *domain.User
	err := e.redeem(ctx, domain.AuthEmailPurposeLogin, rawEmail, code, clientIP, nil,
		func(tx *gorm.DB, addr, _ string) error {
			found, err := repository.NewUserRepository(tx).GetByEmail(ctx, addr)
			if err != nil {
				return err
			}
			if e.eligible(found) {
				user = found
			}
			return nil
		})
	if err != nil {
		return Result{}, err
	}
	if user == nil {
		return Result{}, invalidCode()
	}
	return e.auth.issueResult(ctx, user, clientKind)
}

// ResetPassword sets a new password with a reset code, revokes every refresh
// session, and invalidates access tokens issued before now. It does not sign
// the caller in.
func (e *EmailCodes) ResetPassword(ctx context.Context, rawEmail, code, newPassword, clientIP string) error {
	if !e.Enabled() {
		return codeUnavailable()
	}
	// Same trim as register and login.
	password := strings.TrimSpace(newPassword)
	checkPassword := func() error {
		if len(password) < minPasswordLen {
			return domain.Wrap(ErrInvalidPassword, http.StatusBadRequest, "invalid_password",
				fmt.Sprintf("Mật khẩu cần ít nhất %d ký tự.", minPasswordLen))
		}
		if len(password) > maxPasswordBytes {
			return domain.Wrap(ErrInvalidPassword, http.StatusBadRequest, "invalid_password",
				"Mật khẩu dài quá, bạn chọn mật khẩu ngắn hơn nhé.")
		}
		return nil
	}
	done := false
	err := e.redeem(ctx, domain.AuthEmailPurposeReset, rawEmail, code, clientIP, checkPassword,
		func(tx *gorm.DB, addr, emailHash string) error {
			user, err := repository.NewUserRepository(tx).GetByEmail(ctx, addr)
			if err != nil {
				return err
			}
			if !e.eligible(user) {
				return nil
			}
			hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
			if err != nil {
				return err
			}
			if err := repository.ApplyPasswordResetTx(tx, user.ID, string(hash), emailHash, e.now()); err != nil {
				return err
			}
			done = true
			return nil
		})
	if err != nil {
		return err
	}
	if !done {
		return invalidCode()
	}
	return nil
}

// redeem validates the input, spends one attempt, and runs use when the code
// matches. precheck rejects bad input without spending an attempt.
func (e *EmailCodes) redeem(
	ctx context.Context,
	purpose, rawEmail, rawCode, clientIP string,
	precheck func() error,
	use func(tx *gorm.DB, addr, emailHash string) error,
) error {
	addr, err := codeEmail(rawEmail)
	if err != nil {
		return err
	}
	code, ok := normalizeEmailCode(rawCode)
	if !ok {
		return invalidCode()
	}
	if precheck != nil {
		if err := precheck(); err != nil {
			return err
		}
	}
	now := e.now()
	retryAfter, err := e.store.ReserveVerify(ctx, e.ipHash(clientIP), EmailCodeVerifyPerIP, EmailCodeVerifyWindow, now)
	if errors.Is(err, repository.ErrAuthEmailRateLimited) {
		return codeLimitError(ErrCodeRateLimited, retryAfter)
	}
	if err != nil {
		return appDatabase(err)
	}
	emailHash := email.AddressHash(addr)
	want := []byte(e.codeHash(purpose, emailHash, code))
	err = e.store.Redeem(ctx, purpose, emailHash, EmailCodeMaxAttempts, EmailCodeTTL, now,
		func(stored string) bool { return hmac.Equal([]byte(stored), want) },
		func(tx *gorm.DB) error { return use(tx, addr, emailHash) },
	)
	switch {
	case errors.Is(err, repository.ErrAuthEmailCodeInvalid):
		return invalidCode()
	case errors.Is(err, repository.ErrAuthEmailCodeExhausted):
		return domain.Wrap(ErrCodeAttempts, http.StatusTooManyRequests, "code_attempts_exceeded",
			"Bạn nhập sai quá nhiều lần. Bạn gửi mã mới nhé.")
	case err != nil:
		return appDatabase(err)
	}
	return nil
}

// eligible reports whether the account may use emailed codes.
func (e *EmailCodes) eligible(u *domain.User) bool {
	if u == nil || !u.IsActive {
		return false
	}
	if u.Provider != "" && u.Provider != domain.AuthProviderLocal {
		return false
	}
	return !e.excluded(u.Email)
}

func (e *EmailCodes) mac(parts ...string) string {
	mac := hmac.New(sha256.New, e.key)
	mac.Write([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(mac.Sum(nil))
}

func (e *EmailCodes) codeHash(purpose, emailHash, code string) string {
	return e.mac("code", purpose, emailHash, code)
}

// ipHash keys the IP caps without storing the address. IPv6 clients are
// grouped by /64, which is what one subscriber normally controls.
func (e *EmailCodes) ipHash(raw string) string {
	ip := raw
	if parsed := net.ParseIP(raw); parsed != nil {
		if parsed.To4() == nil {
			parsed = parsed.Mask(net.CIDRMask(64, 128))
		}
		ip = parsed.String()
	}
	return e.mac("ip", ip)
}

func codeEmail(raw string) (string, error) {
	addr := normalizeEmail(raw)
	if accountEmailHasStrangeRunes(addr) || !validAccountEmail(addr) {
		return "", appInvalidEmail()
	}
	return addr, nil
}

// normalizeEmailCode accepts the digits with the spaces or dashes a paste may add.
func normalizeEmailCode(raw string) (string, bool) {
	code := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' {
			return -1
		}
		return r
	}, raw)
	if len(code) != EmailCodeLength {
		return "", false
	}
	for i := 0; i < len(code); i++ {
		if code[i] < '0' || code[i] > '9' {
			return "", false
		}
	}
	return code, true
}

func newEmailCode() (string, error) {
	limit := new(big.Int).Exp(big.NewInt(10), big.NewInt(EmailCodeLength), nil)
	n, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%0*d", EmailCodeLength, n.Int64()), nil
}
