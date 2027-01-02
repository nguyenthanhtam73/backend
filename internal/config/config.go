// Package config loads application configuration from YAML and environment variables.
// Env vars use the prefix DADIARY_ and override file values (12-factor friendly).
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/spf13/viper"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/pkg/retry"
)

// Config is the root application configuration.
type Config struct {
	Env        string           `mapstructure:"env"`
	HTTP       HTTPConfig       `mapstructure:"http"`
	Database   DatabaseConfig   `mapstructure:"database"`
	JWT        JWTConfig        `mapstructure:"jwt"`
	Media      MediaConfig      `mapstructure:"media"`
	Upload     UploadConfig     `mapstructure:"upload"`
	Storage    StorageConfig    `mapstructure:"storage"`
	OpenAI     OpenAIConfig     `mapstructure:"openai"`
	Anthropic  AnthropicConfig  `mapstructure:"anthropic"`
	Moderation ModerationConfig `mapstructure:"moderation"`
	Turnstile  TurnstileConfig  `mapstructure:"turnstile"`
	AI         AIConfig         `mapstructure:"ai"`
	// VAPID holds Web Push application-server keys (Phase 2 send).
	VAPID VAPIDConfig `mapstructure:"vapid"`
	// DailyReminder schedules the check-in nudge job (Asia/Ho_Chi_Minh via streaktime).
	DailyReminder DailyReminderConfig `mapstructure:"daily_reminder"`
	// AdminEmails lists accounts allowed to call full /admin/* endpoints.
	// Comma-separated via DADIARY_ADMIN_EMAILS.
	AdminEmails []string `mapstructure:"admin_emails"`
	// SkinReviewEmails lists accounts allowed only for /admin/skin-review* APIs
	// (and can_skin_review on GET /me). Full admins are always included via
	// CanSkinReviewEmail. Comma-separated via DADIARY_SKIN_REVIEW_EMAILS.
	SkinReviewEmails []string `mapstructure:"skin_review_emails"`
	// SePay is the Payment Gateway (sandbox / production) for Premium checkout.
	SePay SePayConfig `mapstructure:"sepay"`
	// Subscription controls trial length + post-expiry grace (Premium lifecycle).
	Subscription SubscriptionConfig `mapstructure:"subscription"`
	// CheckInReminder marks D0/D1 first-check-in flags (GET /me/check-in-reminder).
	CheckInReminder CheckInReminderConfig `mapstructure:"checkin_reminder"`
	// WinbackEmail controls the signup win-back evening emails.
	WinbackEmail WinbackEmailConfig `mapstructure:"winback_email"`
	// Email is the outbound ESP (Resend). Empty key/from → no-op, channels.email=false.
	Email EmailConfig `mapstructure:"email"`
	// PublicAPIURL is the public API origin (unsubscribe links), e.g. Railway host.
	PublicAPIURL string `mapstructure:"public_api_url"` // DADIARY_PUBLIC_API_URL
	// PendingOrderExpiry expires leftover SePay payment_orders.status=pending.
	PendingOrderExpiry PendingOrderExpiryConfig `mapstructure:"pending_order_expiry"`
	// Alert is optional ops alerting (Slack / Telegram) for payment & cron failures.
	Alert AlertConfig `mapstructure:"alert"`
	// E2ESecret enables POST /api/v1/internal/e2e/* helpers for Playwright smoke.
	// Empty = routes not registered (never enable on production with a weak secret).
	E2ESecret string `mapstructure:"e2e_secret"` // DADIARY_E2E_SECRET
}

// AlertConfig wires optional remote ops alerts (Slack / Telegram).
// Console ops_alert / payment logs always emit; Enabled only gates remote sinks.
// Cooldown (15m per key) applies to successful remote delivery only — see pkg/alert.
type AlertConfig struct {
	// Enabled turns on Slack/Telegram delivery. Default true when a sink URL/token is set.
	// When false, console logging is unchanged (no remote, no cooldown).
	Enabled bool `mapstructure:"enabled"` // DADIARY_ALERT_ENABLED
	// WebhookURL is a Slack Incoming Webhook (or generic JSON POST endpoint).
	WebhookURL string `mapstructure:"webhook_url"` // DADIARY_ALERT_WEBHOOK_URL
	// TelegramBotToken + TelegramChatID enable Telegram Bot API alerts
	// (errors + payment success pings).
	TelegramBotToken string `mapstructure:"telegram_bot_token"` // DADIARY_ALERT_TELEGRAM_BOT_TOKEN
	TelegramChatID   string `mapstructure:"telegram_chat_id"`   // DADIARY_ALERT_TELEGRAM_CHAT_ID
}

// SubscriptionConfig tunes trial / grace windows for Premium lifecycle.
// TrialDays is clamped to [7, 14]; GraceDays to [3, 7].
type SubscriptionConfig struct {
	TrialDays int `mapstructure:"trial_days"` // DADIARY_SUBSCRIPTION_TRIAL_DAYS (default 7)
	GraceDays int `mapstructure:"grace_days"` // DADIARY_SUBSCRIPTION_GRACE_DAYS (default 3)
}

// SePayConfig holds merchant credentials + callback URLs for SePay PG.
// Prefer env vars; sandbox test defaults are applied when MerchantID/SecretKey
// are empty so local Beta can exercise checkout without extra setup.
type SePayConfig struct {
	MerchantID string `mapstructure:"merchant_id"` // DADIARY_SEPAY_MERCHANT_ID
	SecretKey  string `mapstructure:"secret_key"`  // DADIARY_SEPAY_SECRET_KEY
	// Env: sandbox | production. Default sandbox.
	Env string `mapstructure:"env"` // DADIARY_SEPAY_ENV
	// CheckoutEnabled gates self-serve POST /payment/sepay/checkout.
	// Default false (Beta: Free for all; Premium via admin). Set true to open SePay.
	CheckoutEnabled bool `mapstructure:"checkout_enabled"` // DADIARY_SEPAY_CHECKOUT_ENABLED
	// PublicWebURL is the Next.js origin (e.g. https://dadiary.vn).
	// Used to build locale-aware success/error/cancel URLs at checkout time.
	PublicWebURL string `mapstructure:"public_web_url"` // DADIARY_PUBLIC_WEB_URL
	// Callback URLs after the customer leaves SePay (must be publicly reachable).
	// When empty, derived from PublicWebURL + /payment/{success|error|cancel}.
	SuccessURL string `mapstructure:"success_url"` // DADIARY_SEPAY_SUCCESS_URL
	ErrorURL   string `mapstructure:"error_url"`   // DADIARY_SEPAY_ERROR_URL
	CancelURL  string `mapstructure:"cancel_url"`  // DADIARY_SEPAY_CANCEL_URL
}

