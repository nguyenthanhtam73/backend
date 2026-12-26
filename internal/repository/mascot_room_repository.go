package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/lobby"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Membership errors for Bé Da invite rooms. Messages stay generic so a
// handler can map them without logging the account or the code.
var (
	ErrMascotRoomNotFound  = errors.New("mascot room not found")
	ErrMascotRoomFull      = errors.New("mascot room full")
	ErrMascotRoomNotMember = errors.New("mascot room not a member")
	ErrMascotRoomBadCode   = errors.New("mascot room bad code")
	ErrMascotRoomEnded     = errors.New("this room has ended")
	// ErrMascotRoomAlreadyMember is returned by InviteRoom only.
	ErrMascotRoomAlreadyMember = errors.New("mascot room already a member")
)

// MascotRoomView is a room the caller is allowed to see.
// It has no account ids and no emails. EndsAt is when the room stops being
// active. Rooms have no display name; Code is the id.
type MascotRoomView struct {
	Code        string
	CreatedAt   time.Time
	EndsAt      time.Time
	Cap         int
	MemberCount int
	Joined      bool
	Owner       bool
	TreeType    string
	TreeName    string
	ImageKey    string
	Revealed    bool
}

// MascotRoomRepository stores invite rooms and their members.
type MascotRoomRepository struct {
	db *gorm.DB
}

// NewMascotRoomRepository returns a room repository.
func NewMascotRoomRepository(db *gorm.DB) *MascotRoomRepository {
	return &MascotRoomRepository{db: db}
}

// plantFailAfterConsume, when set, runs after a seed is consumed and before
// the room transaction commits. Tests use it to prove a later failure puts
// the seed back. Production leaves it nil.
var plantFailAfterConsume func() error

// Create opens a room and adds the owner as the first member.
// The room ends 8 days later. An account that is already in an active room
// gets AlreadyInRoomError and no new row. The user row lock plus the seat
// primary key keep two concurrent creates from both succeeding.
func (r *MascotRoomRepository) Create(ctx context.Context, owner uuid.UUID) (MascotRoomView, error) {
	return r.create(ctx, owner, domain.TreeTypeLeaf)
}

// CreateWithTree opens a room of the requested type.
// Leaf is free. Another common type spends one seed of that type. "mystery"
// spends one Hạt bí ẩn and rolls a plantable rare type. The seed is removed
// in the same transaction as the room, and only if the room is created.
func (r *MascotRoomRepository) CreateWithTree(ctx context.Context, owner uuid.UUID, rawType string) (MascotRoomView, error) {
	return r.create(ctx, owner, rawType)
}

func (r *MascotRoomRepository) create(ctx context.Context, owner uuid.UUID, treeType string) (MascotRoomView, error) {
	var zero MascotRoomView
	db, err := r.dbOrErr()
	if err != nil {
		return zero, err
	}
	if owner == uuid.Nil {
		return zero, fmt.Errorf("owner required")
	}
	if strings.TrimSpace(treeType) == "" {
		treeType = domain.TreeTypeLeaf
	}
	var view MascotRoomView
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockRoomUser(tx, owner); err != nil {
			return err
		}
		now := time.Now().UTC()
		if err := rejectIfInActiveRoom(tx, owner, now); err != nil {
			return err
		}
		plan, err := preparePlant(tx, owner, treeType)
		if err != nil {
			return err
		}
		treeType = plan.treeType
		created := now.Truncate(time.Second)
		ends := created.Add(domain.MascotRoomDuration)
		for i := 0; i < 8; i++ {
			code, err := lobby.NewRoomCode()
			if err != nil {
				return err
			}
			room := domain.MascotRoom{
				Code:        code,
				OwnerUserID: owner,
				CreatedAt:   created,
				EndsAt:      ends,
				MaxMembers:  lobby.RoomCap,
				TreeType:    treeType,
			}
			if err := tx.SavePoint("mascot_room_code").Error; err != nil {
				return err
			}
			if err := tx.Create(&room).Error; err != nil {
				if IsUniqueConflict(err) {
					if rb := tx.RollbackTo("mascot_room_code"); rb.Error != nil {
						return rb.Error
					}
					continue
				}
				return err
			}
			member := domain.MascotRoomMember{RoomCode: code, UserID: owner, JoinedAt: created, Kind: domain.RoomMemberUser}
			if err := tx.Create(&member).Error; err != nil {
				return err
			}
			if err := claimActiveSeat(tx, owner, code, ends, now); err != nil {
				return err
			}
			if err := consumePlant(tx, owner, plan, code, created, now); err != nil {
				return err
			}
			if plantFailAfterConsume != nil {
				if err := plantFailAfterConsume(); err != nil {
					return err
				}
			}
			view = MascotRoomView{
				Code: code, CreatedAt: created, EndsAt: ends, Cap: lobby.RoomCap,
				MemberCount: 1, Joined: true, Owner: true,
				TreeType: plan.treeType, TreeName: plan.name, ImageKey: plan.image, Revealed: plan.revealed,
			}
			return nil
		}
		return fmt.Errorf("could not allocate room code")
	})
	if err != nil {
		return zero, err
	}
	return view, nil
}

