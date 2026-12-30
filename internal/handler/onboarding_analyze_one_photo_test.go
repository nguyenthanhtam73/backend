package handler

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/platform/openai"
	"github.com/dadiary/backend/internal/service/ai"
	"github.com/gofiber/fiber/v2"
)

func handlerTestJPEG(minBytes int) []byte {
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

func mockOnboardingVisionJSON() string {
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
  "detailed_observations": "Skin looks calm on the photo.",
  "main_concerns": ["closed comedones"],
  "skin_tone": "medium",
  "undertone": "warm",
  "photo_quality": "good",
  "severity_level": "mild",
  "primary_regions": ["cheeks"],
  "concern_types": ["comedones"],
  "phase": "can_add_active",
  "summary": "Calm skin."
}`
}

func mockOnboardingCoachJSON() string {
	return `{"coaching_notes":"Overall your skin looks balanced.\n\nStart simple: gentle cleanser + moisturizer."}`
}

func TestAnalyzeSkinAcceptsOnePhoto(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/chat/completions":
			payload, _ := io.ReadAll(r.Body)
			body := mockOnboardingVisionJSON()
			if !strings.Contains(string(payload), "image_url") {
				body = mockOnboardingCoachJSON()
			}
			raw, _ := json.Marshal(body)
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + string(raw) + `}}]}`))
		case "/v1/messages":
			raw, _ := json.Marshal(mockOnboardingCoachJSON())
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":` + string(raw) + `}]}`))
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	defer openai.SetChatCompletionsURLForTest(srv.URL + "/v1/chat/completions")()
	defer ai.SetAnthropicMessagesURLForTest(srv.URL + "/v1/messages")()

	cfg := &config.Config{
		Upload:    config.UploadConfig{MaxMB: 10},
		AI:        config.AIConfig{PrimaryProvider: "anthropic"},
		OpenAI:    config.OpenAIConfig{APIKey: "sk-test", VisionModel: "gpt-4o", Model: "gpt-4o"},
		Anthropic: config.AnthropicConfig{APIKey: "sk-ant-test", Model: "claude-sonnet-4-20250514"},
	}
	h := NewOnboardingAnalyzeHandler(cfg)
	h.httpClient = srv.Client()
	app := fiber.New(fiber.Config{BodyLimit: 100 * 1024 * 1024})
	app.Post("/analyze", h.AnalyzeSkin)

	status, body := postAnalyzeSuccess(t, app, []analyzeImage{{filename: "front.jpg", size: 0}})
	if status != fiber.StatusOK {
		t.Fatalf("status %d body %s", status, string(body))
	}
	var envelope struct {
		Success bool                              `json:"success"`
		Data    dto.OnboardingSkinAnalyzeResponse `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("decode: %v raw %s", err, string(body))
	}
	if !envelope.Success {
		t.Fatal("expected success envelope")
	}
	if envelope.Data.SkinTypeGuess == "" {
		t.Fatalf("missing skin type: %+v", envelope.Data)
	}
	if strings.TrimSpace(envelope.Data.CoachingNotes) == "" {
		t.Fatalf("missing coaching notes: %+v", envelope.Data)
	}
}

func postAnalyzeSuccess(t *testing.T, app *fiber.App, images []analyzeImage) (int, []byte) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for _, img := range images {
		part, err := w.CreateFormFile("images", img.filename)
		if err != nil {
			t.Fatalf("create form file %s: %v", img.filename, err)
		}
		payload := handlerTestJPEG(img.size)
		if img.size <= 0 {
			payload = handlerTestJPEG(2048)
		}
		if _, err := part.Write(payload); err != nil {
			t.Fatalf("write %s: %v", img.filename, err)
		}
	}
	if err := w.WriteField("locale", "en"); err != nil {
		t.Fatalf("write locale: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, "/analyze", &body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return res.StatusCode, raw
}
