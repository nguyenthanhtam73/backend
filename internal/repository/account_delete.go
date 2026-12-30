package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/service/email"
	"github.com/dadiary/backend/internal/storage"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ErrAccountNotFound means the account row was already gone.
var ErrAccountNotFound = errors.New("account not found")

// FindUser loads the account, or (nil, nil) when it does not exist.
func (r *UserDataRepository) FindUser(ctx context.Context, userID uuid.UUID) (*domain.User, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	if userID == uuid.Nil {
		return nil, fmt.Errorf("user id required")
	}
	var user domain.User
	tx := db.WithContext(ctx).Where("id = ?", userID).First(&user)
	if tx.Error != nil {
		if errors.Is(tx.Error, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, tx.Error
	}
	return &user, nil
}

// DeleteAccount removes the account and everything that still identifies the
// person. Photo keys are returned so the caller can delete files after commit.
//
// Deleted (hard): users (including reminder columns push_opt_in_skipped_at,
// push_opt_in_reshow_used_at, reminder_enabled, reminder_time,
// reminder_timezone, email unsubscribe, and first-touch attribution),
// signup_attributions, refresh_sessions, auth_handoff_tokens, skin_checks (including photo_context: close-up zone and
// touch answers), skin_analyses, skin_profiles, routine_entries,
// skincare_products, ai_user_feedbacks, feedbacks, affiliate_clicks,
// progress_logs, push_subscriptions, push_send_receipts, push_click_events,
// capture_reminder_claims, checkin_reminder_flags, routine_suggest_jobs,
// streaks, user_usages, user_mascot, user_mascot_items,
// mascot_rooms owned by this account, mascot_room_members,
// mascot_room_active_seats, daily_quest_claims, user_ai_friendships,
// ai_quiz_answers, ai_lost_item_claims, ai_wash_sessions, ai_room_visits,
// ai_lobby_greets, caro_entries, caro_boss_wins, caro_daily_quest_claims,
// caro_weekly_stats, caro_matches against an AI, caro_invites and the matches
// they started, subscriptions, admin_skin_reviews owned by this account,
// beta_signups whose email matches, and auth_email_codes plus
// auth_email_limit_hits rows keyed by this address. Keyless send and IP-hash
// rows stay until they age out, so deleting an account resets no send cap.
//
// Anonymized: funnel_events (user_id NULL, props scrubbed), paywall_views
// (user_id NULL), email_send_receipts (user_id replaced; no email column),
// email_engagement_events (user_id NULL, link scrubbed; the table has no
// email or recipient column), usage_events (user_id replaced),
// compatibility_checks (user_id replaced, verdict cleared; ip_hash kept only
// for rows still inside the one-hour IP cap), payment_orders
// (user_id NULL, custom data and webhook cleared; invoice number, amounts,
// and dates kept), payment_ops_events (invoice number unchanged),
// plan_change_logs (user ids NULL, this account's actor email cleared),
// caro_matches against another player (this seat blanked, and the other
// player's entry no longer names the account).
//
// Nullability of payment_orders.user_id and plan_change_logs user ids is
// applied once at startup (migration 024). This path only reads that state.
//
// There is no device-token table. First-touch attribution columns live on users
// and go away with that row. Active Premium is removed with the account; nothing
// here issues a refund.
func (r *UserDataRepository) DeleteAccount(ctx context.Context, userID uuid.UUID) ([]string, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	if userID == uuid.Nil {
		return nil, fmt.Errorf("user id required")
	}
	if err := accountDeletionSchemaReady(db); err != nil {
		return nil, err
	}

	var keys []string
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user domain.User
		if err := tx.Where("id = ?", userID).First(&user).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrAccountNotFound
			}
			return err
		}
		listed, err := listAccountPhotoKeys(tx, &user)
		if err != nil {
			return err
		}
		keys = listed
		if err := anonymizeAccountRows(tx, &user); err != nil {
			return err
		}
		if err := deletePersonalRows(tx, userID, true); err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", userID).Delete(&domain.PushClickEvent{}).Error; err != nil {
			return err
		}
		if tx.Migrator().HasTable(&domain.SignupAttribution{}) {
			if err := tx.Where("user_id = ?", userID).Delete(&domain.SignupAttribution{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Unscoped().Where("user_id = ?", userID).Delete(&domain.RefreshSession{}).Error; err != nil {
			return err
		}
		if tx.Migrator().HasTable(&domain.AuthHandoffToken{}) {
			if err := tx.Where("user_id = ?", userID).Delete(&domain.AuthHandoffToken{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Unscoped().Where("user_id = ?", userID).Delete(&domain.Subscription{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("admin_user_id = ?", userID).Delete(&domain.AdminSkinReview{}).Error; err != nil {
			return err
		}
		email := strings.ToLower(strings.TrimSpace(user.Email))
		if email != "" {
			if err := tx.Where("LOWER(email) = ?", email).Delete(&domain.BetaSignup{}).Error; err != nil {
				return err
			}
			if err := deleteAuthEmailRows(tx, email); err != nil {
				return err
			}
		}
		return tx.Unscoped().Where("id = ?", userID).Delete(&domain.User{}).Error
	})
	if err != nil {
		return nil, err
	}
	return keys, nil
}

func listAccountPhotoKeys(tx *gorm.DB, user *domain.User) ([]string, error) {
	if user == nil {
		return nil, fmt.Errorf("user required")
	}
	seen := map[string]struct{}{}
	addRaw := func(raw json.RawMessage) {
		rels, _ := dto.DecodeStringSlice(raw)
		for _, rel := range rels {
			addPhotoKey(seen, rel)
		}
	}
	add := func(raw string) { addPhotoKey(seen, raw) }

	var checks []domain.SkinCheck
	if err := tx.Unscoped().Select("image_urls").Where("user_id = ?", user.ID).Find(&checks).Error; err != nil {
		return nil, err
	}
	for i := range checks {
		addRaw(checks[i].ImageURLs)
	}
	var profiles []domain.SkinProfile
	if err := tx.Unscoped().Select("photo_urls").Where("user_id = ?", user.ID).Find(&profiles).Error; err != nil {
		return nil, err
	}
	for i := range profiles {
		addRaw(profiles[i].PhotoURLs)
	}
	var logs []domain.ProgressLog
	if err := tx.Unscoped().Select("image_urls").Where("user_id = ?", user.ID).Find(&logs).Error; err != nil {
		return nil, err
	}
	for i := range logs {
		addRaw(logs[i].ImageURLs)
	}
	var reviews []domain.AdminSkinReview
	if err := tx.Select("image_paths", "public_image_paths").Where("admin_user_id = ?", user.ID).Find(&reviews).Error; err != nil {
		return nil, err
	}
	for i := range reviews {
		addRaw(reviews[i].ImagePaths)
		addRaw(reviews[i].PublicImagePaths)
	}
	add(user.AvatarURL)

	out := make([]string, 0, len(seen))
	for key := range seen {
		out = append(out, key)
	}
	return out, nil
}

func addPhotoKey(seen map[string]struct{}, raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	if i := strings.Index(raw, "/uploads/"); i >= 0 {
		raw = raw[i:]
	} else if strings.Contains(raw, "://") {
		return
	}
	// Signed photo URLs are "/uploads/<key>?exp=&sig=". The object key is the
	// path. Dropping the query keeps deletion working when those URLs are stored.
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i]
	}
	key := storage.CleanKey(raw)
	if key == "" {
		return
	}
	seen[key] = struct{}{}
}

func anonymizeAccountRows(tx *gorm.DB, user *domain.User) error {
	email := strings.ToLower(strings.TrimSpace(user.Email))
	if err := anonymizeFunnelEvents(tx, user.ID, email); err != nil {
		return err
	}
	if err := tx.Exec(`UPDATE paywall_views SET user_id = NULL WHERE user_id = ?`, user.ID).Error; err != nil {
		return err
	}
	if err := tx.Exec(
		`UPDATE email_send_receipts SET user_id = ? WHERE user_id = ?`,
		uuid.New(), user.ID,
	).Error; err != nil {
		return err
	}
	if err := anonymizeEmailEngagement(tx, user.ID, email); err != nil {
		return err
	}
	if err := anonymizeCompatibilityChecks(tx, user.ID); err != nil {
		return err
	}
	if err := tx.Exec(
		`UPDATE usage_events SET user_id = ? WHERE user_id = ?`,
		uuid.New(), user.ID,
	).Error; err != nil {
		return err
	}
	if err := anonymizePaymentOrders(tx, user.ID); err != nil {
		return err
	}
	return anonymizePlanChangeLogs(tx, user.ID, email)
}

// deleteAuthEmailRows removes emailed codes and per-address limit rows.
func deleteAuthEmailRows(tx *gorm.DB, address string) error {
	hash := email.AddressHash(address)
	if tx.Migrator().HasTable(&domain.AuthEmailCode{}) {
		if err := tx.Where("email_hash = ?", hash).Delete(&domain.AuthEmailCode{}).Error; err != nil {
			return err
		}
	}
	if !tx.Migrator().HasTable(&domain.AuthEmailLimitHit{}) {
		return nil
	}
	return tx.Where("scope IN ? AND key_hash = ?",
		[]string{domain.AuthEmailHitRequestEmail, domain.AuthEmailHitSendAccount, domain.AuthEmailHitWrongGuess}, hash).
		Delete(&domain.AuthEmailLimitHit{}).Error
}

// SaveAccountDeleteOrphanKey records an object that background photo
// deletion could not remove. The account row is already gone.
func (r *UserDataRepository) SaveAccountDeleteOrphanKey(ctx context.Context, userIDHash, objectKey, lastErr string) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	if strings.TrimSpace(objectKey) == "" {
		return fmt.Errorf("object key required")
	}
	row := &domain.AccountDeleteOrphanKey{
		UserIDHash: userIDHash,
		ObjectKey:  objectKey,
		LastError:  lastErr,
	}
	return db.WithContext(ctx).Create(row).Error
}

// anonymizeCompatibilityChecks keeps recent rows so deleting an account does
// not reset the per-IP cap.
func anonymizeCompatibilityChecks(tx *gorm.DB, userID uuid.UUID) error {
	if !tx.Migrator().HasTable(&domain.CompatibilityCheck{}) {
		return nil
	}
	if err := tx.Model(&domain.CompatibilityCheck{}).
		Where("user_id = ? AND created_at <= ?", userID, time.Now().UTC().Add(-time.Hour)).
		Update("ip_hash", "").Error; err != nil {
		return err
	}
	return tx.Model(&domain.CompatibilityCheck{}).
		Where("user_id = ?", userID).
		Updates(map[string]any{"user_id": uuid.New(), "verdict": nil}).Error
}

func anonymizeEmailEngagement(tx *gorm.DB, userID uuid.UUID, email string) error {
	var events []domain.EmailEngagementEvent
	if err := tx.Where("user_id = ?", userID).Find(&events).Error; err != nil {
		return err
	}
	for i := range events {
		link := scrubPersonal(events[i].LinkURL, email, userID)
		if link == events[i].LinkURL {
			continue
		}
		if err := tx.Model(&domain.EmailEngagementEvent{}).
			Where("id = ?", events[i].ID).
			Update("link_url", link).Error; err != nil {
			return err
		}
	}
	return tx.Exec(`UPDATE email_engagement_events SET user_id = NULL WHERE user_id = ?`, userID).Error
}

func anonymizeFunnelEvents(tx *gorm.DB, userID uuid.UUID, email string) error {
	var events []domain.FunnelEvent
	if err := tx.Where("user_id = ?", userID).Find(&events).Error; err != nil {
		return err
	}
	for i := range events {
		props := scrubPersonal(string(events[i].Props), email, userID)
		if strings.TrimSpace(props) == "" {
			props = "{}"
		}
		if err := tx.Model(&domain.FunnelEvent{}).
			Where("id = ?", events[i].ID).
			Update("props", json.RawMessage(props)).Error; err != nil {
			return err
		}
	}
	return tx.Exec(`UPDATE funnel_events SET user_id = NULL WHERE user_id = ?`, userID).Error
}

func anonymizePaymentOrders(tx *gorm.DB, userID uuid.UUID) error {
	// Raw SQL so soft-deleted orders are included. invoice_number stays so
	// SePay reconciliation and a late webhook can still find the row.
	// payment_ops_events keep that same invoice number.
	return tx.Exec(
		`UPDATE payment_orders SET user_id = NULL, custom_data = '', raw_webhook = '' WHERE user_id = ?`,
		userID,
	).Error
}

func anonymizePlanChangeLogs(tx *gorm.DB, userID uuid.UUID, email string) error {
	var logs []domain.PlanChangeLog
	q := tx.Where("user_id = ? OR actor_user_id = ?", userID, userID)
	if email != "" {
		q = tx.Where("user_id = ? OR actor_user_id = ? OR LOWER(actor_email) = ?", userID, userID, email)
	}
	if err := q.Find(&logs).Error; err != nil {
		return err
	}
	for i := range logs {
		cleaned := scrubPersonal(logs[i].Reason, email, userID)
		if cleaned == logs[i].Reason {
			continue
		}
		if err := tx.Model(&domain.PlanChangeLog{}).Where("id = ?", logs[i].ID).Update("reason", cleaned).Error; err != nil {
			return err
		}
	}
	if err := tx.Exec(`UPDATE plan_change_logs SET user_id = NULL WHERE user_id = ?`, userID).Error; err != nil {
		return err
	}
	if err := tx.Exec(
		`UPDATE plan_change_logs SET actor_user_id = NULL, actor_email = '' WHERE actor_user_id = ?`,
		userID,
	).Error; err != nil {
		return err
	}
	if email == "" {
		return nil
	}
	return tx.Exec(
		`UPDATE plan_change_logs SET actor_email = '' WHERE LOWER(actor_email) = ?`,
		email,
	).Error
}

func scrubPersonal(raw, email string, userID uuid.UUID) string {
	if raw == "" {
		return raw
	}
	out := raw
	for _, part := range personalNeedles(email, userID) {
		out = strings.ReplaceAll(out, part, "")
	}
	return out
}

func personalNeedles(email string, userID uuid.UUID) []string {
	email = strings.TrimSpace(email)
	var parts []string
	if email != "" {
		parts = append(parts, email, strings.ToLower(email))
	}
	if userID != uuid.Nil {
		id := userID.String()
		parts = append(parts, id, strings.ReplaceAll(id, "-", ""))
		short := strings.ReplaceAll(id, "-", "")
		if len(short) > 8 {
			short = short[:8]
		}
		parts = append(parts, strings.ToUpper(short), short)
	}
	return parts
}