// Get loads a room for userID. Joined and Owner describe that caller.
func (r *MascotRoomRepository) Get(ctx context.Context, userID uuid.UUID, rawCode string) (MascotRoomView, error) {
	return r.load(ctx, userID, rawCode, false)
}

// ListOpenForUser returns the active rooms userID owns or still belongs to.
// A room is active until EndsAt. Ending does not delete the row; this list
// omits it anyway. The last member to leave still deletes an empty room.
// Newest created room first. The caller may own a room after leaving it,
// as long as someone else stayed and the end is still ahead.
func (r *MascotRoomRepository) ListOpenForUser(ctx context.Context, userID uuid.UUID) ([]MascotRoomView, error) {
	if userID == uuid.Nil {
		return nil, fmt.Errorf("user required")
	}
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	var memberships []domain.MascotRoomMember
	if err := db.WithContext(ctx).Where("user_id = ?", userID).Find(&memberships).Error; err != nil {
		return nil, err
	}
	joined := make(map[string]struct{}, len(memberships))
	codes := make([]string, 0, len(memberships))
	for _, member := range memberships {
		if _, seen := joined[member.RoomCode]; seen {
			continue
		}
		joined[member.RoomCode] = struct{}{}
		codes = append(codes, member.RoomCode)
	}
	q := db.WithContext(ctx).Order("created_at DESC, code ASC")
	if len(codes) == 0 {
		q = q.Where("owner_user_id = ?", userID)
	} else {
		q = q.Where("owner_user_id = ? OR code IN ?", userID, codes)
	}
	var rooms []domain.MascotRoom
	if err := q.Find(&rooms).Error; err != nil {
		return nil, err
	}
	if len(rooms) == 0 {
		return []MascotRoomView{}, nil
	}
	roomCodes := make([]string, len(rooms))
	for i, room := range rooms {
		roomCodes[i] = room.Code
	}
	var counts []struct {
		RoomCode string
		N        int
	}
	if err := realMembers(db.WithContext(ctx)).
		Model(&domain.MascotRoomMember{}).
		Select("room_code, COUNT(*) as n").
		Where("room_code IN ?", roomCodes).
		Group("room_code").
		Scan(&counts).Error; err != nil {
		return nil, err
	}
	nBy := make(map[string]int, len(counts))
	for _, count := range counts {
		nBy[count.RoomCode] = count.N
	}
	now := time.Now().UTC()
	out := make([]MascotRoomView, 0, len(rooms))
	for _, room := range rooms {
		n := nBy[room.Code]
		if n == 0 || !roomIsActive(room, now) {
			continue
		}
		_, member := joined[room.Code]
		out = append(out, roomView(room, userID, n, member))
	}
	return out, nil
}

