package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/dadiary/backend/internal/caro"
	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/lobby"
	"github.com/dadiary/backend/internal/middleware"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/service/ai"
	"github.com/dadiary/backend/internal/service/analysis"
	"github.com/dadiary/backend/internal/service/email"
	"github.com/dadiary/backend/internal/service/moderation"
	pushsvc "github.com/dadiary/backend/internal/service/push"
	"github.com/dadiary/backend/internal/storage"
	"github.com/dadiary/backend/internal/token"
	adminactivityuc "github.com/dadiary/backend/internal/usecase/adminactivity"
	adminfunneluc "github.com/dadiary/backend/internal/usecase/adminfunnel"
	adminmetricsuc "github.com/dadiary/backend/internal/usecase/adminmetrics"
	adminskinreviewuc "github.com/dadiary/backend/internal/usecase/adminskinreview"
	adminstatsuc "github.com/dadiary/backend/internal/usecase/adminstats"
	adminuseruc "github.com/dadiary/backend/internal/usecase/adminuser"
	affiliateuc "github.com/dadiary/backend/internal/usecase/affiliate"
	aifeedbackuc "github.com/dadiary/backend/internal/usecase/aifeedback"
	airecovery "github.com/dadiary/backend/internal/usecase/airecovery"
	authuc "github.com/dadiary/backend/internal/usecase/auth"
	betasignupuc "github.com/dadiary/backend/internal/usecase/betasignup"
	checkinreminderuc "github.com/dadiary/backend/internal/usecase/checkinreminder"
	coachcopyaudituc "github.com/dadiary/backend/internal/usecase/coachcopyaudit"
	compatibilityuc "github.com/dadiary/backend/internal/usecase/compatibility"
	dashboarduc "github.com/dadiary/backend/internal/usecase/dashboard"
	feedbackuc "github.com/dadiary/backend/internal/usecase/feedback"
	funneleventuc "github.com/dadiary/backend/internal/usecase/funnelevent"
	mascotuc "github.com/dadiary/backend/internal/usecase/mascot"
	outageapology "github.com/dadiary/backend/internal/usecase/outageapology"
	paymentuc "github.com/dadiary/backend/internal/usecase/payment"
	paywallviewuc "github.com/dadiary/backend/internal/usecase/paywallview"
	premiumuc "github.com/dadiary/backend/internal/usecase/premium"
	profileuc "github.com/dadiary/backend/internal/usecase/profile"
	pushuc "github.com/dadiary/backend/internal/usecase/push"
	pushclickuc "github.com/dadiary/backend/internal/usecase/pushclick"
	reminderprefsuc "github.com/dadiary/backend/internal/usecase/reminderprefs"
	resendhookuc "github.com/dadiary/backend/internal/usecase/resendhook"
	retentionuc "github.com/dadiary/backend/internal/usecase/retention"
	"github.com/dadiary/backend/internal/usecase/roomcare"
	"github.com/dadiary/backend/internal/usecase/roomquest"
	"github.com/dadiary/backend/internal/usecase/roomtree"
	routineuc "github.com/dadiary/backend/internal/usecase/routine"
	skincheckuc "github.com/dadiary/backend/internal/usecase/skincheck"
	streakuc "github.com/dadiary/backend/internal/usecase/streak"
	subscriptionuc "github.com/dadiary/backend/internal/usecase/subscription"
	trafficuc "github.com/dadiary/backend/internal/usecase/traffic"
	usageuc "github.com/dadiary/backend/internal/usecase/usage"
	userdatauc "github.com/dadiary/backend/internal/usecase/userdata"
	usermemoryuc "github.com/dadiary/backend/internal/usecase/usermemory"
	wardrobeuc "github.com/dadiary/backend/internal/usecase/wardrobe"
	"github.com/dadiary/backend/pkg/alert"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// AI rate-limit budgets per authenticated user.
