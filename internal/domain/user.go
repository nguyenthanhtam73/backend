package domain

import (
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AuthProvider identifies how the user signed up (local, OAuth, etc.).
type AuthProvider string

const (
	AuthProviderLocal  AuthProvider = "local"
	AuthProviderGoogle AuthProvider = "google"
	AuthProviderApple  AuthProvider = "apple"
)

// PlanTier is the subscription bucket for feature gating (free / premium / premium_plus).
type PlanTier string

const (
	PlanFree        PlanTier = "free"
	PlanPremium     PlanTier = "premium"
	PlanPremiumPlus PlanTier = "premium_plus"
)

// NormalizePlanTier maps unknown/empty values to PlanFree and accepts the three known tiers.
func NormalizePlanTier(raw PlanTier) PlanTier {
	switch PlanTier(strings.ToLower(strings.TrimSpace(string(raw)))) {
	case PlanPremium:
		return PlanPremium
	case PlanPremiumPlus:
		return PlanPremiumPlus
	default:
		return PlanFree
	}
}

// IsPaidPlan reports whether the tier unlocks paid (non-free) entitlements.
func (t PlanTier) IsPaidPlan() bool {
	switch NormalizePlanTier(t) {
	case PlanPremium, PlanPremiumPlus:
		return true
	default:
		return false
	}
}

// User is an account that logs skin check-ins and stores skincare data.
type User struct {
	ID           uuid.UUID    `gorm:"type:uuid;primaryKey" json:"id"`
	Email        string       `gorm:"uniqueIndex;size:255;not null" json:"email"`
	Username     string       `gorm:"uniqueIndex;size:64;not null" json:"username"`
	PasswordHash string       `gorm:"size:255" json:"-"`
	DisplayName  string       `gorm:"size:128" json:"display_name"`
	AvatarURL    string       `gorm:"size:512" json:"avatar_url,omitempty"`
	Provider     AuthProvider `gorm:"size:32;default:local" json:"provider"`
	IsActive     bool         `gorm:"default:true" json:"is_active"`
	PlanTier     PlanTier     `gorm:"size:16;default:free" json:"plan_tier"`
	// PlanExpiresAt is when the paid/trial period ends (before grace).
	// nil = no expiry (admin lifetime grant, or Free tier).
	PlanExpiresAt *time.Time `gorm:"index" json:"plan_expires_at,omitempty"`
	// TrialEndsAt marks the end of the one-time free trial (also proves trial was used).
	TrialEndsAt *time.Time `json:"trial_ends_at,omitempty"`
	// CanceledAt is set when the user cancels; access continues until grace ends.
	CanceledAt *time.Time `json:"canceled_at,omitempty"`
	// SubscriptionStatus is the billing lifecycle (none/trialing/active/canceled/past_due/expired).
	SubscriptionStatus SubscriptionStatus `gorm:"size:16;not null;default:none;index" json:"subscription_status"`
	// OnboardingSkipped is true when the user chose “enter app” without finishing onboarding.
	// Cleared when they complete onboarding. Survives across devices via /me.
	OnboardingSkipped bool `gorm:"not null;default:false" json:"onboarding_skipped"`
	// EmailUnsubscribedAt is set when the user opts out of outbound reminder email.
	EmailUnsubscribedAt *time.Time `json:"email_unsubscribed_at,omitempty"`
	// EmailReminderFailCount counts non-transient D0/D1 reminder rejections for
	// EmailReminderHash. Reset when that address changes.
	EmailReminderFailCount int `gorm:"not null;default:0" json:"-"`
	// EmailReminderHash is the SHA-256 hex of the normalized address those
	// failures belong to. Empty means no failures are tracked.
	EmailReminderHash string `gorm:"size:64;not null;default:''" json:"-"`
	// EmailReminderSuppressedAt stops reminder email to EmailReminderHash.
	// A later change to Email clears it on the next send attempt.
	EmailReminderSuppressedAt *time.Time `json:"-"`
	// PushOptInSkippedAt is when the user dismissed the push permission card.
	// PushOptInReshowUsedAt is set the one time that card is allowed again.
	PushOptInSkippedAt    *time.Time `json:"-"`
	PushOptInReshowUsedAt *time.Time `json:"-"`
	// ReminderEnabled is the capture/check-in reminder switch.
	// nil means never set: the fixed-clock jobs behave as today, and
	// scheduled_capture does not select the user.
	// false stops every outbound reminder in reminder.All.
	// true with ReminderTime set is a saved schedule: scheduled_capture sends
	// the one capture moment, and the fixed-clock jobs skip the user.
	// true without ReminderTime stays on the fixed clocks.
	// Transactional mail does not read this column.
	ReminderEnabled *bool `gorm:"column:reminder_enabled" json:"-"`
	// ReminderTime is a local HH:MM wall clock. With ReminderEnabled true it
	// is the user's capture time. A 5-minute tick sends at or after that
	// minute, at most 2 hours late, and never after local midnight. One row
	// in capture_reminder_claims locks the local civil date.
	ReminderTime *string `gorm:"column:reminder_time;size:5" json:"-"`
	// ReminderTimezone is an IANA name such as Asia/Ho_Chi_Minh.
	// Empty or invalid uses Asia/Ho_Chi_Minh.
	ReminderTimezone *string `gorm:"column:reminder_timezone;size:64" json:"-"`

	// PasswordVersion goes up on every password reset. JWTs carry the value they
	// were issued under.
	PasswordVersion int `gorm:"column:password_version;not null;default:0" json:"-"`

	// First-touch attribution captured at register. Nil means the client did
	// not send a value, or the value was dropped (it contained '@', or a
	// click id failed its pattern). UTM text is trimmed, sanitized, and
	// truncated to 100 runes. A later signup for the same email does not
	// overwrite these columns. fbclid is 256 characters to match the frontend.
	UTMSource   *string `gorm:"column:utm_source;size:100" json:"-"`
	UTMMedium   *string `gorm:"column:utm_medium;size:100" json:"-"`
	UTMCampaign *string `gorm:"column:utm_campaign;size:100" json:"-"`
	UTMContent  *string `gorm:"column:utm_content;size:100" json:"-"`
	FBCLID      *string `gorm:"column:fbclid;size:256" json:"-"`
	TTCLID      *string `gorm:"column:ttclid;size:255" json:"-"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

// TokenRevoked reports whether a JWT issued under passwordVersion predates a
// password reset.
func (u *User) TokenRevoked(passwordVersion int) bool {
	return u != nil && u.PasswordVersion != passwordVersion
}

// ReminderSuppressAfterRejections is how many other 4xx rejections suppress
// reminder email. A rejection that names the recipient address suppresses on
// the first one.
const ReminderSuppressAfterRejections = 3

// EmailAddressRejected reports that the provider called this address invalid:
// it is suppressed with fewer rejections than the soft limit. An unsubscribe
// does not count, and neither does a suppression built up from other errors.
func (u *User) EmailAddressRejected(addressHash string) bool {
	return u != nil && u.EmailReminderSuppressedAt != nil && addressHash != "" &&
		u.EmailReminderHash == addressHash && u.EmailReminderFailCount < ReminderSuppressAfterRejections
}

// EffectivePlanTier returns the entitlements tier at `now` using DefaultGraceDays.
// Prefer EffectivePlanTierWithGrace when the caller has config.
func EffectivePlanTier(u *User, now time.Time) PlanTier {
	return EffectivePlanTierWithGrace(u, now, DefaultGraceDays)
}

// EffectivePlanTierWithGrace returns the entitlements tier at `now`.
//
// Paid access continues through the grace window after plan_expires_at.
// Lifetime grants (nil plan_expires_at) stay paid until explicitly revoked.
// Gates must not wait on the daily cron to clear plan_tier.
func EffectivePlanTierWithGrace(u *User, now time.Time, graceDays int) PlanTier {
	if u == nil {
		return PlanFree
	}
	tier := NormalizePlanTier(u.PlanTier)
	if !tier.IsPaidPlan() {
		return PlanFree
	}
	if u.PlanExpiresAt == nil {
		return tier // lifetime / admin grant
	}
	graceEnd := GraceEndsAt(u.PlanExpiresAt, graceDays)
	if graceEnd == nil || !graceEnd.After(now.UTC()) {
		return PlanFree
	}
	return tier
}

// ResolveSubscriptionStatus derives the live status from timestamps at `now`.
// Stored SubscriptionStatus may lag until cron / cancel / renew writes catch up;
// this is the source of truth for API responses and gates.
func ResolveSubscriptionStatus(u *User, now time.Time, graceDays int) SubscriptionStatus {
	if u == nil {
		return SubStatusNone
	}
	now = now.UTC()
	graceDays = ClampGraceDays(graceDays)
	tier := NormalizePlanTier(u.PlanTier)

	if !tier.IsPaidPlan() {
		stored := NormalizeSubscriptionStatus(u.SubscriptionStatus)
		if stored == SubStatusExpired {
			return SubStatusExpired
		}
		if u.TrialEndsAt != nil {
			return SubStatusExpired
		}
		return SubStatusNone
	}

	// Lifetime paid grant.
	if u.PlanExpiresAt == nil {
		if u.CanceledAt != nil {
			return SubStatusCanceled
		}
		return SubStatusActive
	}

	expires := u.PlanExpiresAt.UTC()
	graceEnd := expires.Add(DaysDuration(graceDays))

	if !graceEnd.After(now) {
		return SubStatusExpired
	}
	if u.CanceledAt != nil {
		return SubStatusCanceled
	}
	if !expires.After(now) {
		return SubStatusPastDue
	}
	// Still inside the billed/trial window.
	if NormalizeSubscriptionStatus(u.SubscriptionStatus) == SubStatusTrialing ||
		(u.TrialEndsAt != nil && !u.TrialEndsAt.Before(expires) && !u.TrialEndsAt.Before(now)) {
		return SubStatusTrialing
	}
	return SubStatusActive
}

// InGracePeriod is true when plan_expires_at has passed but grace has not.
func InGracePeriod(u *User, now time.Time, graceDays int) bool {
	if u == nil || u.PlanExpiresAt == nil {
		return false
	}
	if !NormalizePlanTier(u.PlanTier).IsPaidPlan() {
		return false
	}
	now = now.UTC()
	expires := u.PlanExpiresAt.UTC()
	if expires.After(now) {
		return false
	}
	graceEnd := GraceEndsAt(u.PlanExpiresAt, graceDays)
	return graceEnd != nil && graceEnd.After(now)
}

// AccessEndsAt is when Premium entitlements finally stop (expiry + grace, or nil = lifetime).
func AccessEndsAt(u *User, graceDays int) *time.Time {
	if u == nil || !NormalizePlanTier(u.PlanTier).IsPaidPlan() {
		return nil
	}
	if u.PlanExpiresAt == nil {
		return nil
	}
	return GraceEndsAt(u.PlanExpiresAt, graceDays)
}

// DaysLeftUntilAccessEnd returns whole days remaining (ceil) until AccessEndsAt.
// -1 means lifetime / unknown. 0 means ended or ending today.
func DaysLeftUntilAccessEnd(u *User, now time.Time, graceDays int) int {
	end := AccessEndsAt(u, graceDays)
	if end == nil {
		if u != nil && NormalizePlanTier(u.PlanTier).IsPaidPlan() && u.PlanExpiresAt == nil {
			return -1 // lifetime
		}
		return 0
	}
	remaining := end.UTC().Sub(now.UTC())
	if remaining <= 0 {
		return 0
	}
	return int(math.Ceil(remaining.Hours() / 24))
}

// EligibleForTrial is true when the user has never started a trial and is not paid.
func EligibleForTrial(u *User, now time.Time, graceDays int) bool {
	if u == nil {
		return false
	}
	if u.TrialEndsAt != nil {
		return false
	}
	return !EffectivePlanTierWithGrace(u, now, graceDays).IsPaidPlan()
}

// PlanExpiryDuration returns how long a SePay interval unlocks paid access.
func PlanExpiryDuration(interval BillingInterval) time.Duration {
	switch BillingInterval(strings.ToLower(strings.TrimSpace(string(interval)))) {
	case BillingYearly:
		return 365 * 24 * time.Hour
	default:
		return 30 * 24 * time.Hour
	}
}

// ComputePlanExpiry sets expiry to now+interval, or extends from current
// expiry when the user still has active paid time left (renewal).
func ComputePlanExpiry(interval BillingInterval, now time.Time, current *time.Time) time.Time {
	start := now.UTC()
	if current != nil && current.After(start) {
		start = current.UTC()
	}
	return start.Add(PlanExpiryDuration(interval))
}

func (User) TableName() string {
	return "users"
}

func (u *User) BeforeCreate(tx *gorm.DB) error {
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}
	if u.SubscriptionStatus == "" {
		u.SubscriptionStatus = SubStatusNone
	}
	return nil
}
