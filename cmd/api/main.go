package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	// Embed IANA time zones. The server image has no zoneinfo, and
	// PUT /me/reminder checks timezones with time.LoadLocation.
	_ "time/tzdata"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/handler"
	"github.com/dadiary/backend/internal/mediaurl"
	"github.com/dadiary/backend/internal/middleware"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/scheduler"
	"github.com/dadiary/backend/internal/service/ai"
	"github.com/dadiary/backend/internal/service/email"
	pushsvc "github.com/dadiary/backend/internal/service/push"
	"github.com/dadiary/backend/internal/storage"
	"github.com/dadiary/backend/internal/token"
	authuc "github.com/dadiary/backend/internal/usecase/auth"
	checkinreminderuc "github.com/dadiary/backend/internal/usecase/checkinreminder"
	paymentuc "github.com/dadiary/backend/internal/usecase/payment"
	premiumuc "github.com/dadiary/backend/internal/usecase/premium"
	pushuc "github.com/dadiary/backend/internal/usecase/push"
	retentionuc "github.com/dadiary/backend/internal/usecase/retention"
	scheduledreminderuc "github.com/dadiary/backend/internal/usecase/scheduledreminder"
	subscriptionuc "github.com/dadiary/backend/internal/usecase/subscription"
	trafficuc "github.com/dadiary/backend/internal/usecase/traffic"
	winbackuc "github.com/dadiary/backend/internal/usecase/winback"
	"github.com/dadiary/backend/pkg/alert"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func main() {
	cfg, err := config.Load(".env")
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}
	ai.LogTextCoachProviderOrder(cfg)

	tok, err := token.NewService(cfg.JWT)
	if err != nil {
		fmt.Fprintf(os.Stderr, "jwt: %v\n", err)
		os.Exit(1)
	}

	db, err := repository.NewPostgres(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "database: %v (API will still start; set DADIARY_DATABASE_URL for auth/skin-checks)\n", err)
	} else {
		if migErr := repository.AutoMigrate(db); migErr != nil {
			fmt.Fprintf(os.Stderr, "migrate: %v\n", migErr)
		}
		// Migration 024 drops NOT NULL. AutoMigrate cannot. Run it here, before
		// Listen. Already-nullable columns are skipped. An ALTER that cannot
		// take its lock within 3s is logged and does not stop the process;
		// DELETE /me then returns 503 until a later boot applies it.
		if schemaErr := repository.ApplyAccountDeletionSchema(db); schemaErr != nil {
			slog.Error("account deletion schema: migration 024 failed", "error", schemaErr)
			fmt.Fprintf(os.Stderr, "migration 024: %v\n", schemaErr)
		} else {
			slog.Info("account deletion schema: migration 024 applied")
		}
	}

	app := fiber.New(fiber.Config{
		AppName:      "DaDiary API",
		ReadTimeout:  cfg.HTTP.ReadTimeout,
		WriteTimeout: cfg.HTTP.WriteTimeout,
		// Multipart skin photo uploads need a higher limit than Fiber's default 4MB.
		BodyLimit: 100 * 1024 * 1024,
	})

	middleware.RegisterDefault(app)

	store, err := storage.New(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "storage: %v\n", err)
		os.Exit(1)
	}
	signer := mediaurl.New(cfg.Media.SigningKey, cfg.JWT.Secret, cfg.Media.URLTTL)
	if signer == nil {
		fmt.Fprintf(os.Stderr, "media: signing key missing (set DADIARY_MEDIA_SIGNING_KEY or DADIARY_JWT_SECRET)\n")
		os.Exit(1)
	}
	mediaurl.SetDefault(signer)
	if strings.TrimSpace(cfg.Media.SigningKey) == "" {
		slog.Info("media: photo URLs signed with a key derived from DADIARY_JWT_SECRET", "url_ttl", signer.TTL().String())
	} else {
		slog.Info("media: photo URLs signed with DADIARY_MEDIA_SIGNING_KEY", "url_ttl", signer.TTL().String())
	}
	handler.RegisterUploads(app, store, signer)

	handler.Router(app, cfg, db, tok, store)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Background jobs — cancelled with the same ctx that stops HTTP on SIGINT/SIGTERM.
	startDailyReminderJob(ctx, cfg, db)
	startScheduledCaptureJob(ctx, cfg, db)
	startMonthlyUsageResetJob(ctx, db)
	startPlanExpiryJob(ctx, cfg, db)
	startCheckInReminderJob(ctx, cfg, db)
	startWinbackEmailJob(ctx, cfg, db, tok)
	startPendingOrderExpiryJob(ctx, cfg, db)
	startTrafficSummaryJob(ctx, db)
	startRetentionSummaryJob(ctx, cfg, db)
	if db != nil {
		scheduler.StartHandoffSweep(ctx, repository.NewAuthHandoffRepository(db))
	}

	go func() {
		addr := fmt.Sprintf(":%d", cfg.HTTP.Port)
		if serveErr := app.Listen(addr); serveErr != nil {
			fmt.Fprintf(os.Stderr, "server: %v\n", serveErr)
			stop()
		}
	}()

	<-ctx.Done()
	_ = app.Shutdown()
}

