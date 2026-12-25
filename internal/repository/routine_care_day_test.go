package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
)

func TestLatestCareRoutineDate(t *testing.T) {
	db := testRoutineDB(t)
	repo := NewRoutineEntryRepository(db)
	ctx := context.Background()
	uid := uuid.New()
	day := func(offset int) time.Time {
		return time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC).AddDate(0, 0, offset)
	}
	save := func(user uuid.UUID, offset int, morning, evening string) {
		t.Helper()
		_, err := repo.UpsertForDay(ctx, &domain.RoutineEntry{
			UserID:      user,
			RoutineDate: day(offset),
			Morning:     json.RawMessage(morning),
			Evening:     json.RawMessage(evening),
			Source:      "manual",
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	want := func(label string, offset int) {
		t.Helper()
		got, err := repo.LatestCareRoutineDate(ctx, uid, day(0))
		if err != nil || got == nil || !got.UTC().Equal(day(offset)) {
			t.Fatalf("%s: %v %v", label, got, err)
		}
	}
	full := `[{"id":"wash","title":"Rửa mặt","completed":true}]`
	partial := `[{"id":"wash","title":"Rửa mặt","completed":true},{"id":"spf","title":"Chống nắng","completed":false}]`
	open := `[{"id":"wash","title":"Rửa mặt","completed":false}]`

	save(uid, -6, open, `["Rửa mặt"]`)
	got, err := repo.LatestCareRoutineDate(ctx, uid, day(0))
	if err != nil || got != nil {
		t.Fatalf("nothing ticked: %v %v", got, err)
	}

	save(uid, -5, full, full)
	save(uid, -3, `[]`, partial)
	want("one evening tick", -3)

	save(uid, -1, partial, open)
	want("one morning tick", -1)

	save(uid, -1, open, open)
	want("unticked again", -3)

	if err := db.Where("user_id = ? AND routine_date = ?", uid, day(-3)).Delete(&domain.RoutineEntry{}).Error; err != nil {
		t.Fatal(err)
	}
	want("deleted day", -5)

	save(uid, 1, full, full)
	save(uuid.New(), 0, full, full)
	want("future day and other user", -5)
}
