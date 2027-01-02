package repository

import (
	"context"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/service/email"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestSuppressReminderEmail_ReSuppressesWhenAddressChanges(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:suppress_"+uuid.NewString()+"?mode=memory"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&domain.User{}); err != nil {
		t.Fatal(err)
	}
	users := NewUserRepository(db)
	ctx := context.Background()
	oldAddr := "old@users.fixture.net"
	newAddr := "new@users.fixture.net"
	u := &domain.User{Email: newAddr, Username: "u", IsActive: true}
	if err := users.Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	firstAt := time.Unix(1000, 0).UTC()
	if err := users.SaveReminderEmailState(ctx, u.ID, domain.ReminderSuppressAfterRejections, email.AddressHash(oldAddr), &firstAt); err != nil {
		t.Fatal(err)
	}
	secondAt := time.Unix(2000, 0).UTC()
	if err := users.SuppressReminderEmail(ctx, u.ID, newAddr, secondAt); err != nil {
		t.Fatal(err)
	}
	loaded, err := users.GetByID(ctx, u.ID)
	if err != nil || loaded == nil {
		t.Fatalf("load: %+v err=%v", loaded, err)
	}
	if loaded.EmailReminderHash != email.AddressHash(newAddr) {
		t.Fatalf("hash=%q want %q", loaded.EmailReminderHash, email.AddressHash(newAddr))
	}
	if loaded.EmailReminderSuppressedAt == nil || !loaded.EmailReminderSuppressedAt.Equal(secondAt) {
		t.Fatalf("suppressed_at=%v want %v", loaded.EmailReminderSuppressedAt, secondAt)
	}
}