// Sandbox test credentials (SePay PG Test Mode). Override via env in any shared/prod deploy.
const (
	sepaySandboxMerchantDefault = "SP-TEST-TTA67779"
	sepaySandboxSecretDefault   = "spsk_test_etsH4PdQCBM7KvtTCjkJ5GpLjqYwMX89"
)

// Configured reports whether we have enough credentials to sign checkouts / verify IPN.
func (s SePayConfig) Configured() bool {
	return strings.TrimSpace(s.MerchantID) != "" && strings.TrimSpace(s.SecretKey) != ""
}

// NormalizedEnv returns sandbox or production.
func (s SePayConfig) NormalizedEnv() string {
	if strings.EqualFold(strings.TrimSpace(s.Env), "production") {
		return "production"
	}
	return "sandbox"
}

// CheckInReminderConfig toggles the D0/D1 snapshot job (API GET always computes live).
type CheckInReminderConfig struct {
	Enabled bool `mapstructure:"enabled"` // DADIARY_CHECKIN_REMINDER_ENABLED
}

// WinbackEmailConfig toggles signup win-back emails (default off).
type WinbackEmailConfig struct {
	Enabled  bool `mapstructure:"enabled"`   // DADIARY_WINBACK_EMAIL_ENABLED
	DailyCap int  `mapstructure:"daily_cap"` // DADIARY_WINBACK_EMAIL_DAILY_CAP (default 50)
}

// EmailConfig is the Resend ESP. Both ResendAPIKey and From must be set to send.
// Accepts RESEND_API_KEY / EMAIL_FROM or DADIARY_RESEND_API_KEY / DADIARY_EMAIL_FROM.
type EmailConfig struct {
	ResendAPIKey  string `mapstructure:"resend_api_key"` // RESEND_API_KEY / DADIARY_RESEND_API_KEY
	From          string `mapstructure:"from"`           // EMAIL_FROM / DADIARY_EMAIL_FROM
	WebhookSecret string `mapstructure:"webhook_secret"` // DADIARY_RESEND_WEBHOOK_SECRET / RESEND_WEBHOOK_SECRET
	// AuthDailyCap is the most sign-in and password-reset code emails sent in any
	// 24 hours. 0 means the built-in default. DADIARY_AUTH_EMAIL_DAILY_CAP.
	AuthDailyCap int `mapstructure:"auth_daily_cap"`
}

// PendingOrderExpiryConfig is local hygiene for leftover SePay checkouts.
// TTLHours is a labeled hypothesis (24–168, default 72) — not a SePay-documented
// session lifetime. See docs/RETENTION-AND-PENDING-ORDERS.md.
type PendingOrderExpiryConfig struct {
	Enabled  bool `mapstructure:"enabled"`   // DADIARY_PENDING_ORDER_EXPIRY_ENABLED
	TTLHours int  `mapstructure:"ttl_hours"` // DADIARY_PENDING_ORDER_TTL_HOURS
}

// DailyReminderConfig controls when the Daily Check-in Reminder job fires.
// Hour/Minute are interpreted in Asia/Ho_Chi_Minh (streaktime.Location), matching
// SkinCheck / streak "today". Host TZ is not required for correctness.
type DailyReminderConfig struct {
	// Enabled turns the background job on/off. Default true when unset.
	Enabled bool `mapstructure:"enabled"` // DADIARY_DAILY_REMINDER_ENABLED
	Hour    int  `mapstructure:"hour"`    // DADIARY_DAILY_REMINDER_HOUR (0–23, default 20)
	Minute  int  `mapstructure:"minute"`  // DADIARY_DAILY_REMINDER_MINUTE (0–59, default 0)
}

// VAPIDConfig is the Web Push VAPID key pair used to send notifications.
// Public key must match NEXT_PUBLIC_VAPID_PUBLIC_KEY on the frontend.
type VAPIDConfig struct {
	PublicKey  string `mapstructure:"public_key"`  // DADIARY_VAPID_PUBLIC_KEY
	PrivateKey string `mapstructure:"private_key"` // DADIARY_VAPID_PRIVATE_KEY
	// Subject is the VAPID contact passed to the push library.
	// A bare email is signed as one mailto: URI. An https URL is signed as-is.
	// A value that already starts with mailto: is stripped once before send,
	// because webpush-go v1.4.0 adds that prefix itself.
	// Defaults to noreply@dadiary.app when empty.
	Subject string `mapstructure:"subject"` // DADIARY_VAPID_SUBJECT
}

// AIConfig groups cross-cutting settings for outbound AI provider calls.
type AIConfig struct {
	// Retry controls exponential-backoff retries for transient AI failures
	// (network errors, HTTP 429 rate limits, HTTP 5xx). See pkg/retry.
	Retry retry.Config `mapstructure:"retry"`
	// PrimaryProvider is the raw AI_PRIMARY_PROVIDER value.
	// "openai" (also the default when unset or unrecognised) tries GPT-4o first
	// and falls back to Claude. "anthropic" tries Claude first and falls back
	// to GPT-4o. The name is exactly AI_PRIMARY_PROVIDER — it is not prefixed
	// with DADIARY_, and DADIARY_AI_PRIMARY_PROVIDER is ignored.
	// Order is resolved in ai.TextCoachProviderOrder; call sites do not rank
	// providers themselves.
	PrimaryProvider string `mapstructure:"primary_provider"`
}

