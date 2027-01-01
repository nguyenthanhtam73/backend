package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestListNewUserFunnelRows_OneRowPerUser(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:funnel_repo_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&domain.User{}, &domain.SkinProfile{}, &domain.SkinCheck{}); err != nil {
		t.Fatal(err)
	}
	since := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	created := since.Add(24 * time.Hour)
	users := 3
	snap := json.RawMessage(`{"completed_via":"onboarding_v1"}`)
	for i := 0; i < users; i++ {
		u := &domain.User{
			Email:     "funnel" + uuid.NewString()[:6] + "@dadiary.vn",
			Username:  uuid.NewString()[:10],
			IsActive:  true,
			CreatedAt: created.Add(time.Duration(i) * time.Hour),
		}
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&domain.SkinProfile{
			UserID: u.ID, SkinType: "normal", OnboardingSnapshot: snap,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := NewUserRepository(db)
	rows, err := repo.ListNewUserFunnelRows(context.Background(), since)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != users {
		t.Fatalf("rows=%d want one per user (no profile join fan-out)", len(rows))
	}
	for _, row := range rows {
		if !json.Valid(row.OnboardingSnapshot) {
			t.Fatalf("snapshot=%q", row.OnboardingSnapshot)
		}
	}
}