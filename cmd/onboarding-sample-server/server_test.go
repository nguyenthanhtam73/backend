package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/service/ai"
	"github.com/gofiber/fiber/v2"
)

func TestSampleServer_BatchTokenRequired_DoesNotConsumeSlots(t *testing.T) {
	t.Parallel()
	app := fiber.New()
	srv := newSampleServer(&config.Config{}, "secret-token", stubAnalyzeOK)
	srv.runLimit = 1
	srv.onShutdown = func() {}
	srv.register(app)
	img := minimalPNG()

	if code := postRun(app, "secret-token", img); code != http.StatusOK {
		t.Fatalf("authorized: %d", code)
	}
	if code := postRun(app, "wrong", img); code != http.StatusUnauthorized {
		t.Fatalf("bad token: %d", code)
	}
	if code := postRun(app, "", img); code != http.StatusUnauthorized {
		t.Fatalf("missing token: %d", code)
	}
	if srv.reservedRuns.Load() != 1 {
		t.Fatalf("reserved %d want 1", srv.reservedRuns.Load())
	}
}

func TestSampleServer_FailedAnalyzeConsumesSlot(t *testing.T) {
	t.Parallel()
	app := fiber.New()
	srv := newSampleServer(&config.Config{}, "tok", stubAnalyzeErr)
	srv.runLimit = 2
	srv.onShutdown = func() {}
	srv.register(app)
	img := minimalPNG()

	if code := postRun(app, "tok", img); code != http.StatusUnprocessableEntity {
		t.Fatalf("analyze fail: %d", code)
	}
	if code := postRun(app, "tok", img); code != http.StatusUnprocessableEntity {
		t.Fatalf("second fail: %d", code)
	}
	if code := postRun(app, "tok", img); code != http.StatusTooManyRequests {
		t.Fatalf("cap: %d", code)
	}
	if srv.reservedRuns.Load() != 2 {
		t.Fatalf("reserved %d want 2", srv.reservedRuns.Load())
	}
}

func TestTryReserveRunSlot_Concurrent(t *testing.T) {
	const capK int32 = 5
	const workers = 80
	srv := newSampleServer(&config.Config{}, "tok", nil)
	srv.runLimit = capK
	var wg sync.WaitGroup
	var won atomic.Int32
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			if srv.tryReserveRunSlot() {
				won.Add(1)
			}
		}()
	}
	wg.Wait()
	if won.Load() != capK {
		t.Fatalf("reserved %d want %d", won.Load(), capK)
	}
	if srv.reservedRuns.Load() != capK {
		t.Fatalf("counter %d want %d", srv.reservedRuns.Load(), capK)
	}
}

func TestSampleServer_ParallelRequestsRespectCap(t *testing.T) {
	const capK int32 = 5
	const parallel = 40

	release := make(chan struct{})
	var inAnalyze atomic.Int32

	stub := func(ctx context.Context, cfg *config.Config, client *http.Client, images []ai.ImageBytes, locale string, answers ai.OnboardingCoachUserAnswers) (analyzeOutcome, error) {
		_ = ctx
		_ = cfg
		_ = client
		_ = images
		_ = locale
		_ = answers
		inAnalyze.Add(1)
		<-release
		return analyzeOutcome{out: &dto.OnboardingSkinAnalyzeResponse{Summary: "ok"}}, nil
	}

	app := fiber.New()
	srv := newSampleServer(&config.Config{}, "tok", stub)
	srv.runLimit = capK
	srv.onShutdown = func() {}
	srv.register(app)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() { _ = app.Listener(ln) }()
	runURL := "http://" + ln.Addr().String() + "/run"
	img := minimalPNG()

	var wg sync.WaitGroup
	var okCount atomic.Int32
	var limitedCount atomic.Int32
	wg.Add(parallel)
	for i := 0; i < parallel; i++ {
		go func() {
			defer wg.Done()
			code := postRunURL(runURL, "tok", img)
			switch code {
			case http.StatusOK:
				okCount.Add(1)
			case http.StatusTooManyRequests:
				limitedCount.Add(1)
			default:
				t.Errorf("unexpected status %d", code)
			}
		}()
	}

	deadline := time.Now().Add(5 * time.Second)
	for inAnalyze.Load() < capK && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if inAnalyze.Load() < capK {
		t.Fatalf("only %d entered analyze before timeout", inAnalyze.Load())
	}
	close(release)
	wg.Wait()

	if got := inAnalyze.Load(); got != capK {
		t.Fatalf("in analyze %d want %d", got, capK)
	}
	if ok := okCount.Load(); ok != capK {
		t.Fatalf("ok %d want %d", ok, capK)
	}
	wantLimited := int32(parallel) - capK
	if lim := limitedCount.Load(); lim != wantLimited {
		t.Fatalf("limited %d want %d", lim, wantLimited)
	}
	if srv.reservedRuns.Load() != capK {
		t.Fatalf("reserved %d want %d", srv.reservedRuns.Load(), capK)
	}
}