// TurnstileConfig is Cloudflare Turnstile — used to reduce spam on POST /auth/register.
// When SecretKey is non-empty, registrations must include a valid turnstile_token.
type TurnstileConfig struct {
	SecretKey string `mapstructure:"secret_key"` // Widget secret key (server-only); DADIARY_TURNSTILE_SECRET_KEY
}

// UploadConfig controls local file storage for skin check-in photos.
type UploadConfig struct {
	Dir   string `mapstructure:"dir"`    // absolute or relative path for saved uploads (local driver)
	MaxMB int    `mapstructure:"max_mb"` // max size per file
}

// StorageConfig selects where uploaded photos are persisted.
//
// Driver is "local" (default; files under Upload.Dir) or "r2" (Cloudflare R2).
// Regardless of driver, client image URLs stay "/uploads/<key>" plus a
// short-lived signature (DADIARY_MEDIA_URL_TTL, default 1h). The API reads
// object bytes itself; the browser never receives a permanent object URL.
type StorageConfig struct {
	Driver string   `mapstructure:"driver"` // local | r2
	R2     R2Config `mapstructure:"r2"`
}

// R2Config holds Cloudflare R2 (S3-compatible) credentials and target bucket.
type R2Config struct {
	AccountID       string `mapstructure:"account_id"`
	AccessKeyID     string `mapstructure:"access_key_id"`
	SecretAccessKey string `mapstructure:"secret_access_key"`
	Bucket          string `mapstructure:"bucket"`
	// Endpoint optionally overrides the derived account endpoint
	// (https://<account_id>.r2.cloudflarestorage.com).
	Endpoint string `mapstructure:"endpoint"`
}

// OpenAIConfig holds API access for moderation, **vision** (skin photos), and text coaching.
type OpenAIConfig struct {
	APIKey string `mapstructure:"api_key"`
	// Model is the GPT text-coach model (default gpt-4o). Whether it is tried
	// first or as fallback is AI_PRIMARY_PROVIDER, not this field.
	Model string `mapstructure:"model"`
	// VisionModel is the chat/vision model for the observation-only photo pass (e.g. gpt-4o, gpt-4o-mini).
	// When empty, Model is used, then default gpt-4o.
	VisionModel string `mapstructure:"vision_model"`
}

// AnthropicConfig is the Claude text coach (daily feedback, routine suggest, starter routine, skin check-in, onboarding).
// Vision stays on OpenAI. Whether Claude is tried first or as fallback is AI_PRIMARY_PROVIDER
// (default: GPT-4o first). Timeouts and API key env vars are unchanged.
type AnthropicConfig struct {
	APIKey string `mapstructure:"api_key"`
	// Model — recommended Sonnet IDs (override via DADIARY_ANTHROPIC_MODEL):
	//   claude-sonnet-4-6 (default), claude-sonnet-4-20250514, claude-3-5-sonnet-20241022 (may 404 on some keys)
	Model string `mapstructure:"model"`
	// FastModel is the faster/cheaper model for the text-coach pass, set via
	// DADIARY_ANTHROPIC_FAST_MODEL. As of the latency push it is the OPERATIONAL
	// DEFAULT for coaching: the deployed .env ships "claude-haiku-4-5" (Claude
	// Haiku 4.5 — the accessible fast Haiku; classic claude-3-5-haiku-* 404s on our
	// current key). When set it REPLACES Model for coaching calls ONLY (vision stays
	// on OpenAI) — a deliberate speed/cost lever: Haiku is ~2x faster + much cheaper
	// than Sonnet, at the cost of some nuance in the warm, hyper-specific VN tone.
	// To revert the coach to Sonnet quality, delete/unset the env var: the resolver
	// (AnthropicCoachModel) then falls back to the Sonnet Model. Flip it on/off per
	// environment without any code change so the same build can be A/B'd live.
	FastModel string `mapstructure:"fast_model"`
}

// ModerationConfig toggles safety checks before persisting check-ins.
type ModerationConfig struct {
	// Skip disables OpenAI moderation calls (local dev only; do not use in production).
	Skip bool `mapstructure:"skip"`
}

// HTTPConfig holds HTTP server settings.
type HTTPConfig struct {
	Port         int           `mapstructure:"port"`
	ReadTimeout  time.Duration `mapstructure:"read_timeout"`
	WriteTimeout time.Duration `mapstructure:"write_timeout"`
}

// DatabaseConfig holds database connection settings.
type DatabaseConfig struct {
	URL string `mapstructure:"url"`
}

// DefaultAppRefreshTTL is the Android refresh-token lifetime (90 days).
// Web sessions keep jwt.refresh_ttl. Override with DADIARY_JWT_APP_REFRESH_TTL.
const DefaultAppRefreshTTL = 2160 * time.Hour

// JWTConfig holds signing and TTL settings for access/refresh tokens.
type JWTConfig struct {
	Secret        string        `mapstructure:"secret"`
	AccessTTL     time.Duration `mapstructure:"access_ttl"`
	RefreshTTL    time.Duration `mapstructure:"refresh_ttl"`
	AppRefreshTTL time.Duration `mapstructure:"app_refresh_ttl"`
}

// MediaConfig signs short-lived URLs for user photos under /uploads.
//
// SigningKey is DADIARY_MEDIA_SIGNING_KEY. It is required in production
// (DADIARY_ENV=production): at least 32 bytes, and not equal to the JWT
// secret. Generate with `openssl rand -base64 48`. Outside production an
// empty key falls back to a key derived from DADIARY_JWT_SECRET
// (see internal/mediaurl).
//
// URLTTLRaw is DADIARY_MEDIA_URL_TTL (Go duration, default 1h, max 168h).
// URLTTL is the parsed value.
type MediaConfig struct {
	SigningKey string        `mapstructure:"signing_key"`
	URLTTLRaw  string        `mapstructure:"url_ttl"`
	URLTTL     time.Duration `mapstructure:"-"`
}

