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
	// ErrAuthEmailCodeExhausted means the live code has no attempts left.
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

// AuthEmailLimits are the caps checked before a code request is accepted.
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
// slot of the daily cap, so an accepted request can always be sent. It does not
// know whether the address has an account. The caller passes slot to ClaimSend,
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

// Shares of the daily cap that ClaimSend can report as full.
const (
	AuthEmailShareIP             = "ip"
	AuthEmailShareNewAccount     = "new_account"
	AuthEmailShareNewAccountPool = "new_account_pool"
)

// ClaimSend keeps the slot for this recipient if the per-IP and new-account
// shares allow it. Otherwise it releases the slot and names the full share in
// refused. used is how many slots of the daily cap are taken.
func (r *AuthEmailCodeRepository) ClaimSend(ctx context.Context, c AuthEmailClaim, lim AuthEmailLimits, now time.Time) (used int, refused string, err error) {
	now = now.UTC()
	type share struct {
		name, scope, key string
		limit            int
	}
	shares := []share{{AuthEmailShareIP, domain.AuthEmailHitSendIP, c.IPHash, lim.IPSends}}
	if c.NewAccount {
		shares = append(shares,
			share{AuthEmailShareNewAccount, domain.AuthEmailHitSendAccount, c.EmailHash, lim.NewAccountSends},
			share{AuthEmailShareNewAccountPool, domain.AuthEmailHitSendNew, "", lim.NewPoolSends},
		)
	}
	err = r.locked(ctx, []string{authEmailSendLock}, func(tx *gorm.DB) error {
		marks := make([]*domain.AuthEmailLimitHit, 0, len(shares))
		for _, s := range shares {
			wait, err := authEmailWindowWait(tx, s.scope, s.key, s.limit, authEmailDay, now)
			if err != nil {
				return err
			}
			if wait > 0 {
				refused = s.name
				return releaseAuthEmailSlot(tx, c.Slot)
			}
			marks = append(marks, authEmailHit(s.scope, c.Purpose, s.key, now))
		}
		if err := tx.Create(marks).Error; err != nil {
			return err
		}
		times, err := authEmailHitTimes(tx, domain.AuthEmailHitSend, "", "", now.Add(-authEmailDay))
		used = len(times)
		return err
	})
	return used, refused, err
}

// ReleaseSend gives back a slot that will not be used.
func (r *AuthEmailCodeRepository) ReleaseSend(ctx context.Context, slot uuid.UUID) error {
	return r.locked(ctx, []string{authEmailSendLock}, func(tx *gorm.DB) error {
		return releaseAuthEmailSlot(tx, slot)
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

// Redeem spends one attempt on the live code for (purpose, address). When match
// accepts the stored hash the code is deleted and use runs in the same
// transaction, so a code works at most once. An error from use rolls the
// deletion back.
func (r *AuthEmailCodeRepository) Redeem(
	ctx context.Context,
	purpose, emailHash string,
	maxAttempts int,
	now time.Time,
	match func(storedHash string) bool,
	use func(tx *gorm.DB) error,
) error {
	now = now.UTC()
	var rejected error
	err := r.locked(ctx, nil, func(tx *gorm.DB) error {
		where := func() *gorm.DB {
			return tx.Model(&domain.AuthEmailCode{}).
				Where("purpose = ? AND email_hash = ? AND expires_at > ?", purpose, emailHash, now)
		}
		// The update locks the row until commit: concurrent guesses queue here
		// and each sees the previous one's count.
		spent := where().Where("attempts < ?", maxAttempts).
			UpdateColumn("attempts", gorm.Expr("attempts + 1"))
		if spent.Error != nil {
			return spent.Error
		}
		var row domain.AuthEmailCode
		found := where().Limit(1).Find(&row)
		if found.Error != nil {
			return found.Error
		}
		switch {
		case found.RowsAffected == 0:
			rejected = ErrAuthEmailCodeInvalid
			return nil
		case spent.RowsAffected == 0:
			rejected = ErrAuthEmailCodeExhausted
			return nil
		case !match(row.CodeHash):
			rejected = ErrAuthEmailCodeInvalid
			if row.Attempts >= maxAttempts {
				rejected = ErrAuthEmailCodeExhausted
			}
			return nil
		}
		gone := tx.Where("purpose = ? AND email_hash = ? AND code_hash = ?", purpose, emailHash, row.CodeHash).
			Delete(&domain.AuthEmailCode{})
		if gone.Error != nil {
			return gone.Error
		}
		if gone.RowsAffected != 1 {
			rejected = ErrAuthEmailCodeInvalid
			return nil
		}
		return use(tx)
	})
	if err != nil {
		return err
	}
	return rejected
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
