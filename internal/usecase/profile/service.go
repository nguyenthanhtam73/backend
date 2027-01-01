// Package profile implements skin profile & onboarding completion use cases.
package profile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/service/ai"
	premiumuc "github.com/dadiary/backend/internal/usecase/premium"
	"github.com/google/uuid"
)

var (
	ErrInvalidInput       = errors.New("invalid profile payload")
	ErrUnavailable        = errors.New("profile service unavailable")
	ErrOnboardingNotFound = errors.New("onboarding profile not found")
	// ErrStarterPresent means the profile already has an AI starter routine
	// or the user locked their own steps. Replay treats it as a skip.
	ErrStarterPresent = errors.New("starter routine already present")
	// ErrStarterBusy means another process holds the starter-generation lease.
	ErrStarterBusy = errors.New("starter generation already claimed")
)

// Service coordinates SkinProfile persistence and onboarding + starter routine.
//
// The `checks`, `feedback`, `routines`, and `cache` fields are optional and
// only used when the user is RE-onboarding (i.e. already has history on
// file). Wired this way so a fresh-install API node can still serve
// CompleteOnboarding even when those repos aren't constructed.
type Service struct {
	cfg         *config.Config
	prof        *repository.GormSkinProfileRepository
	checks      *repository.GormSkinCheckRepository
	feedback    *repository.GormAIFeedbackRepository
	routines    *repository.GormRoutineEntryRepository
	wardrobe    *repository.GormSkincareProductRepository
	users       *repository.GormUserRepository
	cache       *ai.MemoryCache
	previewJobs PreviewJobStore // guest preview jobs (DB); required for preview-complete
	premium     *premiumuc.Service
	// starterGen overrides ai.GenerateStarterRoutine in tests.
	starterGen func(ctx context.Context, onboardingJSON []byte, locale, userMemory string) (ai.StarterRoutine, error)
}

// NewService wires dependencies. Pass nil for any of the optional history
// repos / cache — the starter routine will fall back to first-time mode.
func NewService(
	cfg *config.Config,
	prof *repository.GormSkinProfileRepository,
	checks *repository.GormSkinCheckRepository,
	feedback *repository.GormAIFeedbackRepository,
	routines *repository.GormRoutineEntryRepository,
	wardrobe *repository.GormSkincareProductRepository,
	cache *ai.MemoryCache,
) *Service {
	return &Service{
		cfg:      cfg,
		prof:     prof,
		checks:   checks,
		feedback: feedback,
		routines: routines,
		wardrobe: wardrobe,
		cache:    cache,
	}
}

// AttachPreviewJobs wires Postgres-backed guest preview job storage.
func (s *Service) AttachPreviewJobs(jobs PreviewJobStore) {
	if s != nil {
		s.previewJobs = jobs
	}
}

// AttachUsers wires user updates (onboarding_skipped flag).
func (s *Service) AttachUsers(users *repository.GormUserRepository) {
	if s != nil {
		s.users = users
	}
}

// AttachPremium wires FeatureNoAds checks so commerce can be stripped before persist.
func (s *Service) AttachPremium(premium *premiumuc.Service) {
	if s != nil {
		s.premium = premium
	}
}

func (s *Service) userHasNoAds(ctx context.Context, userID uuid.UUID) bool {
	if s == nil || s.premium == nil || userID == uuid.Nil {
		return false
	}
	ok, _, err := s.premium.CanUseFeature(ctx, userID, domain.FeatureNoAds)
	return err == nil && ok
}

func stripStarterCommerce(starter *ai.StarterRoutine, locale string) {
	if starter == nil {
		return
	}
	starter.ProductSuggestions = nil
	starter.ProductGuidance = ai.StripAffiliateFromProductGuidance(starter.ProductGuidance, locale)
}

func stripSkinAnalysisCommerce(a *dto.OnboardingSkinAnalyzeResponse, locale string) {
	if a == nil {
		return
	}
	a.ProductSuggestions = nil
	a.ProductGuidance = ai.StripAffiliateFromProductGuidance(a.ProductGuidance, locale)
}