// Load reads config from optional .env (repo root), config.yaml, and DADIARY_* env vars.
func Load(relativeEnvPath string) (*Config, error) {
	// Optional; ignore missing files. Try CWD and repo root (when `go run` from backend/).
	_ = godotenv.Load(relativeEnvPath)
	_ = godotenv.Load("../.env")

	v := viper.New()
	v.SetConfigName("config")
	v.SetConfigType("yaml")
	v.AddConfigPath(".")
	v.AddConfigPath("./backend")

	v.SetEnvPrefix("DADIARY")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()
	// Explicit binds for common 12-factor names (clearer than nested env mapping).
	_ = v.BindEnv("env", "DADIARY_ENV")
	_ = v.BindEnv("database.url", "DADIARY_DATABASE_URL")
	_ = v.BindEnv("jwt.secret", "DADIARY_JWT_SECRET")
	_ = v.BindEnv("jwt.access_ttl", "DADIARY_JWT_ACCESS_TTL")
	_ = v.BindEnv("jwt.refresh_ttl", "DADIARY_JWT_REFRESH_TTL")
	_ = v.BindEnv("jwt.app_refresh_ttl", "DADIARY_JWT_APP_REFRESH_TTL")
	_ = v.BindEnv("media.signing_key", "DADIARY_MEDIA_SIGNING_KEY")
	_ = v.BindEnv("media.url_ttl", "DADIARY_MEDIA_URL_TTL")
	_ = v.BindEnv("http.port", "DADIARY_HTTP_PORT")
	_ = v.BindEnv("http.read_timeout", "DADIARY_HTTP_READ_TIMEOUT")
	_ = v.BindEnv("http.write_timeout", "DADIARY_HTTP_WRITE_TIMEOUT")
	_ = v.BindEnv("openai.api_key", "DADIARY_OPENAI_API_KEY")
	_ = v.BindEnv("openai.model", "DADIARY_OPENAI_MODEL")
	_ = v.BindEnv("openai.vision_model", "DADIARY_OPENAI_VISION_MODEL")
	_ = v.BindEnv("anthropic.api_key", "DADIARY_ANTHROPIC_API_KEY")
	_ = v.BindEnv("anthropic.model", "DADIARY_ANTHROPIC_MODEL")
	// Explicitly bind the coach fast-model toggle so it is picked up reliably even
	// when it is absent from the config file (AutomaticEnv alone is unreliable for
	// nested keys with no default). This env var is the operational default for the
	// coach model (Haiku) — see AnthropicCoachModel / AnthropicConfig.FastModel.
	_ = v.BindEnv("anthropic.fast_model", "DADIARY_ANTHROPIC_FAST_MODEL")
	_ = v.BindEnv("moderation.skip", "DADIARY_MODERATION_SKIP")
	_ = v.BindEnv("ai.retry.max_retries", "DADIARY_AI_RETRY_MAX_RETRIES")
	_ = v.BindEnv("ai.retry.initial_delay", "DADIARY_AI_RETRY_INITIAL_DELAY")
	_ = v.BindEnv("ai.retry.max_delay", "DADIARY_AI_RETRY_MAX_DELAY")
	_ = v.BindEnv("ai.retry.backoff_multiplier", "DADIARY_AI_RETRY_BACKOFF_MULTIPLIER")
	_ = v.BindEnv("turnstile.secret_key", "DADIARY_TURNSTILE_SECRET_KEY")
	_ = v.BindEnv("upload.dir", "DADIARY_UPLOAD_DIR")
	_ = v.BindEnv("upload.max_mb", "DADIARY_UPLOAD_MAX_MB")
	_ = v.BindEnv("storage.driver", "DADIARY_STORAGE_DRIVER")
	_ = v.BindEnv("storage.r2.account_id", "DADIARY_R2_ACCOUNT_ID")
	_ = v.BindEnv("storage.r2.access_key_id", "DADIARY_R2_ACCESS_KEY_ID")
	_ = v.BindEnv("storage.r2.secret_access_key", "DADIARY_R2_SECRET_ACCESS_KEY")
	_ = v.BindEnv("storage.r2.bucket", "DADIARY_R2_BUCKET")
	_ = v.BindEnv("storage.r2.endpoint", "DADIARY_R2_ENDPOINT")
	_ = v.BindEnv("admin_emails", "DADIARY_ADMIN_EMAILS")
	_ = v.BindEnv("skin_review_emails", "DADIARY_SKIN_REVIEW_EMAILS")
	_ = v.BindEnv("vapid.public_key", "DADIARY_VAPID_PUBLIC_KEY")
	_ = v.BindEnv("vapid.private_key", "DADIARY_VAPID_PRIVATE_KEY")
	_ = v.BindEnv("vapid.subject", "DADIARY_VAPID_SUBJECT")
	_ = v.BindEnv("daily_reminder.enabled", "DADIARY_DAILY_REMINDER_ENABLED")
	_ = v.BindEnv("daily_reminder.hour", "DADIARY_DAILY_REMINDER_HOUR")
	_ = v.BindEnv("daily_reminder.minute", "DADIARY_DAILY_REMINDER_MINUTE")
	_ = v.BindEnv("checkin_reminder.enabled", "DADIARY_CHECKIN_REMINDER_ENABLED")
	_ = v.BindEnv("email.resend_api_key", "DADIARY_RESEND_API_KEY")
	_ = v.BindEnv("email.from", "DADIARY_EMAIL_FROM")
	_ = v.BindEnv("email.webhook_secret", "DADIARY_RESEND_WEBHOOK_SECRET")
	_ = v.BindEnv("email.auth_daily_cap", "DADIARY_AUTH_EMAIL_DAILY_CAP")
	_ = v.BindEnv("public_api_url", "DADIARY_PUBLIC_API_URL")
	_ = v.BindEnv("pending_order_expiry.enabled", "DADIARY_PENDING_ORDER_EXPIRY_ENABLED")
	_ = v.BindEnv("pending_order_expiry.ttl_hours", "DADIARY_PENDING_ORDER_TTL_HOURS")
	_ = v.BindEnv("sepay.merchant_id", "DADIARY_SEPAY_MERCHANT_ID")
	_ = v.BindEnv("sepay.secret_key", "DADIARY_SEPAY_SECRET_KEY")
	_ = v.BindEnv("sepay.env", "DADIARY_SEPAY_ENV")
	_ = v.BindEnv("sepay.checkout_enabled", "DADIARY_SEPAY_CHECKOUT_ENABLED")
	_ = v.BindEnv("sepay.public_web_url", "DADIARY_PUBLIC_WEB_URL")
	_ = v.BindEnv("sepay.success_url", "DADIARY_SEPAY_SUCCESS_URL")
	_ = v.BindEnv("sepay.error_url", "DADIARY_SEPAY_ERROR_URL")
	_ = v.BindEnv("sepay.cancel_url", "DADIARY_SEPAY_CANCEL_URL")
	_ = v.BindEnv("subscription.trial_days", "DADIARY_SUBSCRIPTION_TRIAL_DAYS")
	_ = v.BindEnv("subscription.grace_days", "DADIARY_SUBSCRIPTION_GRACE_DAYS")
	_ = v.BindEnv("alert.enabled", "DADIARY_ALERT_ENABLED")
	_ = v.BindEnv("alert.webhook_url", "DADIARY_ALERT_WEBHOOK_URL")
	_ = v.BindEnv("alert.telegram_bot_token", "DADIARY_ALERT_TELEGRAM_BOT_TOKEN")
	_ = v.BindEnv("alert.telegram_chat_id", "DADIARY_ALERT_TELEGRAM_CHAT_ID")

	if err := v.ReadInConfig(); err != nil {
		// Allow env-only mode if no yaml on disk
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, fmt.Errorf("read config: %w", err)
		}
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}

	if cfg.HTTP.Port == 0 {
		cfg.HTTP.Port = 8080
	}
	// Railway, Render, Fly, etc. inject PORT; prefer it over config file defaults.
	if p := strings.TrimSpace(os.Getenv("PORT")); p != "" {
		if parsed, err := strconv.Atoi(p); err == nil && parsed > 0 {
			cfg.HTTP.Port = parsed
		}
	}
	if cfg.HTTP.ReadTimeout == 0 {
		// Multipart photo uploads may take longer than default browser idle timeouts.
		cfg.HTTP.ReadTimeout = 2 * time.Minute
	}
	if cfg.HTTP.WriteTimeout == 0 {
		// Skin-check AI (vision + Claude) can take minutes — response is held until coach JSON is ready.
		cfg.HTTP.WriteTimeout = 12 * time.Minute
	}
	if cfg.JWT.AccessTTL == 0 {
		cfg.JWT.AccessTTL = 24 * time.Hour
	}
	if cfg.JWT.RefreshTTL == 0 {
		cfg.JWT.RefreshTTL = 7 * 24 * time.Hour
	}
	if cfg.JWT.AppRefreshTTL == 0 {
		cfg.JWT.AppRefreshTTL = DefaultAppRefreshTTL
	}
	cfg.Env = strings.TrimSpace(cfg.Env)
	if raw := strings.TrimSpace(os.Getenv("DADIARY_ENV")); raw != "" {
		cfg.Env = raw
	}
	cfg.JWT.Secret = strings.TrimSpace(cfg.JWT.Secret)
	cfg.Media.SigningKey = strings.TrimSpace(cfg.Media.SigningKey)
	if raw := strings.TrimSpace(cfg.Media.URLTTLRaw); raw == "" {
		cfg.Media.URLTTL = time.Hour
	} else {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("media url ttl %q: want a positive Go duration (example 1h)", raw)
		}
		cfg.Media.URLTTL = d
	}
	if strings.TrimSpace(cfg.Upload.Dir) == "" {
		cfg.Upload.Dir = "./data/uploads"
	}
	if cfg.Upload.MaxMB == 0 {
		cfg.Upload.MaxMB = 10
	}
	if strings.TrimSpace(cfg.Storage.Driver) == "" {
		cfg.Storage.Driver = "local"
	}
	if strings.TrimSpace(cfg.OpenAI.Model) == "" {
		cfg.OpenAI.Model = "gpt-4o"
	}
	if strings.TrimSpace(cfg.Anthropic.Model) == "" {
		// Default: Claude Sonnet 4.6 (current API). Override via DADIARY_ANTHROPIC_MODEL.
		cfg.Anthropic.Model = "claude-sonnet-4-6"
	}
	// AI retry defaults (see pkg/retry). Zero-values mean "unset" → apply the
	// recommended policy so retries are on by default without extra config.
	if cfg.AI.Retry.MaxRetries <= 0 {
		cfg.AI.Retry.MaxRetries = 3
	}
	if cfg.AI.Retry.InitialDelay <= 0 {
		cfg.AI.Retry.InitialDelay = 500 * time.Millisecond
	}
	if cfg.AI.Retry.MaxDelay <= 0 {
		cfg.AI.Retry.MaxDelay = 5 * time.Second
	}
	if cfg.AI.Retry.BackoffMultiplier <= 1 {
		cfg.AI.Retry.BackoffMultiplier = 2
	}
	// Text-coach order. Only AI_PRIMARY_PROVIDER counts. Viper AutomaticEnv
	// would also map ai.primary_provider to DADIARY_AI_PRIMARY_PROVIDER and
	// prefer that name; overwrite so the unprefixed var is the single switch.
	// Unset stays empty — ai.TextCoachProviderOrder treats that as openai.
	if raw, ok := os.LookupEnv("AI_PRIMARY_PROVIDER"); ok {
		cfg.AI.PrimaryProvider = strings.TrimSpace(raw)
	} else {
		prefixed := strings.TrimSpace(os.Getenv("DADIARY_AI_PRIMARY_PROVIDER"))
		current := strings.TrimSpace(cfg.AI.PrimaryProvider)
		if prefixed != "" && strings.EqualFold(current, prefixed) {
			cfg.AI.PrimaryProvider = ""
		} else {
			cfg.AI.PrimaryProvider = current
		}
	}

	// Admin / skin-review emails: support comma-separated env for Beta gating.
	cfg.AdminEmails = normalizeEmailList(cfg.AdminEmails, os.Getenv("DADIARY_ADMIN_EMAILS"))
	cfg.SkinReviewEmails = normalizeEmailList(cfg.SkinReviewEmails, os.Getenv("DADIARY_SKIN_REVIEW_EMAILS"))

	cfg.VAPID.PublicKey = strings.TrimSpace(cfg.VAPID.PublicKey)
	cfg.VAPID.PrivateKey = strings.TrimSpace(cfg.VAPID.PrivateKey)
	cfg.VAPID.Subject = strings.TrimSpace(cfg.VAPID.Subject)
	if cfg.VAPID.Subject == "" {
		cfg.VAPID.Subject = "noreply@dadiary.app"
	}

	// Daily reminder defaults: 20:00 local, enabled unless explicitly turned off.
	// Viper leaves bool zero-value false when the key is absent — treat "unset"
	// as enabled via the env string (same pattern as other optional toggles).
	if raw := strings.TrimSpace(os.Getenv("DADIARY_DAILY_REMINDER_ENABLED")); raw == "" {
		cfg.DailyReminder.Enabled = true
	} else {
		cfg.DailyReminder.Enabled = parseEnvBool(raw, true)
	}
	if cfg.DailyReminder.Hour == 0 && strings.TrimSpace(os.Getenv("DADIARY_DAILY_REMINDER_HOUR")) == "" {
		cfg.DailyReminder.Hour = 20
	}
	if cfg.DailyReminder.Hour < 0 || cfg.DailyReminder.Hour > 23 {
		cfg.DailyReminder.Hour = 20
	}
	if cfg.DailyReminder.Minute < 0 || cfg.DailyReminder.Minute > 59 {
		cfg.DailyReminder.Minute = 0
	}

	if raw := strings.TrimSpace(os.Getenv("DADIARY_CHECKIN_REMINDER_ENABLED")); raw == "" {
		cfg.CheckInReminder.Enabled = true
	} else {
		cfg.CheckInReminder.Enabled = parseEnvBool(raw, true)
	}

	if raw := strings.TrimSpace(os.Getenv("DADIARY_WINBACK_EMAIL_ENABLED")); raw == "" {
		cfg.WinbackEmail.Enabled = false
	} else {
		cfg.WinbackEmail.Enabled = parseEnvBool(raw, false)
	}
	if cfg.WinbackEmail.DailyCap == 0 {
		if raw := strings.TrimSpace(os.Getenv("DADIARY_WINBACK_EMAIL_DAILY_CAP")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 {
				cfg.WinbackEmail.DailyCap = n
			}
		}
	}
	if cfg.WinbackEmail.DailyCap <= 0 {
		cfg.WinbackEmail.DailyCap = 50
	}

	// ESP: prefer DADIARY_* then the unprefixed Resend/EMAIL names.
	cfg.Email.ResendAPIKey = firstNonEmpty(
		cfg.Email.ResendAPIKey,
		os.Getenv("DADIARY_RESEND_API_KEY"),
		os.Getenv("RESEND_API_KEY"),
	)
	cfg.Email.From = firstNonEmpty(
		cfg.Email.From,
		os.Getenv("DADIARY_EMAIL_FROM"),
		os.Getenv("EMAIL_FROM"),
	)
	cfg.Email.WebhookSecret = firstNonEmpty(
		cfg.Email.WebhookSecret,
		os.Getenv("DADIARY_RESEND_WEBHOOK_SECRET"),
		os.Getenv("RESEND_WEBHOOK_SECRET"),
	)
	cfg.PublicAPIURL = strings.TrimRight(firstNonEmpty(
		cfg.PublicAPIURL,
		os.Getenv("DADIARY_PUBLIC_API_URL"),
	), "/")
	if raw := strings.TrimSpace(os.Getenv("DADIARY_PENDING_ORDER_EXPIRY_ENABLED")); raw == "" {
		cfg.PendingOrderExpiry.Enabled = true
	} else {
		cfg.PendingOrderExpiry.Enabled = parseEnvBool(raw, true)
	}
	if cfg.PendingOrderExpiry.TTLHours <= 0 {
		cfg.PendingOrderExpiry.TTLHours = 72
	}

	// SePay: trim + sandbox defaults for local Beta (never rely on these in production).
	cfg.SePay.MerchantID = strings.TrimSpace(cfg.SePay.MerchantID)
	cfg.SePay.SecretKey = strings.TrimSpace(cfg.SePay.SecretKey)
	cfg.SePay.Env = strings.TrimSpace(cfg.SePay.Env)
	cfg.SePay.PublicWebURL = strings.TrimRight(strings.TrimSpace(cfg.SePay.PublicWebURL), "/")
	cfg.SePay.SuccessURL = strings.TrimSpace(cfg.SePay.SuccessURL)
	cfg.SePay.ErrorURL = strings.TrimSpace(cfg.SePay.ErrorURL)
	cfg.SePay.CancelURL = strings.TrimSpace(cfg.SePay.CancelURL)
	if cfg.SePay.Env == "" {
		cfg.SePay.Env = "sandbox"
	}
	if cfg.SePay.MerchantID == "" && cfg.SePay.NormalizedEnv() == "sandbox" {
		cfg.SePay.MerchantID = sepaySandboxMerchantDefault
	}
	if cfg.SePay.SecretKey == "" && cfg.SePay.NormalizedEnv() == "sandbox" {
		cfg.SePay.SecretKey = sepaySandboxSecretDefault
	}
	// Fill default (VI / unprefixed) callbacks from PublicWebURL when unset.
	if web := cfg.SePay.PublicWebURL; web != "" {
		if cfg.SePay.SuccessURL == "" {
			cfg.SePay.SuccessURL = web + "/payment/success"
		}
		if cfg.SePay.ErrorURL == "" {
			cfg.SePay.ErrorURL = web + "/payment/error"
		}
		if cfg.SePay.CancelURL == "" {
			cfg.SePay.CancelURL = web + "/payment/cancel"
		}
	}

	// Subscription lifecycle: trial 7–14d, grace 3–7d.
	cfg.Subscription.TrialDays = domain.ClampTrialDays(cfg.Subscription.TrialDays)
	cfg.Subscription.GraceDays = domain.ClampGraceDays(cfg.Subscription.GraceDays)

	cfg.E2ESecret = strings.TrimSpace(cfg.E2ESecret)
	if raw := strings.TrimSpace(os.Getenv("DADIARY_E2E_SECRET")); raw != "" {
		cfg.E2ESecret = raw
	}

	// Ops alerts: trim sinks; auto-enable remote delivery when a sink is set and
	// DADIARY_ALERT_ENABLED is unset (console always logs via pkg/alert).
	cfg.Alert.WebhookURL = strings.TrimSpace(cfg.Alert.WebhookURL)
	cfg.Alert.TelegramBotToken = strings.TrimSpace(cfg.Alert.TelegramBotToken)
	cfg.Alert.TelegramChatID = strings.TrimSpace(cfg.Alert.TelegramChatID)
	hasAlertSink := cfg.Alert.WebhookURL != "" ||
		(cfg.Alert.TelegramBotToken != "" && cfg.Alert.TelegramChatID != "")
	if raw := strings.TrimSpace(os.Getenv("DADIARY_ALERT_ENABLED")); raw == "" {
		cfg.Alert.Enabled = hasAlertSink
	} else {
		cfg.Alert.Enabled = parseEnvBool(raw, hasAlertSink)
	}

	// Validate the *final* merged retry settings (YAML + env + defaults). This
	// fails startup fast on incoherent combinations that defaults can't fix —
	// most notably an explicit max_delay that is smaller than initial_delay.
	if err := validateRetryConfig(cfg.AI.Retry); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	if err := ValidateStartupSecrets(&cfg); err != nil {
		return nil, err
	}

	return &cfg, nil
}

