package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/reminder"
	"github.com/dadiary/backend/internal/service/email"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// UserRepository persists and loads users. Implementations live in this package;
// usecases depend on this interface (ports) for testability.
type UserRepository interface {
	Create(ctx context.Context, user *domain.User) error
	GetByEmail(ctx context.Context, email string) (*domain.User, error)
	GetByID(ctx context.Context, id uuid.UUID) (*domain.User, error)
	UsernameExists(ctx context.Context, username string) (bool, error)
}

// GormUserRepository is the Postgres-backed UserRepository.
type GormUserRepository struct {
	db *gorm.DB
}

// NewUserRepository returns a UserRepository backed by GORM.
// Callers must pass a non-nil *gorm.DB; methods return errors if db is nil.
func NewUserRepository(db *gorm.DB) *GormUserRepository {
	return &GormUserRepository{db: db}
}

// SetCreatedAtForTest overwrites users.created_at (unit tests / fixtures only).
func (r *GormUserRepository) SetCreatedAtForTest(ctx context.Context, id uuid.UUID, at time.Time) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	if id == uuid.Nil {
		return fmt.Errorf("user id required")
	}
	return db.WithContext(ctx).Model(&domain.User{}).
		Where("id = ?", id).
		Update("created_at", at).Error
}

func (r *GormUserRepository) dbOrErr() (*gorm.DB, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("database not configured")
	}
	return r.db, nil
}

// Create inserts a new user row.
func (r *GormUserRepository) Create(ctx context.Context, user *domain.User) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	return db.WithContext(ctx).Create(user).Error
}

// GetByEmail loads a user by case-insensitive email match.
func (r *GormUserRepository) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	email = strings.TrimSpace(strings.ToLower(email))
	var u domain.User
	tx := db.WithContext(ctx).Where("LOWER(email) = ?", email).First(&u)
	if tx.Error != nil {
		if errors.Is(tx.Error, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, tx.Error
	}
	return &u, nil
}

// GetByID loads a user by primary key.
func (r *GormUserRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	var u domain.User
	tx := db.WithContext(ctx).Where("id = ?", id).First(&u)
	if tx.Error != nil {
		if errors.Is(tx.Error, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, tx.Error
	}
	return &u, nil
}

// UsernameExists returns true if any user has the exact username (case-sensitive as stored).
func (r *GormUserRepository) UsernameExists(ctx context.Context, username string) (bool, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return false, err
	}
	var count int64
	tx := db.WithContext(ctx).Model(&domain.User{}).Where("username = ?", username).Count(&count)
	if tx.Error != nil {
		return false, tx.Error
	}
	return count > 0, nil
}

// SetEmailUnsubscribedAt records an outbound-email opt-out (idempotent).
func (r *GormUserRepository) SetEmailUnsubscribedAt(
	ctx context.Context,
	userID uuid.UUID,
	at time.Time,
) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	if userID == uuid.Nil {
		return fmt.Errorf("user id required")
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return db.WithContext(ctx).Model(&domain.User{}).
		Where("id = ?", userID).
		Where("email_unsubscribed_at IS NULL").
		Update("email_unsubscribed_at", at).Error
}

// SaveReminderEmailState writes D0/D1 reminder suppression for one user.
// A nil suppressedAt clears email_reminder_suppressed_at. An empty addressHash
// clears the tracked address (the mailbox changed, or a send succeeded).
func (r *GormUserRepository) SaveReminderEmailState(
	ctx context.Context,
	userID uuid.UUID,
	failCount int,
	addressHash string,
	suppressedAt *time.Time,
) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	if userID == uuid.Nil {
		return fmt.Errorf("user id required")
	}
	if failCount < 0 {
		failCount = 0
	}
	return db.WithContext(ctx).Exec(
		`UPDATE users
		 SET email_reminder_fail_count = ?,
		     email_reminder_hash = ?,
		     email_reminder_suppressed_at = ?
		 WHERE id = ? AND deleted_at IS NULL`,
		failCount, addressHash, suppressedAt, userID,
	).Error
}

