package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/platform/openai"
)

func TestOnboardingSkinAnalyze_VisionRefusalField_InsufficientScrub(t *testing.T) {
	runOnboardingUnreadableVisionCase(t, onboardingOpenAIVisionHTTPBody("", "I can't analyze this image.", ""), "refusal")
}

func TestOnboardingSkinAnalyze_VisionApologyText_InsufficientScrub(t *testing.T) {
	runOnboardingUnreadableVisionCase(t, onboardingOpenAIVisionHTTPBody("I'm sorry, I can't help with that.", "", ""), "refusal")
}

func TestOnboardingSkinAnalyze_VisionEmptyContent_InsufficientScrub(t *testing.T) {
	runOnboardingUnreadableVisionCase(t, onboardingOpenAIVisionHTTPBody("", "", ""), "empty")
}

func TestOnboardingSkinAnalyze_VisionInvalidJSON_InsufficientScrub(t *testing.T) {
	runOnboardingUnreadableVisionCase(t, onboardingOpenAIVisionHTTPBody(`{broken`, "", ""), "parse")
}

func TestOnboardingSkinAnalyze_VisionLengthTruncated_LogsFinishReason(t *testing.T) {
	var buf bytes.Buffer
	h := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	old := slog.Default()
	slog.SetDefault(slog.New(h))
	t.Cleanup(func() { slog.SetDefault(old) })

	truncated := `{"skin_observations":{"overall_skin_type":"oily"`
	runOnboardingUnreadableVisionCase(t, onboardingOpenAIVisionHTTPBody(truncated, "", "length"), "parse")
	logs := buf.String()
	if !strings.Contains(logs, "onboarding_vision_unreadable") {
		t.Fatalf("missing warn log: %s", logs)
	}
	if !strings.Contains(logs, "finish_reason=length") && !strings.Contains(logs, `"finish_reason":"length"`) {
		t.Fatalf("finish_reason not logged: %s", logs)
	}
	if !strings.Contains(logs, "reason=parse") {
		t.Fatalf("reason parse not logged: %s", logs)
	}
}

func TestOnboardingSkinAnalyze_VisionContentFilter_InsufficientScrub(t *testing.T) {
	runOnboardingUnreadableVisionCase(t, onboardingOpenAIVisionHTTPBody("", "", "content_filter"), "content_filter")
}

func TestOnboardingSkinAnalyze_OpenAI500StillErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/chat/completions" {
			http.Error(w, "fail", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	restore := openai.SetChatCompletionsURLForTest(srv.URL + "/v1/chat/completions")
	defer restore()

	cfg := &config.Config{OpenAI: config.OpenAIConfig{APIKey: "sk-test", VisionModel: "gpt-4o"}}
	imgs := []ImageBytes{{Data: onboardingTestJPEG(1024)}}
	_, err := OnboardingSkinAnalyze(context.Background(), cfg, srv.Client(), imgs, "vi", OnboardingCoachUserAnswers{})
	if err == nil {
		t.Fatal("expected transport error")
	}
}

func TestOnboardingSkinAnalyze_PoorPhotoVisionSkipsCoach(t *testing.T) {
	var coachCalls atomic.Int32
	poorVision := strings.Replace(mockOnboardingVisionResponseJSON(), `"photo_quality": "good"`, `"photo_quality": "poor"`, 1)
	srv := newOnboardingAnalyzeStubServer(t, &coachCalls, poorVision, "")
	defer srv.Close()
	out := runOnboardingAnalyzeOnStub(t, srv, "vi")
	if coachCalls.Load() != 0 {
		t.Fatalf("coach calls %d", coachCalls.Load())
	}
	if out.PhotoQuality.Sufficient {
		t.Fatal("expected insufficient")
	}
	if !strings.Contains(out.ModelUsed, "coach=skipped") {
		t.Fatalf("model_used %q", out.ModelUsed)
	}
}

func TestOnboardingSkinAnalyze_GoodPhotoCallsCoachOnce(t *testing.T) {
	var coachCalls atomic.Int32
	srv := newOnboardingAnalyzeStubServer(t, &coachCalls, mockOnboardingVisionResponseJSON(), mockOnboardingCoachResponseJSON())
	defer srv.Close()
	runOnboardingAnalyzeOnStub(t, srv, "vi")
	if coachCalls.Load() != 1 {
		t.Fatalf("coach calls %d want 1", coachCalls.Load())
	}
}

