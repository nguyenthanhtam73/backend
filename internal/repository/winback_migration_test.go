package repository

import (
	"context"
	"testing"

	"github.com/dadiary/backend/internal/domain"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestApplyWinbackDryRunDay_EmptyDB(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:wb_mig_"+t.Name()+"?mode=memory"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable(&domain.WinbackEmailDryRunDay{}) {
		t.Fatal("expected empty db without dry-run table")
	}
	if err := applyWinbackAndQuickLink(db); err != nil {
		t.Fatal(err)
	}
	if err := applyWinbackRunDay(db); err != nil {
		t.Fatal(err)
	}
	if err := applyWinbackDryRunDay(db); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasTable(&domain.WinbackEmailDryRunDay{}) {
		t.Fatal("winback_email_dry_run_days missing after startup migration")
	}
	ctx := context.Background()
	repo := NewWinbackEmailRepository(db)
	closed, err := repo.IsDryRunDayClosed(ctx, "2026-10-06")
	if err != nil || closed {
		t.Fatalf("dry day should start open closed=%v err=%v", closed, err)
	}
	if err := repo.CloseDryRunDay(ctx, "2026-10-06"); err != nil {
		t.Fatal(err)
	}
	closed, err = repo.IsDryRunDayClosed(ctx, "2026-10-06")
	if err != nil || !closed {
		t.Fatalf("CloseDryRunDay: closed=%v err=%v", closed, err)
	}
}
