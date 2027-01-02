package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/platform/httpx"
	"github.com/dadiary/backend/internal/platform/imgprep"
	platformopenai "github.com/dadiary/backend/internal/platform/openai"
)

func onboardingOutputLocale(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "en":
		return "en"
	default:
		return "vi"
	}
}

// ImageBytes is one decoded onboarding photo (JPEG/PNG/WebP/GIF).
type ImageBytes struct {
	Data []byte
}

// OnboardingSkinAnalyze runs hybrid onboarding skin analysis:
// pass 1 — GPT-4o vision (structured guesses + visual_observations);
// pass 2 — Claude/text coach (coaching_notes from vision JSON).
func OnboardingSkinAnalyze(ctx context.Context, cfg *config.Config, httpClient *http.Client, images []ImageBytes, localeRaw string, answers OnboardingCoachUserAnswers) (*dto.OnboardingSkinAnalyzeResponse, error) {
	return onboardingSkinAnalyze(ctx, cfg, httpClient, images, localeRaw, answers, OnboardingSkinAnalyzeHooks{})
}

// OnboardingSkinAnalyzeWithHooks runs the same pipeline as OnboardingSkinAnalyze.
func OnboardingSkinAnalyzeWithHooks(
	ctx context.Context,
	cfg *config.Config,
	httpClient *http.Client,
	images []ImageBytes,
	localeRaw string,
	answers OnboardingCoachUserAnswers,
	hooks OnboardingSkinAnalyzeHooks,
) (*dto.OnboardingSkinAnalyzeResponse, error) {
	return onboardingSkinAnalyze(ctx, cfg, httpClient, images, localeRaw, answers, hooks)
}

func onboardingSkinAnalyze(ctx context.Context, cfg *config.Config, httpClient *http.Client, images []ImageBytes, localeRaw string, answers OnboardingCoachUserAnswers, hooks OnboardingSkinAnalyzeHooks) (*dto.OnboardingSkinAnalyzeResponse, error) {
	if cfg == nil || strings.TrimSpace(cfg.OpenAI.APIKey) == "" {
		return nil, fmt.Errorf("onboarding skin: openai api key required")
	}
	locale := onboardingOutputLocale(localeRaw)
	if len(images) < 1 || len(images) > 3 {
		return nil, fmt.Errorf("onboarding skin: need 1 to 3 images")
	}
	prepared := make([]ImageBytes, len(images))
	for i, im := range images {
		data, err := imgprep.LimitForVisionAPI(im.Data)
		if err != nil {
			return nil, fmt.Errorf("onboarding skin: prepare image %d: %w", i+1, err)
		}
		prepared[i] = ImageBytes{Data: data}
	}
	images = prepared
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 5 * time.Minute}
	}
	model := strings.TrimSpace(cfg.OpenAI.VisionModel)
	if model == "" {
		model = strings.TrimSpace(cfg.OpenAI.Model)
	}
	if model == "" {
		model = "gpt-4o"
	}

	imageCount := len(images)
	parsed, unreadable, err := onboardingVisionPass(ctx, cfg, httpClient, images, locale, model, answers, hooks)
	if err != nil {
		return nil, err
	}
	if unreadable.active() {
		slog.Warn("onboarding_vision_unreadable", "reason", unreadable.Reason, "finish_reason", unreadable.FinishReason)
	}
	if len(images) > 0 && parsed.PhotoQuality.Sufficient {
		applyOnboardingPhotoPixelGate(parsed, images[0].Data, locale)
	}
	parsed.NonDiagnostic = normalizeOnboardingDisclaimer(parsed.NonDiagnostic, locale, imageCount)
	if parsed.PhotoQuality.Sufficient {
		coachNotes, coachMeta, coachErr := onboardingCoachPass(ctx, cfg, httpClient, parsed, locale, answers)
		if coachErr != nil {
			slog.Warn("onboarding skin: coach pass failed, using vision fallback", "err", coachErr)
			coachNotes = fallbackOnboardingCoachingNotes(parsed, locale, imageCount)
			coachMeta = "coach=error"
		}
		parsed.CoachingNotes = strings.TrimSpace(coachNotes)
		parsed.ModelUsed = fmt.Sprintf("vision=%s|coach=%s", model, coachMeta)
	} else {
		parsed.CoachingNotes = ""
		if unreadable.active() {
			parsed.ModelUsed = fmt.Sprintf("vision=%s|unreadable", model)
		} else {
			parsed.ModelUsed = fmt.Sprintf("vision=%s|coach=skipped", model)
		}
	}
	applyOnboardingPostVisionScrubAndAlign(parsed, locale, answers)
	return parsed, nil
}

