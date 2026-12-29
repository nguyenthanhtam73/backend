package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func getRetentionStats(t *testing.T, app *fiber.App, auth, query string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/retention-stats"+query, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(body)
}

func migrateRetention(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.AutoMigrate(
		&domain.SignupAttribution{}, &domain.RefreshSession{}, &domain.SkinCheck{}, &domain.RoutineEntry{},
		&domain.FunnelEvent{}, &domain.PaywallView{}, &domain.UsageEvent{}, &domain.CompatibilityCheck{},
		&domain.PushClickEvent{}, &domain.DailyQuestClaim{}, &domain.MascotRoomTreeWater{},
		&domain.AIQuizAnswer{}, &domain.AIWashSession{},
	); err != nil {
		t.Fatal(err)
	}
}

func TestAdminRetentionStats(t *testing.T) {
	app, db, tok := newRegistrationStatsApp(t)
	migrateRetention(t, db)
	signup := time.Now().UTC().AddDate(0, 0, -40)
	admin := seedStatsUser(t, db, adminEmail, "adminuser", signup, nil, nil, nil)
	member := seedStatsUser(t, db, "secret-member@dadiary.vn", "member", signup, nil, nil, nil)
	reviewer := seedStatsUser(t, db, "reviewer@example.com", "reviewer", signup, nil, nil, nil)
	if err := db.Create(&domain.UsageEvent{
		UserID: member.ID, Feature: domain.UsageRoutineSuggest, CreatedAt: signup.AddDate(0, 0, 1),
	}).Error; err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct {
		auth string
		want int
	}{
		"anonymous":            {"", http.StatusUnauthorized},
		"bad token":            {"Bearer nope", http.StatusUnauthorized},
		"deleted account":      {bearer(t, tok, uuid.New()), http.StatusUnauthorized},
		"member":               {bearer(t, tok, member.ID), http.StatusForbidden},
		"skin review operator": {bearer(t, tok, reviewer.ID), http.StatusForbidden},
		"admin":                {bearer(t, tok, admin.ID), http.StatusOK},
	} {
		status, body := getRetentionStats(t, app, tc.auth, "")
		if status != tc.want {
			t.Fatalf("%s: status %d %s", name, status, body)
		}
		if tc.want != http.StatusOK && strings.Contains(body, "weekly_cohorts") {
			t.Fatalf("%s: stats leaked %s", name, body)
		}
	}

	auth := bearer(t, tok, admin.ID)
	for _, query := range []string{"?weeks=0", "?weeks=53", "?weeks=abc", "?weeks=-1", "?weeks=1.5"} {
		status, body := getRetentionStats(t, app, auth, query)
		if status != http.StatusBadRequest || !strings.Contains(body, "invalid_weeks") {
			t.Fatalf("%s: %d %s", query, status, body)
		}
	}

	status, body := getRetentionStats(t, app, auth, "?weeks=52")
	var env struct {
		Success bool                    `json:"success"`
		Data    dto.AdminRetentionStats `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &env); err != nil || !env.Success || status != http.StatusOK {
		t.Fatalf("%d %s %v", status, body, err)
	}
	d1 := env.Data.Overall[0]
	if env.Data.Accounts.Included != 1 || d1.Eligible != 1 || d1.Returned != 1 || *d1.RatePct != 100 {
		t.Fatalf("%s", body)
	}
	// Aggregates only.
	for _, private := range []string{"secret-", "@", admin.ID.String(), member.ID.String(), "user_id"} {
		if strings.Contains(body, private) {
			t.Fatalf("response contains %q: %s", private, body)
		}
	}

	if err := db.Migrator().DropTable(&domain.UsageEvent{}); err != nil {
		t.Fatal(err)
	}
	status, body = getRetentionStats(t, app, auth, "")
	if status != http.StatusInternalServerError || !strings.Contains(body, "retention_stats_error") ||
		strings.Contains(body, "no such table") {
		t.Fatalf("%d %s", status, body)
	}
}
