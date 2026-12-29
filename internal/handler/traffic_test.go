package handler

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/repository"
	authuc "github.com/dadiary/backend/internal/usecase/auth"
	trafficuc "github.com/dadiary/backend/internal/usecase/traffic"
	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const browserUA = "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 Chrome/126.0.0.0 Mobile Safari/537.36"

type trafficFixture struct {
	t    *testing.T
	app  *fiber.App
	db   *gorm.DB
	repo *repository.TrafficRepository
	now  time.Time
}

func newTrafficFixture(t *testing.T, ipMax, globalMax int) *trafficFixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:traffic_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&domain.User{}, &domain.RefreshSession{}, &domain.SignupAttribution{}, &domain.TrafficDailyCount{}); err != nil {
		t.Fatal(err)
	}

	f := &trafficFixture{
		t:    t,
		db:   db,
		repo: repository.NewTrafficRepository(db),
		// 17:30 UTC is already the next day in Vietnam.
		now: time.Date(2026, 12, 28, 17, 30, 0, 0, time.UTC),
	}
	svc := trafficuc.NewService(f.repo)
	svc.SetClockForTest(func() time.Time { return f.now })

	auth := authuc.NewUsecase(repository.NewAuthRepository(db), compatToken(t))
	auth.AttachSessions(repository.NewRefreshSessionRepository(db))
	auth.AttachSignupRecorder(svc)

	f.app = fiber.New()
	NewAuthHandler(auth, nil).RegisterRoutes(f.app, nil)
	f.app.Post("/analytics/events", trafficEventHandlers(NewTrafficHandler(svc), ipMax, globalMax, time.Minute)...)
	return f
}

func (f *trafficFixture) post(path, contentType, userAgent, body string, headers ...string) (int, string) {
	f.t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", userAgent)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := f.app.Test(req, -1)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	return res.StatusCode, string(raw)
}

func (f *trafficFixture) event(body string) (int, string) {
	f.t.Helper()
	return f.post("/analytics/events", "text/plain;charset=UTF-8", browserUA, body)
}

// register signs up email with the given raw attribution JSON ("" omits it).
func (f *trafficFixture) register(email, attribution string) (int, string) {
	f.t.Helper()
	body := `{"email":"` + email + `","password":"password1"`
	if attribution != "" {
		body += `,"attribution":` + attribution
	}
	return f.post("/auth/register", "application/json", browserUA, body+"}")
}

func (f *trafficFixture) user(email string) domain.User {
	f.t.Helper()
	var u domain.User
	if err := f.db.Where("email = ?", email).First(&u).Error; err != nil {
		f.t.Fatal(err)
	}
	return u
}

func (f *trafficFixture) firstTouch(email string) *domain.SignupAttribution {
	f.t.Helper()
	var rows []domain.SignupAttribution
	if err := f.db.Where("user_id = ?", f.user(email).ID).Find(&rows).Error; err != nil {
		f.t.Fatal(err)
	}
	if len(rows) == 0 {
		return nil
	}
	return &rows[0]
}

func (f *trafficFixture) counts() []domain.TrafficDailyCount {
	f.t.Helper()
	var rows []domain.TrafficDailyCount
	if err := f.db.Order("event, source_group, landing_path, page_path, ingredient_pair").Find(&rows).Error; err != nil {
		f.t.Fatal(err)
	}
	return rows
}

func TestCompatibilityCheckCountsAIToolUse(t *testing.T) {
	f := newCompatFixture(t)
	if err := f.db.AutoMigrate(&domain.SignupAttribution{}, &domain.TrafficDailyCount{}); err != nil {
		t.Fatal(err)
	}
	f.h.AttachTraffic(trafficuc.NewService(repository.NewTrafficRepository(f.db)))

	attributed := f.user("seo@dadiary.test", domain.PlanFree)
	var u domain.User
	if err := f.db.Where("email = ?", "seo@dadiary.test").First(&u).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&domain.SignupAttribution{UserID: u.ID, SourceGroup: "google", LandingPath: "/guides/mun-an"}).Error; err != nil {
		t.Fatal(err)
	}
	f.mustCheck(attributed, "203.0.113.1")
	// Refused by the weekly quota: no AI call, so nothing to count.
	if status, _ := f.check(attributed, "203.0.113.1"); status == http.StatusOK {
		t.Fatal("expected the second check to be refused")
	}
	f.mustCheck(f.free(), "203.0.113.2")
	f.mustCheck(f.user("qa@example.com", domain.PlanFree), "203.0.113.3")
	f.mustCheck(f.user(compatAdminMail, domain.PlanFree), "203.0.113.4")

	var rows []domain.TrafficDailyCount
	if err := f.db.Order("source_group").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows %+v", rows)
	}
	for i, want := range [][2]string{{"google", "/guides/mun-an"}, {"unknown", ""}} {
		got := rows[i]
		if got.Event != "tool_use" || got.Tier != "ai" || got.Hits != 1 ||
			got.SourceGroup != want[0] || got.LandingPath != want[1] || got.IngredientPair != "bha+retinol" {
			t.Fatalf("row %d %+v", i, got)
		}
	}
}