// startDailyReminderJob wires push deps and starts the scheduler when enabled.
func startDailyReminderJob(ctx context.Context, cfg *config.Config, db *gorm.DB) {
	if cfg == nil || !cfg.DailyReminder.Enabled {
		slog.Info("daily_reminder_job: disabled via config")
		return
	}
	if db == nil {
		slog.Warn("daily_reminder_job: skipped — database not available")
		return
	}
	if !cfg.HasVAPIDKeys() {
		slog.Warn("daily_reminder_job: skipped — VAPID keys not configured")
		return
	}

	pushRepo := repository.NewPushSubscriptionRepository(db)
	pushSender := pushsvc.NewPushSender(cfg, pushRepo)
	skinCheckRepo := repository.NewSkinCheckRepository(db)
	streakRepo := repository.NewStreakRepository(db)
	pushReceipts := repository.NewPushSendReceiptRepository(db)
	pushSvc := pushuc.NewService(pushRepo, pushSender, skinCheckRepo, streakRepo, pushReceipts)
	jobLocks := repository.NewPushJobLockRepository(db)
	scheduler.NewDailyReminderJob(pushSvc, cfg, jobLocks).Start(ctx)
}

// startScheduledCaptureJob sends the one daily capture reminder at each
// user's saved local time. NULL schedules stay on the fixed clocks above.
func startScheduledCaptureJob(ctx context.Context, cfg *config.Config, db *gorm.DB) {
	if db == nil {
		slog.Warn("scheduled_capture_job: skipped — database not available")
		return
	}
	users := repository.NewUserRepository(db)
	checks := repository.NewSkinCheckRepository(db)
	claims := repository.NewCaptureReminderClaimRepository(db)
	streaks := repository.NewStreakRepository(db)
	var pushSvc *pushuc.Service
	if cfg != nil && cfg.HasVAPIDKeys() {
		pushRepo := repository.NewPushSubscriptionRepository(db)
		pushSender := pushsvc.NewPushSender(cfg, pushRepo)
		pushReceipts := repository.NewPushSendReceiptRepository(db)
		pushSvc = pushuc.NewService(pushRepo, pushSender, checks, streaks, pushReceipts)
	} else {
		slog.Info("scheduled_capture_job: push skipped — VAPID keys not configured")
	}
	flags := repository.NewCheckInReminderRepository(db)
	emailSvc := checkinreminderuc.NewService(users, checks, flags, cfg != nil && cfg.HasVAPIDKeys())
	checkinreminderuc.AttachFromConfig(emailSvc, cfg, db, pushSvc)
	scheduler.NewScheduledCaptureJob(
		scheduledreminderuc.NewService(users, checks, claims, pushSvc, streaks, emailSvc),
	).Start(ctx)
}

// startMonthlyUsageResetJob cleans completed user_usages rows on the 1st UTC.
func startMonthlyUsageResetJob(ctx context.Context, db *gorm.DB) {
	if db == nil {
		slog.Warn("monthly_usage_reset_job: skipped — database not available")
		return
	}
	userRepo := repository.NewUserRepository(db)
	usageRepo := repository.NewUserUsageRepository(db)
	premiumSvc := premiumuc.NewService(userRepo, usageRepo)
	jobLocks := repository.NewPushJobLockRepository(db)
	scheduler.NewMonthlyUsageResetJob(premiumSvc, jobLocks).Start(ctx)
}

