package repository

import (
	"context"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
)

func TestSEOTrafficMigrationMatchesBoot(t *testing.T) {
	up, err := os.ReadFile("../../migrations/056_seo_traffic.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if strings.ReplaceAll(string(up), "\r\n", "\n") != seoTrafficSQL {
		t.Fatal("migrations/056 and the boot step differ")
	}
	down, err := os.ReadFile("../../migrations/056_seo_traffic.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"DROP TABLE IF EXISTS signup_attributions", "DROP TABLE IF EXISTS traffic_daily_counts"} {
		if !strings.Contains(string(down), want) {
			t.Fatalf("down migration misses %s", want)
		}
	}
}

// TestSEOTrafficPostgres runs the boot migration, the counter upsert and the
// reporting query against Postgres, the database production uses.
func TestSEOTrafficPostgres(t *testing.T) {
	db := openDailyQuestPostgres(t)
	for range 2 {
		if err := AutoMigrate(db); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	repo := NewTrafficRepository(db)

	// The last instant of yesterday and the first of today, in Vietnam.
	vn := time.FixedZone("ICT", 7*3600)
	now := time.Now().In(vn)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, vn)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	count := func(event, source, landing, page, pair, tier string) domain.TrafficDailyCount {
		return domain.TrafficDailyCount{
			Day: day, Event: event, SourceGroup: source, LandingPath: landing,
			PagePath: page, IngredientPair: pair, Tier: tier,
		}
	}
	const parallel = 24
	var wg sync.WaitGroup
	errs := make(chan error, parallel)
	for range parallel {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- repo.Increment(ctx, count("visit", "google", "/", "", "", ""), false, false)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []domain.TrafficDailyCount{
		count("guide_view", "google", "/", "/guides/mun-an", "", ""),
		count("tool_use", "google", "/", "", "bha+retinol", "free"),
		count("tool_use", "google", "/", "", "aha+retinol", "free"),
		count("tool_use", "google", "/", "", "", "ai"),
		count("signup_cta_click", "google", "/", "/pricing", "", ""),
		count("visit", "social", "/pricing", "", "", ""),
	} {
		if err := repo.Increment(ctx, row, false, false); err != nil {
			t.Fatal(err)
		}
	}
	repo.SetRowsPerDayForTest(1)
	if err := repo.Increment(ctx, count("visit", "direct", "/guides/junk", "", "", ""), true, false); err != nil {
		t.Fatal(err)
	}

	signup := func(email string, at time.Time, touch *domain.SignupAttribution) {
		t.Helper()
		u := &domain.User{Email: email, Username: strings.ReplaceAll(uuid.NewString(), "-", "")[:20], CreatedAt: at}
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
		if touch == nil {
			return
		}
		touch.UserID = u.ID
		if err := repo.CreateSignupAttribution(ctx, touch); err != nil {
			t.Fatal(err)
		}
		// A second write keeps the first touch.
		if err := repo.CreateSignupAttribution(ctx, &domain.SignupAttribution{UserID: u.ID, SourceGroup: "other"}); err != nil {
			t.Fatal(err)
		}
		got, err := repo.SignupAttribution(ctx, u.ID)
		if err != nil || got == nil || got.SourceGroup != touch.SourceGroup {
			t.Fatalf("first touch %+v %v", got, err)
		}
	}
	google := func() *domain.SignupAttribution {
		return &domain.SignupAttribution{SourceGroup: "google", ReferrerDomain: "www.google.com", LandingPath: "/"}
	}
	signup("a@dadiary.test", today, google())
	signup("b@dadiary.test", today.Add(-time.Second), google())
	signup("c@dadiary.test", today, nil)
	signup("app@dadiary.test", today, nil)
	var app domain.User
	if err := db.Where("email = ?", "app@dadiary.test").First(&app).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&domain.RefreshSession{
		ID: uuid.New(), UserID: app.ID, TokenHash: "h", ExpiresAt: today, ClientKind: domain.RefreshClientAndroid,
	}).Error; err != nil {
		t.Fatal(err)
	}
	signup("qa@example.com", today, google())
	signup("QA2@Example.COM", today, google())
	signup("old@dadiary.test", today.AddDate(0, 0, -45), google())

	// The admin report reads the same numbers, here over today and yesterday.
	agg, err := repo.Aggregates(ctx, day.AddDate(0, 0, -1), day, today.AddDate(0, 0, -1), today.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	sum := map[string]int64{}
	for _, e := range agg.Events {
		sum[e.Event+" "+e.Tier] += e.Hits
	}
	for _, v := range agg.Visits {
		sum["landing "+v.LandingPath] += v.Hits
	}
	for _, p := range agg.Pairs {
		sum["pair "+p.IngredientPair] += p.Hits
	}
	for _, s := range agg.Signups {
		sum["signup "+s.SourceGroup+" "+s.LandingPath] += s.Signups
	}
	wantSum := map[string]int64{
		"visit ": parallel + 2, "guide_view ": 1, "tool_use free": 2, "tool_use ai": 1, "signup_cta_click ": 1,
		"landing /": parallel, "landing /pricing": 1, "landing /other": 1,
		"pair bha+retinol": 1, "pair aha+retinol": 1,
		"signup google /": 2, "signup unknown ": 1, "signup android ": 1,
	}
	if !reflect.DeepEqual(sum, wantSum) {
		t.Fatalf("aggregates %v", sum)
	}

	query, err := os.ReadFile("../../docs/seo-traffic-report.sql")
	if err != nil {
		t.Fatal(err)
	}
	type line struct {
		Day             time.Time
		SourceGroup     string
		LandingPath     string
		Visits          int64
		GuideViews      int64
		ToolUsesFree    int64
		ToolUsesAI      int64 `gorm:"column:tool_uses_ai"`
		SignupCTAClicks int64 `gorm:"column:signup_cta_clicks"`
		Signups         int64
	}
	// The report must work on a read-only connection, whatever its time zone.
	tx := db.Begin()
	defer tx.Rollback()
	for _, stmt := range []string{"SET TRANSACTION READ ONLY", "SET LOCAL TIME ZONE 'America/New_York'"} {
		if err := tx.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	var lines []line
	if err := tx.Raw(string(query)).Scan(&lines).Error; err != nil {
		t.Fatal(err)
	}
	got := map[string]line{}
	for _, l := range lines {
		key := l.Day.Format("2006-01-02") + " " + l.SourceGroup + " " + l.LandingPath
		l.Day, l.SourceGroup, l.LandingPath = time.Time{}, "", ""
		got[key] = l
	}
	d0 := day.Format("2006-01-02")
	d1 := day.AddDate(0, 0, -1).Format("2006-01-02")
	want := map[string]line{
		d0 + " google /":        {Visits: parallel, GuideViews: 1, ToolUsesFree: 2, ToolUsesAI: 1, SignupCTAClicks: 1, Signups: 1},
		d0 + " social /pricing": {Visits: 1},
		d0 + " direct /other":   {Visits: 1},
		d0 + " unknown ":        {Signups: 1},
		d0 + " android ":        {Signups: 1},
		d1 + " google /":        {Signups: 1},
	}
	if len(got) != len(want) {
		t.Fatalf("report %+v", got)
	}
	for key, row := range want {
		if got[key] != row {
			t.Fatalf("%q = %+v, want %+v", key, got[key], row)
		}
	}
}
