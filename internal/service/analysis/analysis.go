// Package analysis runs the skin-check AI pipeline and persists SkinAnalysis rows.
// skincheck.Service enqueues Process in the background; clients poll GET /skin-checks/:id for results.
// It loads SkinProfile (when repo is wired) so Claude/GPT personalize feedback with long-term skin type, undertone, and onboarding goals.
// Preferred path: GPT vision (observations only) → text coach JSON.
// Text-coach order is AI_PRIMARY_PROVIDER (default GPT-4o, Claude fallback).
package analysis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/service/ai"
	"github.com/dadiary/backend/internal/storage"
	"github.com/dadiary/backend/pkg/usermsg"
	"github.com/google/uuid"
)

const (
	// ProcessBudget caps one skin-check AI job. It is shorter than
	// repository.AnalysisClaimStaleAge so the lease cannot expire while this
	// process is still allowed to write.
	ProcessBudget = 4 * time.Minute
	// analysisJobTimeout is the background enqueue cap. It matches ProcessBudget.
	analysisJobTimeout = ProcessBudget
	// analysisHTTPTimeout caps each outbound LLM HTTP call so one slow provider cannot block for many minutes.
	analysisHTTPTimeout = 2 * time.Minute
	// staleAnalysisAge marks pending/processing rows as failed when polled after the job should have finished.
	staleAnalysisAge   = analysisJobTimeout + 30*time.Second
	staleFailedMessage = "Phân tích hơi lâu nên dừng lại. Bạn gửi lại giúp mình nhé."
)

// ErrAnalysisBusy means another process already owns this analysis run.
// Callers must not start a second model call.
var ErrAnalysisBusy = errors.New("analysis already claimed")

// blockAfterClaim is a test hook that runs only after this process won the
// claim, so a second Process can observe the lost race. Nil in production.
var blockAfterClaim func()

// pipelineStats is a process-local rolling aggregate of skin-check wall times.
// It exists so the logs alone reveal the latency trend (avg + sample count)
// without wiring an external metrics backend. It resets on restart and is only
// meant for coarse trend-watching, not precise SLO measurement.
var pipelineStats struct {
	mu    sync.Mutex
	count int64
	sumMs int64
}

// recordPipelineDuration folds one job's total wall time into the rolling
// aggregate and returns the running sample count and average (ms).
func recordPipelineDuration(totalMs int64) (count, avgMs int64) {
	pipelineStats.mu.Lock()
	defer pipelineStats.mu.Unlock()
	pipelineStats.count++
	pipelineStats.sumMs += totalMs
	return pipelineStats.count, pipelineStats.sumMs / pipelineStats.count
}

// Service runs the skin-check AI pipeline (optionally enriched with SkinProfile for personalization).
//
// `feedback` and `routines` are optional — when present, the pipeline injects
// the user's long-term memory (profile, prior check-ins with AI feedback,
// thumbs-up/down votes, routine adherence) into the prompt so the coach can
// adapt tone, avoid repeating angles the user marked 👎, and calibrate
// suggestion difficulty against actual adherence.
//
// `cache` is the shared in-process memory cache. When non-nil it is busted
// after every new SkinAnalysis completes so the next AI call (or /me/memory
// fetch) sees the freshly-analysed check immediately instead of waiting out
// the TTL.
type Service struct {
	httpClient *http.Client
	cfg        *config.Config
	checks     *repository.GormSkinCheckRepository
	profiles   *repository.GormSkinProfileRepository
	feedback   *repository.GormAIFeedbackRepository
	routines   *repository.GormRoutineEntryRepository
	wardrobe   *repository.GormSkincareProductRepository
	cache      *ai.MemoryCache
	store      storage.Storage
}