// startPlanExpiryJob downgrades users whose grace window ended (daily UTC).
// Prefers SubscriptionService (history + status) when available; falls back to
// premium.DowngradeExpiredPlans for the same grace-aware cutoff.
func startPlanExpiryJob(ctx context.Context, cfg *config.Config, db *gorm.DB) {
	if db == nil {
		slog.Warn("plan_expiry_job: skipped — database not available")
		return
	}
	userRepo := repository.NewUserRepository(db)
	usageRepo := repository.NewUserUsageRepository(db)
	logs := repository.NewPlanChangeLogRepository(db)
	subsRepo := repository.NewSubscriptionRepository(db)
	graceDays := domain.DefaultGraceDays
	trialDays := domain.DefaultTrialDays
	if cfg != nil {
		graceDays = cfg.Subscription.GraceDays
		trialDays = cfg.Subscription.TrialDays
	}
	premiumSvc := premiumuc.NewService(userRepo, usageRepo)
	premiumSvc.AttachPlanExpiryDeps(db, userRepo, logs, graceDays)
	subSvc := subscriptionuc.NewService(db, userRepo, subsRepo, logs, trialDays, graceDays)
	subSvc.AttachPaymentOrders(repository.NewPaymentOrderRepository(db))
	// Boot reconcile does not use the daily job lock, so a same-day deploy
	// still repairs leftover user / subscription rows.
	if res, recErr := subSvc.ReconcileBillingState(ctx); recErr != nil {
		slog.Error("plan_expiry_job: boot reconcile failed", "error", recErr.Error())
	} else {
		slog.Info("plan_expiry_job: boot reconcile",
			"candidates", res.Candidates,
			"subscription_rows_closed", res.SubscriptionRowsClosed,
			"users_expired", res.UsersExpired,
			"users_marked_past_due", res.UsersMarkedPastDue,
			"users_refreshed", res.UsersRefreshed,
		)
	}
	jobLocks := repository.NewPushJobLockRepository(db)
	job := scheduler.NewPlanExpiryJob(premiumSvc, subSvc, jobLocks)
	if cfg != nil {
		job.AttachAlerter(alert.New(alert.Config{
			Enabled:          cfg.Alert.Enabled,
			WebhookURL:       cfg.Alert.WebhookURL,
			TelegramBotToken: cfg.Alert.TelegramBotToken,
			TelegramChatID:   cfg.Alert.TelegramChatID,
		}))
	}
	job.Start(ctx)
}

// startCheckInReminderJob refreshes D0/D1 flags once per Vietnam civil day.
func startCheckInReminderJob(ctx context.Context, cfg *config.Config, db *gorm.DB) {
	if cfg != nil && !cfg.CheckInReminder.Enabled {
		slog.Info("checkin_reminder_job: disabled via config")
		return
	}
	if db == nil {
		slog.Warn("checkin_reminder_job: skipped — database not available")
		return
	}
	users := repository.NewUserRepository(db)
	checks := repository.NewSkinCheckRepository(db)
	flags := repository.NewCheckInReminderRepository(db)
	vapid := cfg != nil && cfg.HasVAPIDKeys()
	svc := checkinreminderuc.NewService(users, checks, flags, vapid)
	var pushSvc *pushuc.Service
	if vapid {
		pushRepo := repository.NewPushSubscriptionRepository(db)
		pushSender := pushsvc.NewPushSender(cfg, pushRepo)
		pushReceipts := repository.NewPushSendReceiptRepository(db)
		streakRepo := repository.NewStreakRepository(db)
		pushSvc = pushuc.NewService(pushRepo, pushSender, checks, streakRepo, pushReceipts)
	}
	checkinreminderuc.AttachFromConfig(svc, cfg, db, pushSvc)
	if cfg == nil || !cfg.HasEmailESP() {
		slog.Info("checkin_reminder_job: email no-op — set RESEND_API_KEY and EMAIL_FROM to enable")
	}
	if res, err := svc.RefreshAndDeliver(ctx); err != nil {
		slog.Error("checkin_reminder_job: boot refresh failed", "error", err.Error())
	} else {
		slog.Info("checkin_reminder_job: boot refresh",
			"scanned", res.Scanned,
			"due_d0", res.DueD0,
			"due_d1", res.DueD1,
			"cleared", res.Cleared,
			"email_sent", res.Delivery.EmailSent,
			"email_skipped", res.Delivery.EmailSkipped,
			"email_failed", res.Delivery.EmailFailed,
			"push_sent", res.Delivery.PushSent,
			"push_skipped", res.Delivery.PushSkipped,
			"push_failed", res.Delivery.PushFailed,
		)
	}
	jobLocks := repository.NewPushJobLockRepository(db)
	scheduler.NewCheckInReminderJob(svc, jobLocks).Start(ctx)
	// D1 and Day-3 emails send only from 19:30 until 21:30 ICT. D0 stays on the hourly job above.
	scheduler.NewEveningCheckInEmailJob(svc, jobLocks).Start(ctx)
}

