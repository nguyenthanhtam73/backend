package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/storage"
)

// RunSkinCheckCoach runs hybrid coaching: GPT-4o vision (observations) → text coach
// JSON. Text-coach order is TextCoachProviderOrder (GPT-4o first unless
// AI_PRIMARY_PROVIDER=anthropic).
//
// userMemory is an optional pre-built memory block from BuildUserMemoryContext.
func RunSkinCheckCoach(
	ctx context.Context,
	cfg *config.Config,
	httpClient *http.Client,
	store storage.Storage,
	check *domain.SkinCheck,
	profile *domain.SkinProfile,
	userMemory string,
	facts CheckInCoachFacts,
) (out *CoachStructuredOutput, pipelineModelVersion string, err error) {
	if cfg == nil || check == nil {
		return nil, "", fmt.Errorf("ai: invalid input")
	}
	if !cfg.HasOpenAIKey() && !cfg.HasAnthropicKey() {
		return nil, "", fmt.Errorf("ai: configure DADIARY_OPENAI_API_KEY (vision) and/or DADIARY_ANTHROPIC_API_KEY (coach)")
	}
	urls, err := dto.DecodeStringSlice(check.ImageURLs)
	if err != nil || len(urls) == 0 {
		return nil, "", fmt.Errorf("ai: no image paths")
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultTextCoachHTTPTimeout}
	}

	visionRaw, visionStatus := runVisionObservationPass(ctx, cfg, httpClient, store, urls, BuildCheckInVisionHint(check))
	return runSkinCheckCoachAfterVision(ctx, cfg, httpClient, check, profile, userMemory, visionRaw, visionStatus, facts)
}

// RunSkinCheckCoachAfterVision runs the text-coach pass when vision output was
// already computed (e.g. in parallel with BuildUserMemoryContext).
func RunSkinCheckCoachAfterVision(
	ctx context.Context,
	cfg *config.Config,
	httpClient *http.Client,
	check *domain.SkinCheck,
	profile *domain.SkinProfile,
	userMemory, visionRaw, visionStatus string,
	facts CheckInCoachFacts,
) (out *CoachStructuredOutput, pipelineModelVersion string, err error) {
	if cfg == nil || check == nil {
		return nil, "", fmt.Errorf("ai: invalid input")
	}
	if !cfg.HasOpenAIKey() && !cfg.HasAnthropicKey() {
		return nil, "", fmt.Errorf("ai: configure DADIARY_OPENAI_API_KEY (vision) and/or DADIARY_ANTHROPIC_API_KEY (coach)")
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultTextCoachHTTPTimeout}
	}

	return runSkinCheckCoachAfterVision(ctx, cfg, httpClient, check, profile, userMemory, visionRaw, visionStatus, facts)
}

// RunVisionObservationPassForCheck runs the vision-only pass for a saved check-in.
func RunVisionObservationPassForCheck(
	ctx context.Context,
	cfg *config.Config,
	httpClient *http.Client,
	store storage.Storage,
	urls []string,
	hint string,
) (visionRaw, visionStatus string) {
	return runVisionObservationPass(ctx, cfg, httpClient, store, urls, hint)
}

func runVisionObservationPass(
	ctx context.Context,
	cfg *config.Config,
	httpClient *http.Client,
	store storage.Storage,
	urls []string,
	hint string,
) (visionRaw, visionStatus string) {
	visionStatus = "skipped"
	if !cfg.HasOpenAIKey() {
		return "", "no_openai_key"
	}
	raw, vErr := VisionObservationPass(ctx, cfg, httpClient, store, urls, hint)
	if vErr != nil {
		slog.Warn("skin-check: vision pass failed", "err", vErr)
		return "", "unavailable"
	}
	// Fix morphology mislabels before the coach builds care advice on them.
	if fixed, changed := SanitizeCheckInVisionJSON(raw, "vi"); changed {
		slog.Info("skin-check: vision morphology labels aligned")
		raw = fixed
	}
	return raw, "ok"
}

