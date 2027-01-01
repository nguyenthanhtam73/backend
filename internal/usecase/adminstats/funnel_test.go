package adminstats

import (
	"context"
	"encoding/json"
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

func setupFunnelDB(t *testing.T) (*gorm.DB, *Service) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:admin_funnel_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&domain.User{}, &domain.SkinProfile{}, &domain.SkinCheck{}); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{AdminEmails: []string{"boss@dadiary.vn"}, SkinReviewEmails: []string{"operator@dadiary.vn"}}
	svc := NewService(repository.NewUserRepository(db), cfg)
	svc.SetClockForTest(func() time.Time {
		return time.Date(2026, 12, 5, 10, 0, 0, 0, streaktime.Location).UTC()
	})
	return db, svc
}

func funnelUser(t *testing.T, db *gorm.DB, email string, created time.Time, opts struct {
	skipped    bool
	source     *string
	fbclid     *string
	snapshot   json.RawMessage
	checkDates []time.Time
	deleted    bool
}) uuid.UUID {
	t.Helper()
	u := &domain.User{
		Email: email, Username: uuid.NewString()[:10], IsActive: true,
		CreatedAt: created, OnboardingSkipped: opts.skipped, UTMSource: opts.source, FBCLID: opts.fbclid,
	}
	if err := db.Create(u).Error; err != nil {
		t.Fatal(err)
	}
	if opts.snapshot != nil {
		if err := db.Create(&domain.SkinProfile{
			UserID: u.ID, OnboardingSnapshot: opts.snapshot, SkinType: "normal",
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range opts.checkDates {
		if err := db.Create(&domain.SkinCheck{
			UserID: u.ID, CheckDate: d, ImageURLs: json.RawMessage(`[]`),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if opts.deleted {
		if err := db.Delete(&domain.User{}, u.ID).Error; err != nil {
			t.Fatal(err)
		}
	}
	return u.ID
}

func TestNewUserFunnel_ExclusionsAndSteps(t *testing.T) {
	db, svc := setupFunnelDB(t)
	now := svc.now()
	old := now.AddDate(0, 0, -10)
	recent := now.AddDate(0, 0, -1)
	snap := json.RawMessage(`{"completed_via":"onboarding_v1"}`)
	tiktok := "tiktok"
	threads := "threads"

	funnelUser(t, db, "member@dadiary.vn", old, struct {
		skipped bool
		source  *string
		fbclid  *string
		snapshot json.RawMessage
		checkDates []time.Time
		deleted bool
	}{snapshot: snap, checkDates: []time.Time{old, old.AddDate(0, 0, 1)}})
	funnelUser(t, db, "partial@dadiary.vn", old, struct {
		skipped bool
		source  *string
		fbclid  *string
		snapshot json.RawMessage
		checkDates []time.Time
		deleted bool
	}{snapshot: snap, checkDates: []time.Time{old}})
	funnelUser(t, db, "skip@dadiary.vn", old, struct {
		skipped bool
		source  *string
		fbclid  *string
		snapshot json.RawMessage
		checkDates []time.Time
		deleted bool
	}{skipped: true, checkDates: []time.Time{old}})
	funnelUser(t, db, "tt@dadiary.vn", old, struct {
		skipped bool
		source  *string
		fbclid  *string
		snapshot json.RawMessage
		checkDates []time.Time
		deleted bool
	}{source: &tiktok})
	funnelUser(t, db, "th@dadiary.vn", recent, struct {
		skipped bool
		source  *string
		fbclid  *string
		snapshot json.RawMessage
		checkDates []time.Time
		deleted bool
	}{source: &threads})

	funnelUser(t, db, "boss@dadiary.vn", old, struct {
		skipped bool
		source  *string
		fbclid  *string
		snapshot json.RawMessage
		checkDates []time.Time
		deleted bool
	}{})
	funnelUser(t, db, "operator@dadiary.vn", old, struct {
		skipped bool
		source  *string
		fbclid  *string
		snapshot json.RawMessage
		checkDates []time.Time
		deleted bool
	}{})
	funnelUser(t, db, "qa@example.com", old, struct {
		skipped bool
		source  *string
		fbclid  *string
		snapshot json.RawMessage
		checkDates []time.Time
		deleted bool
	}{})
	funnelUser(t, db, "deleted@dadiary.vn", old, struct {
		skipped bool
		source  *string
		fbclid  *string
		snapshot json.RawMessage
		checkDates []time.Time
		deleted bool
	}{deleted: true})

	// Two checks same calendar day = one distinct day.
	sameDay := old.AddDate(0, 0, 3)
	funnelUser(t, db, "sameday@dadiary.vn", old, struct {
		skipped bool
		source  *string
		fbclid  *string
		snapshot json.RawMessage
		checkDates []time.Time
		deleted bool
	}{snapshot: snap, checkDates: []time.Time{sameDay, sameDay}})

	out, err := svc.NewUserFunnel(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	if out.Cohort != 6 {
		t.Fatalf("cohort=%d excluded=%+v", out.Cohort, out.Excluded)
	}
	if out.Excluded != (dto.AdminNewUserFunnelExcluded{Test: 1, Staff: 2}) {
		t.Fatalf("excluded=%+v", out.Excluded)
	}
	if out.OnboardingSkipped != 1 {
		t.Fatalf("skipped=%d", out.OnboardingSkipped)
	}
	// member, partial, sameday, tt, th = 5 matured; th signed up 1 day ago not matured if cutoff is 2 civil days
	if out.MaturedForSecond != 5 {
		t.Fatalf("matured=%d", out.MaturedForSecond)
	}
	stepCount := func(key string) int {
		for _, s := range out.Steps {
			if s.Key == key {
				return s.Count
			}
		}
		return -1
	}
	if stepCount("signed_up") != 6 || stepCount("onboarding_complete") != 3 || stepCount("first_checkin") != 4 || stepCount("second_checkin") != 1 {
		t.Fatalf("steps=%+v", out.Steps)
	}
	if len(out.BySource) < 2 {
		t.Fatalf("by_source=%+v", out.BySource)
	}
}

func TestNewUserFunnel_ExcludesPlusTagAccounts(t *testing.T) {
	db, svc := setupFunnelDB(t)
	now := svc.now()
	old := now.AddDate(0, 0, -5)
	for _, email := range []string{
		"a+goalacne1003@gmail.com",
		"b+nolabel1003@gmail.com",
		"c+fe53test1003@gmail.com",
		"d+dadiarytest0925@gmail.com",
	} {
		funnelUser(t, db, email, old, struct {
			skipped bool
			source  *string
			fbclid  *string
			snapshot json.RawMessage
			checkDates []time.Time
			deleted bool
		}{})
	}
	funnelUser(t, db, "real@dadiary.vn", old, struct {
		skipped bool
		source  *string
		fbclid  *string
		snapshot json.RawMessage
		checkDates []time.Time
		deleted bool
	}{})
	out, err := svc.NewUserFunnel(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	if out.Excluded.Test != 4 || out.Cohort != 1 {
		t.Fatalf("excluded=%+v cohort=%d", out.Excluded, out.Cohort)
	}
}

func TestNewUserFunnel_EmptyOnboardingSnapshotNotComplete(t *testing.T) {
	db, svc := setupFunnelDB(t)
	old := svc.now().AddDate(0, 0, -5)
	funnelUser(t, db, "empty@dadiary.vn", old, struct {
		skipped bool
		source  *string
		fbclid  *string
		snapshot json.RawMessage
		checkDates []time.Time
		deleted bool
	}{snapshot: json.RawMessage(`{ }`)})
	out, err := svc.NewUserFunnel(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	if out.Cohort != 1 {
		t.Fatalf("cohort=%d", out.Cohort)
	}
	for _, s := range out.Steps {
		if s.Key == "onboarding_complete" && s.Count != 0 {
			t.Fatalf("empty snapshot counted complete: %+v", out.Steps)
		}
	}
}

func TestNewUserFunnel_RejectsDays(t *testing.T) {
	_, svc := setupFunnelDB(t)
	if _, err := svc.NewUserFunnel(context.Background(), 7); err == nil {
		t.Fatal("expected invalid days")
	}
}