// skinAnalysisForOnboardingSnapshot normalizes skin_analysis before JSON persist (issues must marshal as []).
func skinAnalysisForOnboardingSnapshot(a *dto.OnboardingSkinAnalyzeResponse) dto.OnboardingSkinAnalyzeResponse {
	if a == nil {
		return dto.OnboardingSkinAnalyzeResponse{}
	}
	sa := *a
	ai.EnsureOnboardingSkinAnalyzeSlices(&sa)
	return sa
}

// GetSkin returns the user's skin profile or a minimal empty projection.
func (s *Service) GetSkin(ctx context.Context, userID uuid.UUID) (dto.SkinProfileResponse, error) {
	var zero dto.SkinProfileResponse
	if s == nil || s.prof == nil {
		return zero, fmt.Errorf("%w", ErrUnavailable)
	}
	p, err := s.prof.GetByUserID(ctx, userID)
	if err != nil {
		return zero, err
	}
	if p == nil {
		return dto.SkinProfileResponse{
			UserID:     userID.String(),
			SkillLevel: string(domain.SkillLevelUnspecified),
			Version:    1,
		}, nil
	}
	res := dto.SkinProfileFromDomain(p)
	return res, nil
}

// EnrichStarterAffiliateSnapshot injects catalog picks into starter_routine when missing.
// Callers with FeatureNoAds must skip this and strip commerce instead.
func (s *Service) EnrichStarterAffiliateSnapshot(ctx context.Context, userID uuid.UUID, snap json.RawMessage) json.RawMessage {
	return s.enrichStarterAffiliateSnapshot(ctx, userID, snap)
}

// PutSkin applies a partial manual update (does not call AI).
func (s *Service) PutSkin(ctx context.Context, userID uuid.UUID, req dto.PutSkinProfileRequest) (dto.SkinProfileResponse, error) {
	var zero dto.SkinProfileResponse
	if s == nil || s.prof == nil {
		return zero, fmt.Errorf("%w", ErrUnavailable)
	}
	existing, err := s.prof.GetByUserID(ctx, userID)
	if err != nil {
		return zero, err
	}
	p := existing
	if p == nil {
		p = &domain.SkinProfile{UserID: userID, SkillLevel: domain.SkillLevelUnspecified}
	}
	if req.SkinType != nil {
		p.SkinType = strings.TrimSpace(*req.SkinType)
	}
	if req.SkillLevel != nil {
		p.SkillLevel = parseSkillLevel(*req.SkillLevel)
	}
	if req.Notes != nil {
		p.Notes = strings.TrimSpace(*req.Notes)
	}
	if req.HomeCountryCode != nil {
		p.HomeCountryCode = strings.ToUpper(strings.TrimSpace(*req.HomeCountryCode))
		if len(p.HomeCountryCode) > 2 {
			p.HomeCountryCode = p.HomeCountryCode[:2]
		}
	}
	if req.ClimateZone != nil {
		p.ClimateZone = strings.TrimSpace(*req.ClimateZone)
	}
	if len(req.Concerns) > 0 {
		b, err := json.Marshal(req.Concerns)
		if err != nil {
			return zero, err
		}
		p.Concerns = b
	}
	if len(req.OnboardingSnapshot) > 0 {
		p.OnboardingSnapshot = append(json.RawMessage(nil), req.OnboardingSnapshot...)
	}
	if err := s.prof.UpsertForUser(ctx, p); err != nil {
		return zero, err
	}
	// Profile is a primary input to BuildUserMemoryContext — bust so the
	// next AI call sees the new tags / skill level immediately instead of
	// waiting out the TTL.
	s.cache.Bust(userID)
	reloaded, err := s.prof.GetByUserID(ctx, userID)
	if err != nil || reloaded == nil {
		return zero, fmt.Errorf("%w: reload profile", ErrUnavailable)
	}
	return dto.SkinProfileFromDomain(reloaded), nil
}