// SuppressReminderEmail records webhook bounce/complaint suppression for address
// (hash + timestamp). Idempotent for the same address; updates when the hash changes.
func (r *GormUserRepository) SuppressReminderEmail(
	ctx context.Context,
	userID uuid.UUID,
	address string,
	at time.Time,
) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	if userID == uuid.Nil {
		return fmt.Errorf("user id required")
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	hash := email.AddressHash(address)
	return db.WithContext(ctx).Exec(
		`UPDATE users
		 SET email_reminder_suppressed_at = ?,
		     email_reminder_hash = ?,
		     email_reminder_fail_count = ?
		 WHERE id = ? AND deleted_at IS NULL
		   AND (email_reminder_suppressed_at IS NULL OR email_reminder_hash <> ?)`,
		at, hash, domain.ReminderSuppressAfterRejections, userID, hash,
	).Error
}

// SetReminderSchedule writes the per-user reminder schedule. A nil pointer
// leaves that column unchanged. enabled nil means "never set" only when the
// column is still NULL; this method does not clear a stored value back to NULL.
func (r *GormUserRepository) SetReminderSchedule(
	ctx context.Context,
	userID uuid.UUID,
	enabled *bool,
	hhmm *string,
	tz *string,
) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	if userID == uuid.Nil {
		return fmt.Errorf("user id required")
	}
	updates := map[string]any{}
	if enabled != nil {
		updates["reminder_enabled"] = *enabled
	}
	if hhmm != nil {
		updates["reminder_time"] = *hhmm
	}
	if tz != nil {
		updates["reminder_timezone"] = *tz
	}
	if len(updates) == 0 {
		return nil
	}
	return db.WithContext(ctx).Model(&domain.User{}).
		Where("id = ?", userID).
		Updates(updates).Error
}

// ListSavedReminderUsers returns active users with a saved capture schedule
// (reminder_enabled true and a non-empty reminder_time). job is the
// scheduled_capture caller. reminder.ExcludeMuted drops reminder_enabled =
// false. NULL enabled is not a saved schedule and is not listed.
func (r *GormUserRepository) ListSavedReminderUsers(
	ctx context.Context,
	limit int,
	job reminder.JobID,
) ([]domain.User, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 5000 {
		limit = 5000
	}
	var rows []domain.User
	err = reminder.ExcludeMuted(ctx, db.WithContext(ctx).
		Model(&domain.User{}).
		Where("is_active = ?", true).
		Where("reminder_enabled = ?", true).
		Where("reminder_time IS NOT NULL AND reminder_time <> ?", ""),
		"id",
		job,
	).Order("id ASC").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// SetPushOptInSkippedAt records the first dismissal of the push permission card.
// A later call does not move the timestamp.
func (r *GormUserRepository) SetPushOptInSkippedAt(
	ctx context.Context,
	userID uuid.UUID,
	at time.Time,
) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	if userID == uuid.Nil {
		return fmt.Errorf("user id required")
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return db.WithContext(ctx).Model(&domain.User{}).
		Where("id = ? AND push_opt_in_skipped_at IS NULL", userID).
		Update("push_opt_in_skipped_at", at.UTC()).Error
}

// SetPushOptInReshowUsedAt records that the one allowed re-show was consumed.
func (r *GormUserRepository) SetPushOptInReshowUsedAt(
	ctx context.Context,
	userID uuid.UUID,
	at time.Time,
) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	if userID == uuid.Nil {
		return fmt.Errorf("user id required")
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return db.WithContext(ctx).Model(&domain.User{}).
		Where("id = ? AND push_opt_in_reshow_used_at IS NULL", userID).
		Update("push_opt_in_reshow_used_at", at.UTC()).Error
}

// SetOnboardingSkipped updates users.onboarding_skipped for the given account.
func (r *GormUserRepository) SetOnboardingSkipped(ctx context.Context, userID uuid.UUID, skipped bool) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	if userID == uuid.Nil {
		return fmt.Errorf("user id required")
	}
	tx := db.WithContext(ctx).Model(&domain.User{}).
		Where("id = ?", userID).
		Update("onboarding_skipped", skipped)
	return tx.Error
}

// AdminUserSearchFilter controls GET /admin/users pagination + query.
type AdminUserSearchFilter struct {
	Query    string
	Page     int
	PageSize int
}