// Join adds userID when the room has a free seat and is still active.
// Joining a room the account is already in is a no-op, including when older
// data still has that account in other active rooms. Joining a different
// active room returns AlreadyInRoomError. An ended room returns
// ErrMascotRoomEnded and keeps its rows. The user-row lock and the seat
// primary key make two concurrent joins of the same account commit once.
func (r *MascotRoomRepository) Join(ctx context.Context, userID uuid.UUID, rawCode string) (MascotRoomView, error) {
	var zero MascotRoomView
	code, ok := lobby.NormalizeRoomCode(rawCode)
	if !ok {
		return zero, ErrMascotRoomBadCode
	}
	if userID == uuid.Nil {
		return zero, fmt.Errorf("user required")
	}
	db, err := r.dbOrErr()
	if err != nil {
		return zero, err
	}
	var view MascotRoomView
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockRoomUser(tx, userID); err != nil {
			return err
		}
		now := time.Now().UTC()
		room, err := lockMascotRoom(tx, code)
		if err != nil {
			return err
		}
		if !roomIsActive(room, now) {
			return ErrMascotRoomEnded
		}
		n, member, err := memberState(tx, code, userID)
		if err != nil {
			return err
		}
		if member {
			view = roomView(room, userID, n, true)
			return nil
		}
		if err := rejectIfInActiveRoom(tx, userID, now); err != nil {
			return err
		}
		if n >= roomCap(room) {
			return ErrMascotRoomFull
		}
		if err := tx.SavePoint("room_member").Error; err != nil {
			return err
		}
		if err := tx.Create(&domain.MascotRoomMember{
			RoomCode: code,
			UserID:   userID,
			JoinedAt: now,
			Kind:     domain.RoomMemberUser,
		}).Error; err != nil {
			if !IsUniqueConflict(err) {
				return err
			}
			if rb := tx.RollbackTo("room_member"); rb.Error != nil {
				return rb.Error
			}
		} else {
			n++
		}
		// The AI buddy never holds the last real seat.
		if n >= roomCap(room) {
			if err := deleteAIBuddies(tx, code); err != nil {
				return err
			}
		}
		if err := claimActiveSeat(tx, userID, code, effectiveEndsAt(room), now); err != nil {
			return err
		}
		view = roomView(room, userID, n, true)
		return nil
	})
	if err != nil {
		return zero, err
	}
	return view, nil
}

// InviteRoom returns the code of the room inviter can invite target into.
// It reads only. Join still decides whether the invite can be taken.
//
// The inviter is checked first: ErrMascotRoomNotMember with no room at all,
// ErrMascotRoomEnded when every room they belong to is over, and
// ErrMascotRoomFull. A target already in that room is
// ErrMascotRoomAlreadyMember, and one in any other active room is
// AlreadyInRoomError. An inviter in several active rooms uses the one that
// ends last.
func (r *MascotRoomRepository) InviteRoom(ctx context.Context, inviter, target uuid.UUID) (string, error) {
	if inviter == uuid.Nil || target == uuid.Nil {
		return "", fmt.Errorf("user required")
	}
	db, err := r.dbOrErr()
	if err != nil {
		return "", err
	}
	db = db.WithContext(ctx)
	now := time.Now().UTC()
	rooms, err := activeRoomsFor(db, inviter, now)
	if err != nil {
		return "", err
	}
	if len(rooms) == 0 {
		var n int64
		if err := db.Model(&domain.MascotRoomMember{}).Where("user_id = ?", inviter).Count(&n).Error; err != nil {
			return "", err
		}
		if n > 0 {
			return "", ErrMascotRoomEnded
		}
		return "", ErrMascotRoomNotMember
	}
	room := rooms[0]
	n, _, err := memberState(db, room.Code, uuid.Nil)
	if err != nil {
		return "", err
	}
	if n >= roomCap(room) {
		return "", ErrMascotRoomFull
	}
	theirs, err := activeRoomsFor(db, target, now)
	if err != nil {
		return "", err
	}
	for _, other := range theirs {
		if other.Code == room.Code {
			return "", ErrMascotRoomAlreadyMember
		}
	}
	if len(theirs) > 0 {
		return "", &AlreadyInRoomError{Code: theirs[0].Code, EndsAt: theirs[0].EndsAt, Count: len(theirs)}
	}
	return room.Code, nil
}