func onboardingVisionPass(
	ctx context.Context,
	cfg *config.Config,
	httpClient *http.Client,
	images []ImageBytes,
	locale, model string,
	answers OnboardingCoachUserAnswers,
	hooks OnboardingSkinAnalyzeHooks,
) (*dto.OnboardingSkinAnalyzeResponse, onboardingVisionUnreadableMeta, error) {
	langHead := "**Output locale: Vietnamese (vi).** Write detailed_observations and main_concerns only in plain everyday Vietnamese — no barrier/erythema/sebum/papules/hyperpigmentation/texture/T-zone jargon. Tiny under-skin bumps with little/no red → **mụn ẩn**; tiny bumps + clear pink redness → mụn ẩn + kích ứng/viêm nhẹ (BAN “chỉ mụn ẩn” / “không viêm”); include comedones (+ redness_irritation when red); BAN denying mụn ẩn when bumps are clear."
	if locale == "en" {
		langHead = "**Output locale: English (en).** Write detailed_observations and main_concerns only in plain everyday English — no clinical jargon or raw enum codes. Tiny under-skin bumps with little/no red → closed comedones; tiny bumps + clear pink redness → closed comedones PLUS mild irritation/inflammation (BAN “comedones only” / “no inflammation”); include concern_types comedones (+ redness_irritation when red)." +
			"\n" + onboardingSkinVisionIssueNamingEN
	}
	userText := langHead + "\n\n" + OnboardingSkinJSONSchemaBlock + "\n\n" + onboardingVisionPhotosUserLine(len(images))
	var userConcernsBlock strings.Builder
	appendOnboardingVisionUserConcernsBlock(&userConcernsBlock, answers, locale)
	userText += userConcernsBlock.String()
	parts := []map[string]any{
		{"type": "text", "text": userText},
	}
	for _, im := range images {
		if len(im.Data) == 0 {
			continue
		}
		head := im.Data
		if len(head) > 512 {
			head = head[:512]
		}
		mime := http.DetectContentType(head)
		if !strings.HasPrefix(mime, "image/") {
			return nil, onboardingVisionUnreadableMeta{}, fmt.Errorf("onboarding skin: invalid image bytes")
		}
		b64 := fmt.Sprintf("data:%s;base64,%s", mime, base64.StdEncoding.EncodeToString(im.Data))
		parts = append(parts, map[string]any{
			"type": "image_url",
			"image_url": map[string]any{
				"url": b64,
			},
		})
	}
	if len(parts) < 2 {
		return nil, onboardingVisionUnreadableMeta{}, fmt.Errorf("onboarding skin: not enough valid images")
	}

	body := map[string]any{
		"model":           model,
		"temperature":     0.2,
		"response_format": map[string]any{"type": "json_object"},
		"messages": []map[string]any{
			{
				"role":    "system",
				"content": OnboardingSkinVisionPrompt(),
			},
			{
				"role":    "user",
				"content": parts,
			},
		},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, onboardingVisionUnreadableMeta{}, err
	}
	headers := map[string]string{
		"Authorization": "Bearer " + cfg.OpenAI.APIKey,
		"Content-Type":  "application/json",
	}
	// Images are prepared before this call; retry only the network round-trip.
	b, err := CallAIWithRetry(ctx, cfg, "openai-onboarding-vision", func(ctx context.Context) ([]byte, error) {
		return httpx.PostJSON(ctx, httpClient, "openai onboarding vision", platformopenai.ChatCompletionsURL(), headers, payload)
	})
	if err != nil {
		return nil, onboardingVisionUnreadableMeta{}, err
	}
	var apiOut struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content string `json:"content"`
				Refusal string `json:"refusal"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(b, &apiOut); err != nil {
		return nil, onboardingVisionUnreadableMeta{}, err
	}
	if len(apiOut.Choices) == 0 {
		out := buildOnboardingUnreadableVisionResponse(locale)
		return out, onboardingVisionUnreadableMeta{Reason: "empty", FinishReason: ""}, nil
	}
	choice := apiOut.Choices[0]
	finishReason := choice.FinishReason
	if reason := classifyOnboardingVisionAPIResponse(finishReason, choice.Message.Refusal, choice.Message.Content); reason != "" {
		out := buildOnboardingUnreadableVisionResponse(locale)
		return out, onboardingVisionUnreadableMeta{Reason: reason, FinishReason: finishReason}, nil
	}
	content := strings.TrimSpace(choice.Message.Content)
	raw, err := ExtractJSONObject(content)
	if err != nil {
		out := buildOnboardingUnreadableVisionResponse(locale)
		return out, onboardingVisionUnreadableMeta{Reason: "parse", FinishReason: finishReason}, nil
	}
	onboardingCaptureVisionModelJSON(hooks, raw)
	var visionRaw onboardingVisionRaw
	if err := json.Unmarshal(raw, &visionRaw); err != nil {
		out := buildOnboardingUnreadableVisionResponse(locale)
		return out, onboardingVisionUnreadableMeta{Reason: "parse", FinishReason: finishReason}, nil
	}
	parsed := mapOnboardingVisionRaw(visionRaw, locale, answers)
	parsed.CoachingNotes = ""
	return &parsed, onboardingVisionUnreadableMeta{}, nil
}

func onboardingCoachPass(
	ctx context.Context,
	cfg *config.Config,
	httpClient *http.Client,
	vision *dto.OnboardingSkinAnalyzeResponse,
	locale string,
	answers OnboardingCoachUserAnswers,
) (notes string, meta string, err error) {
	if vision == nil {
		return "", "", fmt.Errorf("onboarding coach: nil vision")
	}
	if !cfg.HasAnthropicKey() && !cfg.HasOpenAIKey() {
		return "", "", fmt.Errorf("onboarding coach: no text model configured")
	}
	visionJSON, err := json.Marshal(vision)
	if err != nil {
		return "", "", err
	}
	userMsg := buildOnboardingCoachUserMessage(visionJSON, locale, answers, vision)
	result, err := TextCoachCompletion(ctx, cfg, httpClient, "onboarding-skin", OnboardingCoachSystemPrompt(), userMsg)
	if err != nil {
		return "", "", err
	}
	raw, err := ExtractJSONObject(result.Text)
	if err != nil {
		return "", "", err
	}
	var out struct {
		CoachingNotes string `json:"coaching_notes"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", "", fmt.Errorf("parse onboarding coach json: %w", err)
	}
	if strings.TrimSpace(out.CoachingNotes) == "" {
		return "", "", fmt.Errorf("onboarding coach: empty coaching_notes")
	}
	meta = fmt.Sprintf("%s(%s", result.Model, result.Provider)
	if result.Fallback {
		meta += ",fallback"
	}
	meta += ")"
	return out.CoachingNotes, meta, nil
}