// SearchAdmin lists users matching email / username / display_name (ILIKE).
func (r *GormUserRepository) SearchAdmin(
	ctx context.Context,
	filter AdminUserSearchFilter,
) ([]domain.User, int64, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, 0, err
	}
	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	q := db.WithContext(ctx).Model(&domain.User{})
	term := strings.TrimSpace(filter.Query)
	if term != "" {
		like := "%" + strings.ToLower(term) + "%"
		q = q.Where(
			"LOWER(email) LIKE ? OR LOWER(username) LIKE ? OR LOWER(display_name) LIKE ?",
			like, like, like,
		)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var rows []domain.User
	err = q.Order("created_at DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// GetByIDForUpdateTx loads a user with SELECT … FOR UPDATE (must be inside a tx).
// Used by SePay IPN so concurrent webhooks cannot race plan_tier / plan_expires_at.
func (r *GormUserRepository) GetByIDForUpdateTx(tx *gorm.DB, userID uuid.UUID) (*domain.User, error) {
	if tx == nil {
		return nil, fmt.Errorf("transaction required")
	}
	if userID == uuid.Nil {
		return nil, fmt.Errorf("user id required")
	}
	var u domain.User
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ?", userID).
		First(&u).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &u, nil
}

// SubscriptionStatePatch is a partial update for users.* subscription columns.
// Pointer / bool flags distinguish "leave unchanged" from "set NULL".
type SubscriptionStatePatch struct {
	PlanTier           domain.PlanTier
	SetPlanTier        bool
	PlanExpiresAt      *time.Time
	SetPlanExpiresAt   bool // when true, nil PlanExpiresAt → SQL NULL
	TrialEndsAt        *time.Time
	SetTrialEndsAt     bool
	CanceledAt         *time.Time
	SetCanceledAt      bool
	SubscriptionStatus domain.SubscriptionStatus
	SetStatus          bool
}

// UpdatePlanTierTx sets plan_tier (+ expiry) inside an open transaction.
//
//   - Free → clears plan_expires_at + canceled_at; status → expired (keeps trial_ends_at)
//   - Paid → writes expiresAt (nil = lifetime / admin grant, SQL NULL)
func (r *GormUserRepository) UpdatePlanTierTx(
	tx *gorm.DB,
	userID uuid.UUID,
	tier domain.PlanTier,
	expiresAt *time.Time,
) (*domain.User, error) {
	tier = domain.NormalizePlanTier(tier)
	patch := SubscriptionStatePatch{
		PlanTier:         tier,
		SetPlanTier:      true,
		PlanExpiresAt:    expiresAt,
		SetPlanExpiresAt: true,
	}
	if !tier.IsPaidPlan() {
		patch.PlanExpiresAt = nil
		patch.CanceledAt = nil
		patch.SetCanceledAt = true
		patch.SubscriptionStatus = domain.SubStatusExpired
		patch.SetStatus = true
	} else if expiresAt != nil {
		// Best-effort status for legacy callers (SePay fulfill / admin) that
		// have not yet migrated to SubscriptionService.HandleRenewal.
		patch.SubscriptionStatus = domain.SubStatusActive
		patch.SetStatus = true
		patch.CanceledAt = nil
		patch.SetCanceledAt = true
	} else {
		patch.SubscriptionStatus = domain.SubStatusActive
		patch.SetStatus = true
	}
	return r.ApplySubscriptionStateTx(tx, userID, patch)
}

// ApplySubscriptionStateTx updates subscription columns inside an open transaction.
func (r *GormUserRepository) ApplySubscriptionStateTx(
	tx *gorm.DB,
	userID uuid.UUID,
	patch SubscriptionStatePatch,
) (*domain.User, error) {
	if tx == nil {
		return nil, fmt.Errorf("transaction required")
	}
	if userID == uuid.Nil {
		return nil, fmt.Errorf("user id required")
	}
	updates := map[string]any{}
	if patch.SetPlanTier {
		updates["plan_tier"] = domain.NormalizePlanTier(patch.PlanTier)
	}
	if patch.SetPlanExpiresAt {
		if patch.PlanExpiresAt == nil {
			updates["plan_expires_at"] = gorm.Expr("NULL")
		} else {
			updates["plan_expires_at"] = patch.PlanExpiresAt.UTC()
		}
	}
	if patch.SetTrialEndsAt {
		if patch.TrialEndsAt == nil {
			updates["trial_ends_at"] = gorm.Expr("NULL")
		} else {
			updates["trial_ends_at"] = patch.TrialEndsAt.UTC()
		}
	}
	if patch.SetCanceledAt {
		if patch.CanceledAt == nil {
			updates["canceled_at"] = gorm.Expr("NULL")
		} else {
			updates["canceled_at"] = patch.CanceledAt.UTC()
		}
	}
	if patch.SetStatus {
		updates["subscription_status"] = domain.NormalizeSubscriptionStatus(patch.SubscriptionStatus)
	}
	if len(updates) == 0 {
		return r.GetByIDForUpdateTx(tx, userID)
	}
	res := tx.Model(&domain.User{}).
		Where("id = ?", userID).
		Updates(updates)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	var u domain.User
	if err := tx.Where("id = ?", userID).First(&u).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &u, nil
}

// ListExpiredPaidUsers returns paid users whose plan_expires_at is at or before now.
// Prefer ListPastGracePaidUsers for the daily cron (respects grace period).
func (r *GormUserRepository) ListExpiredPaidUsers(
	ctx context.Context,
	now time.Time,
	limit int,
) ([]domain.User, error) {
	return r.listPaidUsersExpiresAtOrBefore(ctx, now, limit)
}

// CountActivePremiumUsers counts users currently on a paid plan_tier.
func (r *GormUserRepository) CountActivePremiumUsers(ctx context.Context) (int64, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return 0, err
	}
	var n int64
	err = db.WithContext(ctx).Model(&domain.User{}).
		Where("plan_tier IN ?", []domain.PlanTier{domain.PlanPremium, domain.PlanPremiumPlus}).
		Count(&n).Error
	return n, err
}

// CountUsersBySubscriptionStatus counts users with the given stored status.
func (r *GormUserRepository) CountUsersBySubscriptionStatus(
	ctx context.Context,
	status domain.SubscriptionStatus,
) (int64, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return 0, err
	}
	var n int64
	err = db.WithContext(ctx).Model(&domain.User{}).
		Where("subscription_status = ?", domain.NormalizeSubscriptionStatus(status)).
		Count(&n).Error
	return n, err
}

