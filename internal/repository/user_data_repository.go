package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/storage"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// UserDataRepository wipes personal skincare data for one account.
type UserDataRepository struct {
	db *gorm.DB
}

// NewUserDataRepository returns a user-data repository.
func NewUserDataRepository(db *gorm.DB) *UserDataRepository {
	return &UserDataRepository{db: db}
}

func (r *UserDataRepository) dbOrErr() (*gorm.DB, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("database not configured")
	}
	return r.db, nil
}

// DeleteAllPersonalData soft-deletes every user-owned row (GORM DeletedAt).
// The account row is kept; only diary/profile/shelf data is removed. Stored
// photo files are removed separately by the use case via the storage backend.
func (r *UserDataRepository) DeleteAllPersonalData(
	ctx context.Context,
	userID uuid.UUID,
) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	if userID == uuid.Nil {
		return fmt.Errorf("user id required")
	}

	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return deletePersonalRows(tx, userID, false)
	})
}

// deletePersonalRows removes diary rows for userID.
// hard is false for DELETE /me/data (GORM soft-delete where the model has DeletedAt;
// the account row stays). hard is true for account deletion so foreign keys and
// previously soft-deleted rows cannot keep the person linked.
func deletePersonalRows(tx *gorm.DB, userID uuid.UUID, hard bool) error {
	scope := func(q *gorm.DB) *gorm.DB {
		if hard {
			return q.Unscoped()
		}
		return q
	}
	checkQ := scope(tx).Model(&domain.SkinCheck{}).Select("id").Where("user_id = ?", userID)
	if err := scope(tx).Where("skin_check_id IN (?)", checkQ).Delete(&domain.SkinAnalysis{}).Error; err != nil {
		return err
	}
	models := []any{
		&domain.SkinCheck{},
		&domain.SkinProfile{},
		&domain.RoutineEntry{},
		&domain.SkincareProduct{},
		&domain.AIUserFeedback{},
		&domain.Feedback{},
		&domain.AffiliateClick{},
		&domain.ProgressLog{},
		&domain.PushSubscription{},
		&domain.PushSendReceipt{},
		&domain.CaptureReminderClaim{},
		&domain.CheckInReminderFlag{},
		&domain.RoutineSuggestJob{},
		// Streak / usage rows have no DeletedAt — Delete removes them either way.
		&domain.Streak{},
		&domain.UserUsage{},
	}
	for _, model := range models {
		if err := scope(tx).Where("user_id = ?", userID).Delete(model).Error; err != nil {
			return err
		}
	}
	// A diary wipe keeps the quota rows (otherwise it would refill the AI quota)
	// and only clears what the check concluded.
	if !hard && tx.Migrator().HasTable(&domain.CompatibilityCheck{}) {
		if err := tx.Model(&domain.CompatibilityCheck{}).Where("user_id = ?", userID).Update("verdict", nil).Error; err != nil {
			return err
		}
	}
	// The mascot is the account's cosmetic, not diary data, so a diary wipe keeps it.
	// Account deletion must remove it or the user row can fail its foreign key.
	if hard && tx.Migrator().HasTable(&domain.UserMascotItem{}) {
		if err := tx.Where("user_id = ?", userID).Delete(&domain.UserMascotItem{}).Error; err != nil {
			return err
		}
	}
	if hard && tx.Migrator().HasTable(&domain.UserMascot{}) {
		if err := tx.Where("user_id = ?", userID).Delete(&domain.UserMascot{}).Error; err != nil {
			return err
		}
	}
	if hard {
		if err := deleteOwnedMascotRooms(tx, userID); err != nil {
			return err
		}
		if err := deleteUserRoomSharedRows(tx, userID); err != nil {
			return err
		}
	}
	return nil
}