// Leave removes userID only. The room creator cannot remove anyone else.
// There is no kick or ban. The room row is deleted when it has no members left.
func (r *MascotRoomRepository) Leave(ctx context.Context, userID uuid.UUID, rawCode string) error {
	code, ok := lobby.NormalizeRoomCode(rawCode)
	if !ok {
		return ErrMascotRoomBadCode
	}
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockRoomUser(tx, userID); err != nil {
			return err
		}
		if _, err := lockMascotRoom(tx, code); err != nil {
			return err
		}
		var leaving domain.MascotRoomMember
		err := tx.Where("room_code = ? AND user_id = ?", code, userID).Take(&leaving).Error
		if err == nil {
			if err := recordMemberLeave(tx, leaving, time.Now().UTC()); err != nil {
				return err
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := tx.Where("room_code = ? AND user_id = ?", code, userID).Delete(&domain.MascotRoomMember{}).Error; err != nil {
			return err
		}
		if err := releaseSeat(tx, userID, code); err != nil {
			return err
		}
		var n int64
		if err := realMembers(tx).Model(&domain.MascotRoomMember{}).Where("room_code = ?", code).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			if err := deleteAIBuddies(tx, code); err != nil {
				return err
			}
			if err := tx.Where("room_code = ?", code).Delete(&domain.MascotRoomActiveSeat{}).Error; err != nil {
				return err
			}
			if err := deleteRoomSharedRows(tx, []string{code}); err != nil {
				return err
			}
			return tx.Where("code = ?", code).Delete(&domain.MascotRoom{}).Error
		}
		return nil
	})
}

// RoomMember is one roster row. UserID stays inside the server.
// Kind is domain.RoomMemberUser or domain.RoomMemberAI.
type RoomMember struct {
	UserID   uuid.UUID
	Nickname string
	JoinedAt time.Time
	Kind     string
}

// ListLobbyMateIDs returns other accounts in the viewer's active mascot room.
// When the viewer has no active room, the slice is empty.
func (r *MascotRoomRepository) ListLobbyMateIDs(ctx context.Context, viewer uuid.UUID) ([]uuid.UUID, error) {
	if viewer == uuid.Nil {
		return nil, fmt.Errorf("user required")
	}
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	var seat domain.MascotRoomActiveSeat
	err = db.WithContext(ctx).Where("user_id = ? AND ends_at > ?", viewer, now).Take(&seat).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return []uuid.UUID{}, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	err = realMembers(db.WithContext(ctx)).
		Model(&domain.MascotRoomMember{}).
		Where("room_code = ? AND user_id <> ?", seat.RoomCode, viewer).
		Pluck("user_id", &ids).Error
	if err != nil {
		return nil, err
	}
	if ids == nil {
		return []uuid.UUID{}, nil
	}
	return ids, nil
}

