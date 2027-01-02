package ai

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/platform/openai"
)

func mockOnboardingVisionResponseJSON() string {
	return `{
  "skin_observations": {
    "overall_skin_type": "combination",
    "t_zone": "slightly_oily",
    "cheeks": "normal",
    "pore_size": "medium",
    "texture": "smooth",
    "redness": "none",
    "pigmentation": "even",
    "acne_status": "clear",
    "oiliness_level": "medium"
  },
  "detailed_observations": "Da trông ổn trên ảnh.",
  "main_concerns": ["mụn ẩn"],
  "skin_tone": "medium",
  "undertone": "warm",
  "photo_quality": "good",
  "severity_level": "mild",
  "primary_regions": ["má"],
  "concern_types": ["comedones"],
  "phase": "can_add_active",
  "summary": "Da ổn."
}`
}

func mockOnboardingCoachResponseJSON() string {
	return `{"coaching_notes":"Tóm lại da ổn.\n\nHướng xử lý: rửa dịu + dưỡng ẩm."}`
}

func TestOnboardingSkinAnalyze_SingleImageE2E(t *testing.T) {
	out := runOnboardingAnalyzeWithNImages(t, 1)
	if out.SkinTypeGuess == "" || strings.TrimSpace(out.CoachingNotes) == "" {
		t.Fatalf("incomplete response: skin=%q coaching=%q", out.SkinTypeGuess, out.CoachingNotes)
	}
	if !out.PhotoQuality.Sufficient || out.Confidence < 0.8 {
		t.Fatalf("single image should not down-rank confidence for count alone: sufficient=%v confidence=%v",
			out.PhotoQuality.Sufficient, out.Confidence)
	}
}

func TestOnboardingSkinAnalyze_TwoImagesE2E(t *testing.T) {
	runOnboardingAnalyzeWithNImages(t, 2)
}

func TestOnboardingSkinAnalyze_ThreeImagesE2E(t *testing.T) {
	runOnboardingAnalyzeWithNImages(t, 3)
}

func runOnboardingAnalyzeWithNImages(t *testing.T, n int) *dto.OnboardingSkinAnalyzeResponse {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/chat/completions":
			payload, _ := io.ReadAll(r.Body)
			body := mockOnboardingVisionResponseJSON()
			if !strings.Contains(string(payload), "image_url") {
				body = mockOnboardingCoachResponseJSON()
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + jsonQuote(body) + `}}]}`))
		case "/v1/messages":
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":` + jsonQuote(mockOnboardingCoachResponseJSON()) + `}]}`))
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	prevAnthropic := anthropicMessagesURL
	anthropicMessagesURL = srv.URL + "/v1/messages"
	defer func() { anthropicMessagesURL = prevAnthropic }()
	restore := openai.SetChatCompletionsURLForTest(srv.URL + "/v1/chat/completions")
	defer restore()

	cfg := &config.Config{
		AI:        config.AIConfig{PrimaryProvider: "anthropic"},
		OpenAI:    config.OpenAIConfig{APIKey: "sk-test", VisionModel: "gpt-4o", Model: "gpt-4o"},
		Anthropic: config.AnthropicConfig{APIKey: "sk-ant-test", Model: "claude-sonnet-4-20250514"},
	}
	imgs := make([]ImageBytes, n)
	for i := range imgs {
		imgs[i] = ImageBytes{Data: onboardingTestJPEG(2048)}
	}
	out, err := OnboardingSkinAnalyze(context.Background(), cfg, srv.Client(), imgs, "vi", OnboardingCoachUserAnswers{})
	if err != nil {
		t.Fatalf("%d images: %v", n, err)
	}
	return out
}

func onboardingTestJPEG(minBytes int) []byte {
	src := image.NewRGBA(image.Rect(0, 0, 64, 64))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: 85}); err != nil {
		panic(err)
	}
	out := buf.Bytes()
	for len(out) < minBytes {
		var b bytes.Buffer
		_ = jpeg.Encode(&b, src, &jpeg.Options{Quality: 95})
		out = append(out, b.Bytes()...)
	}
	return out
}

