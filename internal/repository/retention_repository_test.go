package repository

import (
	"context"
	"encoding/json"
	"maps"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestRetentionRepository_SQLite(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:retention_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(
		&domain.User{}, &domain.SignupAttribution{}, &domain.RefreshSession{}, &domain.SkinCheck{},
		&domain.RoutineEntry{}, &domain.FunnelEvent{}, &domain.PaywallView{}, &domain.UsageEvent{},
		&domain.CompatibilityCheck{}, &domain.PushClickEvent{}, &domain.DailyQuestClaim{},
		&domain.MascotRoomTreeWater{}, &domain.AIQuizAnswer{}, &domain.AIWashSession{},
	); err != nil {
		t.Fatal(err)
	}
	testRetentionRepository(t, db)
}

// TestRetentionRepository_Postgres runs the same rows against the schema the
// server boots, on the database production uses.
func TestRetentionRepository_Postgres(t *testing.T) {
	db := openDailyQuestPostgres(t)
	if err := AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	// The session time zone must not move a day.
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.Exec("SET TIME ZONE 'America/New_York'").Error; err != nil {
		t.Fatal(err)
	}
	testRetentionRepository(t, db)
}

func testRetentionRepository(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	create := func(row any) {
		t.Helper()
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("%T: %v", row, err)
		}
	}
	newUser := func(name string) *domain.User {
		u := &domain.User{Email: name + "@dadiary.vn", Username: name, IsActive: true}
		create(u)
		return u
	}

	// 00:30 on 2 November in Vietnam is still 1 November in UTC.
	at := time.Date(2026, 11, 1, 17, 30, 0, 0, time.UTC)
	const atDay = "2026-11-02"
	day := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	ticked := json.RawMessage(`[{"title":"Sữa rửa mặt","completed":true}]`)
	unticked := json.RawMessage(`[{"title":"Sữa rửa mặt","completed":false}]`)

	user := newUser("active")
	id := user.ID
	signals := map[string]func(userID uuid.UUID){
		"skin_checks": func(u uuid.UUID) {
			create(&domain.SkinCheck{UserID: u, ImageURLs: json.RawMessage(`[]`), CheckDate: day})
		},
		"routine_entries": func(u uuid.UUID) {
			create(&domain.RoutineEntry{UserID: u, RoutineDate: day, Morning: ticked})
		},
		"refresh_sessions": func(u uuid.UUID) {
			create(&domain.RefreshSession{UserID: u, ID: uuid.New(), TokenHash: "h", ExpiresAt: at, CreatedAt: at, ClientKind: "web"})
		},
		"funnel_events": func(u uuid.UUID) {
			create(&domain.FunnelEvent{UserID: &u, SessionID: "s", Event: domain.FunnelCheckinPageView, Path: "/check-in", ClientTS: at, ServerTS: at})
		},
		"paywall_views": func(u uuid.UUID) {
			create(&domain.PaywallView{UserID: &u, Surface: domain.PaywallSurfacePricing, CreatedAt: at})
		},
		"usage_events": func(u uuid.UUID) {
			create(&domain.UsageEvent{UserID: u, Feature: domain.UsageRoutineSuggest, CreatedAt: at})
		},
		"compatibility_checks": func(u uuid.UUID) {
			create(&domain.CompatibilityCheck{ID: uuid.New(), UserID: u, Status: domain.CompatibilityCompleted, CreatedAt: at})
		},
		"push_click_events": func(u uuid.UUID) {
			create(&domain.PushClickEvent{UserID: u, IdempotencyKey: "k", ClickedAt: at, CreatedAt: at})
		},
		"daily_quest_claims": func(u uuid.UUID) {
			create(&domain.DailyQuestClaim{UserID: u, Day: atDay, Session: domain.DailyQuestSessionMorning, CreatedAt: at})
		},
		"mascot_room_tree_waters": func(u uuid.UUID) {
			create(&domain.MascotRoomTreeWater{RoomCode: "ABC123", UserID: u, VNDate: atDay, CreatedAt: at})
		},
		"ai_quiz_answers": func(u uuid.UUID) {
			create(&domain.AIQuizAnswer{UserID: u, Day: atDay, QuestionID: "q", HostPersona: "a", CreatedAt: at})
		},
		"ai_wash_sessions": func(u uuid.UUID) {
			create(&domain.AIWashSession{ID: uuid.New(), UserID: u, Persona: "a", StartedAt: at, TargetSeconds: 60, MinSeconds: 30})
		},
	}
	if len(signals) != len(retentionSignals) {
		t.Fatalf("test covers %d signals, the query has %d", len(signals), len(retentionSignals))
	}

	repo := NewRetentionRepository(db)
	read := func() map[uuid.UUID]map[string]int {
		t.Helper()
		rows, err := repo.ActivityDays(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := map[uuid.UUID]map[string]int{}
		for _, r := range rows {
			if out[r.UserID] == nil {
				out[r.UserID] = map[string]int{}
			}
			out[r.UserID][r.Day]++
		}
		return out
	}

	// Each signal alone puts its account on the Vietnam day.
	names := map[uuid.UUID]string{}
	for name, add := range signals {
		u := newUser(name)
		add(u.ID)
		names[u.ID] = name
	}
	got := read()
	for userID, name := range names {
		if !maps.Equal(got[userID], map[string]int{atDay: 1}) {
			t.Errorf("%s: days %v", name, got[userID])
		}
	}

	// All of them together are still one day.
	for name, add := range signals {
		if name != "daily_quest_claims" && name != "ai_quiz_answers" && name != "mascot_room_tree_waters" {
			add(id)
		}
	}
	// Neither an unticked routine nor an anonymous event is activity.
	idle := newUser("idle")
	create(&domain.RoutineEntry{UserID: idle.ID, RoutineDate: day, Morning: unticked})
	create(&domain.FunnelEvent{SessionID: "anon", Event: domain.FunnelRegisterFormView, Path: "/register", ClientTS: at, ServerTS: at})
	got = read()
	if !maps.Equal(got[id], map[string]int{atDay: 1}) || got[idle.ID] != nil {
		t.Fatalf("active %v, idle %v", got[id], got[idle.ID])
	}

	// Sources: attribution wins, then the registration session's app marker.
	web, app, laterApp, gone := newUser("web"), newUser("app"), newUser("laterapp"), newUser("gone")
	session := func(u uuid.UUID, kind string, created time.Time) {
		create(&domain.RefreshSession{ID: uuid.New(), UserID: u, TokenHash: "h", ExpiresAt: created, CreatedAt: created, ClientKind: kind})
	}
	create(&domain.SignupAttribution{UserID: web.ID, SourceGroup: "social", CreatedAt: at})
	session(web.ID, domain.RefreshClientAndroid, at)
	session(app.ID, domain.RefreshClientAndroid, at)
	session(laterApp.ID, domain.RefreshClientWeb, at)
	session(laterApp.ID, domain.RefreshClientAndroid, at.Add(time.Hour))
	if err := db.Delete(gone).Error; err != nil {
		t.Fatal(err)
	}

	accounts, err := repo.Accounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	source := map[uuid.UUID]string{}
	for _, a := range accounts {
		source[a.ID] = a.SourceGroup
		if a.Email == "" || a.CreatedAt.IsZero() {
			t.Fatalf("account %+v", a)
		}
	}
	for userID, want := range map[uuid.UUID]string{web.ID: "social", app.ID: "android", laterApp.ID: "unknown", idle.ID: "unknown", gone.ID: ""} {
		if source[userID] != want {
			t.Errorf("source %q, want %q", source[userID], want)
		}
	}
}
