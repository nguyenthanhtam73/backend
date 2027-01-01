package repository

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	// ErrAuthEmailCooldown means a code for this address was requested too recently.
	ErrAuthEmailCooldown = errors.New("email code resend cooldown")
	// ErrAuthEmailRateLimited means a per-address or per-IP cap is full.
	ErrAuthEmailRateLimited = errors.New("email code rate limited")
	// ErrAuthEmailDailyCap means the whole service sent its daily maximum.
	ErrAuthEmailDailyCap = errors.New("email code daily cap reached")
	// ErrAuthEmailCodeInvalid means no live code matched.
	ErrAuthEmailCodeInvalid = errors.New("email code invalid")
	// ErrAuthEmailCodeExhausted means too many wrong codes for this address.
	ErrAuthEmailCodeExhausted = errors.New("email code attempts exhausted")
)

const (
	authEmailHour = time.Hour
	authEmailDay  = 24 * time.Hour
	// authEmailHitRetention outlives every window above.
	authEmailHitRetention = 48 * time.Hour
	// authEmailSendLock serialises changes to the daily cap.
	authEmailSendLock = "authmail:send"
)

// AuthEmailLimits are the caps on code requests and on the emails they cause.
// Cooldown and the Email and IP fields count every accepted request, whether or
// not it leads to an email, so their refusals say nothing about accounts.
type AuthEmailLimits struct {
	Cooldown    time.Duration
	EmailHourly int
	EmailDaily  int
	IPHourly    int
	IPDaily     int
	// DailySends caps emails handed to the provider in any 24 hours. The fields
	// below are shares of it, and each must be at least 1.
	DailySends int
	// LoginSends caps login codes; the rest is only usable by password reset.
	LoginSends int
	// IPSends caps the emails one IP can cause.
	IPSends int
	// NewAccountSends caps emails to one new account, NewPoolSends to all of
	// them together.
	NewAccountSends int
	NewPoolSends    int
}

// AuthEmailCodeRepository persists emailed codes and their rate limits.
type AuthEmailCodeRepository struct {
	db *gorm.DB
	// mu serialises writes on SQLite, which has no advisory locks or row locks.
	mu sync.Mutex
}

// NewAuthEmailCodeRepository returns a repository backed by db.
func NewAuthEmailCodeRepository(db *gorm.DB) *AuthEmailCodeRepository {
	return &AuthEmailCodeRepository{db: db}
}

// locked runs fn in one transaction. On Postgres the advisory keys are taken in
// the given order, so concurrent callers count each other's rows.
func (r *AuthEmailCodeRepository) locked(ctx context.Context, keys []string, fn func(tx *gorm.DB) error) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("database not configured")
	}
	postgres := r.db.Dialector.Name() == "postgres"
	if !postgres {
		r.mu.Lock()
		defer r.mu.Unlock()
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if postgres {
			for _, key := range keys {
				if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", key).Error; err != nil {
					return err
				}
			}
		}
		return fn(tx)
	})
}