// New constructs the analysis worker. profiles, feedback, routines, and
// cache may each be nil (the coach degrades gracefully — uses check-in only,
// and no caching when cache is nil).
func New(
	cfg *config.Config,
	checks *repository.GormSkinCheckRepository,
	profiles *repository.GormSkinProfileRepository,
	feedback *repository.GormAIFeedbackRepository,
	routines *repository.GormRoutineEntryRepository,
	wardrobe *repository.GormSkincareProductRepository,
	cache *ai.MemoryCache,
	store storage.Storage,
) *Service {
	return &Service{
		cfg:      cfg,
		checks:   checks,
		profiles: profiles,
		feedback: feedback,
		routines: routines,
		wardrobe: wardrobe,
		cache:    cache,
		store:    store,
		httpClient: &http.Client{
			Timeout: analysisHTTPTimeout,
		},
	}
}

// EnqueueAnalysis starts a background job.
func (s *Service) EnqueueAnalysis(skinCheckID uuid.UUID) {
	s.EnqueueAnalysisWithDevice(skinCheckID, "")
}

// EnqueueAnalysisWithDevice starts a background job and keeps the coarse device
// class for the measurement log. deviceType is not stored.
func (s *Service) EnqueueAnalysisWithDevice(skinCheckID uuid.UUID, deviceType string) {
	if s == nil || skinCheckID == uuid.Nil {
		return
	}
	go func(id uuid.UUID, device string) {
		ctx, cancel := context.WithTimeout(context.Background(), analysisJobTimeout)
		defer cancel()
		if err := s.Process(ctx, id, device); err != nil && !errors.Is(err, ErrAnalysisBusy) {
			slog.Warn("skin-check: background analysis failed", "check_id", id, "err", err)
		}
	}(skinCheckID, deviceType)
}

// ExpireStaleAnalysis marks long-running pending/processing rows as failed so clients stop polling forever.
// Returns true when the row was updated.
func ExpireStaleAnalysis(ctx context.Context, checks *repository.GormSkinCheckRepository, a *domain.SkinAnalysis) bool {
	if checks == nil || a == nil {
		return false
	}
	if a.Status != domain.AnalysisStatusPending && a.Status != domain.AnalysisStatusProcessing {
		return false
	}
	ref := a.UpdatedAt
	if ref.IsZero() {
		ref = a.CreatedAt
	}
	if time.Since(ref) < staleAnalysisAge {
		return false
	}
	// Conditional update only. SaveAnalysis would rewrite the claim token and
	// outage_affected if a replay re-claimed the row after this poll.
	saved, err := checks.FailStaleAnalysisIfUnchanged(ctx, a, staleFailedMessage)
	if err != nil || !saved {
		return false
	}
	a.Status = domain.AnalysisStatusFailed
	a.ErrorMessage = staleFailedMessage
	return true
}