func runSkinCheckCoachAfterVision(
	ctx context.Context,
	cfg *config.Config,
	httpClient *http.Client,
	check *domain.SkinCheck,
	profile *domain.SkinProfile,
	userMemory, visionRaw, visionStatus string,
	facts CheckInCoachFacts,
) (out *CoachStructuredOutput, pipelineModelVersion string, err error) {
	skill := ResolveCoachSkillLevel(check, profile)
	system := GetCoachPromptForClient(skill, check.ClientKind)

	fullCtx := BuildDailyCheckInCoachContext(check, profile)
	fullCtx += FormatCheckInStateBlock(facts)
	if s := strings.TrimSpace(userMemory); s != "" {
		fullCtx += "\n" + s
	}

	userMsg := buildSkinCheckCoachUserMessage(check, profile, userMemory, visionRaw, visionStatus, fullCtx, facts)
	coachResult, cErr := TextCoachCompletion(ctx, cfg, httpClient, "skin-check", system, userMsg)
	if cErr != nil {
		return nil, "", cErr
	}

	parsed, pErr := parseCoachStructuredOutput(coachResult.Text, "skin-check")
	if pErr != nil {
		return nil, "", pErr
	}
	if visionStatus == "ok" {
		retryBody := userMsg
		for attempt := 1; attempt <= MaxCoachValidationRetries && needsCoachOutputRetry(visionRaw, fullCtx, parsed); attempt++ {
			retryBody = userMsg + coachOutputRetryPromptForVoice(visionRaw, fullCtx, attempt, check.ClientKind)
			retryResult, retryErr := TextCoachCompletion(ctx, cfg, httpClient, fmt.Sprintf("skin-check-retry-%d", attempt), system, retryBody)
			if retryErr != nil {
				slog.Warn("skin-check: coach validation retry failed", "attempt", attempt, "err", retryErr)
				break
			}
			retryOut, retryParseErr := parseCoachStructuredOutput(retryResult.Text, fmt.Sprintf("skin-check-retry-%d", attempt))
			if retryParseErr != nil {
				slog.Warn("skin-check: coach validation retry parse failed", "attempt", attempt, "err", retryParseErr)
				break
			}
			parsed = retryOut
		}
	}
	parsed.ProductSuggestions, parsed.ProductGuidance, parsed.CarePhase = FinalizeCoachCommerce(
		parsed.ProductSuggestions,
		fullCtx,
		localeFromUserContext(fullCtx),
		visionRaw,
	)
	ApplyCabinetFirstCare(parsed, fullCtx)
	clientKind := ""
	if check != nil {
		clientKind = check.ClientKind
	}
	if applyCoachVoiceGuard(parsed, clientKind, webQAForCheck(check, facts, visionStatus, visionRaw, parsed)) {
		slog.Warn("skin-check: voice guard rewrote coach text", "check_id", check.ID, "prompt_family", promptFamilyForCoachLog(clientKind))
	}
	photoCtx := json.RawMessage(nil)
	if check != nil {
		photoCtx = check.PhotoContext
	}
	FilterCoachOutputForCheekSide(parsed, photoCtx, CheckLocale(check))
	if ApplyCheckInAdviceGuard(parsed, facts, clientKind) {
		slog.Info("skin-check: advice guard rewrote coach text",
			"check_id", check.ID,
			"first_check_in", facts.FirstEver(),
			"today_skin", facts.TodayRating,
		)
	}

	ver := PipelineModelVersion(
		cfg.OpenAIVisionModel(), visionStatus,
		coachResult.Model, string(coachResult.Provider),
		coachResult.Fallback, check.ClientKind,
	)
	slog.Debug("skin-check coach completed",
		"vision_status", visionStatus,
		"coach_provider", coachResult.Provider,
		"coach_model", coachResult.Model,
		"coach_fallback", coachResult.Fallback,
		"prompt_version", CoachDailyPromptVersion,
		"prompt_family", promptFamilyForCoachLog(clientKind),
	)
	return parsed, ver, nil
}

