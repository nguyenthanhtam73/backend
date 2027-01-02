package winback

import (
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/service/email"
)

func TestExcludeUser_PlusLocalPart(t *testing.T) {
	t.Parallel()
	u := &domain.User{Email: "ops+tag@mail.provider.test", IsActive: true}
	if ExcludeUser(u, nil) != ExcludePlusAddress {
		t.Fatalf("got %q", ExcludeUser(u, nil))
	}
}

func TestExcludeUser_ReminderSuppressed(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	addr := "real@users.fixture.net"
	u := &domain.User{
		Email:                     addr,
		IsActive:                  true,
		EmailReminderSuppressedAt: &now,
		EmailReminderHash:         email.AddressHash(addr),
	}
	if ExcludeUser(u, nil) != ExcludeReminderSuppressed {
		t.Fatalf("got %q", ExcludeUser(u, nil))
	}
}

func TestExcludeUser_SuppressedOldHashEligible(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	u := &domain.User{
		Email:                     "new@users.fixture.net",
		IsActive:                  true,
		EmailReminderSuppressedAt: &now,
		EmailReminderHash:         email.AddressHash("old@users.fixture.net"),
	}
	if ExcludeUser(u, nil) != ExcludeNone {
		t.Fatalf("changed email should clear suppression for win-back: %q", ExcludeUser(u, nil))
	}
}
