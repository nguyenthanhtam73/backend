package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const trafficStatsPath = "/api/v1/admin/traffic-stats"

func getTrafficStats(t *testing.T, app *fiber.App, auth, query string) (int, []byte) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, trafficStatsPath+query, nil)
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
	return res.StatusCode, body
}

func migrateTraffic(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.AutoMigrate(&domain.RefreshSession{}, &domain.SignupAttribution{}, &domain.TrafficDailyCount{}); err != nil {
		t.Fatal(err)
	}
}

func TestAdminTrafficStats_RequiresAdmin(t *testing.T) {
	app, db, tok := newRegistrationStatsApp(t)
	migrateTraffic(t, db)
	now := time.Now().UTC()
	admin := seedStatsUser(t, db, adminEmail, "adminuser", now, nil, nil, nil)
	member := seedStatsUser(t, db, "member@dadiary.test", "member", now, nil, nil, nil)
	reviewer := seedStatsUser(t, db, "reviewer@example.com", "reviewer", now, nil, nil, nil)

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
		status, body := getTrafficStats(t, app, tc.auth, "?days=30")
		if status != tc.want {
			t.Fatalf("%s: status %d %s", name, status, body)
		}
		if tc.want != http.StatusOK && strings.Contains(string(body), "by_source") {
			t.Fatalf("%s: stats leaked %s", name, body)
		}
	}

	auth := bearer(t, tok, admin.ID)
	for _, query := range []string{"?days=1", "?days=31", "?days=abc", "?days=-7", "?days=7.0"} {
		status, body := getTrafficStats(t, app, auth, query)
		if status != http.StatusBadRequest || !strings.Contains(string(body), "invalid_days") {
			t.Fatalf("%s: %d %s", query, status, body)
		}
	}
}