// CompleteOnboarding validates onboarding answers, persists SkinProfile, calls AI for starter routine.
// photoRels are relative upload paths (e.g. userID/onboarding/file.jpg); empty when photos were skipped.
func (s *Service) CompleteOnboarding(ctx context.Context, userID uuid.UUID, req dto.OnboardingCompleteRequest, photoRels []string) (dto.OnboardingCompleteResponse, error) {
	var zero dto.OnboardingCompleteResponse
	if s == nil || s.prof == nil {
		return zero, fmt.Errorf("%w", ErrUnavailable)
	}
	if userID == uuid.Nil {
		return zero, fmt.Errorf("%w: user id required", ErrInvalidInput)
	}
	if strings.TrimSpace(req.SkinType) == "" || strings.TrimSpace(req.Goal) == "" || strings.TrimSpace(req.SkillLevel) == "" {
		return zero, fmt.Errorf("%w: skin_type, goal, and skill_level are required", ErrInvalidInput)
	}
	if strings.TrimSpace(req.Undertone) == "" {
		return zero, fmt.Errorf("%w: undertone is required", ErrInvalidInput)
	}
	budget := strings.TrimSpace(req.Budget)
	if budget == "" {
		budget = "mid"
	}
	contexts := req.Contexts
	if contexts == nil {
		contexts = []string{}
	}

	snap := map[string]any{
		"undertone":       req.Undertone,
		"contexts":        contexts,
		"budget":          budget,
		"goal":            req.Goal,
		"skin_type":       strings.TrimSpace(req.SkinType),
		"skill_level":     strings.TrimSpace(req.SkillLevel),
		"body_concerns":   req.BodyConcerns,
		"current_routine": strings.TrimSpace(req.CurrentRoutine),
		"completed_via":   "onboarding_v1",
		"locale":          onboardingLocale(req.Locale),
		"photos_skipped":  req.PhotosSkipped,
	}
	if req.SkinAnalysis != nil {
		snap["skin_analysis"] = skinAnalysisForOnboardingSnapshot(req.SkinAnalysis)
	}
	snapJSON, err := json.Marshal(snap)
	if err != nil {
		return zero, err
	}

	loc := onboardingLocale(req.Locale)

	// Respond instantly: persist a quick local scaffold now and let the LLM
	// generate the personalized routine in the background. The client shows
	// the scaffold immediately and polls GET /profile/skin until the AI
	// routine replaces it (starter_routine_pending flips to false).
	//
	// When the client sends edited morning/evening steps, prefer those and
	// skip the background AI overwrite so /routine + review stay in sync.
	starter := quickStarterFromOnboarding(req, loc)
	userEditedStarter := applyClientStarterSteps(&starter, req)
	// Keep product affiliate intros for Premium (same as Free) — do not strip at persist.
	snap["starter_routine"] = starter
	if userEditedStarter {
		snap["starter_routine_pending"] = false
		snap["starter_user_edited"] = true
	} else {
		snap["starter_routine_pending"] = true
	}

	var photoJSON json.RawMessage
	if len(photoRels) > 0 {
		b, err := json.Marshal(photoRels)
		if err != nil {
			return zero, err
		}
		photoJSON = b
		snap["photo_urls"] = dto.BuildPublicUploadURLs(photoJSON)
	}

	fullSnap, err := json.Marshal(snap)
	if err != nil {
		return zero, err
	}

	concernTags := []string{req.Goal, req.SkinType}
	concernTags = append(concernTags, req.BodyConcerns...)
	concernsJSON, _ := json.Marshal(concernTags)

	prof := &domain.SkinProfile{
		UserID:             userID,
		SkinType:           strings.TrimSpace(req.SkinType),
		SkillLevel:         parseSkillLevel(req.SkillLevel),
		Concerns:           concernsJSON,
		OnboardingSnapshot: fullSnap,
		PhotoURLs:          photoJSON,
	}
	if code := strings.TrimSpace(req.HomeCountryCode); code != "" {
		c := strings.ToUpper(code)
		if len(c) > 2 {
			c = c[:2]
		}
		prof.HomeCountryCode = c
	}
	if err := s.prof.UpsertForUser(ctx, prof); err != nil {
		return zero, err
	}
	// Completing onboarding supersedes a prior “enter app” skip.
	if s.users != nil {
		if err := s.users.SetOnboardingSkipped(ctx, userID, false); err != nil {
			slog.Warn("onboarding: clear onboarding_skipped failed",
				"user_id", userID,
				"err", err,
			)
		}
	}
	// Onboarding completion materially changes the SkinProfile (and may
	// rewrite the starter routine inside the onboarding snapshot). Bust
	// the cache so the very next AI call after onboarding sees the new
	// profile instead of the pre-onboarding zero state.
	s.cache.Bust(userID)

	// Profile is persisted — safe to kick off the background AI refresh now
	// without racing the initial upsert. Memory is built inside the goroutine
	// so the HTTP response is not blocked on multiple DB reads.
	// Skip when the user already locked in edited AM/PM steps.
	if !userEditedStarter {
		s.enqueueStarterRoutineRefresh(userID, snapJSON, loc)
	}

	out := dto.OnboardingCompleteResponse{
		Profile:               dto.SkinProfileFromDomain(prof),
		StarterRoutine:        starterRoutineResponseFromAI(starter),
		StarterRoutinePending: !userEditedStarter,
	}
	return out, nil
}

