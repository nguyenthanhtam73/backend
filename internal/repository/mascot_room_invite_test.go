package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/lobby"
	"github.com/google/uuid"
)

func TestMascotRoomInviteRules(t *testing.T) {
	db := openRoomDB(t)
	repo := NewMascotRoomRepository(db)
	ctx := context.Background()
	user := func() uuid.UUID { return insertRoomUser(t, db, uuid.NewString()+"@example.com").ID }
	create := func(owner uuid.UUID) string {
		t.Helper()
		view, err := repo.Create(ctx, owner)
		if err != nil {
			t.Fatal(err)
		}
		return view.Code
	}
	end := func(code string) {
		t.Helper()
		err := db.Model(&domain.MascotRoom{}).Where("code = ?", code).Update("ends_at", time.Now().UTC().Add(-time.Minute)).Error
		if err != nil {
			t.Fatal(err)
		}
	}

	inviter, target := user(), user()
	if _, err := repo.InviteRoom(ctx, inviter, target); !errors.Is(err, ErrMascotRoomNotMember) {
		t.Fatalf("no room: %v", err)
	}
	code := create(inviter)
	got, err := repo.InviteRoom(ctx, inviter, target)
	if err != nil || got != code {
		t.Fatalf("invite %q %v", got, err)
	}
	if _, member, err := memberState(db, code, target); err != nil || member {
		t.Fatalf("checking joined the target: %v %v", member, err)
	}

	other := create(target)
	var taken *AlreadyInRoomError
	if _, err := repo.InviteRoom(ctx, inviter, target); !errors.As(err, &taken) || taken.Code != other {
		t.Fatalf("target elsewhere: %v", err)
	}
	end(other)
	if _, err := repo.InviteRoom(ctx, inviter, target); err != nil {
		t.Fatalf("ended target room still blocks: %v", err)
	}
	if _, err := repo.Join(ctx, target, code); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.InviteRoom(ctx, inviter, target); !errors.Is(err, ErrMascotRoomAlreadyMember) {
		t.Fatalf("same room: %v", err)
	}

	for i := 2; i < lobby.RoomCap; i++ {
		if _, err := repo.Join(ctx, user(), code); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.InviteRoom(ctx, inviter, user()); !errors.Is(err, ErrMascotRoomFull) {
		t.Fatalf("full: %v", err)
	}
	end(code)
	if _, err := repo.InviteRoom(ctx, inviter, user()); !errors.Is(err, ErrMascotRoomEnded) {
		t.Fatalf("ended: %v", err)
	}
}