// authEmailHitTimes lists hits oldest first. An empty purpose counts both.
func authEmailHitTimes(tx *gorm.DB, scope, keyHash, purpose string, since time.Time) ([]time.Time, error) {
	q := tx.Select("created_at").
		Where("scope = ? AND key_hash = ? AND created_at > ?", scope, keyHash, since)
	if purpose != "" {
		q = q.Where("purpose = ?", purpose)
	}
	var rows []domain.AuthEmailLimitHit
	if err := q.Order("created_at ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]time.Time, len(rows))
	for i := range rows {
		out[i] = rows[i].CreatedAt.UTC()
	}
	return out, nil
}

// authEmailWindowWait is how long until the window has room, or 0 if it does now.
func authEmailWindowWait(tx *gorm.DB, scope, keyHash string, limit int, window time.Duration, now time.Time) (time.Duration, error) {
	return authEmailPurposeWait(tx, scope, keyHash, "", limit, window, now)
}

func authEmailPurposeWait(tx *gorm.DB, scope, keyHash, purpose string, limit int, window time.Duration, now time.Time) (time.Duration, error) {
	times, err := authEmailHitTimes(tx, scope, keyHash, purpose, now.Add(-window))
	if err != nil || len(times) < limit {
		return 0, err
	}
	return times[len(times)-limit].Add(window).Sub(now), nil
}

func authEmailHit(scope, purpose, keyHash string, now time.Time) *domain.AuthEmailLimitHit {
	return &domain.AuthEmailLimitHit{ID: uuid.New(), Scope: scope, Purpose: purpose, KeyHash: keyHash, CreatedAt: now}
}

// ReserveRequest checks every request limit, records the request and takes a
// slot of the daily cap, so an accepted request is never refused for the cap
// later. It does not know whether the address has an account. The caller passes slot to ClaimSend,
// or to ReleaseSend when nothing will be sent. On a limit error retryAfter is
// how long the caller has to wait.
func (r *AuthEmailCodeRepository) ReserveRequest(ctx context.Context, purpose, emailHash, ipHash string, lim AuthEmailLimits, now time.Time) (slot uuid.UUID, retryAfter time.Duration, err error) {
	now = now.UTC()
	keys := []string{"authmail:email:" + emailHash, "authmail:ip:" + ipHash, authEmailSendLock}
	err = r.locked(ctx, keys, func(tx *gorm.DB) error {
		var recent []domain.AuthEmailLimitHit
		if err := tx.Select("created_at").
			Where("scope = ? AND key_hash = ? AND purpose = ? AND created_at > ?",
				domain.AuthEmailHitRequestEmail, emailHash, purpose, now.Add(-lim.Cooldown)).
			Order("created_at DESC").Limit(1).
			Find(&recent).Error; err != nil {
			return err
		}
		if len(recent) > 0 {
			retryAfter = recent[0].CreatedAt.UTC().Add(lim.Cooldown).Sub(now)
			return ErrAuthEmailCooldown
		}

		for _, w := range []struct {
			scope, key string
			limit      int
			window     time.Duration
		}{
			{domain.AuthEmailHitRequestEmail, emailHash, lim.EmailHourly, authEmailHour},
			{domain.AuthEmailHitRequestEmail, emailHash, lim.EmailDaily, authEmailDay},
			{domain.AuthEmailHitRequestIP, ipHash, lim.IPHourly, authEmailHour},
			{domain.AuthEmailHitRequestIP, ipHash, lim.IPDaily, authEmailDay},
		} {
			wait, err := authEmailWindowWait(tx, w.scope, w.key, w.limit, w.window, now)
			if err != nil {
				return err
			}
			retryAfter = max(retryAfter, wait)
		}
		if retryAfter > 0 {
			return ErrAuthEmailRateLimited
		}

		wait, err := authEmailWindowWait(tx, domain.AuthEmailHitSend, "", lim.DailySends, authEmailDay, now)
		if err != nil {
			return err
		}
		if purpose == domain.AuthEmailPurposeLogin {
			loginWait, err := authEmailPurposeWait(tx, domain.AuthEmailHitSend, "", purpose, lim.LoginSends, authEmailDay, now)
			if err != nil {
				return err
			}
			wait = max(wait, loginWait)
		}
		if wait > 0 {
			retryAfter = wait
			return ErrAuthEmailDailyCap
		}

		send := authEmailHit(domain.AuthEmailHitSend, purpose, "", now)
		slot = send.ID
		return tx.Create([]*domain.AuthEmailLimitHit{
			send,
			authEmailHit(domain.AuthEmailHitRequestEmail, purpose, emailHash, now),
			authEmailHit(domain.AuthEmailHitRequestIP, purpose, ipHash, now),
		}).Error
	})
	if err != nil {
		slot = uuid.Nil
	}
	return slot, retryAfter, err
}

// AuthEmailClaim is one email about to be handed to the provider.
type AuthEmailClaim struct {
	Slot       uuid.UUID
	Purpose    string
	EmailHash  string
	IPHash     string
	NewAccount bool
}

// Limits that ClaimSend can report as reached.
const (
	AuthEmailLimitIP             = "ip"
	AuthEmailLimitNewAccount     = "new_account"
	AuthEmailLimitNewAccountPool = "new_account_pool"
)

// AuthEmailClaimResult is what ClaimSend decided.
type AuthEmailClaimResult struct {
	// Refused names the limit that was reached. The slot is then released.
	Refused string
	// Used is how many slots of the daily cap are taken.
	Used int
	// RecipientMarks count this email against the new-account limits. Pass them
	// to ReleaseRecipient if the email is not sent.
	RecipientMarks []uuid.UUID
	// SendIPMark tracks the per-IP send cap for this attempt.
	SendIPMark uuid.UUID
}

// ClaimSend keeps the slot for this recipient if the per-IP and new-account
// limits allow it, and counts the email against each.
func (r *AuthEmailCodeRepository) ClaimSend(ctx context.Context, c AuthEmailClaim, lim AuthEmailLimits, now time.Time) (res AuthEmailClaimResult, err error) {
	now = now.UTC()
	type check struct {
		name, scope, key string
		limit            int
	}
	checks := []check{{AuthEmailLimitIP, domain.AuthEmailHitSendIP, c.IPHash, lim.IPSends}}
	if c.NewAccount {
		checks = append(checks,
			check{AuthEmailLimitNewAccount, domain.AuthEmailHitSendAccount, c.EmailHash, lim.NewAccountSends},
			check{AuthEmailLimitNewAccountPool, domain.AuthEmailHitSendNew, "", lim.NewPoolSends},
		)
	}
	err = r.locked(ctx, []string{authEmailSendLock}, func(tx *gorm.DB) error {
		for _, k := range checks {
			wait, err := authEmailWindowWait(tx, k.scope, k.key, k.limit, authEmailDay, now)
			if err != nil {
				return err
			}
			if wait > 0 {
				res.Refused = k.name
				return releaseAuthEmailSlot(tx, c.Slot)
			}
		}
		marks := []*domain.AuthEmailLimitHit{authEmailHit(domain.AuthEmailHitSendIP, c.Purpose, c.IPHash, now)}
		res.SendIPMark = marks[0].ID
		if c.NewAccount {
			account := authEmailHit(domain.AuthEmailHitSendAccount, c.Purpose, c.EmailHash, now)
			pool := authEmailHit(domain.AuthEmailHitSendNew, c.Purpose, "", now)
			marks = append(marks, account, pool)
			res.RecipientMarks = []uuid.UUID{account.ID, pool.ID}
		}
		if err := tx.Create(marks).Error; err != nil {
			return err
		}
		times, err := authEmailHitTimes(tx, domain.AuthEmailHitSend, "", "", now.Add(-authEmailDay))
		res.Used = len(times)
		return err
	})
	return res, err
}

// ReleaseRecipient undoes the new-account counts of a failed send.
// The slot of the daily cap and the IP count stay, which bounds how often a
// failing provider is called.
func (r *AuthEmailCodeRepository) ReleaseRecipient(ctx context.Context, marks []uuid.UUID) error {
	if len(marks) == 0 {
		return nil
	}
	return r.locked(ctx, []string{authEmailSendLock}, func(tx *gorm.DB) error {
		return tx.Where("id IN ?", marks).Delete(&domain.AuthEmailLimitHit{}).Error
	})
}

// CountDailyAuthSends counts AuthEmailHitSend rows since (rolling auth email budget).
func (r *AuthEmailCodeRepository) CountDailyAuthSends(ctx context.Context, since time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, fmt.Errorf("database not configured")
	}
	var n int64
	err := r.db.WithContext(ctx).
		Model(&domain.AuthEmailLimitHit{}).
		Where("scope = ? AND created_at >= ?", domain.AuthEmailHitSend, since.UTC()).
		Count(&n).Error
	return n, err
}