// AttachOnboardingPhotos stores face photos on an already-completed profile
// (used by guest claim: JSON complete first, photos uploaded in background).
func (s *Service) AttachOnboardingPhotos(ctx context.Context, userID uuid.UUID, photoRels []string) (dto.SkinProfileResponse, error) {
	var zero dto.SkinProfileResponse
	if s == nil || s.prof == nil {
		return zero, fmt.Errorf("%w", ErrUnavailable)
	}
	if userID == uuid.Nil {
		return zero, fmt.Errorf("%w: user id required", ErrInvalidInput)
	}
	if len(photoRels) == 0 {
		return zero, fmt.Errorf("%w: photos required", ErrInvalidInput)
	}

	p, err := s.prof.GetByUserID(ctx, userID)
	if err != nil {
		return zero, err
	}
	if p == nil || !hasOnboardingData(p) {
		return zero, fmt.Errorf("%w", ErrOnboardingNotFound)
	}

	photoJSON, err := json.Marshal(photoRels)
	if err != nil {
		return zero, err
	}
	p.PhotoURLs = photoJSON

	var snap map[string]any
	if len(p.OnboardingSnapshot) > 0 {
		if err := json.Unmarshal(p.OnboardingSnapshot, &snap); err != nil {
			return zero, err
		}
	}
	if snap == nil {
		snap = map[string]any{}
	}
	snap["photos_skipped"] = false
	snap["photo_urls"] = dto.BuildPublicUploadURLs(photoJSON)
	fullSnap, err := json.Marshal(snap)
	if err != nil {
		return zero, err
	}
	p.OnboardingSnapshot = fullSnap

	if err := s.prof.UpsertForUser(ctx, p); err != nil {
		return zero, err
	}
	s.cache.Bust(userID)
	return dto.SkinProfileFromDomain(p), nil
}

func (s *Service) memoryForStarterPrompt(ctx context.Context, userID uuid.UUID) string {
	if s == nil {
		return ""
	}
	memory, memDebug := ai.BuildUserMemoryWithDebug(
		ctx,
		userID,
		ai.UserMemoryDeps{
			Profiles: s.prof,
			Checks:   s.checks,
			Feedback: s.feedback,
			Routines: s.routines,
			Wardrobe: s.wardrobe,
			Cache:    s.cache,
		},
		ai.UserMemoryOptions{},
	)
	if !hasMeaningfulHistory(memory) {
		return ""
	}
	ai.LogMemoryInjection("starter-routine", userID, uuid.Nil, memDebug)
	return memory
}