func TestRegisterStoresFirstTouch(t *testing.T) {
	f := newTrafficFixture(t, 1000, 1000)
	status, body := f.register("seo@dadiary.test", `{
		"utm_source":"newsletter",
		"landing_path":"/guides/mun-an?email=a@b.co&gclid=1#x",
		"referrer":"https://www.google.com/search?q=private+words"
	}`)
	if status != http.StatusCreated {
		t.Fatalf("status %d %s", status, body)
	}
	got := f.firstTouch("seo@dadiary.test")
	if got == nil || got.SourceGroup != "google" || got.ReferrerDomain != "www.google.com" || got.LandingPath != "/guides/mun-an" {
		t.Fatalf("first touch %+v", got)
	}
	if u := f.user("seo@dadiary.test"); u.UTMSource == nil || *u.UTMSource != "newsletter" {
		t.Fatalf("utm_source %v", u.UTMSource)
	}

	// A taken email creates no account and keeps the first touch.
	if status, _ := f.register("seo@dadiary.test", `{"landing_path":"/","referrer":"https://facebook.com/"}`); status != http.StatusConflict {
		t.Fatalf("second register status %d", status)
	}
	var n int64
	if err := f.db.Model(&domain.SignupAttribution{}).Count(&n).Error; err != nil || n != 1 {
		t.Fatalf("rows %d %v", n, err)
	}

	if status, body := f.register("direct@dadiary.test", `{"landing_path":"/","referrer":""}`); status != http.StatusCreated {
		t.Fatalf("status %d %s", status, body)
	}
	if got := f.firstTouch("direct@dadiary.test"); got == nil || got.SourceGroup != "direct" || got.ReferrerDomain != "" {
		t.Fatalf("direct %+v", got)
	}
}

func TestRegisterNeverFailsOnAttribution(t *testing.T) {
	f := newTrafficFixture(t, 1000, 1000)
	long := strings.Repeat("a", 200_000)
	cases := []struct {
		name, attribution string
		row               bool
	}{
		{"absent", "", false},
		{"null", `null`, false},
		{"string", `"google"`, false},
		{"number", `12`, false},
		{"array", `[{"landing_path":"/"}]`, false},
		{"boolean", `true`, false},
		{"wrong field types", `{"landing_path":{"a":1},"referrer":7,"utm_source":["x"]}`, false},
		{"utm only, as old web clients send", `{"utm_source":"facebook"}`, false},
		// A browser path too long to store still counts as a first touch.
		{"oversized path", `{"landing_path":"/` + long + `"}`, true},
		{"double slash path", `{"landing_path":"//guides"}`, true},
		{"malformed path", `{"landing_path":"not a path"}`, false},
		{"oversized referrer", `{"referrer":"` + long + `"}`, true},
		{"control characters", `{"landing_path":"/\u0000x","referrer":"https://a\u0000.com"}`, true},
	}
	for i, tc := range cases {
		email := uuid.NewString()[:8] + "@dadiary.test"
		status, body := f.register(email, tc.attribution)
		if status != http.StatusCreated {
			t.Fatalf("%s: status %d %.300s", tc.name, status, body)
		}
		got := f.firstTouch(email)
		if (got != nil) != tc.row {
			t.Fatalf("case %d %s: row %+v", i, tc.name, got)
		}
		if got != nil && (len(got.ReferrerDomain) > 253 || strings.ContainsRune(got.ReferrerDomain+got.LandingPath, 0)) {
			t.Fatalf("%s: unsafe row %+v", tc.name, got)
		}
	}

	// A mistyped field does not cost the valid ones.
	status, body := f.register("mixed@dadiary.test", `{"utm_source":9,"utm_medium":"cpc","landing_path":"/pricing","referrer":false}`)
	if status != http.StatusCreated {
		t.Fatalf("status %d %s", status, body)
	}
	if u := f.user("mixed@dadiary.test"); u.UTMMedium == nil || *u.UTMMedium != "cpc" || u.UTMSource != nil {
		t.Fatalf("utm %v %v", u.UTMMedium, u.UTMSource)
	}
	if got := f.firstTouch("mixed@dadiary.test"); got == nil || got.LandingPath != "/pricing" {
		t.Fatalf("row %+v", got)
	}
}

func TestRegisterSucceedsWhenAttributionCannotBeStored(t *testing.T) {
	f := newTrafficFixture(t, 1000, 1000)
	if err := f.db.Migrator().DropTable(&domain.SignupAttribution{}); err != nil {
		t.Fatal(err)
	}
	status, body := f.register("nostore@dadiary.test", `{"landing_path":"/","referrer":"https://google.com/"}`)
	if status != http.StatusCreated || !strings.Contains(body, "access_token") {
		t.Fatalf("status %d %s", status, body)
	}
}

