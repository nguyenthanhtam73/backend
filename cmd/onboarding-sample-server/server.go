package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/service/ai"
	"github.com/gofiber/fiber/v2"
)

const maxRuns int32 = 30

type analyzeOutcome struct {
	out       *dto.OnboardingSkinAnalyzeResponse
	rawVision json.RawMessage
}

type analyzeFunc func(ctx context.Context, cfg *config.Config, httpClient *http.Client, images []ai.ImageBytes, localeRaw string, answers ai.OnboardingCoachUserAnswers) (analyzeOutcome, error)

type sampleServer struct {
	cfg        *config.Config
	batchToken string
	httpClient *http.Client
	analyze    analyzeFunc

	runLimit     int32 // 0 => maxRuns (tests may lower)
	reservedRuns atomic.Int32
	runSerial    atomic.Uint64
	onShutdown   func()
	shutdownOnce sync.Once
}

func newSampleServer(cfg *config.Config, batchToken string, analyze analyzeFunc) *sampleServer {
	if analyze == nil {
		analyze = productionAnalyzeWithDebug
	}
	return &sampleServer{
		cfg:        cfg,
		batchToken: batchToken,
		httpClient: &http.Client{Timeout: 6 * time.Minute},
		analyze:    analyze,
	}
}

func productionAnalyzeWithDebug(
	ctx context.Context,
	cfg *config.Config,
	httpClient *http.Client,
	images []ai.ImageBytes,
	localeRaw string,
	answers ai.OnboardingCoachUserAnswers,
) (analyzeOutcome, error) {
	var raw json.RawMessage
	out, err := ai.OnboardingSkinAnalyzeWithHooks(ctx, cfg, httpClient, images, localeRaw, answers, ai.OnboardingSkinAnalyzeHooks{
		VisionModelJSON: func(b json.RawMessage) { raw = b },
	})
	if err != nil {
		return analyzeOutcome{}, err
	}
	return analyzeOutcome{out: out, rawVision: raw}, nil
}

func (s *sampleServer) effectiveRunLimit() int32 {
	if s.runLimit > 0 {
		return s.runLimit
	}
	return maxRuns
}

// tryReserveRunSlot increments the reserved run count up to the cap using CAS.
func (s *sampleServer) tryReserveRunSlot() bool {
	limit := s.effectiveRunLimit()
	for {
		cur := s.reservedRuns.Load()
		if cur >= limit {
			return false
		}
		if s.reservedRuns.CompareAndSwap(cur, cur+1) {
			return true
		}
	}
}

func (s *sampleServer) triggerShutdownIfCapReached() {
	if s.reservedRuns.Load() < s.effectiveRunLimit() {
		return
	}
	s.shutdownOnce.Do(func() {
		if s.onShutdown != nil {
			s.onShutdown()
			return
		}
		os.Exit(0)
	})
}

func (s *sampleServer) register(app *fiber.App) {
	app.Get("/api/v1/health", s.handleHealth)
	app.Post("/run", s.handleRun)
}

func (s *sampleServer) handleHealth(c *fiber.Ctx) error {
	return c.Status(fiber.StatusOK).SendString("ok")
}