// CountLifetimePaidUsers counts paid plan_tier rows with NULL plan_expires_at
// (admin lifetime grants — no subscriptions row by design).
func (r *GormUserRepository) CountLifetimePaidUsers(ctx context.Context) (int64, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return 0, err
	}
	var n int64
	err = db.WithContext(ctx).Model(&domain.User{}).
		Where("plan_tier IN ?", []domain.PlanTier{domain.PlanPremium, domain.PlanPremiumPlus}).
		Where("plan_expires_at IS NULL").
		Count(&n).Error
	return n, err
}

// ListPaidLookingUsers returns users whose stored columns claim paid or open
// access (plan_tier paid, or subscription_status in an open lifecycle state).
// Used by billing reconcile so dated Premium without a covering subscription
// is still selected.
func (r *GormUserRepository) ListPaidLookingUsers(
	ctx context.Context,
	limit int,
) ([]domain.User, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	if limit < 1 {
		limit = 200
	}
	if limit > 2000 {
		limit = 2000
	}
	var rows []domain.User
	err = db.WithContext(ctx).
		Where(
			"plan_tier IN ? OR subscription_status IN ?",
			[]domain.PlanTier{domain.PlanPremium, domain.PlanPremiumPlus},
			domain.OpenSubscriptionStatuses(),
		).
		Order("updated_at ASC").
		Limit(limit).
		Find(&rows).Error
	return rows, err
}