// ReleaseSend gives back a slot that will not be used.
func (r *AuthEmailCodeRepository) ReleaseSend(ctx context.Context, slot uuid.UUID) error {
	return r.locked(ctx, []string{authEmailSendLock}, func(tx *gorm.DB) error {
		return releaseAuthEmailSlot(tx, slot)
	})
}

// ReleaseFailedSend rolls back a reservation when the provider rejected an
// email: daily slot, resend cooldown, per-address/IP request counts, and any
// ClaimSend marks from the same attempt.
func (r *AuthEmailCodeRepository) ReleaseFailedSend(
	ctx context.Context,
	purpose, emailHash, ipHash string,
	reservedAt time.Time,
	slot uuid.UUID,
	claim AuthEmailClaimResult,
) error {
	if slot == uuid.Nil {
		return nil
	}
	reservedAt = reservedAt.UTC()
	ids := append([]uuid.UUID{slot}, claim.RecipientMarks...)
	if claim.SendIPMark != uuid.Nil {
		ids = append(ids, claim.SendIPMark)
	}
	return r.locked(ctx, []string{"authmail:email:" + emailHash, "authmail:ip:" + ipHash, authEmailSendLock}, func(tx *gorm.DB) error {
		if err := tx.Where("id IN ?", ids).Delete(&domain.AuthEmailLimitHit{}).Error; err != nil {
			return err
		}
		for _, row := range []struct {
			scope, key string
		}{
			{domain.AuthEmailHitRequestEmail, emailHash},
			{domain.AuthEmailHitRequestIP, ipHash},
		} {
			q := tx.Where("scope = ? AND key_hash = ? AND created_at = ?", row.scope, row.key, reservedAt)
			if row.scope == domain.AuthEmailHitRequestEmail {
				q = q.Where("purpose = ?", purpose)
			} else {
				q = q.Where("purpose = ?", purpose)
			}
			if err := q.Delete(&domain.AuthEmailLimitHit{}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func releaseAuthEmailSlot(tx *gorm.DB, slot uuid.UUID) error {
	return tx.Where("id = ? AND scope = ?", slot, domain.AuthEmailHitSend).Delete(&domain.AuthEmailLimitHit{}).Error
}

// ReserveVerify counts one code submission from an IP.
func (r *AuthEmailCodeRepository) ReserveVerify(ctx context.Context, ipHash string, limit int, window time.Duration, now time.Time) (retryAfter time.Duration, err error) {
	now = now.UTC()
	err = r.locked(ctx, []string{"authmail:verify:" + ipHash}, func(tx *gorm.DB) error {
		wait, err := authEmailWindowWait(tx, domain.AuthEmailHitVerifyIP, ipHash, limit, window, now)
		if err != nil {
			return err
		}
		if wait > 0 {
			retryAfter = wait
			return ErrAuthEmailRateLimited
		}
		return tx.Create(authEmailHit(domain.AuthEmailHitVerifyIP, "", ipHash, now)).Error
	})
	return retryAfter, err
}

// SaveCode stores the code for (purpose, address), replacing any previous one
// and resetting its attempt count.
func (r *AuthEmailCodeRepository) SaveCode(ctx context.Context, row *domain.AuthEmailCode) error {
	return r.locked(ctx, nil, func(tx *gorm.DB) error {
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "purpose"}, {Name: "email_hash"}},
			DoUpdates: clause.AssignmentColumns([]string{"code_hash", "attempts", "expires_at", "created_at"}),
		}).Create(row).Error
	})
}

// Redeem checks one submitted code. When match accepts the stored hash the code
// is deleted and use runs in the same transaction, so a code works at most
// once. An error from use rolls the deletion back.
//
// Two counts limit guessing. ErrAuthEmailCodeExhausted follows the wrong
// guesses for the address since its last code request within window, whether or
// not a code exists. The stored code also has its own count, which only a new
// code resets, so a request that sends nothing grants no extra guesses at it.
func (r *AuthEmailCodeRepository) Redeem(
	ctx context.Context,
	purpose, emailHash string,
	maxAttempts int,
	window time.Duration,
	now time.Time,
	match func(storedHash string) bool,
	use func(tx *gorm.DB) error,
) error {
	now = now.UTC()
	var rejected error
	err := r.locked(ctx, []string{"authmail:guess:" + purpose + ":" + emailHash}, func(tx *gorm.DB) error {
		guesses, err := authEmailWrongGuesses(tx, purpose, emailHash, now.Add(-window))
		if err != nil {
			return err
		}
		if guesses >= maxAttempts {
			rejected = ErrAuthEmailCodeExhausted
			return nil
		}

		where := func() *gorm.DB {
			return tx.Model(&domain.AuthEmailCode{}).
				Where("purpose = ? AND email_hash = ? AND expires_at > ?", purpose, emailHash, now)
		}
		spent := where().Where("attempts < ?", maxAttempts).
			UpdateColumn("attempts", gorm.Expr("attempts + 1"))
		if spent.Error != nil {
			return spent.Error
		}
		var row domain.AuthEmailCode
		if err := where().Limit(1).Find(&row).Error; err != nil {
			return err
		}
		if spent.RowsAffected == 1 && match(row.CodeHash) {
			gone := tx.Where("purpose = ? AND email_hash = ? AND code_hash = ?", purpose, emailHash, row.CodeHash).
				Delete(&domain.AuthEmailCode{})
			if gone.Error != nil {
				return gone.Error
			}
			if gone.RowsAffected == 1 {
				return use(tx)
			}
		}

		rejected = ErrAuthEmailCodeInvalid
		if guesses+1 >= maxAttempts {
			rejected = ErrAuthEmailCodeExhausted
		}
		return tx.Create(authEmailHit(domain.AuthEmailHitWrongGuess, purpose, emailHash, now)).Error
	})
	if err != nil {
		return err
	}
	return rejected
}

func authEmailWrongGuesses(tx *gorm.DB, purpose, emailHash string, since time.Time) (int, error) {
	requests, err := authEmailHitTimes(tx, domain.AuthEmailHitRequestEmail, emailHash, purpose, since)
	if err != nil {
		return 0, err
	}
	if len(requests) > 0 {
		since = requests[len(requests)-1]
	}
	guesses, err := authEmailHitTimes(tx, domain.AuthEmailHitWrongGuess, emailHash, purpose, since)
	return len(guesses), err
}

// Purge drops expired codes and hits older than every limit window.
func (r *AuthEmailCodeRepository) Purge(ctx context.Context, now time.Time) error {
	now = now.UTC()
	return r.locked(ctx, nil, func(tx *gorm.DB) error {
		if err := tx.Where("expires_at < ?", now.Add(-authEmailHour)).Delete(&domain.AuthEmailCode{}).Error; err != nil {
			return err
		}
		return tx.Where("created_at < ?", now.Add(-authEmailHitRetention)).Delete(&domain.AuthEmailLimitHit{}).Error
	})
}

// ApplyPasswordResetTx stores a new password hash, revokes every refresh
// session, invalidates issued JWTs, and drops outstanding codes.
func ApplyPasswordResetTx(tx *gorm.DB, userID uuid.UUID, passwordHash, emailHash string, at time.Time) error {
	at = at.UTC()
	res := tx.Model(&domain.User{}).Where("id = ?", userID).Updates(map[string]any{
		"password_hash":    passwordHash,
		"password_version": gorm.Expr("password_version + 1"),
		"updated_at":       at,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("password reset: user row not updated")
	}
	if err := tx.Model(&domain.RefreshSession{}).
		Where("user_id = ? AND revoked_at IS NULL", userID).
		Update("revoked_at", at).Error; err != nil {
		return err
	}
	return tx.Where("email_hash = ?", emailHash).Delete(&domain.AuthEmailCode{}).Error
}