func (s *Service) enqueueStarterRoutineRefresh(userID uuid.UUID, snapJSON []byte, loc string) {
	if s == nil || s.prof == nil || userID == uuid.Nil {
		return
	}
	payload := append([]byte(nil), snapJSON...)
	go func(uid uuid.UUID, snap []byte, locale string) {
		ctx, cancel := context.WithTimeout(context.Background(), starterRoutineBGTimeout)
		defer cancel()
		token, won, claimErr := s.prof.ClaimStarterGeneration(ctx, uid, time.Now().UTC())
		if claimErr != nil || !won {
			return
		}
		release := true
		defer func() {
			if release {
				_ = s.prof.ReleaseStarterGeneration(context.Background(), uid, token)
			}
		}()
		memoryForAI := s.memoryForStarterPrompt(ctx, uid)
		starter, err := s.generateStarter(ctx, snap, locale, memoryForAI)
		if err != nil {
			ai.NoteAnalysisFailure(err)
			slog.Warn("onboarding: background starter routine failed",
				"user_id", uid,
				"err", err,
			)
			if clrErr := s.clearStarterRoutinePending(ctx, uid); clrErr != nil {
				slog.Warn("onboarding: clear starter pending failed",
					"user_id", uid,
					"err", clrErr,
				)
			}
			return
		}
		ai.NoteAnalysisSuccess()
		if err := s.patchProfileStarterRoutine(ctx, uid, token, starter); err != nil {
			if !errors.Is(err, ErrStarterPresent) {
				slog.Warn("onboarding: patch starter routine failed",
					"user_id", uid,
					"err", err,
				)
			}
			return
		}
		release = false
		_ = s.prof.ReleaseStarterGeneration(ctx, uid, token)
		s.cache.Bust(uid)
		slog.Info("onboarding: background starter routine ready", "user_id", uid)
	}(userID, payload, loc)
}

func (s *Service) clearStarterRoutinePending(ctx context.Context, userID uuid.UUID) error {
	if s == nil || s.prof == nil {
		return fmt.Errorf("%w", ErrUnavailable)
	}
	p, err := s.prof.GetByUserID(ctx, userID)
	if err != nil {
		return err
	}
	if p == nil {
		return fmt.Errorf("%w: profile not found", ErrUnavailable)
	}
	var snap map[string]any
	if len(p.OnboardingSnapshot) == 0 {
		return nil
	}
	if err := json.Unmarshal(p.OnboardingSnapshot, &snap); err != nil {
		return err
	}
	if snap["starter_routine_pending"] == nil {
		return nil
	}
	delete(snap, "starter_routine_pending")
	fullSnap, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	p.OnboardingSnapshot = fullSnap
	return s.prof.UpsertForUser(ctx, p)
}

// ReplayMissingStarter generates the AI starter for one user whose snapshot
// is still the local scaffold. It is safe to call twice: the second call sees
// starter_routine_source=ai and returns ErrStarterPresent. Logs omit user ids,
// emails, and photo URLs.
func (s *Service) ReplayMissingStarter(ctx context.Context, userID uuid.UUID) error {
	if s == nil || s.prof == nil {
		return fmt.Errorf("%w", ErrUnavailable)
	}
	if userID == uuid.Nil {
		return fmt.Errorf("%w: user id required", ErrInvalidInput)
	}
	ctx, cancel := context.WithTimeout(ctx, StarterReplayBudget)
	defer cancel()
	p, err := s.prof.GetByUserID(ctx, userID)
	if err != nil {
		return err
	}
	if p == nil {
		return fmt.Errorf("%w: profile not found", ErrUnavailable)
	}
	if !SnapshotNeedsAIStarter(p.OnboardingSnapshot) {
		return ErrStarterPresent
	}
	token, won, err := s.prof.ClaimStarterGeneration(ctx, userID, time.Now().UTC())
	if err != nil {
		return err
	}
	if !won {
		return ErrStarterBusy
	}
	release := true
	defer func() {
		if release {
			_ = s.prof.ReleaseStarterGeneration(context.Background(), userID, token)
		}
	}()
	p, err = s.prof.GetByUserID(ctx, userID)
	if err != nil {
		return err
	}
	if p == nil || !SnapshotNeedsAIStarter(p.OnboardingSnapshot) {
		return ErrStarterPresent
	}
	payload, err := starterPromptPayload(p.OnboardingSnapshot)
	if err != nil {
		return err
	}
	locale := ai.LocaleFromOnboardingSnapshot(p.OnboardingSnapshot)
	starter, err := s.generateStarter(ctx, payload, locale, s.memoryForStarterPrompt(ctx, userID))
	if err != nil {
		ai.NoteAnalysisFailure(err)
		slog.Warn("onboarding: starter replay failed", "credit_or_quota", ai.IsCreditOrQuotaError(err))
		return err
	}
	ai.NoteAnalysisSuccess()
	if err := s.patchProfileStarterRoutine(ctx, userID, token, starter); err != nil {
		return err
	}
	release = false
	_ = s.prof.ReleaseStarterGeneration(ctx, userID, token)
	s.cache.Bust(userID)
	slog.Info("onboarding: starter replay ready")
	return nil
}

