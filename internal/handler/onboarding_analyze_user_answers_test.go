package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/platform/openai"
	"github.com/dadiary/backend/internal/service/ai"
	"github.com/gofiber/fiber/v2"
)

func TestAnalyzeSkinPrePhotoAnswersReachCoach(t *testing.T) {
	var mu sync.Mutex
	var coachBodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/chat/completions":
			payload, _ := io.ReadAll(r.Body)
			body := mockOnboardingVisionJSON()
			if !strings.Contains(string(payload), "image_url") {
				mu.Lock()
				coachBodies = append(coachBodies, string(payload))
				mu.Unlock()
				body = mockOnboardingCoachJSON()
			}
			raw, _ := json.Marshal(body)
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + string(raw) + `}}]}`))
		case "/v1/messages":
			payload, _ := io.ReadAll(r.Body)
			mu.Lock()
			coachBodies = append(coachBodies, string(payload))
			mu.Unlock()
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

	withFields := postAnalyzeMultipart(t, app, multipartFields{
		images:        []analyzeImage{{filename: "a.jpg", size: 0}},
		locale:        "vi",
		goal:          "clear_acne",
		concerns:      "acne,bogus_concern,hyperpigmentation",
		skinTypeSelf: "dry",
	})
	if withFields != fiber.StatusOK {
		t.Fatalf("with fields status %d", withFields)
	}
	mu.Lock()
	combined := strings.Join(coachBodies, "\n")
	mu.Unlock()
	if !strings.Contains(combined, "USER_ANSWERS") || !strings.Contains(combined, "giảm mụn") || !strings.Contains(combined, "da khô") {
		t.Fatalf("coach must include validated answers: %q", combined)
	}
	if strings.Contains(combined, "bogus_concern") {
		t.Fatal("unknown concern must be dropped")
	}

	coachBodies = nil
	without := postAnalyzeMultipart(t, app, multipartFields{
		images: []analyzeImage{{filename: "b.jpg", size: 0}},
		locale: "vi",
	})
	if without != fiber.StatusOK {
		t.Fatalf("without fields status %d", without)
	}
	mu.Lock()
	combined = strings.Join(coachBodies, "\n")
	mu.Unlock()
	if strings.Contains(combined, "USER_ANSWERS") {
		t.Fatalf("legacy request must not add USER_ANSWERS: %q", combined)
	}
}

type multipartFields struct {
	images        []analyzeImage
	locale        string
	goal          string
	concerns      string
	skinTypeSelf string
}

func postAnalyzeMultipart(t *testing.T, app *fiber.App, f multipartFields) int {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for _, img := range f.images {
		part, err := w.CreateFormFile("images", img.filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(handlerTestJPEG(2048)); err != nil {
			t.Fatal(err)
		}
	}
	writeField := func(k, v string) {
		if v != "" {
			if err := w.WriteField(k, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	writeField("locale", f.locale)
	writeField("goal", f.goal)
	writeField("concerns", f.concerns)
	writeField("skin_type_self", f.skinTypeSelf)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPost, "/analyze", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	return res.StatusCode
}