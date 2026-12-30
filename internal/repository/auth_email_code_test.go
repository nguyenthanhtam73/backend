package repository

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/dadiary/backend/internal/domain"
)

func TestAuthEmailCodesMigrationMatchesBoot(t *testing.T) {
	up, err := os.ReadFile("../../migrations/057_auth_email_codes.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if strings.ReplaceAll(string(up), "\r\n", "\n") != authEmailCodesSQL {
		t.Fatal("migrations/057 and the boot step differ")
	}
}

func race(n int, fn func(i int)) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			fn(i)
		}()
	}
	close(start)
	wg.Wait()
}

func TestAuthEmailCodesPostgres(t *testing.T) {
	db := openDailyQuestPostgres(t)
	// Twice: boot runs this on every start.
	for range 2 {
		if err := AutoMigrate(db); err != nil {
			t.Fatal(err)
		}
	}
	if !db.Migrator().HasColumn(&domain.User{}, "password_version") {
		t.Fatal("users.password_version missing")
	}
	ctx := context.Background()
	repo := NewAuthEmailCodeRepository(db)
	now := time.Now().UTC().Truncate(time.Microsecond)
	const attempts = 5

	save := func(purpose, emailHash, codeHash string) {
		t.Helper()
		if err := repo.SaveCode(ctx, &domain.AuthEmailCode{
			Purpose: purpose, EmailHash: emailHash, CodeHash: codeHash,
			ExpiresAt: now.Add(10 * time.Minute), CreatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	redeem := func(purpose, emailHash, guess string, use func(*gorm.DB) error) error {
		if use == nil {
			use = func(*gorm.DB) error { return nil }
		}
		return repo.Redeem(ctx, purpose, emailHash, attempts, 10*time.Minute, now,
			func(stored string) bool { return stored == guess }, use)
	}

	t.Run("a code works once under concurrency", func(t *testing.T) {
		save(domain.AuthEmailPurposeLogin, "once", "right")
		var used, rejected atomic.Int32
		race(attempts, func(int) {
			err := redeem(domain.AuthEmailPurposeLogin, "once", "right", func(*gorm.DB) error {
				used.Add(1)
				return nil
			})
			if errors.Is(err, ErrAuthEmailCodeInvalid) {
				rejected.Add(1)
			} else if err != nil {
				t.Error(err)
			}
		})
		if used.Load() != 1 || rejected.Load() != attempts-1 {
			t.Fatalf("used %d rejected %d", used.Load(), rejected.Load())
		}
	})

	t.Run("concurrent guesses cannot pass the attempt cap", func(t *testing.T) {
		save(domain.AuthEmailPurposeLogin, "guess", "right")
		var compared atomic.Int32
		race(24, func(int) {
			err := repo.Redeem(ctx, domain.AuthEmailPurposeLogin, "guess", attempts, 10*time.Minute, now,
				func(string) bool { compared.Add(1); return false },
				func(*gorm.DB) error { return nil })
			if !errors.Is(err, ErrAuthEmailCodeInvalid) && !errors.Is(err, ErrAuthEmailCodeExhausted) {
				t.Error(err)
			}
		})
		if compared.Load() != attempts {
			t.Fatalf("compared %d times", compared.Load())
		}
		if err := redeem(domain.AuthEmailPurposeLogin, "guess", "right", nil); !errors.Is(err, ErrAuthEmailCodeExhausted) {
			t.Fatalf("after the cap: %v", err)
		}
		save(domain.AuthEmailPurposeLogin, "guess", "second")
		if err := db.Create(authEmailHit(domain.AuthEmailHitRequestEmail, domain.AuthEmailPurposeLogin, "guess", now)).Error; err != nil {
			t.Fatal(err)
		}
		if err := redeem(domain.AuthEmailPurposeLogin, "guess", "second", nil); err != nil {
			t.Fatalf("replacement code: %v", err)
		}
	})

	t.Run("purpose and expiry", func(t *testing.T) {
		save(domain.AuthEmailPurposeReset, "bound", "right")
		if err := redeem(domain.AuthEmailPurposeLogin, "bound", "right", nil); !errors.Is(err, ErrAuthEmailCodeInvalid) {
			t.Fatalf("other purpose: %v", err)
		}
		err := repo.Redeem(ctx, domain.AuthEmailPurposeReset, "bound", attempts, 10*time.Minute, now.Add(11*time.Minute),
			func(string) bool { return true }, func(*gorm.DB) error { return nil })
		if !errors.Is(err, ErrAuthEmailCodeInvalid) {
			t.Fatalf("expired: %v", err)
		}
	})

	t.Run("a failed use keeps the code", func(t *testing.T) {
		save(domain.AuthEmailPurposeReset, "rollback", "right")
		boom := errors.New("boom")
		if err := redeem(domain.AuthEmailPurposeReset, "rollback", "right", func(*gorm.DB) error { return boom }); !errors.Is(err, boom) {
			t.Fatal(err)
		}
		if err := redeem(domain.AuthEmailPurposeReset, "rollback", "right", nil); err != nil {
			t.Fatal(err)
		}
	})

	limits := AuthEmailLimits{
		Cooldown: time.Minute, IPHourly: 3, IPDaily: 40, EmailHourly: 5, EmailDaily: 10,
		DailySends: 100, LoginSends: 100, IPSends: 100, NewAccountSends: 2, NewPoolSends: 100,
	}

	t.Run("concurrent requests get one cooldown slot", func(t *testing.T) {
		var ok atomic.Int32
		race(12, func(i int) {
			_, _, err := repo.ReserveRequest(ctx, domain.AuthEmailPurposeLogin, "cool", "ip-"+uuid.NewString(), limits, now)
			switch {
			case err == nil:
				ok.Add(1)
			case !errors.Is(err, ErrAuthEmailCooldown):
				t.Error(err)
			}
		})
		if ok.Load() != 1 {
			t.Fatalf("accepted %d", ok.Load())
		}
	})

	t.Run("concurrent requests cannot pass the IP cap", func(t *testing.T) {
		var ok atomic.Int32
		race(12, func(int) {
			_, _, err := repo.ReserveRequest(ctx, domain.AuthEmailPurposeLogin, "e-"+uuid.NewString(), "one-ip", limits, now)
			switch {
			case err == nil:
				ok.Add(1)
			case !errors.Is(err, ErrAuthEmailRateLimited):
				t.Error(err)
			}
		})
		if ok.Load() != 3 {
			t.Fatalf("accepted %d", ok.Load())
		}
	})

	t.Run("every accepted request holds a slot it can send", func(t *testing.T) {
		if err := db.Where("1 = 1").Delete(&domain.AuthEmailLimitHit{}).Error; err != nil {
			t.Fatal(err)
		}
		capped := limits
		capped.DailySends, capped.LoginSends = 6, 4
		reserve := func(purpose string) (uuid.UUID, error) {
			slot, _, err := repo.ReserveRequest(ctx, purpose, "e-"+uuid.NewString(), "ip-"+uuid.NewString(), capped, now)
			return slot, err
		}
		var mu sync.Mutex
		var slots []uuid.UUID
		fill := func(purpose string) {
			race(16, func(int) {
				slot, err := reserve(purpose)
				switch {
				case err == nil:
					mu.Lock()
					slots = append(slots, slot)
					mu.Unlock()
				case !errors.Is(err, ErrAuthEmailDailyCap):
					t.Error(err)
				}
			})
		}
		fill(domain.AuthEmailPurposeLogin)
		if len(slots) != 4 {
			t.Fatalf("login slots %d", len(slots))
		}
		fill(domain.AuthEmailPurposeReset)
		if len(slots) != 6 {
			t.Fatalf("all slots %d", len(slots))
		}
		for i, slot := range slots {
			res, err := repo.ClaimSend(ctx, AuthEmailClaim{
				Slot: slot, Purpose: domain.AuthEmailPurposeLogin, EmailHash: "c" + uuid.NewString(), IPHash: "claim-ip-" + uuid.NewString(),
			}, capped, now)
			if err != nil || res.Refused != "" || res.Used != 6 {
				t.Fatalf("claim %d: %+v err %v", i, res, err)
			}
		}
		if err := repo.ReleaseSend(ctx, slots[0]); err != nil {
			t.Fatal(err)
		}
		if _, err := reserve(domain.AuthEmailPurposeReset); err != nil {
			t.Fatalf("released slot: %v", err)
		}
	})

	t.Run("concurrent claims cannot pass a share", func(t *testing.T) {
		if err := db.Where("1 = 1").Delete(&domain.AuthEmailLimitHit{}).Error; err != nil {
			t.Fatal(err)
		}
		shares := limits
		shares.IPSends, shares.NewPoolSends = 100, 3
		var ok atomic.Int32
		race(12, func(int) {
			slot, _, err := repo.ReserveRequest(ctx, domain.AuthEmailPurposeLogin, "n-"+uuid.NewString(), "ip-"+uuid.NewString(), shares, now)
			if err != nil {
				t.Error(err)
				return
			}
			res, err := repo.ClaimSend(ctx, AuthEmailClaim{
				Slot: slot, Purpose: domain.AuthEmailPurposeLogin, EmailHash: "n" + uuid.NewString(), IPHash: "p-" + uuid.NewString(), NewAccount: true,
			}, shares, now)
			switch {
			case err != nil:
				t.Error(err)
			case res.Refused == "":
				ok.Add(1)
			case res.Refused != AuthEmailLimitNewAccountPool:
				t.Errorf("refused %q", res.Refused)
			}
		})
		var held int64
		db.Model(&domain.AuthEmailLimitHit{}).Where("scope = ?", domain.AuthEmailHitSend).Count(&held)
		if ok.Load() != 3 || held != 3 {
			t.Fatalf("claimed %d, slots held %d", ok.Load(), held)
		}
	})

	t.Run("verify cap", func(t *testing.T) {
		var ok atomic.Int32
		race(10, func(int) {
			_, err := repo.ReserveVerify(ctx, "verify-ip", 6, time.Minute, now)
			if err == nil {
				ok.Add(1)
			} else if !errors.Is(err, ErrAuthEmailRateLimited) {
				t.Error(err)
			}
		})
		if ok.Load() != 6 {
			t.Fatalf("accepted %d", ok.Load())
		}
	})

	t.Run("password reset revokes sessions", func(t *testing.T) {
		user := &domain.User{ID: uuid.New(), Username: "reset_me", Email: "reset@example.com", PasswordHash: "old", Provider: domain.AuthProviderLocal, IsActive: true}
		if err := db.Create(user).Error; err != nil {
			t.Fatal(err)
		}
		session := &domain.RefreshSession{ID: uuid.New(), UserID: user.ID, ExpiresAt: now.Add(time.Hour)}
		if err := db.Create(session).Error; err != nil {
			t.Fatal(err)
		}
		save(domain.AuthEmailPurposeLogin, "reset-hash", "login-code")
		save(domain.AuthEmailPurposeReset, "reset-hash", "reset-code")
		if err := redeem(domain.AuthEmailPurposeReset, "reset-hash", "reset-code", func(tx *gorm.DB) error {
			return ApplyPasswordResetTx(tx, user.ID, "new", "reset-hash", now)
		}); err != nil {
			t.Fatal(err)
		}
		var got domain.User
		if err := db.First(&got, "id = ?", user.ID).Error; err != nil {
			t.Fatal(err)
		}
		if got.PasswordHash != "new" || got.PasswordVersion != 1 || !got.TokenRevoked(0) || got.TokenRevoked(1) {
			t.Fatalf("user after reset: %q %d", got.PasswordHash, got.PasswordVersion)
		}
		var live, codes int64
		db.Model(&domain.RefreshSession{}).Where("user_id = ? AND revoked_at IS NULL", user.ID).Count(&live)
		db.Model(&domain.AuthEmailCode{}).Where("email_hash = ?", "reset-hash").Count(&codes)
		if live != 0 || codes != 0 {
			t.Fatalf("live sessions %d codes %d", live, codes)
		}
	})

	t.Run("purge", func(t *testing.T) {
		if err := repo.Purge(ctx, now.Add(72*time.Hour)); err != nil {
			t.Fatal(err)
		}
		var hits, codes int64
		db.Model(&domain.AuthEmailLimitHit{}).Count(&hits)
		db.Model(&domain.AuthEmailCode{}).Count(&codes)
		if hits != 0 || codes != 0 {
			t.Fatalf("left hits=%d codes=%d", hits, codes)
		}
	})
}