const minSecretBytes = 32

// jwtPlaceholderSecrets are values that must never sign production tokens.
// Matching is case-insensitive on the trimmed string.
var jwtPlaceholderSecrets = map[string]struct{}{
	"change-me-in-production-use-long-random-string": {},
	"change-me":        {},
	"changeme":         {},
	"secret":           {},
	"jwt-secret":       {},
	"jwt_secret":       {},
	"password":         {},
	"placeholder":      {},
	"replace-me":       {},
	"your-secret-here": {},
	"todo":             {},
	"example":          {},
	"test":             {},
	"development":      {},
	"default":          {},
}

// IsProduction reports whether this process is the production API.
// DADIARY_ENV=production (any case) is production. Anything else, including
// empty and "development", is not.
func (c *Config) IsProduction() bool {
	if c == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(c.Env), "production")
}

// ValidateStartupSecrets refuses to boot production with a weak JWT secret
// or a missing/short/duplicated media signing key. Development and test
// configs are unchanged, including the config.yaml JWT placeholder and the
// media-key fallback to the JWT secret.
//
// Errors name the variable and never include the secret value.
func ValidateStartupSecrets(cfg *Config) error {
	if cfg == nil || !cfg.IsProduction() {
		return nil
	}
	jwt := strings.TrimSpace(cfg.JWT.Secret)
	switch {
	case jwt == "":
		return fmt.Errorf("fatal: refusing to start: DADIARY_JWT_SECRET is missing")
	case len(jwt) < minSecretBytes:
		return fmt.Errorf("fatal: refusing to start: DADIARY_JWT_SECRET is shorter than 32 bytes")
	case isJWTPlaceholder(jwt):
		return fmt.Errorf("fatal: refusing to start: DADIARY_JWT_SECRET is a known placeholder")
	}
	media := strings.TrimSpace(cfg.Media.SigningKey)
	switch {
	case media == "":
		return fmt.Errorf("fatal: refusing to start: DADIARY_MEDIA_SIGNING_KEY is required in production (openssl rand -base64 48)")
	case len(media) < minSecretBytes:
		return fmt.Errorf("fatal: refusing to start: DADIARY_MEDIA_SIGNING_KEY is shorter than 32 bytes")
	case media == jwt:
		return fmt.Errorf("fatal: refusing to start: DADIARY_MEDIA_SIGNING_KEY must not equal DADIARY_JWT_SECRET")
	}
	return nil
}

