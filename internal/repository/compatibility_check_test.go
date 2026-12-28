package repository

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestCompatibilityMigrationMatchesBoot(t *testing.T) {
	up, err := os.ReadFile("../../migrations/055_compatibility_checks.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if strings.ReplaceAll(string(up), "\r\n", "\n") != compatibilityChecksSQL {
		t.Fatal("migrations/055 and the boot step differ")
	}
}

func compatLimits() CompatibilityLimits {
	return CompatibilityLimits{
		UserLimit: 1, UserWindow: 7 * 24 * time.Hour,
		IPLimit: 5, IPWindow: time.Hour, PendingTTL: 5 * time.Minute,
	}
}

func compatRow(userID uuid.UUID, ip string, at time.Time) *domain.CompatibilityCheck {
	return &domain.CompatibilityCheck{ID: uuid.New(), UserID: userID, IPHash: ip, CreatedAt: at}
}

func TestCompatibilityPostgres(t *testing.T) {
	db := openDailyQuestPostgres(t)
	if err := AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	if err := ApplyAccountDeletionSchema(db); err != nil {
		t.Fatal(err)
	}
	assertSchema := func() {
		t.Helper()
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(&domain.CompatibilityCheck{}); err != nil {
			t.Fatal(err)
		}
		for _, column := range stmt.Schema.DBNames {
			if !db.Migrator().HasColumn(&domain.CompatibilityCheck{}, column) {
				t.Fatalf("no column %s", column)
			}
		}
		for _, index := range []string{"idx_compatibility_checks_user_created", "idx_compatibility_checks_ip_created"} {
			if !db.Migrator().HasIndex(&domain.CompatibilityCheck{}, index) {
				t.Fatalf("no index %s", index)
			}
		}
	}
	assertSchema()

	ctx := context.Background()
	repo := NewCompatibilityCheckRepository(db)
	now := time.Now().UTC()
	lim := compatLimits()

	race := func(row func() *domain.CompatibilityCheck) (ok, quota, ip int) {
		t.Helper()
		for _, err := range aiRace(func() error {
			_, err := repo.Reserve(ctx, row(), lim)
			return err
		}) {
			switch {
			case err == nil:
				ok++
			case errors.Is(err, ErrCompatibilityQuota):
				quota++
			case errors.Is(err, ErrCompatibilityIPLimit):
				ip++
			default:
				t.Fatal(err)
			}
		}
		return ok, quota, ip
	}
	// Double click: one user, one slot.
	user := uuid.New()
	if ok, quota, _ := race(func() *domain.CompatibilityCheck { return compatRow(user, "ip-a", now) }); ok != 1 || quota != 7 {
		t.Fatalf("same user: ok=%d quota=%d", ok, quota)
	}
	// Throwaway accounts on one address.
	if ok, _, ip := race(func() *domain.CompatibilityCheck { return compatRow(uuid.New(), "ip-b", now) }); ok != 5 || ip != 3 {
		t.Fatalf("same ip: ok=%d limited=%d", ok, ip)
	}

	// Complete spends the slot, Fail releases it, a stale reservation expires.
	done, failed := compatRow(uuid.New(), "ip-c", now), compatRow(uuid.New(), "ip-c", now)
	stale := compatRow(uuid.New(), "ip-c", now.Add(-10*time.Minute))
	for _, row := range []*domain.CompatibilityCheck{done, failed, stale} {
		if _, err := repo.Reserve(ctx, row, lim); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.Complete(ctx, done.ID, false, ""); err != nil {
		t.Fatal(err)
	}
	if err := repo.Fail(ctx, failed.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Complete(ctx, failed.ID, true, "ok"); err == nil {
		t.Fatal("a failed row must not be completed")
	}
	for name, want := range map[*domain.CompatibilityCheck]int{done: 1, failed: 0, stale: 0} {
		used, err := repo.UsageTimes(ctx, name.UserID, lim, now)
		if err != nil || len(used) != want {
			t.Fatalf("usage %d want %d (%v)", len(used), want, err)
		}
	}

	// Re-running the boot and the file keeps data.
	if err := AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	up := aiMigrationFile(t, "055_compatibility_checks.up.sql")
	if err := db.Exec(up).Error; err != nil {
		t.Fatal(err)
	}
	assertSchema()
	var rows int64
	if err := db.Model(&domain.CompatibilityCheck{}).Count(&rows).Error; err != nil || rows != 9 {
		t.Fatalf("rows %d %v", rows, err)
	}

	// A diary wipe keeps the quota rows. Account deletion unlinks them and
	// keeps the hash only while the IP cap still needs it.
	account := aiUser(t, db)
	for _, at := range []time.Time{now, now.Add(-2 * time.Hour)} {
		verdict := "ok"
		row := compatRow(account, "ip-d", at)
		row.Status, row.Verdict = domain.CompatibilityCompleted, &verdict
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	data := NewUserDataRepository(db)
	if err := data.DeleteAllPersonalData(ctx, account); err != nil {
		t.Fatal(err)
	}
	var mine []domain.CompatibilityCheck
	if err := db.Where("user_id = ?", account).Find(&mine).Error; err != nil {
		t.Fatal(err)
	}
	if len(mine) != 2 || mine[0].Verdict != nil || mine[1].Verdict != nil {
		t.Fatalf("after wipe: %+v", mine)
	}
	if _, err := data.DeleteAccount(ctx, account); err != nil {
		t.Fatal(err)
	}
	var linked, hashed int64
	if err := db.Model(&domain.CompatibilityCheck{}).Where("user_id = ?", account).Count(&linked).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&domain.CompatibilityCheck{}).Where("ip_hash = ?", "ip-d").Count(&hashed).Error; err != nil {
		t.Fatal(err)
	}
	if linked != 0 || hashed != 1 {
		t.Fatalf("after delete: linked=%d hashed=%d", linked, hashed)
	}

	down := aiMigrationFile(t, "055_compatibility_checks.down.sql")
	for range 2 {
		if err := db.Exec(down).Error; err != nil {
			t.Fatal(err)
		}
	}
	if db.Migrator().HasTable(&domain.CompatibilityCheck{}) {
		t.Fatal("down left the table")
	}
	if err := db.Exec(up).Error; err != nil {
		t.Fatal(err)
	}
	assertSchema()
}