// CountActivePremiumInPeriod counts users whose stored entitlement is still in
// a billed window: paid plan, status=active, plan_expires_at in the future.
// Excludes lifetime grants (NULL plan_expires_at) and in-grace / expired users.
func (r *GormUserRepository) CountActivePremiumInPeriod(ctx context.Context, now time.Time) (int64, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return 0, err
	}
	var n int64
	err = db.WithContext(ctx).Model(&domain.User{}).
		Where("plan_tier IN ?", []domain.PlanTier{domain.PlanPremium, domain.PlanPremiumPlus}).
		Where("subscription_status = ?", domain.SubStatusActive).
		Where("plan_expires_at IS NOT NULL AND plan_expires_at > ?", now.UTC()).
		Count(&n).Error
	return n, err
}

// UpcomingExpiry is a compact row for admin payment metrics.
type UpcomingExpiry struct {
	UserID        uuid.UUID
	Email         string
	PlanTier      domain.PlanTier
	PlanExpiresAt time.Time
}

// ListUpcomingExpiries returns paid users whose plan_expires_at is in [now, now+within].
func (r *GormUserRepository) ListUpcomingExpiries(
	ctx context.Context,
	now time.Time,
	within time.Duration,
	limit int,
) ([]UpcomingExpiry, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	if limit < 1 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	from := now.UTC()
	to := from.Add(within)
	var rows []domain.User
	err = db.WithContext(ctx).
		Select("id", "email", "plan_tier", "plan_expires_at").
		Where("plan_tier IN ? AND plan_expires_at IS NOT NULL AND plan_expires_at >= ? AND plan_expires_at <= ?",
			[]domain.PlanTier{domain.PlanPremium, domain.PlanPremiumPlus},
			from, to,
		).
		Order("plan_expires_at ASC").
		Limit(limit).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]UpcomingExpiry, 0, len(rows))
	for i := range rows {
		if rows[i].PlanExpiresAt == nil {
			continue
		}
		out = append(out, UpcomingExpiry{
			UserID:        rows[i].ID,
			Email:         rows[i].Email,
			PlanTier:      domain.NormalizePlanTier(rows[i].PlanTier),
			PlanExpiresAt: rows[i].PlanExpiresAt.UTC(),
		})
	}
	return out, nil
}

// ListPastGracePaidUsers returns paid users whose grace window has ended
// (plan_expires_at + graceDays <= now). Used by the daily downgrade cron.
func (r *GormUserRepository) ListPastGracePaidUsers(
	ctx context.Context,
	now time.Time,
	graceDays int,
	limit int,
) ([]domain.User, error) {
	graceDays = domain.ClampGraceDays(graceDays)
	// plan_expires_at <= now - graceDays  ⇔  plan_expires_at + grace <= now
	cutoff := now.UTC().Add(-domain.DaysDuration(graceDays))
	return r.listPaidUsersExpiresAtOrBefore(ctx, cutoff, limit)
}

// ListCreatedBetween returns active users whose created_at is in [from, to).
// Used by the D0/D1 check-in reminder refresh to find new-account cohorts.
func (r *GormUserRepository) ListCreatedBetween(
	ctx context.Context,
	from, to time.Time,
	limit int,
) ([]domain.User, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	if limit < 1 {
		limit = 200
	}
	if limit > 5000 {
		limit = 5000
	}
	var rows []domain.User
	err = db.WithContext(ctx).
		Where("created_at >= ? AND created_at < ?", from, to).
		Where("is_active = ?", true).
		Order("created_at ASC").
		Limit(limit).
		Find(&rows).Error
	return rows, err
}

func (r *GormUserRepository) listPaidUsersExpiresAtOrBefore(
	ctx context.Context,
	expiresAtOrBefore time.Time,
	limit int,
) ([]domain.User, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	if limit < 1 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	var rows []domain.User
	err = db.WithContext(ctx).
		Where("plan_tier IN ? AND plan_expires_at IS NOT NULL AND plan_expires_at <= ?",
			[]domain.PlanTier{domain.PlanPremium, domain.PlanPremiumPlus},
			expiresAtOrBefore.UTC(),
		).
		Order("plan_expires_at ASC").
		Limit(limit).
		Find(&rows).Error
	return rows, err
}