func onboardingVisionPhotosUserLine(imageCount int) string {
	if imageCount <= 1 {
		return "Photos: **One close, well-lit, front-facing photo of facial skin** (natural light, little or no makeup). This flow is optimized for face-only onboarding."
	}
	return "Photos: **1–3 close, well-lit photos of facial skin** (natural light, little or no makeup). Include a **main front-facing** view; you may add a **slight side/profile** as extras—this flow is optimized for face-only onboarding. In photo_assessment: **face_count** = people visible **in each single photo**, never summed across uploads (same person in 3 photos → 1). Judge **face_frontal_full** / **face_in_frame** only on the main frontal photo; side photos must not force framing to no/cropped."
}

func fallbackOnboardingCoachingNotes(vision *dto.OnboardingSkinAnalyzeResponse, locale string, imageCount int) string {
	if vision == nil {
		return ""
	}
	obs := strings.TrimSpace(vision.DetailedObservations)
	if obs == "" && len(vision.VisualObservations) > 0 {
		obs = strings.Join(vision.VisualObservations, ". ")
	}
	primaryConcern := ""
	if len(vision.MainConcerns) > 0 {
		primaryConcern = vision.MainConcerns[0]
	} else if len(vision.Concerns) > 0 {
		primaryConcern = vision.Concerns[0]
	}
	if strings.EqualFold(locale, "en") {
		p1 := obs
		if p1 == "" {
			if imageCount <= 1 {
				p1 = "The photo was hard to read in detail — lighting or angle may be limiting."
			} else {
				p1 = "The photos were hard to read in detail — lighting or angle may be limiting."
			}
		} else if imageCount <= 1 {
			if !strings.HasPrefix(strings.ToLower(p1), "on the photo") {
				p1 = "On the photo I can see: " + p1
			}
		} else if !strings.HasPrefix(strings.ToLower(p1), "on the photo") {
			p1 = "On the photos I can see: " + p1
		}
		skin := friendlySkinType(vision.SkinTypeGuess, locale)
		tone := friendlyUndertone(vision.UndertoneGuess, locale)
		concern := friendlyConcern(primaryConcern, locale)
		p2 := fmt.Sprintf("Overall your skin looks like %s with a %s — the main thing to focus on is %s.",
			skin, tone, concern)
		p3 := "Soft read from photos only — tweak anything that doesn't match how your skin feels."
		if imageCount <= 1 {
			p3 = "Soft read from the photo only — tweak anything that doesn't match how your skin feels."
		}
		p4 := fmt.Sprintf("Start simple: gentle cleanser + moisturizer + morning sunscreen; focus on %s first.", concern)
		return strings.Join([]string{p1, p2, p3, p4}, "\n\n")
	}
	p1 := obs
	if p1 == "" {
		p1 = "Ảnh hơi khó nhìn chi tiết — ánh sáng hoặc góc chụp đang làm khó đọc chi tiết."
	} else if !strings.HasPrefix(strings.ToLower(p1), "trên ảnh") {
		p1 = "Trên ảnh thấy: " + p1
	}
	skin := strings.TrimPrefix(friendlySkinType(vision.SkinTypeGuess, locale), "da ")
	tone := friendlyUndertone(vision.UndertoneGuess, locale)
	concern := friendlyConcern(primaryConcern, locale)
	p2 := fmt.Sprintf("Tóm lại da bạn đang %s, %s — vấn đề chính là %s.", skin, tone, concern)
	p3 := "Đây chỉ là đọc từ ảnh thôi — bạn cứ chỉnh lại nếu không khớp cảm nhận nhé."
	p4 := fmt.Sprintf("Bắt đầu đơn giản: rửa dịu + dưỡng ẩm + kem chống nắng buổi sáng; ưu tiên xử lý %s trước.", concern)
	return strings.Join([]string{p1, p2, p3, p4}, "\n\n")
}