func TestOnboardingVisionPhotosUserLine_OneVsMany(t *testing.T) {
	t.Parallel()
	one := onboardingVisionPhotosUserLine(1)
	if !strings.Contains(one, "One close") || strings.Contains(one, "1–3") {
		t.Fatalf("single-photo line: %q", one)
	}
	many := onboardingVisionPhotosUserLine(2)
	if !strings.Contains(many, "1–3") {
		t.Fatalf("multi-photo line: %q", many)
	}
}

func TestOnboardingPhotoQualityTips_PoorOnePhoto(t *testing.T) {
	t.Parallel()
	vi := onboardingPhotoQualityTips("vi", true)
	if len(vi) == 0 || !strings.Contains(vi[0], "1 ảnh chính diện") || strings.Contains(vi[0], "2–3") {
		t.Fatalf("vi poor tips: %v", vi)
	}
	en := onboardingPhotoQualityTips("en", true)
	if len(en) == 0 || !strings.Contains(strings.ToLower(en[0]), "one clear front") {
		t.Fatalf("en poor tips: %v", en)
	}
}

func TestNormalizeOnboardingDisclaimer_ENSingularPhoto(t *testing.T) {
	t.Parallel()
	one := normalizeOnboardingDisclaimer("", "en", 1)
	if strings.Contains(strings.ToLower(one), "photos") {
		t.Fatalf("single-photo default: %q", one)
	}
	if !strings.Contains(one, "the photo") {
		t.Fatalf("single-photo default: %q", one)
	}
	two := normalizeOnboardingDisclaimer("", "en", 2)
	if !strings.Contains(two, "photos") {
		t.Fatalf("multi-photo default: %q", two)
	}
	fromModel := normalizeOnboardingDisclaimer("Friendly read from photos, not a diagnosis.", "en", 1)
	if strings.Contains(strings.ToLower(fromModel), "photos") {
		t.Fatalf("singularized model disclaimer: %q", fromModel)
	}
}

func TestFallbackOnboardingCoachingNotes_ENSingularPhoto(t *testing.T) {
	t.Parallel()
	vision := &dto.OnboardingSkinAnalyzeResponse{
		SkinTypeGuess:  "combination",
		UndertoneGuess: "warm",
		MainConcerns:   []string{"comedones"},
	}
	one := fallbackOnboardingCoachingNotes(vision, "en", 1)
	if strings.Contains(one, "Soft read from photos only") {
		t.Fatalf("single image fallback: %q", one)
	}
	if !strings.Contains(one, "Soft read from the photo only") {
		t.Fatalf("single image fallback: %q", one)
	}
	two := fallbackOnboardingCoachingNotes(vision, "en", 2)
	if !strings.Contains(two, "Soft read from photos only") {
		t.Fatalf("two images fallback: %q", two)
	}
}

func TestOnboardingVisionPass_AcceptsSingleImage(t *testing.T) {
	var lastBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("path %s", r.URL.Path)
		}
		payload, _ := io.ReadAll(r.Body)
		lastBody = string(payload)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + jsonQuote(mockOnboardingVisionResponseJSON()) + `}}]}`))
	}))
	defer srv.Close()
	restore := openai.SetChatCompletionsURLForTest(srv.URL + "/v1/chat/completions")
	defer restore()

	cfg := &config.Config{OpenAI: config.OpenAIConfig{APIKey: "sk-test", VisionModel: "gpt-4o"}}
	imgs := []ImageBytes{{Data: onboardingTestJPEG(1024)}}
	out, unreadable, err := onboardingVisionPass(context.Background(), cfg, srv.Client(), imgs, "vi", "gpt-4o", OnboardingCoachUserAnswers{}, OnboardingSkinAnalyzeHooks{})
	if err != nil || unreadable.active() {
		t.Fatalf("vision: err=%v unreadable=%+v", err, unreadable)
	}
	if out == nil || out.SkinTypeGuess == "" {
		t.Fatalf("got %+v", out)
	}
	if !strings.Contains(lastBody, "One close") {
		snip := lastBody
		if len(snip) > 200 {
			snip = snip[:200]
		}
		t.Fatalf("vision user prompt should mention single photo, body snippet: %s", snip)
	}
}