func TestTrafficEvents(t *testing.T) {
	f := newTrafficFixture(t, 1000, 1000)
	ok := []string{
		`{"event":"visit","landing_path":"/guides/mun-an?x=1","referrer":"https://www.google.com/"}`,
		`{"event":"visit","landing_path":"/guides/mun-an","referrer":"google.com.vn"}`,
		`{"event":"guide_view","landing_path":"/","referrer":"","path":"/en/guides/mun-an#faq"}`,
		`{"event":"tool_use","landing_path":"/tools","ingredient_a":"retinol","ingredient_b":"bha","tier":"ai","user_id":"x","email":"a@b.co"}`,
		`{"event":"signup_cta_click","path":"/pricing"}`,
	}
	for _, body := range ok {
		if status, res := f.event(body); status != http.StatusNoContent {
			t.Fatalf("%s: %d %s", body, status, res)
		}
	}
	// application/json is accepted too.
	if status, res := f.post("/analytics/events", "application/json", browserUA, ok[0]); status != http.StatusNoContent {
		t.Fatalf("json: %d %s", status, res)
	}

	day := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	want := []domain.TrafficDailyCount{
		{Event: "guide_view", SourceGroup: "direct", LandingPath: "/", PagePath: "/en/guides/mun-an", Hits: 1},
		{Event: "signup_cta_click", SourceGroup: "direct", PagePath: "/pricing", Hits: 1},
		{Event: "tool_use", SourceGroup: "direct", LandingPath: "/tools", IngredientPair: "bha+retinol", Tier: "free", Hits: 1},
		{Event: "visit", SourceGroup: "google", LandingPath: "/guides/mun-an", Hits: 3},
	}
	got := f.counts()
	if len(got) != len(want) {
		t.Fatalf("rows %+v", got)
	}
	for i := range want {
		if !got[i].Day.Equal(day) {
			t.Fatalf("day %v, want the Vietnam date %v", got[i].Day, day)
		}
		got[i].Day = time.Time{}
		if got[i] != want[i] {
			t.Fatalf("row %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestTrafficEventsRejectJunk(t *testing.T) {
	f := newTrafficFixture(t, 1000, 1000)
	for _, body := range []string{
		``, `not json`, `[]`, `{}`,
		`{"event":"purchase","landing_path":"/"}`,
		`{"event":"visit"}`,
		`{"event":"visit","landing_path":"relative"}`,
		`{"event":"visit","landing_path":5}`,
		`{"event":"guide_view","path":"/pricing"}`,
		`{"event":"guide_view","path":"/guides/Not A Slug"}`,
		`{"event":"tool_use","ingredient_a":"CeraVe Foaming Cleanser","ingredient_b":"bha"}`,
		`{"event":"tool_use","ingredient_a":"bha"}`,
		`{"event":"visit","landing_path":"/","pad":"` + strings.Repeat("a", 5000) + `"}`,
	} {
		if status, res := f.event(body); status != http.StatusBadRequest {
			t.Fatalf("%.100s: %d %s", body, status, res)
		}
	}
	for _, ua := range []string{"", "Googlebot/2.1", "curl/8.5.0"} {
		status, res := f.post("/analytics/events", "application/json", ua, `{"event":"visit","landing_path":"/"}`)
		if status != http.StatusNoContent {
			t.Fatalf("bot %q: %d %s", ua, status, res)
		}
	}
	if rows := f.counts(); len(rows) != 0 {
		t.Fatalf("stored %+v", rows)
	}
}

func TestTrafficEventsRateLimit(t *testing.T) {
	f := newTrafficFixture(t, 2, 3)
	const visit = `{"event":"visit","landing_path":"/"}`
	send := func(ip, ua string) int {
		status, _ := f.post("/analytics/events", "text/plain", ua, visit, "X-Real-IP", ip)
		return status
	}
	// Bots do not spend the budget.
	for range 10 {
		send("203.0.113.1", "Googlebot/2.1")
	}
	for i, want := range []int{204, 204, 429, 429} {
		if got := send("203.0.113.1", browserUA); got != want {
			t.Fatalf("request %d = %d, want %d", i, got, want)
		}
	}
	// Another address has its own bucket, until the process-wide cap.
	if got := send("203.0.113.2", browserUA); got != 204 {
		t.Fatalf("second ip = %d", got)
	}
	if got := send("203.0.113.3", browserUA); got != 429 {
		t.Fatalf("global cap = %d", got)
	}
}

func TestTrafficDailyCapFoldsNewSlugs(t *testing.T) {
	f := newTrafficFixture(t, 1000, 1000)
	f.repo.SetRowsPerDayForTest(2)
	visit := func(path string) {
		if status, res := f.event(`{"event":"visit","landing_path":"` + path + `"}`); status != http.StatusNoContent {
			t.Fatalf("%s: %d %s", path, status, res)
		}
	}
	visit("/guides/one")
	visit("/guides/two")
	visit("/guides/junk-a")
	visit("/guides/junk-b")
	visit("/guides/one") // an existing counter keeps counting
	visit("/pricing")    // fixed routes are never folded

	got := map[string]int64{}
	for _, row := range f.counts() {
		got[row.LandingPath] = row.Hits
	}
	want := map[string]int64{"/guides/one": 2, "/guides/two": 1, "/other": 2, "/pricing": 1}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for path, n := range want {
		if got[path] != n {
			t.Fatalf("%s = %d, want %d (%v)", path, got[path], n, got)
		}
	}
}