// deleteOwnedMascotRooms removes rooms this account owns and every membership
// they still have. Missing tables are ignored so older test databases stay valid.
func deleteOwnedMascotRooms(tx *gorm.DB, userID uuid.UUID) error {
	if tx == nil || !tx.Migrator().HasTable(&domain.MascotRoomMember{}) {
		return nil
	}
	var codes []string
	if tx.Migrator().HasTable(&domain.MascotRoom{}) {
		if err := tx.Model(&domain.MascotRoom{}).Where("owner_user_id = ?", userID).Pluck("code", &codes).Error; err != nil {
			return err
		}
		if len(codes) > 0 {
			var inRoom []domain.MascotRoomMember
			if err := tx.Where("room_code IN ?", codes).Find(&inRoom).Error; err != nil {
				return err
			}
			if err := recordMemberLeaves(tx, inRoom, time.Now().UTC()); err != nil {
				return err
			}
			if err := deleteRoomSharedRows(tx, codes); err != nil {
				return err
			}
			if err := tx.Where("room_code IN ?", codes).Delete(&domain.MascotRoomMember{}).Error; err != nil {
				return err
			}
		}
	}
	if tx.Migrator().HasTable(&domain.MascotRoomActiveSeat{}) {
		if len(codes) > 0 {
			if err := tx.Where("room_code IN ?", codes).Delete(&domain.MascotRoomActiveSeat{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("user_id = ?", userID).Delete(&domain.MascotRoomActiveSeat{}).Error; err != nil {
			return err
		}
	}
	var mine []domain.MascotRoomMember
	if err := tx.Where("user_id = ?", userID).Find(&mine).Error; err != nil {
		return err
	}
	if err := recordMemberLeaves(tx, mine, time.Now().UTC()); err != nil {
		return err
	}
	if err := tx.Where("user_id = ?", userID).Delete(&domain.MascotRoomMember{}).Error; err != nil {
		return err
	}
	for _, left := range mine {
		var people int64
		if err := realMembers(tx).Model(&domain.MascotRoomMember{}).Where("room_code = ?", left.RoomCode).Count(&people).Error; err != nil {
			return err
		}
		if people == 0 {
			if err := deleteAIBuddies(tx, left.RoomCode); err != nil {
				return err
			}
		}
	}
	if len(codes) == 0 {
		return nil
	}
	return tx.Where("code IN ?", codes).Delete(&domain.MascotRoom{}).Error
}

// ListPhotoKeys returns every stored photo key owned by the user (check-ins,
// onboarding, progress logs) so GDPR wipe can delete date-prefixed R2 objects
// that DeletePrefix(userID+"/") would miss.
func (r *UserDataRepository) ListPhotoKeys(ctx context.Context, userID uuid.UUID) ([]string, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	if userID == uuid.Nil {
		return nil, fmt.Errorf("user id required")
	}

	seen := map[string]struct{}{}
	add := func(raw json.RawMessage) {
		rels, _ := dto.DecodeStringSlice(raw)
		for _, rel := range rels {
			k := storage.CleanKey(rel)
			if k == "" {
				continue
			}
			seen[k] = struct{}{}
		}
	}

	var checks []domain.SkinCheck
	if err := db.WithContext(ctx).
		Select("image_urls").
		Where("user_id = ?", userID).
		Find(&checks).Error; err != nil {
		return nil, err
	}
	for i := range checks {
		add(checks[i].ImageURLs)
	}

	var profiles []domain.SkinProfile
	if err := db.WithContext(ctx).
		Select("photo_urls").
		Where("user_id = ?", userID).
		Find(&profiles).Error; err != nil {
		return nil, err
	}
	for i := range profiles {
		add(profiles[i].PhotoURLs)
	}

	var logs []domain.ProgressLog
	if err := db.WithContext(ctx).
		Select("image_urls").
		Where("user_id = ?", userID).
		Find(&logs).Error; err != nil {
		return nil, err
	}
	for i := range logs {
		add(logs[i].ImageURLs)
	}

	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	return out, nil
}