func isJWTPlaceholder(secret string) bool {
	_, ok := jwtPlaceholderSecrets[strings.ToLower(strings.TrimSpace(secret))]
	return ok
}

// E2EHelpersEnabled reports whether Playwright smoke helpers may be registered.
func (c *Config) E2EHelpersEnabled() bool {
	return c != nil && strings.TrimSpace(c.E2ESecret) != ""
}

// validateRetryConfig verifies the ai.retry block is internally consistent.
//
// Rules:
//   - max_retries        > 0            (at least one attempt budget)
//   - initial_delay      > 0            (a real base backoff)
//   - max_delay          >= initial_delay (the cap can't be below the floor)
//   - backoff_multiplier >= 1           (delay must not shrink between retries)
//
// All violations are collected and returned together via errors.Join so an
// operator sees every problem at once instead of fixing them one restart at a
// time. It works identically whether values came from config.yaml or the
// DADIARY_AI_RETRY_* environment variables, since both feed the same struct.
func validateRetryConfig(cfg retry.Config) error {
	var errs []error
	if cfg.MaxRetries <= 0 {
		errs = append(errs, fmt.Errorf("ai.retry.max_retries must be greater than 0 (got %d)", cfg.MaxRetries))
	}
	if cfg.InitialDelay <= 0 {
		errs = append(errs, fmt.Errorf("ai.retry.initial_delay must be greater than 0 (got %s)", cfg.InitialDelay))
	}
	if cfg.MaxDelay < cfg.InitialDelay {
		errs = append(errs, fmt.Errorf("ai.retry.max_delay must be greater than or equal to initial_delay (max_delay=%s, initial_delay=%s)", cfg.MaxDelay, cfg.InitialDelay))
	}
	if cfg.BackoffMultiplier < 1 {
		errs = append(errs, fmt.Errorf("ai.retry.backoff_multiplier must be greater than or equal to 1 (got %g)", cfg.BackoffMultiplier))
	}
	// errors.Join returns nil when errs is empty.
	return errors.Join(errs...)
}