//
// These caps are designed for normal usage (a handful of check-ins per day,
// occasional onboarding) while keeping vendor cost predictable and stopping
// scripted abuse. Tune via env if you ever want to expose these as config.
const (
	onboardingAnalyzeRateMax              = 5
	onboardingAnalyzeRateWindow           = time.Hour
	onboardingAnalyzeGlobalAnonMax        = 150
	onboardingAnalyzeGlobalAnonRateWindow = time.Hour

	// Skin check create: combines moderation + multimodal vision; the most
	// expensive endpoint. Three a minute / ~30 an hour is plenty for daily
	// use without enabling abuse.
	skinCheckRateMax    = 3
	skinCheckRateWindow = time.Minute

	// Routine suggestion + onboarding complete: single LLM JSON call each;
	// users may iterate a few times when they don't love the first draft.
	routineSuggestRateMax    = 12
	routineSuggestRateWindow = time.Minute

	onboardingCompleteRateMax    = 6
	onboardingCompleteRateWindow = time.Minute

	// Wardrobe label scan: vision OCR only (no product persist). Cap spam / cost.
	wardrobeScanRateMax    = 10
	wardrobeScanRateWindow = time.Hour

	// Cabinet product insight: one text-model card per saved product.
	// Same hourly budget as label scan so wardrobe AI stays quota-aware.
	wardrobeInsightRateMax    = 10
	wardrobeInsightRateWindow = time.Hour

	// Paywall impression ingest is cheap, but public (JWT optional). Cap bursts.
	paywallViewRateMax    = 40
	paywallViewRateWindow = 15 * time.Minute

	// Check-in funnel ingest is a single insert.
	// Per session_id, plus a process-wide cap. The session limiter is mounted
	// first (see funnelEventHandlers) so its rejects do not spend the global
	// budget. Not per IP: c.IP() is the Railway proxy address until ProxyHeader
	// is configured.
	funnelEventRateMax       = 60
	funnelEventRateWindow    = time.Minute
	funnelEventGlobalRateMax = 600

	// Account deletion re-checks the password. Cap guesses so a stolen access
	// token cannot brute-force it. Count failures: a wrong password is the attack.
	accountDeleteRateMax    = 5
	accountDeleteRateWindow = 15 * time.Minute
)

// funnelEventHandlers is the POST /funnel-events chain.
// The per-session limiter runs before the process-wide cap. Requests it
// rejects, including a missing or invalid session_id, never reach the global
// limiter. Do not insert c.IP() here: behind Railway that is the proxy.
func funnelEventHandlers(auth fiber.Handler, log fiber.Handler, sessionMax, globalMax int, window time.Duration) []fiber.Handler {
	return []fiber.Handler{
		auth,
		middleware.FunnelEventSessionLimiter(sessionMax, window),
		middleware.FunnelEventGlobalLimiter(globalMax, window),
		log,
	}
}

