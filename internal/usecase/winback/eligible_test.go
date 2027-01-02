package winback

import (
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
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
	u := &domain.User{Email: "real@users.fixture.net", IsActive: true, EmailReminderSuppressedAt: &now}
	if ExcludeUser(u, nil) != ExcludeReminderSuppressed {
		t.Fatalf("got %q", ExcludeUser(u, nil))
	}
}