// AnthropicModel returns the configured Claude model with package default applied.
func (c *Config) AnthropicModel() string {
	if c == nil {
		return "claude-sonnet-4-6"
	}
	if m := strings.TrimSpace(c.Anthropic.Model); m != "" {
		return m
	}
	return "claude-sonnet-4-6"
}

// AnthropicCoachModel returns the model to use for the Claude text-coach pass.
// It prefers Anthropic.FastModel — which is the operational default today
// (DADIARY_ANTHROPIC_FAST_MODEL=claude-3-5-haiku-latest, our latency lever) — and
// falls back to the standard AnthropicModel (Sonnet) only when FastModel is unset,
// which is how an operator reverts the coach to Sonnet quality. Every coach call
// and its logging resolves the model through this so logs report the model that
// actually ran (Haiku vs Sonnet vs override).
func (c *Config) AnthropicCoachModel() string {
	if c != nil {
		if m := strings.TrimSpace(c.Anthropic.FastModel); m != "" {
			return m
		}
	}
	return c.AnthropicModel()
}

// OpenAITextModel is the GPT model for text-coaching fallback (default gpt-4o).
func (c *Config) OpenAITextModel() string {
	if c == nil {
		return "gpt-4o"
	}
	if m := strings.TrimSpace(c.OpenAI.Model); m != "" {
		return m
	}
	return "gpt-4o"
}