// Process loads images, runs the AI coach pipeline, and saves structured fields to SkinAnalysis.
// deviceType is the coarse client class captured on the request. Empty falls back
// to android-app when the stored client kind is android, otherwise unknown.
func (s *Service) Process(ctx context.Context, skinCheckID uuid.UUID, deviceType string) error {
	jobStart := time.Now()
	if s == nil || s.checks == nil || s.cfg == nil {
		return fmt.Errorf("analysis: not configured")
	}
	o, err := s.checks.GetByID(ctx, skinCheckID)
	if err != nil {
		return err
	}
	if o == nil {
		return fmt.Errorf("skin check or analysis not found")
	}
	if o.Analysis == nil {
		if err := s.checks.EnsurePendingAnalysis(ctx, skinCheckID); err != nil {
			return err
		}
	}
	// One conditional UPDATE. CLI replay, reanalyze, and the create job all
	// come through here; the loser gets ErrAnalysisBusy and does not call the model.
	token, won, err := s.checks.ClaimAnalysisRun(ctx, skinCheckID, time.Now().UTC())
	if err != nil {
		return err
	}
	if !won {
		return ErrAnalysisBusy
	}
	if blockAfterClaim != nil {
		blockAfterClaim()
	}
	// Stop before AnalysisClaimStaleAge so a newer worker can reclaim only
	// after this process has stopped writing. The parent context can be shorter.
	ctx, cancel := context.WithTimeout(ctx, ProcessBudget)
	defer cancel()

	urls, urlErr := dto.DecodeStringSlice(o.ImageURLs)
	skipPhoto := urlErr != nil || len(urls) == 0
	// visionMs + coachMs is the AI time logged after the job. Declared here so
	// early photo failures can emit the same measurement line with a zero latency.
	// Reason fields stay at their zero values until visionReady, so a failure
	// before the vision pass logs photo_evidence=unknown rather than skip.
	var visionMs, coachMs int64
	var visionRaw, visionStatus string
	var resultLabels map[string]any
	visionReady := false
	emitAIResult := func(outcome, confidence string, fallback bool) {
		if skipPhoto {
			return
		}
		entry := aiResultLog{
			CheckID:       skinCheckID,
			Confidence:    confidence,
			DeviceType:    deviceTypeForLog(deviceType, o.ClientKind),
			PhotoPresent:  true,
			AILatencyMs:   visionMs + coachMs,
			Outcome:       outcome,
			Fallback:      fallback,
			PromptVersion: ai.CoachDailyPromptVersion,
			PromptFamily:  promptFamilyForLog(o.ClientKind),
		}
		if visionReady {
			applyLowConfidenceLogFields(&entry, visionStatus, visionRaw, resultLabels)
		}
		logSkinCheckAIResult(entry)
	}
	// Photo check-ins need OpenAI for the vision pass; tag/notes-only skip-mode
	// goes straight to the text coach (Anthropic / OpenAI text).
	if !skipPhoto && strings.TrimSpace(s.cfg.OpenAI.APIKey) == "" {
		emitAIResult("failed", "", false)
		miss := fmt.Errorf("OpenAI API key missing (required for photo analysis vision pass)")
		ai.NoteAnalysisFailure(miss)
		return s.failWithMessage(ctx, skinCheckID, token, miss.Error())
	}

	var prof *domain.SkinProfile
	if s.profiles != nil {
		p, perr := s.profiles.GetByUserID(ctx, o.UserID)
		if perr == nil {
			prof = p
		}
	}

	var (
		memory   string
		memDebug ai.MemoryDebug
		memMs    int64
	)
	// vision + memory are independent, so run them concurrently: wall time is
	// max(vision, memory) instead of their sum. Each leg is timed separately so
	// the logs below show which one dominates.
	parallelStart := time.Now()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		start := time.Now()
		memory, memDebug = ai.BuildUserMemoryWithDebug(
			ctx,
			o.UserID,
			ai.UserMemoryDeps{
				Profiles: s.profiles,
				Checks:   s.checks,
				Feedback: s.feedback,
				Routines: s.routines,
				Wardrobe: s.wardrobe,
			},
			ai.UserMemoryOptions{ExcludeCheckID: o.ID},
		)
		memMs = time.Since(start).Milliseconds()
	}()
	go func() {
		defer wg.Done()
		start := time.Now()
		if skipPhoto {
			// Privacy / skip-face path — coach uses tags + notes + memory only.
			visionRaw, visionStatus = "", "skipped_no_photo"
		} else {
			visionRaw, visionStatus = ai.RunVisionObservationPassForCheck(
				ctx, s.cfg, s.httpClient, s.store, urls, ai.BuildCheckInVisionHint(o),
			)
		}
		visionMs = time.Since(start).Milliseconds()
	}()
	wg.Wait()
	visionReady = true
	parallelMs := time.Since(parallelStart).Milliseconds()
	ai.LogMemoryInjection("skin-check", o.UserID, o.ID, memDebug)

	facts := ai.DeriveCheckInCoachFacts(o)
	if s.checks != nil {
		if n, countErr := s.checks.CountForUser(ctx, o.UserID); countErr == nil {
			facts.CountKnown = true
			facts.TotalIncludesToday = n
		} else {
			slog.Warn("skin-check: check-in count unavailable", "check_id", o.ID, "err", countErr)
		}
		if rows, histErr := s.checks.ListRecentWithAnalysis(ctx, o.UserID, o.ID, 6); histErr == nil {
			facts.History = ai.HistoryFactsFromChecks(rows)
		} else {
			slog.Warn("skin-check: check-in history unavailable", "check_id", o.ID, "err", histErr)
		}
	}
	coachStart := time.Now()
	parsed, ver, err := ai.RunSkinCheckCoachAfterVision(
		ctx, s.cfg, s.httpClient, o, prof, memory, visionRaw, visionStatus, facts,
	)
	coachMs = time.Since(coachStart).Milliseconds()
	totalMs := time.Since(jobStart).Milliseconds()
	// Fold this job into the process-local rolling average so the trend is visible
	// in logs (e.g. to confirm the <80s target holds across many check-ins).
	sampleCount, avgTotalMs := recordPipelineDuration(totalMs)
	slog.Info("skin-check: pipeline timings",
		"check_id", skinCheckID,
		"vision_ms", visionMs,
		"memory_ms", memMs,
		"vision_memory_parallel_ms", parallelMs,
		"coach_ms", coachMs,
		"vision_status", visionStatus,
		"client_kind", domain.NormalizeRefreshClient(o.ClientKind),
		"total_ms", totalMs,
		"avg_total_ms", avgTotalMs,
		"sample_count", sampleCount,
	)
	if err != nil {
		ai.NoteAnalysisFailure(err)
		emitAIResult("failed", "", analysisUsedFallback("", visionStatus))
		return s.failWithMessage(ctx, skinCheckID, token, err.Error())
	}

	a2, err := s.checks.GetByID(ctx, skinCheckID)
	if err != nil || a2 == nil || a2.Analysis == nil {
		emitAIResult("failed", "", analysisUsedFallback("", visionStatus))
		return s.failWithMessage(ctx, skinCheckID, token, "could not reload analysis after coach run")
	}
	up := a2.Analysis

	labels := parsed.SkinScores
	if labels == nil {
		labels = map[string]any{}
	}
	labels["overall"] = parsed.Score
	labels["concern_alignment"] = parsed.ConcernAlignment
	if strings.TrimSpace(parsed.SituationAnalysis) != "" {
		labels["situation_analysis"] = strings.TrimSpace(parsed.SituationAnalysis)
	}
	// In-app care checklist (NOT for public Admin Skin Review share).
	if care := ai.NormalizeCareSuggestions(parsed); len(care) > 0 {
		labels["care_suggestions"] = care
	}
	if len(parsed.ProductGuidance) > 0 {
		labels["product_guidance"] = parsed.ProductGuidance
	}
	if phase := strings.TrimSpace(parsed.CarePhase); phase != "" {
		labels["care_phase"] = phase
	}
	ev := ai.ClassifyCheckInPhotoEvidence(visionStatus, visionRaw)
	ai.ApplyPhotoEvidenceToScores(labels, ev)
	locale := ai.CheckLocale(o)
	ai.ApplyCheckInDetail(labels, parsed, visionRaw, o.PhotoContext, ev, o.ClientKind, locale)
	if known, ok := labels["cheek_side_known"].(bool); ok && !known {
		ai.SoftenStoredCheckInCopy(labels, locale)
	}
	// Zone keys are the user's own left/right cheeks (vision + coach convention).
	labels["cheek_coords"] = "user"
	if n, ok := labels["photo_limited_note"].(string); ok {
		// Technical tokens come off for every client. Pronouns stay unless this
		// check is the Android voice, which still uses its own filter.
		cleaned := strings.TrimSpace(ai.SanitizePublicCopy(n))
		if ai.IsAndroidCoachVoice(o.ClientKind) {
			cleaned = strings.TrimSpace(ai.SanitizeAndroidVoiceText(cleaned))
		}
		if cleaned == "" {
			delete(labels, "photo_limited_note")
		} else {
			labels["photo_limited_note"] = cleaned
		}
	}
	resultLabels = labels
	ss, _ := json.Marshal(labels)

	str, _ := json.Marshal(parsed.Strengths)
	imp, _ := json.Marshal(parsed.Improvements)
	rh, _ := json.Marshal(parsed.RoutineHints)
	ps, _ := json.Marshal(parsed.ProductSuggestions)
	av, _ := json.Marshal(parsed.AvoidOrPatch)

	disclaimer := strings.TrimSpace(parsed.MedicalDisclaimer)
	if disclaimer == "" {
		disclaimer = ai.DefaultMedicalDisclaimerVI
	}
	reminders := parsed.SafetyReminders
	if reminders == nil {
		reminders = []string{}
	}
	safetyObj := map[string]any{
		"reminders":  reminders,
		"disclaimer": disclaimer,
	}
	sf, _ := json.Marshal(safetyObj)

	up.Status = domain.AnalysisStatusCompleted
	up.ModelVersion = ver
	up.PromptVersion = ai.CoachDailyPromptVersion
	up.SkinScores = ss
	up.Strengths = str
	up.Improvements = imp
	up.RoutineHints = rh
	up.ProductSuggestions = ps
	up.AvoidOrPatch = av
	up.SafetyFlags = sf
	up.SummaryNotes = strings.TrimSpace(parsed.SummaryNotes)

	modern := time.Now().UTC()
	up.AnalyzedAt = &modern
	up.ErrorMessage = ""

	// The job ctx may be nearly exhausted. The write itself is a short conditional
	// UPDATE keyed by the claim token, so a worker whose lease was taken cannot
	// overwrite the newer result.
	saveCtx, saveCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer saveCancel()
	saved, err := s.checks.FinishAnalysisIfClaim(saveCtx, up, token)
	if err != nil {
		slog.Warn("skin-check: save completed analysis failed",
			"check_id", skinCheckID,
			"model_version_len", len(up.ModelVersion),
			"err", err,
		)
		emitAIResult("failed", confidenceFromLabels(labels), analysisUsedFallback(ver, visionStatus))
		return s.failWithMessage(ctx, skinCheckID, token, "could not save completed analysis")
	}
	if !saved {
		return ErrAnalysisBusy
	}
	// Fresh analysis row → next AI call (Routine Suggest, Daily Feedback,
	// or /me/memory) should see it. Busting now keeps the cache honest
	// without waiting for the TTL.
	if s.cache != nil {
		s.cache.Bust(o.UserID)
	}
	ai.NoteAnalysisSuccess()
	emitAIResult("completed", confidenceFromLabels(labels), analysisUsedFallback(ver, visionStatus))
	return nil
}

