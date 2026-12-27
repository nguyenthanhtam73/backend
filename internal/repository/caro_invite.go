package repository

import (
	"context"
	"errors"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// DisplayName is the account name. Callers must reduce it before showing it
// to anyone else.
func (r *CaroRepository) DisplayName(ctx context.Context, userID uuid.UUID) (string, error) {
	db, err := r.ready(ctx)
	if err != nil {
		return "", err
	}
	var users []domain.User
	if err := db.Select("display_name").Where("id = ?", userID).Limit(1).Find(&users).Error; err != nil {
		return "", err
	}
	if len(users) == 0 {
		return "", nil
	}
	return users[0].DisplayName, nil
}

// CreateInvite stores a new link and cancels the account's oldest unjoined
// ones beyond maxOpen. The account row lock serializes two creates.
func (r *CaroRepository) CreateInvite(ctx context.Context, invite domain.CaroInvite, maxOpen int, now time.Time) error {
	db, err := r.ready(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := lockDailyQuestUser(tx, invite.InviterID); err != nil {
			return err
		}
		var open []domain.CaroInvite
		if err := tx.Select("code").
			Where("inviter_user_id = ? AND status = ? AND expires_at > ?", invite.InviterID, domain.CaroInviteWaiting, now.UTC()).
			Order("created_at DESC").Find(&open).Error; err != nil {
			return err
		}
		if keep := max(maxOpen-1, 0); len(open) > keep {
			codes := make([]string, 0, len(open)-keep)
			for _, old := range open[keep:] {
				codes = append(codes, old.Code)
			}
			if err := tx.Model(&domain.CaroInvite{}).
				Where("code IN ? AND status = ?", codes, domain.CaroInviteWaiting).
				Update("status", domain.CaroInviteCanceled).Error; err != nil {
				return err
			}
		}
		return tx.Omit(clause.Associations).Create(&invite).Error
	})
}

// Invite loads one link by code.
func (r *CaroRepository) Invite(ctx context.Context, code string) (domain.CaroInvite, error) {
	var invite domain.CaroInvite
	db, err := r.ready(ctx)
	if err != nil {
		return invite, err
	}
	err = db.Where("code = ?", code).Take(&invite).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return invite, domain.NewCaroError(domain.CaroCodeInviteNotFound)
	}
	return invite, err
}

// CancelInvite cancels an unjoined link of inviterID. It reports false when
// the link is no longer waiting.
func (r *CaroRepository) CancelInvite(ctx context.Context, code string, inviterID uuid.UUID, now time.Time) (bool, error) {
	db, err := r.ready(ctx)
	if err != nil {
		return false, err
	}
	res := db.Model(&domain.CaroInvite{}).
		Where("code = ? AND inviter_user_id = ? AND status = ? AND expires_at > ?",
			code, inviterID, domain.CaroInviteWaiting, now.UTC()).
		Update("status", domain.CaroInviteCanceled)
	return res.RowsAffected > 0, res.Error
}

// ClaimInvite gives a waiting link to one guest. A match, when given, is
// started in the same transaction. It reports false when another guest, a
// cancel, or the expiry came first.
func (r *CaroRepository) ClaimInvite(ctx context.Context, claim domain.CaroInviteClaim, match *domain.CaroMatch, now time.Time) (bool, error) {
	db, err := r.ready(ctx)
	if err != nil {
		return false, err
	}
	claimed := false
	err = db.Transaction(func(tx *gorm.DB) error {
		at := now.UTC()
		set := map[string]any{
			"status": domain.CaroInviteActive, "match_mode": claim.MatchMode, "match_id": claim.MatchID,
			"guest_id": claim.GuestID, "guest_name": claim.GuestName, "claimed_at": at,
		}
		if match != nil {
			set["started_at"] = at
		}
		res := tx.Model(&domain.CaroInvite{}).
			Where("code = ? AND status = ? AND expires_at > ?", claim.Code, domain.CaroInviteWaiting, at).
			Updates(set)
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}
		claimed = true
		if match == nil {
			return nil
		}
		return startCaroMatch(tx, *match, nil, now)
	})
	if err != nil {
		return false, err
	}
	return claimed, nil
}

// StartInviteMatch deals the board of a joined link, once: the inviter's
// accept and the guest's fallback race for it. It reports false when the
// board was already dealt or the link closed.
func (r *CaroRepository) StartInviteMatch(ctx context.Context, code string, match domain.CaroMatch, seats []domain.CaroEntry, now time.Time) (bool, error) {
	db, err := r.ready(ctx)
	if err != nil {
		return false, err
	}
	started := false
	err = db.Transaction(func(tx *gorm.DB) error {
		// Account rows before the invite row, the order every Caro write uses.
		if err := lockCaroUsers(tx, seats); err != nil {
			return err
		}
		res := tx.Model(&domain.CaroInvite{}).
			Where("code = ? AND status = ? AND started_at IS NULL", code, domain.CaroInviteActive).
			Updates(map[string]any{"started_at": now.UTC(), "match_mode": match.Mode})
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}
		started = true
		return startCaroMatch(tx, match, seats, now)
	})
	if err != nil {
		return false, err
	}
	return started, nil
}

// CloseInvite ends a joined link whose board was never dealt.
func (r *CaroRepository) CloseInvite(ctx context.Context, code string) (bool, error) {
	db, err := r.ready(ctx)
	if err != nil {
		return false, err
	}
	res := db.Model(&domain.CaroInvite{}).
		Where("code = ? AND status = ? AND started_at IS NULL", code, domain.CaroInviteActive).
		Update("status", domain.CaroInviteCompleted)
	return res.RowsAffected > 0, res.Error
}