// Router wires API v1 routes: health (public), auth (mixed), skin-checks (protected).
func Router(app *fiber.App, cfg *config.Config, db *gorm.DB, tok *token.Service, store storage.Storage) {
	api := app.Group("/api/v1")
	NewHealthHandler(cfg).Register(api)

	// Per-route JWT only. Do NOT use api.Group("", jwt): in Fiber that registers USE on
	// /api/v1 and runs auth before public routes like POST /auth/register.
	// Lookup rejects access tokens after the account row is gone (DELETE /me).
	var userLookup middleware.UserLookup
	if db != nil {
		userLookup = repository.NewUserRepository(db).GetByID
	}
	jwt := middleware.RequireAccessJWT(tok, userLookup)
	jwtOptional := middleware.OptionalAccessJWT(tok, userLookup)

	// Auth — Domain → AuthRepository → AuthUsecase → Handler
	var authSvc *authuc.Usecase
	if db != nil && tok != nil {
		authRepo := repository.NewAuthRepository(db)
		authSvc = authuc.NewUsecase(authRepo, tok)
		authSvc.AttachSessions(repository.NewRefreshSessionRepository(db))
	}
	var trafficSvc *trafficuc.Service
	if db != nil {
		trafficSvc = trafficuc.NewService(repository.NewTrafficRepository(db))
		if authSvc != nil {
			authSvc.AttachSignupRecorder(trafficSvc)
		}
		api.Post("/analytics/events", trafficEventHandlers(
			NewTrafficHandler(trafficSvc), trafficIPRateMax, trafficGlobalRateMax, trafficRateWindow,
		)...)
	}
	authH := NewAuthHandler(authSvc, cfg)
	if authSvc != nil && cfg != nil {
		codes := authuc.NewEmailCodes(
			authSvc,
			repository.NewAuthEmailCodeRepository(db),
			email.NewResendClient(cfg.Email.ResendAPIKey, cfg.Email.From),
			cfg.CanSkinReviewEmail,
			cfg.JWT.Secret,
			cfg.Email.AuthDailyCap,
		)
		authH.AttachEmailCodes(codes)
		// Let an accepted request finish sending before the process exits.
		app.Hooks().OnShutdown(func() error {
			codes.Wait()
			return nil
		})
	}
	authH.RegisterRoutes(api, jwt)

	// Rate limiters scoped per authenticated user (falls back to IP for anon).
	// Order matters: limiter must run AFTER `jwt` so the key generator can
	// pick up the user UUID from locals; otherwise every request from one
	// IP would share a bucket.
	onboardingAnalyzeGlobalAnon := middleware.OnboardingAnalyzeGlobalAnonLimiter(
		onboardingAnalyzeGlobalAnonMax,
		onboardingAnalyzeGlobalAnonRateWindow,
	)
	onboardingAnalyzePerKey := middleware.OnboardingAnalyzePerKeyLimiter(
		onboardingAnalyzeRateMax,
		onboardingAnalyzeRateWindow,
	)
	skinCheckLimit := middleware.AILimiter(
		skinCheckRateMax,
		skinCheckRateWindow,
	)
	routineSuggestLimit := middleware.AILimiter(
		routineSuggestRateMax,
		routineSuggestRateWindow,
	)
	onboardingCompleteLimit := middleware.AILimiter(
		onboardingCompleteRateMax,
		onboardingCompleteRateWindow,
	)
	wardrobeScanLimit := middleware.AILimiter(
		wardrobeScanRateMax,
		wardrobeScanRateWindow,
	)
	wardrobeInsightLimit := middleware.AILimiter(
		wardrobeInsightRateMax,
		wardrobeInsightRateWindow,
	)

	var onboardingAnalyzeH *OnboardingAnalyzeHandler
	if cfg != nil {
		onboardingAnalyzeH = NewOnboardingAnalyzeHandler(cfg)
		api.Post("/onboarding/analyze-skin", jwtOptional, onboardingAnalyzePerKey, onboardingAnalyzeGlobalAnon, onboardingAnalyzeH.AnalyzeSkin)
		// No model call — catalog matching only, so it skips the AI limiter.
		api.Post("/onboarding/product-guidance", jwtOptional, onboardingAnalyzeH.ProductGuidance)
	}

	if cfg != nil && db != nil {
		repo := repository.NewSkinCheckRepository(db)
		profRepo := repository.NewSkinProfileRepository(db)
		// Feedback + routine repos are constructed early so both the
		// analysis service (daily check-in coach) and the routine service
		// (AI suggest) can inject the user's long-term memory — prior
		// thumbs-up/down votes AND routine adherence — into prompts.
		fbRepo := repository.NewAIFeedbackRepository(db)
		routineRepo := repository.NewRoutineEntryRepository(db)
		wardRepo := repository.NewSkincareProductRepository(db)
		affiliateRepo := repository.NewAffiliateClickRepository(db)
		paywallViewRepo := repository.NewPaywallViewRepository(db)
		funnelEventRepo := repository.NewFunnelEventRepository(db)
		// One in-process memory cache shared by all services that read or
		// invalidate the long-term USER_MEMORY block. 5-minute TTL +
		// explicit bust from each write path keeps results fresh without
		// pegging the DB on every AI call.
		memCache := ai.NewMemoryCache()
		userRepo := repository.NewUserRepository(db)

		// One-time handoff of a signed-in session to another browser.
		if authSvc != nil && cfg.JWT.Secret != "" {
			handoffs := authuc.NewHandoffs(authSvc, repository.NewAuthHandoffRepository(db), cfg.CanSkinReviewEmail, cfg.JWT.Secret)
			handoffs.AttachCounter(trafficSvc)
			NewAuthHandoffHandler(authH, handoffs).Register(api, jwt, jwtOptional)
			quickLinks := authuc.NewQuickLinks(authSvc, repository.NewAuthQuickLinkRepository(db), cfg.CanSkinReviewEmail)
			RegisterQuickLinkRoutes(api.Group("/auth"), authH, quickLinks)
		}

		userUsageRepo := repository.NewUserUsageRepository(db)
		premiumSvc := premiumuc.NewService(userRepo, userUsageRepo)
		if onboardingAnalyzeH != nil {
			onboardingAnalyzeH.AttachPremium(premiumSvc)
		}
		usageSvc := usageuc.NewWithGates(premiumSvc)
		usageSvc.AttachShelfCounter(wardRepo)
		usageH := NewMeUsageHandler(usageSvc)
		api.Get("/me/usage", jwt, usageH.Get)

		// Cosmetic compatibility check. Quota and the per-IP cap are enforced
		// in the database, so no in-memory limiter is mounted here.
		compatHTTP := &http.Client{Timeout: 45 * time.Second}
		compatH := NewCompatibilityHandler(compatibilityuc.NewService(
			repository.NewCompatibilityCheckRepository(db),
			premiumSvc,
			compatibilityuc.AnalyzerFunc(func(ctx context.Context, in ai.CompatibilityInput) (dto.CompatibilityAnalysis, error) {
				return ai.CheckCompatibility(ctx, cfg, compatHTTP, in)
			}),
			cfg.JWT.Secret,
		), cfg)
		compatH.AttachTraffic(trafficSvc)
		api.Get("/tools/check-compatibility/quota", jwt, compatH.Quota)
		api.Post("/tools/check-compatibility", jwt, compatH.Check)

		streakRepo := repository.NewStreakRepository(db)
		streakSvc := streakuc.NewService(streakRepo, repo)
		streakH := NewStreakHandler(streakSvc, premiumSvc)
		api.Get("/me/streak", jwt, streakH.Get)
		api.Get("/me/streak/milestones", jwt, streakH.Milestones)
		api.Post("/me/streak/freeze", jwt, streakH.UseFreeze)
		// Reconcile is intentionally NOT on /me/* — see AdminReconcile below.

		// Dashboard aggregate (home summary) — keeps /me/streak + /me/usage URLs intact.
		dashSvc := dashboarduc.NewUsecase(streakSvc, usageSvc, repo, premiumSvc)
		dashH := NewDashboardHandler(dashSvc)
		api.Get("/me/dashboard", jwt, dashH.GetSummary)

		mascotSvc := mascotuc.NewService(
			repository.NewMascotRepository(db),
			repo,
			routineRepo,
			streakRepo,
		)
		mascotSvc.AttachProfiles(repository.NewSkinProfileRepository(db))
		mascotH := NewMascotHandler(mascotSvc, cfg)
		mascotH.AttachShop(repository.NewXuShopRepository(db))
		mascotH.AttachDailyQuest(repository.NewDailyQuestRepository(db))
		api.Get("/mascot/shop", jwt, mascotH.ShopCatalog)
		api.Post("/mascot/shop/buy", jwt, mascotH.ShopBuy)
		api.Post("/mascot/daily-quest/claim", jwt, mascotH.ClaimDailyQuest)
		aiActivities := repository.NewAIActivityRepository(db)
		mascotH.AttachAIActivities(aiActivities)
		mascotH.RegisterAIActivities(api, jwt)
		api.Get("/me/mascot", jwt, mascotH.Get)
		api.Put("/me/mascot/loadout", jwt, mascotH.PutLoadout)
		api.Post("/me/mascot/glow/seen", jwt, mascotH.AckGlowSeen)
		api.Post("/me/mascot/intro", jwt, mascotH.SaveIntro)
		// Admin-only, on the caller's own account. Non-admins get 404.
		// The Android trial header does not open this route.
		api.Delete("/me/mascot/intro", jwt, mascotH.ResetIntro)

		// Bé Da shared lobby. In memory only. Same access JWT and the same
		// features.mascot gate as GET /me. Nothing here is deployed or configured
		// outside this process.
		var questSvc *roomquest.Service
		if tok != nil {
			lobbyHub := lobby.NewHub(lobby.Config{Companions: true})
			lobbyHub.Start()
			tables := caro.NewManager(repository.NewCaroRepository(db), lobbyHub, caro.Config{})
			tables.Start()
			app.Hooks().OnShutdown(func() error {
				// Caro first, so its refunds can still reach open sockets.
				tables.Shutdown()
				lobbyHub.Stop()
				return nil
			})
			lobbyH := NewLobbyHandler(lobbyHub, tok, cfg, userLookup)
			lobbyH.AttachCaro(tables)
			lobbyH.Register(api)
			NewCaroHandler(tables, cfg).Register(api, jwt)
			NewCaroInviteHandler(tables, cfg, tok).Register(api, jwt, jwtOptional)
			roomRepo := repository.NewMascotRoomRepository(db)
			care := roomcare.NewCache(routineRepo)
			lobbyHub.SetRoomGate(newMascotRoomGate(roomRepo))
			lobbyHub.SetRoomCare(roomRepo.SaveNickname, care.Refresh)
			lobbyHub.SetMateLookup(mascotLobbyMateLookup(roomRepo))
			lobbyHub.SetRoomBuddyLookup(roomRepo.AIBuddy)
			lobbyHub.SetCompanionGifts(companionGiftGate{repo: repository.NewCompanionGiftRepository(db)})
			lobbyHub.SetCompanionFriends(companionFriendGate{repo: aiActivities})
			questSvc = roomquest.NewService(repository.NewRoomQuestRepository(db), lobbyHub)
			roomH := NewMascotRoomHandler(roomRepo, cfg, lobbyHub, care)
			roomH.AttachQuest(questSvc)
			roomH.AttachTree(roomtree.NewService(repository.NewRoomTreeRepository(db), lobbyHub))
			roomH.Register(api, jwt)
		}

		reminderFlags := repository.NewCheckInReminderRepository(db)
		reminderSvc := checkinreminderuc.NewService(userRepo, repo, reminderFlags, cfg != nil && cfg.HasVAPIDKeys())
		checkinreminderuc.AttachFromConfig(reminderSvc, cfg, db, nil)
		reminderH := NewCheckInReminderHandler(reminderSvc)
		api.Get("/me/check-in-reminder", jwt, reminderH.Get)
		unsubSigner := email.NewUnsubscribeSigner("", "")
		if cfg != nil {
			unsubSigner = email.NewUnsubscribeSigner(cfg.JWT.Secret, cfg.PublicAPIOrigin())
		}
		unsubH := NewEmailUnsubscribeHandler(unsubSigner, userRepo)
		api.Get("/email/unsubscribe", unsubH.Handle)
		api.Post("/email/unsubscribe", unsubH.Handle)

		webhookSecret := ""
		if cfg != nil {
			webhookSecret = cfg.Email.WebhookSecret
		}
		resendHook := resendhookuc.NewService(
			webhookSecret,
			repository.NewEmailEngagementRepository(db),
			repository.NewEmailSendReceiptRepository(db),
			userRepo,
		)
		// Svix signature is the only auth. Cap is process-wide: behind Railway
		// c.IP() is the proxy, so a per-IP bucket would be one bucket anyway.
		api.Post("/email/resend/webhook", middleware.FunnelEventGlobalLimiter(300, time.Minute), NewResendWebhookHandler(resendHook).Handle)

		prefsH := NewReminderPrefsHandler(reminderprefsuc.NewService(userRepo))
		api.Get("/me/reminder", jwt, prefsH.Get)
		api.Put("/me/reminder", jwt, prefsH.Put)

		mod := moderation.New(cfg)
		analyzer := analysis.New(cfg, repo, profRepo, fbRepo, routineRepo, wardRepo, memCache, store)
		txRunner := repository.NewTxRunner(db)
		svc := skincheckuc.NewService(cfg, repo, mod, analyzer, store, streakSvc, txRunner)
		h := NewSkinCheckHandler(svc, repo, cfg, premiumSvc)
		h.AttachUsers(userRepo)
		api.Post("/skin-checks", jwt, skinCheckLimit, h.Create)
		api.Get("/skin-checks/:id", jwt, h.Get)
		// Reanalyze re-runs vision on stored URLs (no upload). Shares the create
		// limiter so check-in + reanalyze together stay inside the same cost cap.
		api.Post("/skin-checks/:id/reanalyze", jwt, skinCheckLimit, h.Reanalyze)

		// Progress Timeline + Summary — both read aggregations over skin_checks +
		// skin_analyses. No LLM call, so they stay snappy even on cold cache.
		progressH := NewProgressHandler(repo, premiumSvc)
		api.Get("/progress", jwt, progressH.Timeline)
		api.Get("/progress/summary", jwt, progressH.Summary)

		// profileSvc carries the full repo + cache set so re-onboarding
		// can pull the user's existing memory and inject it into the
		// starter routine prompt — keeping the new starter coherent with
		// what the coach already knows about them.
		profSvc := profileuc.NewService(cfg, profRepo, repo, fbRepo, routineRepo, wardRepo, memCache)
		profSvc.AttachPreviewJobs(repository.NewOnboardingPreviewJobRepository(db))
		profSvc.AttachUsers(userRepo)
		profSvc.AttachPremium(premiumSvc)
		authH.AttachOnboardingStatus(profSvc)
		ph := NewProfileHandler(profSvc, cfg, store, premiumSvc)
		ph.AttachUsers(userRepo)
		api.Get("/profile/skin", jwt, ph.GetSkin)
		api.Put("/profile/skin", jwt, ph.PutSkin)
		api.Post(
			"/profile/onboarding/complete",
			jwt,
			onboardingCompleteLimit,
			ph.CompleteOnboarding,
		)
		api.Post(
			"/profile/onboarding/photos",
			jwt,
			onboardingCompleteLimit,
			ph.AttachOnboardingPhotos,
		)
		api.Post("/profile/onboarding/skip", jwt, ph.SkipOnboarding)
		api.Delete("/profile/onboarding", jwt, ph.DeleteOnboarding)
		api.Post(
			"/onboarding/preview-complete",
			jwtOptional,
			onboardingCompleteLimit,
			ph.PreviewOnboardingComplete,
		)
		api.Get(
			"/onboarding/preview-routine/:id",
			ph.GetPreviewRoutine,
		)

		wardSvc := wardrobeuc.NewService(wardRepo, memCache, usageSvc)
		wh := NewWardrobeHandler(wardSvc, cfg)
		wh.AttachSkinSources(profRepo, repo)
		api.Post("/wardrobe/products/scan", jwt, wardrobeScanLimit, wh.ScanProduct)
		api.Post("/wardrobe/products", jwt, wh.CreateProduct)
		api.Post("/wardrobe/products/:id/insight", jwt, wardrobeInsightLimit, wh.ProductInsight)
		api.Patch("/wardrobe/products/:id", jwt, wh.UpdateProduct)
		api.Delete("/wardrobe/products/:id", jwt, wh.DeleteProduct)
		api.Get("/wardrobe", jwt, wh.List)

		affiliateSvc := affiliateuc.NewService(affiliateRepo)
		affH := NewAffiliateHandler(affiliateSvc)
		api.Post("/affiliate/clicks", jwt, affH.LogClick)

		paywallViewLimit := middleware.AILimiter(paywallViewRateMax, paywallViewRateWindow)
		paywallViewH := NewPaywallViewHandler(paywallviewuc.NewService(paywallViewRepo))
		api.Post("/analytics/paywall-view", jwtOptional, paywallViewLimit, paywallViewH.Log)

		// Optional auth: guests are stored with a NULL user_id. Never 401 for a missing token.
		funnelH := NewFunnelEventHandler(funneleventuc.NewService(funnelEventRepo))
		api.Post("/funnel-events", funnelEventHandlers(
			jwtOptional,
			funnelH.Log,
			funnelEventRateMax,
			funnelEventGlobalRateMax,
			funnelEventRateWindow,
		)...)

		fbSvc := aifeedbackuc.NewService(fbRepo, memCache)
		fbh := NewAIFeedbackHandler(fbSvc)
		api.Post("/ai/feedback", jwt, fbh.Create)
		// History — let users (and the future "your votes" view) read back
		// their feedback. No rate limit: this is a cheap read.
		api.Get("/ai/feedback/me", jwt, fbh.List)

		// /me/memory — debug / inspect endpoint. Returns the same
		// USER_MEMORY block we inject into AI prompts plus a small
		// diagnostic block (char count, cache stats, history counts).
		// Useful for the frontend "what does the AI know about me?"
		// transparency view and for engineers verifying the prompt loop.
		memSvc := usermemoryuc.NewService(repo, profRepo, fbRepo, routineRepo, wardRepo, memCache)
		mh := NewMeMemoryHandler(memSvc)
		api.Get("/me/memory", jwt, mh.Get)

		userDataRepo := repository.NewUserDataRepository(db)
		userDataSvc := userdatauc.NewService(userDataRepo, store, memCache, premiumSvc)
		mdh := NewMeDataHandler(userDataSvc)
		api.Get("/me/export", jwt, mdh.Export)
		api.Delete("/me/data", jwt, mdh.Delete)
		// DELETE /me removes the account. Limiter runs after JWT so the bucket is per user.
		accountDeleteLimit := middleware.AccountDeleteLimiter(accountDeleteRateMax, accountDeleteRateWindow)
		api.Delete("/me", jwt, accountDeleteLimit, mdh.DeleteAccount)

		// Routine Management — daily AM/PM skincare routines, AI suggestion,
		// and history for the progress view. The skinCheck repo is reused
		// here read-only so the AI suggest call can pull the user's most
		// recent check-in as context (tags / symptoms / situation). The
		// feedback repo lets the suggest prompt adapt to past votes; the
		// routine repo is reused below for adherence stats in the memory
		// builder; the memory cache is busted after every Upsert.
		routineSvc := routineuc.NewService(cfg, routineRepo, profRepo, repo, fbRepo, wardRepo, memCache, usageSvc)
		routineSvc.AttachSuggestJobs(repository.NewRoutineSuggestJobRepository(db))
		rh := NewRoutineHandler(routineSvc, premiumSvc)
		api.Get("/routines", jwt, rh.GetCurrent)
		api.Post("/routines", jwt, rh.Put)
		api.Get("/routines/history", jwt, rh.History)
		api.Post("/routines/suggest", jwt, routineSuggestLimit, rh.Suggest)
		api.Get("/routines/suggest/status", jwt, rh.SuggestStatus)
		api.Delete("/routines/suggest", jwt, rh.CancelSuggest)

		// Web Push: subscribe lifecycle (Phase 1) + send infrastructure (Phase 2).
		pushRepo := repository.NewPushSubscriptionRepository(db)
		pushSender := pushsvc.NewPushSender(cfg, pushRepo)
		// Skin-check + streak repos power reminder filters (checked-in today / at risk).
		pushReceipts := repository.NewPushSendReceiptRepository(db)
		pushSvc := pushuc.NewService(pushRepo, pushSender, repo, streakRepo, pushReceipts)
		if questSvc != nil {
			questSvc.SetPush(pushSvc)
		}
		checkinreminderuc.AttachFromConfig(reminderSvc, cfg, db, pushSvc)
		pushH := NewPushSubscriptionHandler(pushSvc)
		api.Post("/me/push/subscribe", jwt, pushH.Subscribe)
		api.Delete("/me/push/unsubscribe", jwt, pushH.Unsubscribe)
		api.Get("/me/push/subscription", jwt, pushH.GetActive)
		api.Post("/me/push/test", jwt, pushH.SendTest)
		api.Post("/me/push/click", jwt, middleware.AILimiter(60, time.Minute), NewPushClickHandler(pushclickuc.NewService(repository.NewPushClickRepository(db))).Click)

		// User product feedback (bugs, feature ideas) — distinct from AI thumbs.
		appFeedbackRepo := repository.NewFeedbackRepository(db)
		appFeedbackSvc := feedbackuc.NewService(appFeedbackRepo)
		appFeedbackH := NewFeedbackHandler(appFeedbackSvc)
		api.Post("/feedbacks", jwt, appFeedbackH.Create)

		// Admin triage console — gated by DADIARY_ADMIN_EMAILS allow-list
		// (exposed to clients as user.is_admin on GET /me).
		// Skin-review-only operators use DADIARY_SKIN_REVIEW_EMAILS + RequireSkinReview
		// (can_skin_review on GET /me) — they do not get other /admin/* routes.
		admin := middleware.RequireAdmin(cfg, userRepo)
		skinReview := middleware.RequireSkinReview(cfg, userRepo)
		api.Get("/admin/feedbacks", jwt, admin, appFeedbackH.AdminList)
		api.Patch("/admin/feedbacks/:id", jwt, admin, appFeedbackH.AdminUpdateStatus)
		// Streak reconcile: repair drifted counters from SkinCheck history.
		// Admin-only — must never be a self-serve refill for freezes.
		api.Post("/admin/users/:userId/streak/reconcile", jwt, admin, streakH.AdminReconcile)

		// Internal plan grant/revoke for Premium testing.
		planLogRepo := repository.NewPlanChangeLogRepository(db)
		adminUserSvc := adminuseruc.NewService(db, userRepo, planLogRepo, cfg)
		adminUsersH := NewAdminUsersHandler(adminUserSvc)
		api.Get("/admin/users", jwt, admin, adminUsersH.List)
		api.Get("/admin/users/:id", jwt, admin, adminUsersH.Get)
		api.Put("/admin/users/:id/plan", jwt, admin, adminUsersH.UpdatePlan)

		adminActivityH := NewAdminActivityHandler(
			adminactivityuc.NewService(repo, routineRepo),
		)
		api.Get("/admin/activity", jwt, admin, adminActivityH.Get)

		// Payment / subscription monitoring dashboard (admin-only).
		payOrders := repository.NewPaymentOrderRepository(db)
		payOps := repository.NewPaymentOpsEventRepository(db)
		adminMetricsH := NewAdminMetricsHandler(
			adminmetricsuc.NewService(payOrders, userRepo, payOps).WithAffiliate(affiliateRepo),
		)
		api.Get("/admin/metrics/payment", jwt, admin, adminMetricsH.Payment)
		api.Get("/admin/metrics/affiliate", jwt, admin, adminMetricsH.Affiliate)
		adminFunnelH := NewAdminFunnelHandler(
			adminfunneluc.NewService(userRepo, repo, payOrders, paywallViewRepo),
		)
		api.Get("/admin/funnel-stats", jwt, admin, adminFunnelH.Get)
		// Visits, signups and tool uses by traffic source. Counts only.
		api.Get("/admin/traffic-stats", jwt, admin, NewAdminTrafficHandler(trafficSvc).Get)
		// Day 1/7/14/30 retention. Aggregates only.
		api.Get("/admin/retention-stats", jwt, admin, NewAdminRetentionHandler(
			retentionuc.NewService(repository.NewRetentionRepository(db), cfg),
		).Get)
		// Daily signup counts from users.utm_source / utm_medium / fbclid / ttclid
		// (tiktok, facebook, threads, organic subsets, other, none).
		// Same admin gate as funnel-stats. Response is counts only.
		adminStatsH := NewAdminStatsHandler(adminstatsuc.NewService(userRepo, cfg))
		api.Get("/admin/stats/registrations-by-source", jwt, admin, adminStatsH.RegistrationsBySource)
		api.Get("/admin/stats/new-user-funnel", jwt, admin, adminStatsH.NewUserFunnel)
		// Stored coach prose, counts only. SELECT. Emails ending @example.com
		// are left out. days defaults to 7.
		api.Get("/admin/coach-copy-audit", jwt, admin, NewAdminCoachCopyHandler(coachcopyaudituc.NewService(db)).Get)

		// Admin Skin Review — deep observations-only AI (bypasses Free quota;
		// no AILimiter — gated by RequireSkinReview: full admin OR skin-review list).
		if store != nil {
			adminReviewRepo := repository.NewAdminSkinReviewRepository(db)
			adminReviewSvc := adminskinreviewuc.NewService(adminReviewRepo, store, cfg)
			adminReviewH := NewAdminSkinReviewHandler(adminReviewSvc, cfg)
			adminReviewH.AttachUsers(userRepo)
			api.Post("/admin/skin-review", jwt, skinReview, adminReviewH.Create)
			api.Get("/admin/skin-reviews", jwt, skinReview, adminReviewH.List)
			api.Get("/admin/skin-review/:id", jwt, skinReview, adminReviewH.Get)
			// Register longer paths before /:id patch so Fiber matches correctly.
			api.Post("/admin/skin-review/:id/reanalyze", jwt, skinReview, adminReviewH.Reanalyze)
			api.Post("/admin/skin-review/:id/suggest-answer", jwt, skinReview, adminReviewH.SuggestAnswer)
			api.Patch("/admin/skin-review/:id/publish", jwt, skinReview, adminReviewH.Publish)
			api.Patch("/admin/skin-review/:id/unpublish", jwt, skinReview, adminReviewH.Unpublish)
			api.Patch("/admin/skin-review/:id", jwt, skinReview, adminReviewH.Patch)
			// Public share page (Facebook) — no auth; observations + blurred images only.
			// List route before :slug so Fiber does not treat "skin-reviews" as a slug.
			api.Get("/public/skin-reviews", adminReviewH.ListPublicSitemap)
			api.Get("/public/skin-review/:slug", adminReviewH.GetPublic)
		}

		// Public Beta waitlist — landing page email capture (no auth required).
		betaSignupRepo := repository.NewBetaSignupRepository(db)
		betaSignupSvc := betasignupuc.NewService(betaSignupRepo)
		betaSignupH := NewBetaSignupHandler(betaSignupSvc)
		api.Post("/beta-signups", betaSignupH.Create)

		// Subscription lifecycle (trial / cancel / renew / grace).
		subsRepo := repository.NewSubscriptionRepository(db)
		trialDays, graceDays := 7, 3
		if cfg != nil {
			trialDays = cfg.Subscription.TrialDays
			graceDays = cfg.Subscription.GraceDays
		}
		subSvc := subscriptionuc.NewService(db, userRepo, subsRepo, planLogRepo, trialDays, graceDays)
		subSvc.AttachPaymentOrders(payOrders)
		authH.AttachSubscription(subSvc)
		subH := NewSubscriptionHandler(subSvc)
		api.Post("/subscription/cancel", jwt, subH.Cancel)
		api.Post("/admin/billing/reconcile", jwt, admin, NewAdminBillingHandler(subSvc).Reconcile)
		api.Post("/admin/check-in-reminders/refresh", jwt, admin, reminderH.AdminRefresh)

		// SePay Payment Gateway — checkout (JWT) + IPN webhook (public).
		// Configure IPN URL in SePay dashboard → POST /api/v1/payment/sepay/webhook
		// ORDER_PAID → SubscriptionService.ApplyRenewalTx (same DB transaction).
		paySvc := paymentuc.NewService(db, cfg, payOrders, userRepo, planLogRepo)
		paySvc.AttachSubscription(subSvc)
		var opsAlerter alert.Alerter
		var alertRec *alert.Recorder
		if cfg != nil {
			fanout := alert.New(alert.Config{
				Enabled:          cfg.Alert.Enabled,
				WebhookURL:       cfg.Alert.WebhookURL,
				TelegramBotToken: cfg.Alert.TelegramBotToken,
				TelegramChatID:   cfg.Alert.TelegramChatID,
			})
			// When E2E helpers are on, tee alerts into an in-memory Recorder so
			// Playwright can assert payment_success without real Telegram.
			if cfg.E2EHelpersEnabled() {
				alertRec = alert.NewRecorder(fanout)
				opsAlerter = alertRec
			} else {
				opsAlerter = fanout
			}
			paySvc.AttachAlerter(opsAlerter)
			paySvc.AttachMonitor(paymentuc.NewMonitor(opsAlerter, payOps))
		}
		payH := NewPaymentSePayHandler(paySvc)
		api.Post("/payment/sepay/checkout", jwt, payH.CreateCheckout)
		api.Post("/payment/sepay/webhook", payH.Webhook)
		api.Post("/admin/payments/expire-pending", jwt, admin, NewAdminPaymentsHandler(paySvc).ExpirePending)
		// Replay photo check-ins and onboarding starters saved during the
		// credit-balance outage. Same DADIARY_ADMIN_EMAILS gate as other /admin routes.
		// Dry-run unless the JSON body sets apply=true.
		api.Post("/admin/ai/replay-outage", jwt, admin, NewAdminAIRecoveryHandler(
			airecovery.NewService(repo, profRepo, analyzer, profSvc),
		).Replay)
		apologyOrigin := "https://dadiary.vn"
		var apologyAdmins []string
		apologyKey, apologyFrom := "", ""
		if cfg != nil {
			apologyOrigin = cfg.PublicWebOrigin()
			apologyAdmins = cfg.AdminEmails
			apologyKey = cfg.Email.ResendAPIKey
			apologyFrom = cfg.Email.From
		}
		api.Post("/admin/ai/outage-apology", jwt, admin, NewAdminOutageApologyHandler(
			outageapology.NewService(
				repo,
				repository.NewEmailSendReceiptRepository(db),
				email.NewResendClient(apologyKey, apologyFrom),
				apologyOrigin,
				apologyAdmins,
			),
		).Send)

		// Playwright smoke helpers — only when DADIARY_E2E_SECRET is set.
		NewE2EHandler(cfg, db, userRepo).
			AttachAlertRecorder(alertRec).
			AttachOpsRepo(payOps).
			Register(api)
	}
}