func (s *Service) failWithMessage(_ context.Context, skinCheckID uuid.UUID, token, msg string) error {
	saveCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	saved, err := s.checks.FailAnalysisIfClaim(saveCtx, skinCheckID, token, storedAnalysisError(msg))
	if err != nil {
		return fmt.Errorf("%s (save failed: %v)", msg, err)
	}
	if !saved {
		return ErrAnalysisBusy
	}
	return fmt.Errorf("%s", msg)
}

// storedAnalysisError is the user-facing skin_analyses.error_message.
// Credit/quota failures, and any provider failure while the pipeline is down,
// use the deferred maintenance line so clients can show analysis_pending
// instead of a blank coach. Other errors stay on the usual plain-language map.
func storedAnalysisError(msg string) string {
	if ai.IsCreditOrQuotaText(msg) || (ai.AnalysisDown() && ai.IsProviderFailure(fmt.Errorf("%s", msg))) {
		return domain.DeferredAnalysisMessage
	}
	return usermsg.Plain(msg)
}

// AnnotatePending sets analysis_pending on a check-in response.
func AnnotatePending(res *dto.CreateSkinCheckResponse, check *domain.SkinCheck) {
	if res == nil || check == nil {
		return
	}
	dto.MarkAnalysisPending(res, check, check.Analysis, ai.AnalysisDown())
}