func (s *Service) generateStarter(ctx context.Context, onboardingJSON []byte, locale, userMemory string) (ai.StarterRoutine, error) {
	if s != nil && s.starterGen != nil {
		return s.starterGen(ctx, onboardingJSON, locale, userMemory)
	}
	return ai.GenerateStarterRoutine(ctx, s.cfg, onboardingJSON, locale, userMemory)
}

func (s *Service) patchProfileStarterRoutine(ctx context.Context, userID uuid.UUID, token string, starter ai.StarterRoutine) error {
	if s == nil || s.prof == nil {
		return fmt.Errorf("%w", ErrUnavailable)
	}
	p, err := s.prof.GetByUserID(ctx, userID)
	if err != nil {
		return err
	}
	if p == nil {
		return fmt.Errorf("%w: profile not found", ErrUnavailable)
	}
	var snap map[string]any
	if len(p.OnboardingSnapshot) > 0 {
		if err := json.Unmarshal(p.OnboardingSnapshot, &snap); err != nil {
			return err
		}
	} else {
		snap = map[string]any{}
	}
	if snapshotBool(snap, "starter_user_edited") {
		return ErrStarterPresent
	}
	if src, _ := snap["starter_routine_source"].(string); src == StarterRoutineSourceAI {
		return ErrStarterPresent
	}
	snap["starter_routine"] = starter
	snap["starter_routine_source"] = StarterRoutineSourceAI
	delete(snap, "starter_routine_pending")
	fullSnap, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	saved, err := s.prof.SaveSnapshotIfClaim(ctx, userID, token, fullSnap)
	if err != nil {
		return err
	}
	if !saved {
		return ErrStarterBusy
	}
	return nil
}