// startWinbackEmailJob sends signup win-back emails in the 19:30–21:30 ICT window.
func startWinbackEmailJob(ctx context.Context, cfg *config.Config, db *gorm.DB, tok *token.Service) {
	if db == nil {
		slog.Warn("winback_email_job: skipped — database not available")
		return
	}
	enabled := false
	dailyCap := 50
	authCap := 0
	web := "https://dadiary.vn"
	var staff func(string) bool
	if cfg != nil {
		enabled = cfg.WinbackEmail.Enabled
		dailyCap = cfg.WinbackEmail.DailyCap
		authCap = cfg.Email.AuthDailyCap
		web = cfg.PublicWebOrigin()
		staff = cfg.CanSkinReviewEmail
	}
	users := repository.NewUserRepository(db)
	checks := repository.NewSkinCheckRepository(db)
	steps := repository.NewWinbackEmailRepository(db)
	daily := repository.NewReminderEmailDailyRepository(db)
	authSends := repository.NewAuthEmailCodeRepository(db)
	svc := winbackuc.NewService(users, checks, steps, daily, authSends)
	svc.Configure(enabled, dailyCap, authCap, web, staff)
	if cfg != nil && cfg.HasEmailESP() && tok != nil {
		authSvc := authuc.NewUsecase(repository.NewAuthRepository(db), tok)
		authSvc.AttachSessions(repository.NewRefreshSessionRepository(db))
		quick := authuc.NewQuickLinks(authSvc, repository.NewAuthQuickLinkRepository(db), staff)
		svc.AttachOutbound(
			email.NewResendClient(cfg.Email.ResendAPIKey, cfg.Email.From),
			email.NewUnsubscribeSigner(cfg.JWT.Secret, cfg.PublicAPIOrigin()),
			quick,
		)
		svc.AttachReceipts(repository.NewEmailSendReceiptRepository(db))
	}
	if !enabled {
		slog.Info("winback_email_job: registered but disabled (set DADIARY_WINBACK_EMAIL_ENABLED=true to send)")
	}
	jobLocks := repository.NewPushJobLockRepository(db)
	scheduler.NewWinbackEmailJob(svc, jobLocks).Start(ctx)
}

// startPendingOrderExpiryJob expires leftover SePay pending orders past the local TTL.
func startPendingOrderExpiryJob(ctx context.Context, cfg *config.Config, db *gorm.DB) {
	if cfg != nil && !cfg.PendingOrderExpiry.Enabled {
		slog.Info("pending_order_expiry_job: disabled via config")
		return
	}
	if db == nil {
		slog.Warn("pending_order_expiry_job: skipped — database not available")
		return
	}
	users := repository.NewUserRepository(db)
	orders := repository.NewPaymentOrderRepository(db)
	logs := repository.NewPlanChangeLogRepository(db)
	paySvc := paymentuc.NewService(db, cfg, orders, users, logs)
	if res, err := paySvc.ExpireStalePending(ctx, time.Time{}); err != nil {
		slog.Error("pending_order_expiry_job: boot expire failed", "error", err.Error())
	} else {
		slog.Info("pending_order_expiry_job: boot expire",
			"expired", res.Expired,
			"pending_fresh", res.PendingFresh,
			"ttl_hours", res.TTLHours,
		)
	}
	jobLocks := repository.NewPushJobLockRepository(db)
	scheduler.NewPendingOrderExpiryJob(paySvc, jobLocks).Start(ctx)
}

// startRetentionSummaryJob writes overall retention to the log.
func startRetentionSummaryJob(ctx context.Context, cfg *config.Config, db *gorm.DB) {
	if db == nil {
		slog.Warn("retention_summary_job: skipped — database not available")
		return
	}
	scheduler.NewRetentionSummaryJob(retentionuc.NewService(repository.NewRetentionRepository(db), cfg)).Start(ctx)
}

// startTrafficSummaryJob writes anonymous traffic totals to the log.
func startTrafficSummaryJob(ctx context.Context, db *gorm.DB) {
	if db == nil {
		slog.Warn("traffic_summary_job: skipped — database not available")
		return
	}
	scheduler.NewTrafficSummaryJob(trafficuc.NewService(repository.NewTrafficRepository(db))).Start(ctx)
}
