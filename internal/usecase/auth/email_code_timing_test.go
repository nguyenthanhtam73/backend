package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/service/email"
)

type timingMailer struct {
	err error
}

func (m *timingMailer) Configured() bool { return true }

func (m *timingMailer) Send(context.Context, email.Message) (string, error) {
	return "id", m.err
}

type timingEnv struct {
	codes   *EmailCodes
	mailer  *timingMailer
	db      *gorm.DB
	measure func(func() error) time.Duration
}

func newTimingEnv(t *testing.T) *timingEnv {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:timing_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []any{&domain.User{}, &domain.AuthEmailCode{}, &domain.AuthEmailLimitHit{}} {
		if err := db.AutoMigrate(m); err != nil {
			t.Fatal(err)
		}
	}
	mailer := &timingMailer{}
	uc := NewUsecase(repository.NewAuthRepository(db), &stubTokens{})
	codes := NewEmailCodes(uc, repository.NewAuthEmailCodeRepository(db), mailer,
		func(string) bool { return false }, "timing-test-secret", 50)

	cur := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	codes.now = func() time.Time { return cur }
	codes.sleeper = func(ctx context.Context, d time.Duration) error {
		if d <= 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			cur = cur.Add(d)
			return nil
		}
	}
	env := &timingEnv{codes: codes, mailer: mailer, db: db}
	env.measure = func(fn func() error) time.Duration {
		start := cur
		_ = fn()
		return cur.Sub(start)
	}
	return env
}

func (env *timingEnv) seedUser(t *testing.T, addr string) {
	t.Helper()
	if err := env.db.Create(&domain.User{
		ID: uuid.New(), Email: addr, Username: addr, IsActive: true,
		Provider: domain.AuthProviderLocal, CreatedAt: time.Now().UTC().Add(-48 * time.Hour),
	}).Error; err != nil {
		t.Fatal(err)
	}
}

func TestEmailCodeRequest_MinResponseSameForUnknownAndMember(t *testing.T) {
	env := newTimingEnv(t)
	ctx := context.Background()
	env.seedUser(t, "member@example.com")

	unk := env.measure(func() error {
		return env.codes.Request(ctx, domain.AuthEmailPurposeLogin, "nobody@example.com", "", "203.0.113.1")
	})
	if unk != emailCodeMinResponse {
		t.Fatalf("unknown elapsed %v want %v", unk, emailCodeMinResponse)
	}

	env.mailer.err = nil
	mem := env.measure(func() error {
		return env.codes.Request(ctx, domain.AuthEmailPurposeLogin, "member@example.com", "", "203.0.113.2")
	})
	if mem != unk {
		t.Fatalf("member %v unknown %v", mem, unk)
	}
}

func TestEmailCodeRequest_FirstSendFailurePadded(t *testing.T) {
	env := newTimingEnv(t)
	ctx := context.Background()
	env.seedUser(t, "m@example.com")
	env.mailer.err = errors.New("provider down")

	var limited *RetryAfterError
	took := env.measure(func() error {
		err := env.codes.Request(ctx, domain.AuthEmailPurposeLogin, "m@example.com", "", "203.0.113.4")
		if errors.As(err, &limited) {
			return err
		}
		return err
	})
	if limited == nil {
		t.Fatal("expected RetryAfterError")
	}
	if took != emailCodeMinResponse {
		t.Fatalf("first failure took %v", took)
	}
}

func TestEmailCodeRequest_ProviderDownWindowNotPadded(t *testing.T) {
	env := newTimingEnv(t)
	ctx := context.Background()
	env.seedUser(t, "m2@example.com")
	env.mailer.err = errors.New("provider down")
	_ = env.codes.Request(ctx, domain.AuthEmailPurposeLogin, "m2@example.com", "", "203.0.113.5")

	took := env.measure(func() error {
		return env.codes.Request(ctx, domain.AuthEmailPurposeLogin, "nobody@example.com", "", "203.0.113.6")
	})
	if took != 0 {
		t.Fatalf("outage window padded %v", took)
	}
}

func TestEmailCodeRequest_WaitHonoursCancelledContext(t *testing.T) {
	env := newTimingEnv(t)
	env.seedUser(t, "c@example.com")
	env.mailer.err = nil
	ctx, cancel := context.WithCancel(context.Background())
	env.codes.sleeper = func(ctx context.Context, d time.Duration) error {
		cancel()
		return ctx.Err()
	}
	err := env.codes.Request(ctx, domain.AuthEmailPurposeLogin, "c@example.com", "", "203.0.113.7")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}