func (s *sampleServer) handleRun(c *fiber.Ctx) error {
	start := time.Now()
	n := s.runSerial.Add(1)
	status := fiber.StatusOK
	slotReserved := false
	defer func() {
		slog.Info("sample_run", "n", n, "status", status, "ms", time.Since(start).Milliseconds())
		if slotReserved {
			s.triggerShutdownIfCapReached()
		}
	}()

	if !s.authorizeBatch(c) {
		status = fiber.StatusUnauthorized
		return c.Status(status).JSON(fiber.Map{"error": "unauthorized"})
	}
	if !s.tryReserveRunSlot() {
		status = fiber.StatusTooManyRequests
		return c.Status(status).JSON(fiber.Map{"error": "run_limit_exceeded"})
	}
	slotReserved = true

	form, err := c.MultipartForm()
	if err != nil {
		status = fiber.StatusBadRequest
		return c.Status(status).JSON(fiber.Map{"error": "invalid_multipart"})
	}
	defer func() { _ = form.RemoveAll() }()

	files := form.File["image"]
	if len(files) != 1 {
		status = fiber.StatusBadRequest
		return c.Status(status).JSON(fiber.Map{"error": "expected_one_image"})
	}
	fh := files[0]
	maxBytes := int64(10 * 1024 * 1024)
	if s.cfg != nil && s.cfg.Upload.MaxMB > 0 {
		maxBytes = int64(s.cfg.Upload.MaxMB) * 1024 * 1024
	}
	if fh.Size > maxBytes {
		status = fiber.StatusRequestEntityTooLarge
		return c.Status(status).JSON(fiber.Map{"error": "file_too_large"})
	}
	data, err := readMultipartFile(fh)
	if err != nil {
		status = fiber.StatusBadRequest
		return c.Status(status).JSON(fiber.Map{"error": "read_failed"})
	}
	if !looksLikeImage(data) {
		status = fiber.StatusBadRequest
		return c.Status(status).JSON(fiber.Map{"error": "invalid_image"})
	}

	locale := firstFormValue(form, "locale")
	answers := ai.NormalizeOnboardingCoachUserAnswers(
		firstFormValue(form, "goal"),
		firstFormValue(form, "concerns"),
		firstFormValue(form, "skin_type_self"),
	)

	result, err := s.analyze(c.UserContext(), s.cfg, s.httpClient, []ai.ImageBytes{{Data: data}}, locale, answers)
	if err != nil {
		status = fiber.StatusUnprocessableEntity
		return c.Status(status).JSON(fiber.Map{"error": publicAnalyzeError(err)})
	}

	return c.Status(status).JSON(runResponseEnvelope(result))
}

func runResponseEnvelope(result analyzeOutcome) fiber.Map {
	body := fiber.Map{"data": result.out}
	rawField := any(nil)
	if len(result.rawVision) > 0 {
		var asObject any
		if err := json.Unmarshal(result.rawVision, &asObject); err == nil {
			rawField = asObject
		} else {
			rawField = string(result.rawVision)
		}
	}
	body["debug"] = fiber.Map{"raw_vision": rawField}
	return body
}

func (s *sampleServer) authorizeBatch(c *fiber.Ctx) bool {
	if strings.TrimSpace(s.batchToken) == "" {
		return false
	}
	got := strings.TrimSpace(c.Get("X-Batch-Token"))
	if got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.batchToken)) == 1
}

func publicAnalyzeError(err error) string {
	if err == nil {
		return "analysis_failed"
	}
	if strings.Contains(strings.ToLower(err.Error()), "api key") {
		return "openai_not_configured"
	}
	return "analysis_failed"
}

func readMultipartFile(fh *multipart.FileHeader) ([]byte, error) {
	src, err := fh.Open()
	if err != nil {
		return nil, err
	}
	defer src.Close()
	return io.ReadAll(src)
}

func firstFormValue(form *multipart.Form, key string) string {
	if form == nil {
		return ""
	}
	vals := form.Value[key]
	if len(vals) == 0 {
		return ""
	}
	return strings.TrimSpace(vals[0])
}

func looksLikeImage(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	head := data
	if len(head) > 512 {
		head = head[:512]
	}
	mime := http.DetectContentType(head)
	return strings.HasPrefix(mime, "image/")
}

// loadSampleServerConfig loads API AI settings without requiring DB/JWT/R2.
func loadSampleServerConfig() (*config.Config, error) {
	if strings.TrimSpace(os.Getenv("DADIARY_ENV")) == "" {
		_ = os.Setenv("DADIARY_ENV", "development")
	}
	cfg, err := config.Load(".")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.OpenAI.APIKey) == "" {
		return nil, fmt.Errorf("DADIARY_OPENAI_API_KEY is required for onboarding sample runs")
	}
	return cfg, nil
}
