package retention

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// vn is noon or another time of one Vietnam day.
func vn(month time.Month, day, hour int) time.Time {
	return time.Date(2026, month, day, hour, 0, 0, 0, streaktime.Location).UTC()
}

func TestReport(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:retention_uc_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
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

	signup := func(email, source string, at time.Time, activeOn ...time.Time) {
		t.Helper()
		u := &domain.User{Email: email, Username: uuid.NewString()[:12], IsActive: true, CreatedAt: at}
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
		if source != "" {
			if err := db.Create(&domain.SignupAttribution{UserID: u.ID, SourceGroup: source, CreatedAt: at}).Error; err != nil {
				t.Fatal(err)
			}
		}
		for _, when := range activeOn {
			if err := db.Create(&domain.UsageEvent{UserID: u.ID, Feature: domain.UsageRoutineSuggest, CreatedAt: when}).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	// Friday 20 November: old enough for every window.
	signup("a@dadiary.vn", "google", vn(11, 20, 23),
		vn(11, 20, 23), // the signup day never counts
		vn(11, 21, 0), vn(11, 27, 12), vn(12, 20, 12))
	signup("b@dadiary.vn", "", vn(11, 20, 0), vn(11, 23, 12))
	// Sunday 27 December: day 1 (the 28th) is over.
	signup("d@dadiary.vn", "google", vn(12, 27, 12), vn(12, 28, 12))
	// Monday 28 December: day 1 is today and not over yet.
	signup("c@dadiary.vn", "", vn(12, 28, 12), vn(12, 29, 1))

	signup("boss@dadiary.vn", "", vn(11, 20, 12), vn(11, 21, 12))
	signup("operator@dadiary.vn", "", vn(11, 20, 12), vn(11, 21, 12))
	signup("qa@example.com", "", vn(11, 20, 12), vn(11, 21, 12))
	signup("eval+nolabel1003@gmail.com", "", vn(11, 20, 12), vn(11, 21, 12))

	cfg := &config.Config{AdminEmails: []string{"boss@dadiary.vn"}, SkinReviewEmails: []string{"operator@dadiary.vn"}}
	svc := NewService(repository.NewRetentionRepository(db), cfg)
	svc.SetClockForTest(func() time.Time { return vn(12, 29, 9) })

	got, err := svc.Report(context.Background(), DefaultWeeks)
	if err != nil {
		t.Fatal(err)
	}
	if got.Today != "2026-12-29" || got.Timezone != "Asia/Ho_Chi_Minh" || !reflect.DeepEqual(got.Days, []int{1, 7, 14, 30}) {
		t.Fatalf("header %+v", got)
	}
	if got.Accounts != (dto.AdminRetentionAccounts{Included: 4, ExcludedTest: 2, ExcludedStaff: 2}) {
		t.Fatalf("accounts %+v", got.Accounts)
	}

	pct := func(v float64) *float64 { return &v }
	w := func(day, eligible, returned int, rate *float64, within int, withinRate *float64, complete bool) dto.AdminRetentionWindow {
		return dto.AdminRetentionWindow{
			Day: day, Eligible: eligible, Returned: returned, RatePct: rate,
			ReturnedWithin: within, WithinRatePct: withinRate, Complete: complete,
		}
	}
	same := func(name string, got, want []dto.AdminRetentionWindow) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %s", name, describe(got))
		}
	}
	same("overall", got.Overall, []dto.AdminRetentionWindow{
		w(1, 3, 2, pct(66.7), 2, pct(66.7), false),
		w(7, 2, 1, pct(50), 2, pct(100), false),
		w(14, 2, 0, pct(0), 2, pct(100), false),
		w(30, 2, 1, pct(50), 2, pct(100), false),
	})

	sources := map[string]int{}
	order := []string{}
	for _, s := range got.BySource {
		order = append(order, s.SourceGroup)
		sources[s.SourceGroup] = s.Accounts
	}
	if !reflect.DeepEqual(order, []string{"google", "other_search", "social", "direct", "other", "unknown", "android"}) ||
		sources["google"] != 2 || sources["unknown"] != 2 {
		t.Fatalf("sources %v %v", order, sources)
	}
	same("google", got.BySource[0].Windows, []dto.AdminRetentionWindow{
		w(1, 2, 2, pct(100), 2, pct(100), true),
		w(7, 1, 1, pct(100), 1, pct(100), false),
		w(14, 1, 0, pct(0), 1, pct(100), false),
		w(30, 1, 1, pct(100), 1, pct(100), false),
	})
	same("android", got.BySource[6].Windows, []dto.AdminRetentionWindow{
		w(1, 0, 0, nil, 0, nil, false), w(7, 0, 0, nil, 0, nil, false),
		w(14, 0, 0, nil, 0, nil, false), w(30, 0, 0, nil, 0, nil, false),
	})

	var weeks []string
	for _, c := range got.WeeklyCohorts {
		weeks = append(weeks, c.WeekStart+" "+c.WeekEnd)
	}
	if !reflect.DeepEqual(weeks, []string{"2026-12-28 2027-01-03", "2026-12-21 2026-12-27", "2026-11-16 2026-11-22"}) {
		t.Fatalf("weeks %v", weeks)
	}
	if c := got.WeeklyCohorts[2]; c.Accounts != 2 || !c.Windows[3].Complete || c.Windows[0].Returned != 1 {
		t.Fatalf("november %+v %s", c, describe(c.Windows))
	}

	one, err := svc.Report(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	// weeks trims only the cohort list.
	if len(one.WeeklyCohorts) != 1 || one.Accounts.Included != 4 || !reflect.DeepEqual(one.Overall, got.Overall) {
		t.Fatalf("weeks=1 %+v", one)
	}
}

func describe(windows []dto.AdminRetentionWindow) string {
	out := ""
	for _, w := range windows {
		rate, within := -1.0, -1.0
		if w.RatePct != nil {
			rate, within = *w.RatePct, *w.WithinRatePct
		}
		out += fmt.Sprintf("d%d %d/%d=%v within %d=%v complete=%t; ", w.Day, w.Returned, w.Eligible, rate, w.ReturnedWithin, within, w.Complete)
	}
	return out
}
