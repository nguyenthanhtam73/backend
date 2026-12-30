package repository

import (
	"context"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
)

func TestAuthHandoffMigrationMatchesBoot(t *testing.T) {
	up, err := os.ReadFile("../../migrations/060_auth_handoff_tokens.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if strings.ReplaceAll(string(up), "\r\n", "\n") != authHandoffSQL {
		t.Fatal("migrations/060 and the boot step differ")
	}
	down, err := os.ReadFile("../../migrations/060_auth_handoff_tokens.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(down), "DROP TABLE IF EXISTS auth_handoff_tokens") {
		t.Fatal("down migration does not drop the table")
	}
}

// TestAuthHandoffPostgres runs the boot migration twice, then the upsert and
// the single-use delete under concurrency.
func TestAuthHandoffPostgres(t *testing.T) {
	db := openDailyQuestPostgres(t)
	for range 2 {
		if err := AutoMigrate(db); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	repo := NewAuthHandoffRepository(db)
	userID := uuid.New()
	t.Cleanup(func() { _ = repo.DeleteForUser(ctx, userID) })

	now := time.Now().UTC()
	row := func(hash string) *domain.AuthHandoffToken {
		return &domain.AuthHandoffToken{
			UserID: userID, TokenHash: hash, CredentialHash: "c", ReturnPath: "/check-in",
			ExpiresAt: now.Add(2 * time.Minute), CreatedAt: now,
		}
	}
	oldHash := strings.ReplaceAll(uuid.NewString(), "-", "")
	newHash := strings.ReplaceAll(uuid.NewString(), "-", "")
	for _, h := range []string{oldHash, newHash} {
		if err := repo.Replace(ctx, row(h)); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := repo.FindActive(ctx, oldHash, now); err != nil || got != nil {
		t.Fatalf("replaced token still found: %v %v", got, err)
	}
	got, err := repo.FindActive(ctx, newHash, now)
	if err != nil || got == nil || got.ReturnPath != "/check-in" {
		t.Fatalf("active token: %+v %v", got, err)
	}
	if got, err := repo.FindActive(ctx, newHash, now.Add(3*time.Minute)); err != nil || got != nil {
		t.Fatalf("expired token found: %v %v", got, err)
	}
	if ok, err := repo.Consume(ctx, newHash, now.Add(3*time.Minute)); err != nil || ok {
		t.Fatalf("expired token consumed: %v %v", ok, err)
	}

	var won atomic.Int32
	var wg sync.WaitGroup
	for range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := repo.Consume(ctx, newHash, now)
			if err != nil {
				t.Error(err)
			}
			if ok {
				won.Add(1)
			}
		}()
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("winners=%d", won.Load())
	}

	sessionID, refreshHash := uuid.New(), strings.Repeat("cd", 32)
	sessions := NewRefreshSessionRepository(db)
	if err := sessions.Create(ctx, &domain.RefreshSession{
		ID: sessionID, UserID: userID, TokenHash: refreshHash, ExpiresAt: now.Add(time.Hour),
	}); err != nil {
		// Some local databases carry the account-deletion test's foreign key.
		t.Skipf("cannot add a session without a user row: %v", err)
	}
	t.Cleanup(func() { db.Unscoped().Where("id = ?", sessionID).Delete(&domain.RefreshSession{}) })
	if ok, err := repo.HasActiveRefreshSession(ctx, userID, refreshHash, now); err != nil || !ok {
		t.Fatalf("live session: %v %v", ok, err)
	}
	if ok, err := repo.HasActiveRefreshSession(ctx, uuid.New(), refreshHash, now); err != nil || ok {
		t.Fatalf("other user: %v %v", ok, err)
	}
	if err := sessions.RevokeByID(ctx, sessionID, now); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.HasActiveRefreshSession(ctx, userID, refreshHash, now); err != nil || ok {
		t.Fatalf("revoked session: %v %v", ok, err)
	}
}
