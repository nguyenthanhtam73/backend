package repository

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/lobby"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AI buddy errors. A room has at most one buddy.
var (
	ErrAIBuddyExists  = errors.New("this room already has an ai buddy")
	ErrAIBuddyPersona = errors.New("unknown ai buddy persona")
)

// realMembers limits a mascot_room_members query to people. Seats, caps,
// counts, quests, and the tree only ever see these rows.
func realMembers(q *gorm.DB) *gorm.DB {
	return q.Where("kind IN ?", []string{"", domain.RoomMemberUser})
}

func deleteAIBuddies(tx *gorm.DB, code string) error {
	return tx.Where("room_code = ? AND kind = ?", code, domain.RoomMemberAI).Delete(&domain.MascotRoomMember{}).Error
}

// AddAIBuddy seats one AI companion in a room userID belongs to. An empty
// personaID picks one from the room code. The buddy takes no active seat and
// does not count toward the cap, but a room that already has a full set of
// people has no space for it.
func (r *MascotRoomRepository) AddAIBuddy(ctx context.Context, userID uuid.UUID, rawCode, personaID string) (MascotRoomView, error) {
	var view MascotRoomView
	err := r.withMemberRoom(ctx, userID, rawCode, func(tx *gorm.DB, room domain.MascotRoom, people int, now time.Time) error {
		personaID = strings.TrimSpace(personaID)
		if personaID == "" {
			all := domain.AICompanions()
			sum := fnv.New32a()
			_, _ = sum.Write([]byte(room.Code))
			personaID = all[sum.Sum32()%uint32(len(all))].ID
		}
		persona, ok := domain.AICompanionByID(personaID)
		if !ok {
			return ErrAIBuddyPersona
		}
		var buddies int64
		if err := tx.Model(&domain.MascotRoomMember{}).Where("room_code = ? AND kind = ?", room.Code, domain.RoomMemberAI).Count(&buddies).Error; err != nil {
			return err
		}
		if buddies > 0 {
			return ErrAIBuddyExists
		}
		if people >= roomCap(room) {
			return ErrMascotRoomFull
		}
		row := domain.MascotRoomMember{
			RoomCode: room.Code, UserID: persona.MemberID, JoinedAt: now,
			Nickname: persona.Name, Kind: domain.RoomMemberAI,
		}
		if err := tx.Create(&row).Error; err != nil {
			if IsUniqueConflict(err) {
				return ErrAIBuddyExists
			}
			return err
		}
		view = roomView(room, userID, people, true)
		return nil
	})
	if err != nil {
		return MascotRoomView{}, err
	}
	return view, nil
}

// RemoveAIBuddy dismisses the room's buddy. A room without one is not an error.
func (r *MascotRoomRepository) RemoveAIBuddy(ctx context.Context, userID uuid.UUID, rawCode string) (MascotRoomView, error) {
	var view MascotRoomView
	err := r.withMemberRoom(ctx, userID, rawCode, func(tx *gorm.DB, room domain.MascotRoom, people int, _ time.Time) error {
		view = roomView(room, userID, people, true)
		return deleteAIBuddies(tx, room.Code)
	})
	if err != nil {
		return MascotRoomView{}, err
	}
	return view, nil
}

// withMemberRoom runs fn under the room lock, the same lock Join takes, for an
// active room userID belongs to.
func (r *MascotRoomRepository) withMemberRoom(
	ctx context.Context,
	userID uuid.UUID,
	rawCode string,
	fn func(tx *gorm.DB, room domain.MascotRoom, people int, now time.Time) error,
) error {
	code, ok := lobby.NormalizeRoomCode(rawCode)
	if !ok {
		return ErrMascotRoomBadCode
	}
	if userID == uuid.Nil {
		return fmt.Errorf("user required")
	}
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		room, err := lockMascotRoom(tx, code)
		if err != nil {
			return err
		}
		people, member, err := memberState(tx, code, userID)
		if err != nil {
			return err
		}
		if !member {
			return ErrMascotRoomNotMember
		}
		now := time.Now().UTC()
		if !roomIsActive(room, now) {
			return ErrMascotRoomEnded
		}
		return fn(tx, room, people, now)
	})
}

// AIBuddy returns the persona id of the room's buddy, or "".
func (r *MascotRoomRepository) AIBuddy(ctx context.Context, rawCode string) (string, error) {
	code, ok := lobby.NormalizeRoomCode(rawCode)
	if !ok {
		return "", ErrMascotRoomBadCode
	}
	db, err := r.dbOrErr()
	if err != nil {
		return "", err
	}
	var rows []domain.MascotRoomMember
	err = db.WithContext(ctx).Where("room_code = ? AND kind = ?", code, domain.RoomMemberAI).Limit(1).Find(&rows).Error
	if err != nil || len(rows) == 0 {
		return "", err
	}
	persona, ok := domain.AICompanionByMemberID(rows[0].UserID)
	if !ok {
		return "", nil
	}
	return persona.ID, nil
}

// applyMascotRoomAIBuddy drops the users foreign key that
// migrations/032_mascot_rooms.up.sql put on mascot_room_members.user_id, so a
// kind "ai" row can be stored. AutoMigrate never creates that key. Account
// deletion already removes memberships itself. SQLite tests have no key.
func applyMascotRoomAIBuddy(db *gorm.DB) error {
	if db == nil || db.Dialector == nil || db.Dialector.Name() != "postgres" {
		return nil
	}
	if !db.Migrator().HasTable(&domain.MascotRoomMember{}) || !db.Migrator().HasTable(&domain.User{}) {
		return nil
	}
	return db.Exec(mascotRoomAIBuddySQL).Error
}

// mascotRoomAIBuddySQL is migrations/050_mascot_room_ai_buddy.up.sql.
// TestMascotRoomAIBuddyMigrationMatchesBoot keeps the two copies the same.
const mascotRoomAIBuddySQL = `-- AI buddies are mascot_room_members rows with kind 'ai'. Their user_id is a
-- fixed persona id with no users row, so the users foreign key from 032 has to
-- go. Account deletion deletes memberships explicitly and does not rely on the
-- cascade. Older code keeps working without the key. Safe to run again.

DO $$
DECLARE
    fk record;
BEGIN
    FOR fk IN
        SELECT conname
        FROM pg_constraint
        WHERE conrelid = 'mascot_room_members'::regclass
          AND confrelid = 'users'::regclass
          AND contype = 'f'
    LOOP
        EXECUTE format('ALTER TABLE mascot_room_members DROP CONSTRAINT %I', fk.conname);
    END LOOP;
END $$;
`