// DeleteOnboarding removes the user's skin profile and carried-over starter routines.
func (s *Service) DeleteOnboarding(ctx context.Context, userID uuid.UUID) (dto.DeleteOnboardingResponse, error) {
	var zero dto.DeleteOnboardingResponse
	if s == nil || s.prof == nil {
		return zero, fmt.Errorf("%w", ErrUnavailable)
	}
	if userID == uuid.Nil {
		return zero, fmt.Errorf("%w: user id required", ErrInvalidInput)
	}
	existing, err := s.prof.GetByUserID(ctx, userID)
	if err != nil {
		return zero, err
	}
	if existing == nil || !hasOnboardingData(existing) {
		return zero, fmt.Errorf("%w", ErrOnboardingNotFound)
	}
	if s.routines != nil {
		if err := s.routines.DeleteCarriedOverByUserID(ctx, userID); err != nil {
			return zero, err
		}
	}
	if err := s.prof.DeleteByUserID(ctx, userID); err != nil {
		return zero, err
	}
	// Reset must not leave a stale enter-app skip (e.g. clear-on-complete failed).
	if s.users != nil {
		if err := s.users.SetOnboardingSkipped(ctx, userID, false); err != nil {
			slog.Warn("onboarding: clear onboarding_skipped on delete failed",
				"user_id", userID,
				"err", err,
			)
		}
	}
	s.cache.Bust(userID)
	return dto.DeleteOnboardingResponse{
		DeletedAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func hasOnboardingData(p *domain.SkinProfile) bool {
	if p == nil {
		return false
	}
	if strings.TrimSpace(p.SkinType) == "" && len(p.OnboardingSnapshot) == 0 {
		return false
	}
	if len(p.OnboardingSnapshot) == 0 {
		return strings.TrimSpace(p.SkinType) != ""
	}
	var snap map[string]any
	if err := json.Unmarshal(p.OnboardingSnapshot, &snap); err != nil {
		return len(p.OnboardingSnapshot) > 0
	}
	if via, _ := snap["completed_via"].(string); strings.TrimSpace(via) != "" {
		return true
	}
	if sr, ok := snap["starter_routine"]; ok && sr != nil {
		return true
	}
	return strings.TrimSpace(p.SkinType) != ""
}

// PreviewOnboardingComplete enqueues a guest starter routine job and returns a quick scaffold immediately.
func (s *Service) PreviewOnboardingComplete(ctx context.Context, req dto.OnboardingCompleteRequest) (dto.OnboardingPreviewResponse, error) {
	var zero dto.OnboardingPreviewResponse
	if s == nil {
		return zero, fmt.Errorf("%w", ErrUnavailable)
	}
	if strings.TrimSpace(req.SkinType) == "" || strings.TrimSpace(req.Goal) == "" || strings.TrimSpace(req.SkillLevel) == "" {
		return zero, fmt.Errorf("%w: skin_type, goal, and skill_level are required", ErrInvalidInput)
	}
	if strings.TrimSpace(req.Undertone) == "" {
		return zero, fmt.Errorf("%w: undertone is required", ErrInvalidInput)
	}
	budget := strings.TrimSpace(req.Budget)
	if budget == "" {
		budget = "mid"
	}
	contexts := req.Contexts
	if contexts == nil {
		contexts = []string{}
	}

	snap := map[string]any{
		"undertone":       req.Undertone,
		"contexts":        contexts,
		"budget":          budget,
		"goal":            req.Goal,
		"skin_type":       strings.TrimSpace(req.SkinType),
		"skill_level":     strings.TrimSpace(req.SkillLevel),
		"body_concerns":   req.BodyConcerns,
		"current_routine": strings.TrimSpace(req.CurrentRoutine),
		"completed_via":   "onboarding_guest_preview",
		"locale":          onboardingLocale(req.Locale),
	}
	if req.SkinAnalysis != nil {
		snap["skin_analysis"] = skinAnalysisForOnboardingSnapshot(req.SkinAnalysis)
	}
	snapJSON, err := json.Marshal(snap)
	if err != nil {
		return zero, err
	}

	loc := onboardingLocale(req.Locale)
	quick := quickStarterFromOnboarding(req, loc)
	userEditedStarter := applyClientStarterSteps(&quick, req)
	quickDTO := starterRoutineResponseFromAI(quick)

	// Guest edited AM/PM in the wizard — return that snapshot immediately and
	// skip the background AI job so poll cannot overwrite their edits.
	if userEditedStarter {
		return dto.OnboardingPreviewResponse{
			StarterRoutine:        quickDTO,
			StarterRoutinePending: false,
		}, nil
	}

	jobID, accessToken, err := s.createPreviewJob(ctx, quickDTO)
	if err != nil {
		return zero, err
	}

	go func(payload []byte, locale string, id uuid.UUID, fallback dto.StarterRoutineResponse) {
		bg, cancel := context.WithTimeout(context.Background(), starterRoutineBGTimeout)
		defer cancel()
		starter, err := s.generateStarter(bg, payload, locale, "")
		if err != nil {
			ai.NoteAnalysisFailure(err)
			slog.Warn("onboarding: guest preview starter routine failed", "preview_job_id", id, "err", err)
			s.failPreviewJob(bg, id, fallback)
			return
		}
		ai.NoteAnalysisSuccess()
		s.finishPreviewJob(bg, id, starterRoutineResponseFromAI(starter))
		slog.Info("onboarding: guest preview starter routine ready", "preview_job_id", id)
	}(snapJSON, loc, jobID, quickDTO)

	return dto.OnboardingPreviewResponse{
		StarterRoutine:        quickDTO,
		StarterRoutinePending: true,
		PreviewJobID:          jobID.String(),
		PreviewAccessToken:    accessToken,
	}, nil
}

// IsOnboardingComplete reports whether the user has a persisted onboarding
// skin profile (used by GET /me and login redirects).
func (s *Service) IsOnboardingComplete(ctx context.Context, userID uuid.UUID) (bool, error) {
	if s == nil || s.prof == nil {
		return false, fmt.Errorf("%w", ErrUnavailable)
	}
	if userID == uuid.Nil {
		return false, fmt.Errorf("%w: user id required", ErrInvalidInput)
	}
	p, err := s.prof.GetByUserID(ctx, userID)
	if err != nil {
		return false, err
	}
	return hasOnboardingData(p), nil
}

// SkipOnboarding marks the auth user as having chosen “enter app” without
// finishing the wizard. Survives across devices via users.onboarding_skipped.
func (s *Service) SkipOnboarding(ctx context.Context, userID uuid.UUID) error {
	if s == nil || s.users == nil {
		return fmt.Errorf("%w", ErrUnavailable)
	}
	if userID == uuid.Nil {
		return fmt.Errorf("%w: user id required", ErrInvalidInput)
	}
	return s.users.SetOnboardingSkipped(ctx, userID, true)
}

// hasMeaningfulHistory returns true when BuildUserMemoryContext produced any
// real section (profile, recent checks, feedback, or routine adherence).
//
// We detect "empty" memory by the sentinel line emitted when no repos return
// data. Cheap, single substring scan — no parsing.
func hasMeaningfulHistory(memory string) bool {
	if strings.TrimSpace(memory) == "" {
		return false
	}
	if strings.Contains(memory, "no saved memory yet") {
		return false
	}
	return strings.Contains(memory, "##")
}

func parseSkillLevel(raw string) domain.SkillLevel {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "beginner":
		return domain.SkillLevelBeginner
	case "intermediate":
		return domain.SkillLevelIntermediate
	case "advanced":
		return domain.SkillLevelAdvanced
	default:
		return domain.SkillLevelUnspecified
	}
}

func (s *Service) enrichStarterAffiliateSnapshot(ctx context.Context, userID uuid.UUID, snap json.RawMessage) json.RawMessage {
	if len(snap) == 0 {
		return snap
	}
	loc := ai.LocaleFromOnboardingSnapshot(snap)
	return ai.EnrichOnboardingSnapshotStarterAffiliate(snap, loc, s.listOwnedWardrobe(ctx, userID))
}

func (s *Service) listOwnedWardrobe(ctx context.Context, userID uuid.UUID) []ai.OwnedWardrobeItem {
	if s == nil || s.wardrobe == nil || userID == uuid.Nil {
		return nil
	}
	rows, err := s.wardrobe.ListByUser(ctx, userID)
	if err != nil || len(rows) == 0 {
		return nil
	}
	out := make([]ai.OwnedWardrobeItem, 0, len(rows))
	for _, p := range rows {
		out = append(out, ai.OwnedWardrobeItem{
			Name:     p.Name,
			Brand:    p.Brand,
			Category: string(p.Category),
		})
	}
	return out
}

func onboardingLocale(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "en":
		return "en"
	case "vi":
		return "vi"
	default:
		return "vi"
	}
}

func fallbackStarterRoutine(locale string) ai.StarterRoutine {
	if locale == "en" {
		return ai.StarterRoutine{
			Encouragement:   "",
			SkinReadback:    "",
			Morning:         []string{},
			Evening:         []string{},
			Rationale:       "",
			WeekNotes:       "Starter routine could not be generated (AI unavailable). You can edit your profile and try again.",
			SafetyNotes:     "This is general skincare guidance, not a substitute for medical advice.",
			ClosingReminder: "Skin changes day to day — track gently, and see a dermatologist when something worries you.",
		}
	}
	return ai.StarterRoutine{
		Encouragement:   "",
		SkinReadback:    "",
		Morning:         []string{},
		Evening:         []string{},
		Rationale:       "",
		WeekNotes:       "Chưa tạo được Starter Routine (AI tạm không khả dụng). Bạn có thể chỉnh hồ sơ và thử hoàn tất onboarding lại.",
		SafetyNotes:     "Đây chỉ là gợi ý chăm sóc da; không thay thế tư vấn y tế.",
		ClosingReminder: "Da thay đổi theo ngày — theo dõi nhẹ nhàng và hỏi bác sĩ da liễu khi bạn lo lắng.",
	}
}