func TestSampleServer_MaxReservedRuns(t *testing.T) {
	if testing.Short() {
		t.Skip("30-run cap smoke; run without -short")
	}
	app := fiber.New()
	srv := newSampleServer(&config.Config{}, "tok", stubAnalyzeOK)
	srv.onShutdown = func() {}
	srv.register(app)
	img := minimalPNG()

	for i := int32(0); i < maxRuns; i++ {
		if code := postRun(app, "tok", img); code != http.StatusOK {
			t.Fatalf("run %d: %d", i, code)
		}
	}
	if code := postRun(app, "tok", img); code != http.StatusTooManyRequests {
		t.Fatalf("cap: %d", code)
	}
}

func TestSampleServer_ResponseIncludesDebugRawVision(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(`{"skin_type_guess":"oily"}`)
	app := fiber.New()
	stub := func(ctx context.Context, cfg *config.Config, client *http.Client, images []ai.ImageBytes, locale string, answers ai.OnboardingCoachUserAnswers) (analyzeOutcome, error) {
		_ = ctx
		_ = cfg
		_ = client
		_ = images
		_ = locale
		_ = answers
		return analyzeOutcome{
			out:       &dto.OnboardingSkinAnalyzeResponse{Summary: "ok", SkinTypeGuess: "oily"},
			rawVision: raw,
		}, nil
	}
	srv := newSampleServer(&config.Config{}, "tok", stub)
	srv.onShutdown = func() {}
	srv.register(app)
	body, contentType := multipartImageBody(minimalPNG())
	req := httptest.NewRequest(http.MethodPost, "/run", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-Batch-Token", "tok")
	resp, err := app.Test(req, 5000)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatal(err)
	}
	if _, ok := decoded["data"]; !ok {
		t.Fatalf("missing data: %s", b)
	}
	dbg, ok := decoded["debug"]
	if !ok {
		t.Fatalf("missing debug: %s", b)
	}
	var dbgObj struct {
		RawVision map[string]any `json:"raw_vision"`
	}
	if err := json.Unmarshal(dbg, &dbgObj); err != nil {
		t.Fatal(err)
	}
	if dbgObj.RawVision["skin_type_guess"] != "oily" {
		t.Fatalf("raw_vision %+v", dbgObj.RawVision)
	}
}

func TestSampleServer_ShutdownWhenCapReached(t *testing.T) {
	t.Parallel()
	var shutdowns atomic.Int32
	app := fiber.New()
	srv := newSampleServer(&config.Config{}, "tok", stubAnalyzeOK)
	srv.runLimit = 1
	srv.onShutdown = func() { shutdowns.Add(1) }
	srv.register(app)
	img := minimalPNG()

	if code := postRun(app, "tok", img); code != http.StatusOK {
		t.Fatalf("run: %d", code)
	}
	if shutdowns.Load() != 1 {
		t.Fatalf("shutdown hook calls %d", shutdowns.Load())
	}
}

func postRun(app *fiber.App, token string, img []byte) int {
	body, contentType := multipartImageBody(img)
	req := httptest.NewRequest(http.MethodPost, "/run", body)
	req.Header.Set("Content-Type", contentType)
	if token != "" {
		req.Header.Set("X-Batch-Token", token)
	}
	resp, err := app.Test(req, 5000)
	if err != nil {
		panic(err)
	}
	return resp.StatusCode
}

func postRunURL(url, token string, img []byte) int {
	body, contentType := multipartImageBody(img)
	req, err := http.NewRequest(http.MethodPost, url, body)
	if err != nil {
		panic(err)
	}
	req.Header.Set("Content-Type", contentType)
	if token != "" {
		req.Header.Set("X-Batch-Token", token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func multipartImageBody(img []byte) (*bytes.Buffer, string) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("image", "face.png")
	if err != nil {
		panic(err)
	}
	if _, err := part.Write(img); err != nil {
		panic(err)
	}
	_ = w.WriteField("locale", "vi")
	if err := w.Close(); err != nil {
		panic(err)
	}
	return &buf, w.FormDataContentType()
}

func stubAnalyzeOK(ctx context.Context, cfg *config.Config, client *http.Client, images []ai.ImageBytes, locale string, answers ai.OnboardingCoachUserAnswers) (analyzeOutcome, error) {
	_ = ctx
	_ = cfg
	_ = client
	_ = images
	_ = locale
	_ = answers
	return analyzeOutcome{
		out:       &dto.OnboardingSkinAnalyzeResponse{Summary: "ok", Issues: []dto.OnboardingSkinIssue{}},
		rawVision: json.RawMessage(`{"summary":"ok"}`),
	}, nil
}

func stubAnalyzeErr(ctx context.Context, cfg *config.Config, client *http.Client, images []ai.ImageBytes, locale string, answers ai.OnboardingCoachUserAnswers) (analyzeOutcome, error) {
	_ = ctx
	_ = cfg
	_ = client
	_ = images
	_ = locale
	_ = answers
	return analyzeOutcome{}, errors.New("analysis_failed")
}

func minimalPNG() []byte {
	return []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
		0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
		0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
		0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
		0x42, 0x60, 0x82,
	}
}
