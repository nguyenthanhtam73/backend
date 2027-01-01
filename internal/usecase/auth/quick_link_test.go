package auth

import (
	"context"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/token"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupQuickLinks(t *testing.T) (*QuickLinks, *gorm.DB, *domain.User) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:ql_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&domain.User{}, &domain.AuthQuickLinkToken{}, &domain.RefreshSession{}); err != nil {
		t.Fatal(err)
	}
	users := repository.NewUserRepository(db)
	u := &domain.User{Email: "ql@users.fixture.net", Username: "qluser", IsActive: true}
	if err := users.Create(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	tok, err := token.NewService(config.JWTConfig{
		Secret:    "quick-link-test-secret-32b-minimum",
		AccessTTL: time.Hour, RefreshTTL: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	authSvc := NewUsecase(repository.NewAuthRepository(db), tok)
	authSvc.AttachSessions(repository.NewRefreshSessionRepository(db))
	q := NewQuickLinks(authSvc, repository.NewAuthQuickLinkRepository(db), nil)
	return q, db, u
}

func TestQuickLink_SingleUseAndSession(t *testing.T) {
	q, db, u := setupQuickLinks(t)
	raw, err := q.Mint(context.Background(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	res, err := q.Consume(context.Background(), raw, domain.RefreshClientWeb)
	if err != nil {
		t.Fatal(err)
	}
	if res.Tokens.AccessToken == "" {
		t.Fatal("expected session tokens")
	}
	_, err = q.Consume(context.Background(), raw, domain.RefreshClientWeb)
	if err == nil {
		t.Fatal("second consume should fail")
	}
	var n int64
	db.Model(&domain.AuthQuickLinkToken{}).Count(&n)
	if n != 0 {
		t.Fatalf("token row should be gone, n=%d", n)
	}
}

func TestQuickLink_Expired(t *testing.T) {
	q, _, u := setupQuickLinks(t)
	q.SetClockForTest(func() time.Time { return time.Now().Add(-25 * time.Hour) })
	raw, err := q.Mint(context.Background(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	q.SetClockForTest(time.Now)
	_, err = q.Consume(context.Background(), raw, domain.RefreshClientWeb)
	if err == nil {
		t.Fatal("expected expired")
	}
}

func TestQuickLink_HashOnlyStored(t *testing.T) {
	q, db, u := setupQuickLinks(t)
	raw, err := q.Mint(context.Background(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasColumn(&domain.AuthQuickLinkToken{}, "token") {
		t.Fatal("raw token must not be a column")
	}
	var row domain.AuthQuickLinkToken
	if err := db.First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.TokenHash == raw || row.TokenHash == "" {
		t.Fatal("stored hash must differ from raw secret")
	}
	_ = u
}