// ListMembers returns the roster in join order. The code must already be canonical.
func (r *MascotRoomRepository) ListMembers(ctx context.Context, code string) ([]RoomMember, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	code, ok := lobby.NormalizeRoomCode(code)
	if !ok {
		return nil, ErrMascotRoomBadCode
	}
	var rows []domain.MascotRoomMember
	err = db.WithContext(ctx).
		Where("room_code = ?", code).
		Order("joined_at ASC, user_id ASC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]RoomMember, len(rows))
	for i, row := range rows {
		out[i] = RoomMember{UserID: row.UserID, Nickname: row.Nickname, JoinedAt: row.JoinedAt, Kind: row.Kind}
	}
	return out, nil
}

// SaveNickname stores the live room persona for this member.
// A name the lobby would reject is ignored. Missing membership is not an error.
func (r *MascotRoomRepository) SaveNickname(ctx context.Context, userID uuid.UUID, rawCode, nickname string) error {
	code, ok := lobby.NormalizeRoomCode(rawCode)
	if !ok {
		return ErrMascotRoomBadCode
	}
	if userID == uuid.Nil {
		return nil
	}
	nick, ok := lobby.CleanNickname(nickname)
	if !ok || utf8.RuneCountInString(nick) > lobby.MaxNicknameRunes {
		return nil
	}
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	return db.WithContext(ctx).
		Model(&domain.MascotRoomMember{}).
		Where("room_code = ? AND user_id = ?", code, userID).
		Update("nickname", nick).Error
}

// CanEnter reports whether userID is a member of an existing room.
// The live seat cap is enforced by the hub, not here.
func (r *MascotRoomRepository) CanEnter(ctx context.Context, userID uuid.UUID, rawCode string) error {
	view, err := r.load(ctx, userID, rawCode, true)
	if err != nil {
		return err
	}
	if !view.EndsAt.After(time.Now().UTC()) {
		return ErrMascotRoomEnded
	}
	return nil
}

func (r *MascotRoomRepository) load(ctx context.Context, userID uuid.UUID, rawCode string, membersOnly bool) (MascotRoomView, error) {
	var zero MascotRoomView
	code, ok := lobby.NormalizeRoomCode(rawCode)
	if !ok {
		return zero, ErrMascotRoomBadCode
	}
	db, err := r.dbOrErr()
	if err != nil {
		return zero, err
	}
	var room domain.MascotRoom
	err = db.WithContext(ctx).Where("code = ?", code).First(&room).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return zero, ErrMascotRoomNotFound
	}
	if err != nil {
		return zero, err
	}
	n, member, err := memberState(db.WithContext(ctx), code, userID)
	if err != nil {
		return zero, err
	}
	if membersOnly && !member {
		return zero, ErrMascotRoomNotMember
	}
	return roomView(room, userID, n, member), nil
}

func (r *MascotRoomRepository) dbOrErr() (*gorm.DB, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("database not configured")
	}
	return r.db, nil
}

// lockRoomUser serializes create, join, and leave for one account on
// Postgres. The seat primary key is the backstop when this lock is skipped
// (SQLite tests). The id is not scanned.
func lockRoomUser(tx *gorm.DB, userID uuid.UUID) error {
	if tx.Dialector == nil || tx.Dialector.Name() != "postgres" {
		return nil
	}
	return tx.Exec("SELECT id FROM users WHERE id = ? FOR UPDATE", userID).Error
}

func lockMascotRoom(tx *gorm.DB, code string) (domain.MascotRoom, error) {
	q := tx
	if tx.Dialector != nil && tx.Dialector.Name() == "postgres" {
		q = tx.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var room domain.MascotRoom
	err := q.Where("code = ?", code).First(&room).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.MascotRoom{}, ErrMascotRoomNotFound
	}
	if err != nil {
		return domain.MascotRoom{}, err
	}
	return room, nil
}

func memberState(tx *gorm.DB, code string, userID uuid.UUID) (count int, member bool, err error) {
	var n int64
	if err = realMembers(tx).Model(&domain.MascotRoomMember{}).Where("room_code = ?", code).Count(&n).Error; err != nil {
		return 0, false, err
	}
	if userID == uuid.Nil {
		return int(n), false, nil
	}
	var mine int64
	if err = tx.Model(&domain.MascotRoomMember{}).Where("room_code = ? AND user_id = ?", code, userID).Count(&mine).Error; err != nil {
		return 0, false, err
	}
	return int(n), mine > 0, nil
}

func roomCap(room domain.MascotRoom) int {
	if room.MaxMembers > 0 && room.MaxMembers < lobby.RoomCap {
		return room.MaxMembers
	}
	return lobby.RoomCap
}

func roomView(room domain.MascotRoom, userID uuid.UUID, count int, member bool) MascotRoomView {
	return MascotRoomView{
		Code:        room.Code,
		CreatedAt:   room.CreatedAt,
		EndsAt:      effectiveEndsAt(room),
		Cap:         roomCap(room),
		MemberCount: count,
		Joined:      member,
		Owner:       userID != uuid.Nil && room.OwnerUserID == userID,
	}
}
