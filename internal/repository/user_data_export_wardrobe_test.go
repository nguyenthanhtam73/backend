package repository

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestExportBundle_IncludesWardrobeShelfFields(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:export_wardrobe_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&domain.User{},
		&domain.SkinProfile{},
		&domain.Streak{},
		&domain.SkinCheck{},
		&domain.SkinAnalysis{},
		&domain.RoutineEntry{},
		&domain.SkincareProduct{},
	); err != nil {
		t.Fatal(err)
	}
	user := &domain.User{Email: "export-shelf@test.com", Username: "export-shelf", IsActive: true}
	if err := NewUserRepository(db).Create(context.Background(), user); err != nil {
		t.Fatal(err)
	}
	months := 12
	expires := time.Date(2027, 3, 31, 0, 0, 0, 0, time.UTC)
	products := NewSkincareProductRepository(db)
	for _, p := range []*domain.SkincareProduct{
		{
			UserID:    user.ID,
			Name:      "full",
			PAOMonths: &months,
			ExpiresAt: &expires,
			UsageTime: domain.UsageTimeEvening,
			UsageTip:  "dùng buổi tối",
		},
		{UserID: user.ID, Name: "bare"},
	} {
		if err := products.Create(context.Background(), p); err != nil {
			t.Fatal(err)
		}
	}

	got, err := NewUserDataRepository(db).ExportBundle(context.Background(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Wardrobe) != 2 {
		t.Fatalf("wardrobe: %+v", got.Wardrobe)
	}
	for _, item := range got.Wardrobe {
		raw, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		if item.Name == "bare" {
			if string(raw) != `{"name":"bare"}` {
				t.Fatalf("bare item: %s", raw)
			}
			continue
		}
		for _, want := range []string{
			`"pao_months":12`,
			`"expires_at":"2027-03-31"`,
			`"usage_time":"evening"`,
			`"usage_tip":"dùng buổi tối"`,
		} {
			if !strings.Contains(string(raw), want) {
				t.Fatalf("missing %s in %s", want, raw)
			}
		}
	}
}