func TestAdminTrafficStats_Aggregates(t *testing.T) {
	app, db, tok := newRegistrationStatsApp(t)
	migrateTraffic(t, db)
	repo := repository.NewTrafficRepository(db)
	today := streaktime.DateOf(time.Now())
	// The first instant of today in Vietnam.
	midnight := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, streaktime.Location).UTC()

	count := func(daysAgo int, hits int, event, source, landing, pair, tier string) {
		t.Helper()
		for range hits {
			err := repo.Increment(context.Background(), domain.TrafficDailyCount{
				Day: today.AddDate(0, 0, -daysAgo), Event: event, SourceGroup: source,
				LandingPath: landing, IngredientPair: pair, Tier: tier,
			}, false, false)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	count(0, 3, "visit", "google", "/guides/mun-an", "", "")
	count(6, 2, "visit", "direct", "/", "", "")
	count(7, 5, "visit", "social", "/pricing", "", "") // only in 30 days
	count(30, 9, "visit", "other", "/", "", "")        // in neither
	count(0, 2, "guide_view", "google", "/guides/mun-an", "", "")
	count(0, 4, "tool_use", "google", "/", "bha+retinol", "free")
	count(1, 1, "tool_use", "direct", "/", "bha+retinol", "ai")
	count(1, 2, "tool_use", "direct", "/", "aha+spf", "free")
	count(1, 1, "tool_use", "unknown", "", "", "ai")
	count(0, 1, "signup_cta_click", "google", "/", "", "")

	admin := seedStatsUser(t, db, adminEmail, "adminuser", midnight, nil, nil, nil)
	signup := func(email, source, landing string, at time.Time) {
		t.Helper()
		u := seedStatsUser(t, db, email, uuid.NewString()[:12], at, nil, nil, nil)
		if source == "" {
			return
		}
		err := repo.CreateSignupAttribution(context.Background(), &domain.SignupAttribution{
			UserID: u.ID, SourceGroup: source, LandingPath: landing,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	signup("secret-a@dadiary.test", "google", "/guides/mun-an", midnight)
	signup("secret-b@dadiary.test", "google", "/login", midnight.AddDate(0, 0, -6))
	signup("secret-c@dadiary.test", "", "", midnight.Add(-time.Second))
	signup("secret-d@dadiary.test", "social", "/pricing", midnight.AddDate(0, 0, -6).Add(-time.Second)) // only in 30 days
	signup("secret-e@dadiary.test", "social", "/pricing", midnight.AddDate(0, 0, -29).Add(-time.Second))
	signup("qa@example.com", "google", "/", midnight)
	signup("QA@Example.COM", "google", "/", midnight)
	// No attribution, registered from the app.
	app1 := seedStatsUser(t, db, "secret-app@dadiary.test", "appuser", midnight, nil, nil, nil)
	if err := db.Create(&domain.RefreshSession{
		ID: uuid.New(), UserID: app1.ID, TokenHash: "h", ExpiresAt: midnight, ClientKind: domain.RefreshClientAndroid,
	}).Error; err != nil {
		t.Fatal(err)
	}

	read := func(query string) (dto.AdminTrafficStats, string) {
		t.Helper()
		status, body := getTrafficStats(t, app, bearer(t, tok, admin.ID), query)
		if status != http.StatusOK {
			t.Fatalf("%d %s", status, body)
		}
		var env struct {
			Success bool                  `json:"success"`
			Data    dto.AdminTrafficStats `json:"data"`
		}
		if err := json.Unmarshal(body, &env); err != nil || !env.Success {
			t.Fatalf("%s: %v", body, err)
		}
		return env.Data, string(body)
	}

	week, raw := read("")
	if week.Days != 7 || week.To != today.Format(time.DateOnly) ||
		week.From != today.AddDate(0, 0, -6).Format(time.DateOnly) || week.Timezone != "Asia/Ho_Chi_Minh" {
		t.Fatalf("range %+v", week)
	}
	wantTotals := dto.AdminTrafficTotals{
		Visits: 5, Signups: 4, GuideViews: 2, ToolUsesFree: 6, ToolUsesAI: 2, SignupCTAClicks: 1,
	}
	if week.Totals != wantTotals {
		t.Fatalf("totals %+v", week.Totals)
	}
	wantSources := []dto.AdminTrafficSource{
		{SourceGroup: "google", Visits: 3, Signups: 2},
		{SourceGroup: "other_search"},
		{SourceGroup: "social"},
		{SourceGroup: "direct", Visits: 2},
		{SourceGroup: "other"},
		{SourceGroup: "unknown", Signups: 1},
		{SourceGroup: "android", Signups: 1},
	}
	if !reflect.DeepEqual(week.BySource, wantSources) {
		t.Fatalf("by_source %+v", week.BySource)
	}
	wantPages := []dto.AdminTrafficPage{
		{LandingPath: "/guides/mun-an", Visits: 3, Signups: 1},
		{LandingPath: "/", Visits: 2},
		{LandingPath: "/login", Signups: 1},
	}
	if !reflect.DeepEqual(week.TopLandingPages, wantPages) {
		t.Fatalf("pages %+v", week.TopLandingPages)
	}
	wantPairs := []dto.AdminTrafficPair{
		{IngredientA: "bha", IngredientB: "retinol", Free: 4, AI: 1, Total: 5},
		{IngredientA: "aha", IngredientB: "spf", Free: 2, Total: 2},
	}
	if !reflect.DeepEqual(week.TopIngredientPairs, wantPairs) {
		t.Fatalf("pairs %+v", week.TopIngredientPairs)
	}
	for _, private := range []string{"secret-", "@", admin.ID.String(), "user_id"} {
		if strings.Contains(raw, private) {
			t.Fatalf("response contains %q: %s", private, raw)
		}
	}

	month, _ := read("?days=30")
	if month.Days != 30 || month.Totals.Visits != 10 || month.Totals.Signups != 5 {
		t.Fatalf("month %+v", month.Totals)
	}
}

func TestAdminTrafficStats_EmptyAndUnavailable(t *testing.T) {
	db := openCompatDB(t)
	migrateTraffic(t, db)
	app := fiber.New()
	cfg := &config.Config{AdminEmails: []string{compatAdminMail}}
	tok := compatToken(t)
	Router(app, cfg, db, tok, nil)
	admin := &domain.User{Email: compatAdminMail, Username: "admin", IsActive: true}
	if err := db.Create(admin).Error; err != nil {
		t.Fatal(err)
	}
	if err := repository.NewUserRepository(db).SetCreatedAtForTest(context.Background(), admin.ID, time.Now().AddDate(-1, 0, 0)); err != nil {
		t.Fatal(err)
	}

	status, body := getTrafficStats(t, app, bearer(t, tok, admin.ID), "?days=7")
	// Empty lists are arrays, not null.
	for _, want := range []string{`"top_landing_pages":[]`, `"top_ingredient_pairs":[]`, `"visits":0`} {
		if status != http.StatusOK || !strings.Contains(string(body), want) {
			t.Fatalf("%d missing %s in %s", status, want, body)
		}
	}

	if err := db.Migrator().DropTable(&domain.TrafficDailyCount{}); err != nil {
		t.Fatal(err)
	}
	status, body = getTrafficStats(t, app, bearer(t, tok, admin.ID), "")
	if status != http.StatusInternalServerError || !strings.Contains(string(body), "traffic_stats_error") ||
		strings.Contains(string(body), "no such table") {
		t.Fatalf("%d %s", status, body)
	}
}