func runOnboardingUnreadableVisionCase(t *testing.T, visionHTTPBody string, wantReasonSubstring string) {
	t.Helper()
	var coachCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/chat/completions":
			_, _ = io.ReadAll(r.Body)
			_, _ = w.Write([]byte(visionHTTPBody))
		case "/v1/messages":
			coachCalls.Add(1)
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":` + jsonQuote(mockOnboardingCoachResponseJSON()) + `}]}`))
		default:
			t.Fatalf("path %s", r.URL.Path)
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
		OpenAI:    config.OpenAIConfig{APIKey: "sk-test", VisionModel: "gpt-4o"},
		Anthropic: config.AnthropicConfig{APIKey: "sk-ant-test", Model: "claude-sonnet-4-20250514"},
	}
	imgs := []ImageBytes{{Data: onboardingTestJPEG(1024)}}
	out, err := OnboardingSkinAnalyze(context.Background(), cfg, srv.Client(), imgs, "vi", OnboardingCoachUserAnswers{})
	if err != nil {
		t.Fatalf("unreadable should succeed: %v", err)
	}
	if coachCalls.Load() != 0 {
		t.Fatalf("coach should not run: %d", coachCalls.Load())
	}
	if out.PhotoQuality.Sufficient || out.PhotoQuality.LimitedReason != PhotoLimitedReasonUnreadable {
		t.Fatalf("photo_quality sufficient=%v reason=%q", out.PhotoQuality.Sufficient, out.PhotoQuality.LimitedReason)
	}
	if !strings.Contains(out.ModelUsed, "|unreadable") {
		t.Fatalf("model_used %q", out.ModelUsed)
	}
	if !strings.Contains(out.CoachingNotes, onboardingUnreadablePhotoTips("vi")[0]) {
		t.Fatalf("coaching %q", out.CoachingNotes)
	}
	assertInsufficientOnboardingReadFieldsScrubbed(t, out)
}

func onboardingOpenAIVisionHTTPBody(content, refusal, finishReason string) string {
	if finishReason == "" {
		finishReason = "stop"
	}
	payload := map[string]any{
		"choices": []map[string]any{
			{
				"finish_reason": finishReason,
				"message": map[string]any{
					"content": content,
					"refusal": refusal,
				},
			},
		},
	}
	b, _ := json.Marshal(payload)
	return string(b)
}

func newOnboardingAnalyzeStubServer(t *testing.T, coachCalls *atomic.Int32, visionJSON, coachJSON string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		payload, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/v1/chat/completions":
			body := visionJSON
			if coachJSON != "" && !strings.Contains(string(payload), "image_url") {
				coachCalls.Add(1)
				body = coachJSON
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + jsonQuote(body) + `}}]}`))
		case "/v1/messages":
			if coachJSON == "" {
				http.Error(w, "unexpected coach", http.StatusInternalServerError)
				return
			}
			coachCalls.Add(1)
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":` + jsonQuote(coachJSON) + `}]}`))
		default:
			t.Fatalf("path %s", r.URL.Path)
		}
	}))
}

func runOnboardingAnalyzeOnStub(t *testing.T, srv *httptest.Server, locale string) *dto.OnboardingSkinAnalyzeResponse {
	t.Helper()
	prevAnthropic := anthropicMessagesURL
	anthropicMessagesURL = srv.URL + "/v1/messages"
	defer func() { anthropicMessagesURL = prevAnthropic }()
	restore := openai.SetChatCompletionsURLForTest(srv.URL + "/v1/chat/completions")
	defer restore()

	cfg := &config.Config{
		AI:        config.AIConfig{PrimaryProvider: "anthropic"},
		OpenAI:    config.OpenAIConfig{APIKey: "sk-test", VisionModel: "gpt-4o"},
		Anthropic: config.AnthropicConfig{APIKey: "sk-ant-test", Model: "claude-sonnet-4-20250514"},
	}
	imgs := []ImageBytes{{Data: onboardingTestJPEG(1024)}}
	out, err := OnboardingSkinAnalyze(context.Background(), cfg, srv.Client(), imgs, locale, OnboardingCoachUserAnswers{})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