// CountCreatedSince counts non-deleted users with created_at >= since.
func (r *GormUserRepository) CountCreatedSince(ctx context.Context, since time.Time) (int64, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return 0, err
	}
	var n int64
	err = db.WithContext(ctx).Model(&domain.User{}).
		Where("created_at >= ?", since.UTC()).
		Count(&n).Error
	return n, err
}

// FunnelSignupRow is the compact signup payload for D0/D1 aggregation.
type FunnelSignupRow struct {
	ID        uuid.UUID
	CreatedAt time.Time
}

// ListFunnelSignups returns every non-deleted user's id + created_at.
func (r *GormUserRepository) ListFunnelSignups(ctx context.Context) ([]FunnelSignupRow, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	var rows []FunnelSignupRow
	err = db.WithContext(ctx).Model(&domain.User{}).
		Select("id", "created_at").
		Order("created_at ASC").
		Find(&rows).Error
	return rows, err
}

// RegistrationAttributionRow is the first-touch slice used to bucket a signup.
// Email, username, and user id are not selected.
type RegistrationAttributionRow struct {
	CreatedAt time.Time `gorm:"column:created_at"`
	UTMSource *string   `gorm:"column:utm_source"`
	UTMMedium *string   `gorm:"column:utm_medium"`
	FBCLID    *string   `gorm:"column:fbclid"`
	TTCLID    *string   `gorm:"column:ttclid"`
}

// ListRegistrationAttributionSince returns attribution columns for non-deleted
// users with created_at >= since. Inactive accounts are included: they still
// registered. Soft-deleted rows are excluded by the users model scope.
func (r *GormUserRepository) ListRegistrationAttributionSince(ctx context.Context, since time.Time) ([]RegistrationAttributionRow, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	var rows []RegistrationAttributionRow
	err = db.WithContext(ctx).Model(&domain.User{}).
		Select("created_at", "utm_source", "utm_medium", "fbclid", "ttclid").
		Where("created_at >= ?", since.UTC()).
		Order("created_at ASC").
		Find(&rows).Error
	return rows, err
}

// NewUserFunnelRow is one signup in the funnel cohort window (before test/staff filters).
type NewUserFunnelRow struct {
	UserID             uuid.UUID       `gorm:"column:user_id"`
	Email              string          `gorm:"column:email"`
	CreatedAt          time.Time       `gorm:"column:created_at"`
	OnboardingSkipped  bool            `gorm:"column:onboarding_skipped"`
	UTMSource          *string         `gorm:"column:utm_source"`
	UTMMedium          *string         `gorm:"column:utm_medium"`
	FBCLID             *string         `gorm:"column:fbclid"`
	TTCLID             *string         `gorm:"column:ttclid"`
	OnboardingSnapshot json.RawMessage `gorm:"column:onboarding_snapshot"`
	DistinctCheckDays  int             `gorm:"column:distinct_check_days"`
}

// ListNewUserFunnelRows returns cohort members created since with funnel signals.
func (r *GormUserRepository) ListNewUserFunnelRows(ctx context.Context, since time.Time) ([]NewUserFunnelRow, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	var rows []NewUserFunnelRow
	// One row per user: onboarding_snapshot from the latest non-deleted profile only (no join fan-out).
	err = db.WithContext(ctx).Raw(`
SELECT
	u.id AS user_id,
	u.email,
	u.created_at,
	u.onboarding_skipped,
	u.utm_source,
	u.utm_medium,
	u.fbclid,
	u.ttclid,
	(
		SELECT sp.onboarding_snapshot
		FROM skin_profiles sp
		WHERE sp.user_id = u.id AND sp.deleted_at IS NULL
		ORDER BY sp.updated_at DESC
		LIMIT 1
	) AS onboarding_snapshot,
	COALESCE(ch.distinct_check_days, 0) AS distinct_check_days
FROM users u
LEFT JOIN (
	SELECT user_id, COUNT(DISTINCT check_date) AS distinct_check_days
	FROM skin_checks
	WHERE deleted_at IS NULL
	GROUP BY user_id
) ch ON ch.user_id = u.id
WHERE u.deleted_at IS NULL
  AND u.created_at >= ?`, since.UTC()).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("new user funnel rows: %w", err)
	}
	return rows, nil
}