func buildSkinCheckCoachUserMessage(
	check *domain.SkinCheck,
	profile *domain.SkinProfile,
	userMemory, visionRaw, visionStatus, fullCtx string,
	facts CheckInCoachFacts,
) string {
	if strings.TrimSpace(fullCtx) == "" {
		fullCtx = BuildDailyCheckInCoachContext(check, profile)
		fullCtx += FormatCheckInStateBlock(facts)
		if s := strings.TrimSpace(userMemory); s != "" {
			fullCtx += "\n" + s
		}
	}

	ev := ClassifyCheckInPhotoEvidence(visionStatus, visionRaw)
	locale := localeFromUserContext(fullCtx)

	var userMsg strings.Builder
	photoCtx := json.RawMessage(nil)
	if check != nil {
		photoCtx = check.PhotoContext
	}
	doc := dto.DecodePhotoContext(photoCtx)
	switch visionStatus {
	case "ok":
		userMsg.WriteString("The following VISION_SUMMARY_JSON was produced by a separate vision-only pass over the user's check-in photos. It is NOT a diagnosis — only soft visual cues.\n")
		if CheekSideKnown(doc) {
			userMsg.WriteString("zone_observations zone keys are already mapped to the user's own left/right cheeks (not photo edges). Use «má trái/phải» in user-facing text to match those keys.\n\n")
		} else {
			userMsg.WriteString("CHEEK_SIDE: unknown for this check-in (no explicit mirrored flag, not rear camera, not close-up-only). Never write má trái/phải or left/right cheek.\n")
			userMsg.WriteString("If one sentence compares both cheeks with different states, write «Một bên má …, bên còn lại …» (EN: \"One cheek …, the other …\"). If both cheeks share the same state in one breath, write «Hai bên má …» (EN: \"Both cheeks …\"). If only one cheek is in view or you mention a single cheek, write «Vùng má …» (EN: \"Cheek area …\").\n")
			userMsg.WriteString("zone_notes: when left_cheek and right_cheek both have notes with different wording, phrase each as «Một bên má …» and «Bên còn lại …», not two «Vùng má» lines that sound contradictory.\n\n")
		}
		userMsg.WriteString("VISION_SUMMARY_JSON:\n")
		userMsg.WriteString(VisionJSONForCoach(visionRaw, photoCtx))
	default:
		userMsg.WriteString("VISION_SUMMARY_JSON: <unavailable for this turn — skip-face, missing key, or the vision pass could not run cleanly. Coach based on TODAY_CHECK_IN + RECENT_DIARY only.>")
	}
	userMsg.WriteString(PhotoEvidencePromptBlock(ev, locale))
	if priority := prependCoachActionPriority(fullCtx); priority != "" {
		userMsg.WriteString("\n\n")
		userMsg.WriteString(priority)
	}
	userMsg.WriteString("\n\nUSER_CONTEXT (saved profile + today's self-report + environment):\n")
	userMsg.WriteString(fullCtx)
	clientKind := ""
	if check != nil {
		clientKind = check.ClientKind
	}
	userMsg.WriteString(coachTurnChecklistForVoice(fullCtx, visionStatus == "ok", clientKind))
	AppendCoachKnowledgeContext(&userMsg, fullCtx+"\n"+visionRaw)
	AppendAffiliateCoachContext(&userMsg)
	userMsg.WriteString("\n\nNow produce the FINAL coach output as ONE JSON object matching this schema exactly.\n\n")
	userMsg.WriteString(coachOutputSchemaForClient(clientKind))
	// Detail keys are photo check-in only. Daily feedback does not append this block.
	userMsg.WriteString("\n\n")
	userMsg.WriteString(CheckInDetailJSONFields)
	return userMsg.String()
}

// PipelineModelVersion is stored on skin_analyses.model_version after a coach run.
// Web stays "pipeline=hybrid|vision=…|coach=…". Android appends "+android" so
// prompt-version stats can separate the polite voice from the web voice.
// The suffix is not a "|" segment. CoachDailyPromptVersion is not bumped.
func PipelineModelVersion(visionModel, visionStatus, coachModel, coachProvider string, fallback bool, clientKind string) string {
	ver := fmt.Sprintf(
		"pipeline=hybrid|vision=%s(%s)|coach=%s(%s%s)",
		visionModel, visionStatus,
		coachModel, coachProvider,
		fallbackSuffix(fallback),
	)
	if IsAndroidCoachVoice(clientKind) {
		ver += "+android"
	}
	return ver
}

// applyCoachVoiceGuard runs one sanitizer. Android never falls through to the
// web polish, even when the Android sanitizer leaves the text unchanged.
func applyCoachVoiceGuard(out *CoachStructuredOutput, clientKind string, qa webQA) bool {
	if IsAndroidCoachVoice(clientKind) {
		return SanitizeAndroidCoachOutput(out)
	}
	return sanitizeWebFull(out, qa)
}

// skinTrendWorse is true only when today's score is lower than the newest
// saved check-in score. Prose such as "hơn lần trước" is not a trend.
func skinTrendWorse(facts CheckInCoachFacts, today float64) bool {
	if today <= 0 || len(facts.History) == 0 || facts.History[0].Score == nil {
		return false
	}
	return today < *facts.History[0].Score
}

func promptFamilyForCoachLog(clientKind string) string {
	if IsAndroidCoachVoice(clientKind) {
		return "android"
	}
	return "web"
}

func fallbackSuffix(fallback bool) string {
	if fallback {
		return ",fallback"
	}
	return ""
}