// OpenAIVisionModel is the GPT model for photo vision + moderation (default gpt-4o).
func (c *Config) OpenAIVisionModel() string {
	if c == nil {
		return "gpt-4o"
	}
	if m := strings.TrimSpace(c.OpenAI.VisionModel); m != "" {
		return m
	}
	return c.OpenAITextModel()
}

// HasAnthropicKey reports whether Claude text coaching can be attempted.
func (c *Config) HasAnthropicKey() bool {
	return c != nil && strings.TrimSpace(c.Anthropic.APIKey) != ""
}

// HasOpenAIKey reports whether OpenAI vision / text fallback is available.
func (c *Config) HasOpenAIKey() bool {
	return c != nil && strings.TrimSpace(c.OpenAI.APIKey) != ""
}

// IsAdminEmail reports whether email is in the configured full-admin allow-list.
func (c *Config) IsAdminEmail(email string) bool {
	return emailInList(c, c.AdminEmails, email)
}

// IsSkinReviewOperatorEmail reports whether email is on the skin-review-only list
// (does not imply full admin).
func (c *Config) IsSkinReviewOperatorEmail(email string) bool {
	return emailInList(c, c.SkinReviewEmails, email)
}

// CanSkinReviewEmail reports whether email may use /admin/skin-review* —
// full admins or skin-review operators.
func (c *Config) CanSkinReviewEmail(email string) bool {
	return c.IsAdminEmail(email) || c.IsSkinReviewOperatorEmail(email)
}

func emailInList(c *Config, list []string, email string) bool {
	if c == nil || len(list) == 0 {
		return false
	}
	norm := strings.TrimSpace(strings.ToLower(email))
	if norm == "" {
		return false
	}
	for _, e := range list {
		if e == norm {
			return true
		}
	}
	return false
}

// normalizeEmailList lowercases/trims a configured list; if empty, falls back to
// parsing a comma-separated env raw value.
func normalizeEmailList(existing []string, envRaw string) []string {
	out := make([]string, 0, len(existing))
	for _, e := range existing {
		if n := strings.TrimSpace(strings.ToLower(e)); n != "" {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		for _, part := range strings.Split(strings.TrimSpace(envRaw), ",") {
			if e := strings.TrimSpace(strings.ToLower(part)); e != "" {
				out = append(out, e)
			}
		}
	}
	return out
}

// HasVAPIDKeys reports whether Web Push sending can be attempted.
func (c *Config) HasVAPIDKeys() bool {
	return c != nil &&
		strings.TrimSpace(c.VAPID.PublicKey) != "" &&
		strings.TrimSpace(c.VAPID.PrivateKey) != ""
}

// HasEmailESP reports whether outbound email can be attempted (Resend key + From).
func (c *Config) HasEmailESP() bool {
	return c != nil &&
		strings.TrimSpace(c.Email.ResendAPIKey) != "" &&
		strings.TrimSpace(c.Email.From) != ""
}

// PublicWebOrigin is the Next.js origin for deep links (default https://dadiary.vn).
func (c *Config) PublicWebOrigin() string {
	if c != nil {
		if u := strings.TrimRight(strings.TrimSpace(c.SePay.PublicWebURL), "/"); u != "" {
			return u
		}
	}
	return "https://dadiary.vn"
}

// CheckInURL is the photo check-in deep link (auth-aware on the web app).
func (c *Config) CheckInURL() string {
	return c.PublicWebOrigin() + "/check-in"
}

// PublicAPIOrigin is the API host for unsubscribe links. Empty when unset.
func (c *Config) PublicAPIOrigin() string {
	if c == nil {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(c.PublicAPIURL), "/")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// OnboardingPixelGateEnabled reports whether server-side onboarding pixel blocking
// is active. DADIARY_ONBOARDING_PIXEL_GATE defaults to on; set 0/false/off to disable
// blocking (metrics are still computed and logged). Read on each call so deploy env
// changes take effect after process restart.
func OnboardingPixelGateEnabled() bool {
	return parseEnvBool(strings.TrimSpace(os.Getenv("DADIARY_ONBOARDING_PIXEL_GATE")), true)
}

func parseEnvBool(raw string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}
