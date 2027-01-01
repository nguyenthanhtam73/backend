package middleware

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

func TestOnboardingAnalyzePerKeyLimiter_RailwayXRealIPSameBucketDespiteXFFHop(t *testing.T) {
	perKey := OnboardingAnalyzePerKeyLimiter(5, time.Hour)
	app := fiber.New()
	app.Post("/", perKey, func(c *fiber.Ctx) error { return c.SendStatus(http.StatusOK) })

	realIP := "198.51.100.10"
	for i := 0; i < 5; i++ {
		xff := fmt.Sprintf("%s, 203.0.113.%d", realIP, i)
		if code := postRailway(app, realIP, xff); code != http.StatusOK {
			t.Fatalf("req %d: %d", i, code)
		}
	}
	if code := postRailway(app, realIP, realIP+", 203.0.113.99"); code != http.StatusTooManyRequests {
		t.Fatalf("6th same X-Real-IP: %d", code)
	}
}

func TestOnboardingAnalyzePerKeyLimiter_DifferentXRealIPDifferentBuckets(t *testing.T) {
	perKey := OnboardingAnalyzePerKeyLimiter(5, time.Hour)
	app := fiber.New()
	app.Post("/", perKey, func(c *fiber.Ctx) error { return c.SendStatus(http.StatusOK) })

	for i := 0; i < 5; i++ {
		if code := postRailway(app, "192.0.2.10", "192.0.2.10, 1.1.1.1"); code != http.StatusOK {
			t.Fatal(i)
		}
	}
	if code := postRailway(app, "192.0.2.11", "192.0.2.11, 1.1.1.1"); code != http.StatusOK {
		t.Fatalf("different X-Real-IP: %d", code)
	}
}

func TestOnboardingAnalyzePerKeyLimiter_NoXRealIPFallsBackToPeerIP(t *testing.T) {
	perKey := OnboardingAnalyzePerKeyLimiter(5, time.Hour)
	app := fiber.New()
	app.Post("/", perKey, func(c *fiber.Ctx) error { return c.SendStatus(http.StatusOK) })

	for i := 0; i < 5; i++ {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.Header.Set("X-Forwarded-For", "203.0.113.1, 10.0.0.1")
		resp, err := app.Test(req, 5000)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("req %d: %d", i, resp.StatusCode)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("X-Forwarded-For", "203.0.113.2, 10.0.0.2")
	resp, err := app.Test(req, 5000)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("peer IP bucket: %d", resp.StatusCode)
	}
}

func TestOnboardingAnalyzeLimiter_PerKeyBeforeGlobal_PerKey429NotGlobal(t *testing.T) {
	perKey := OnboardingAnalyzePerKeyLimiter(2, time.Hour)
	global := OnboardingAnalyzeGlobalAnonLimiter(3, time.Hour)
	app := fiber.New()
	app.Post("/", perKey, global, func(c *fiber.Ctx) error { return c.SendStatus(http.StatusOK) })

	for i := 0; i < 6; i++ {
		_ = postRailway(app, "192.0.2.10", "192.0.2.10, 203.0.113.1")
	}
	if code := postRailway(app, "192.0.2.20", "192.0.2.20, 203.0.113.2"); code != http.StatusOK {
		t.Fatalf("different IP should not inherit global cap from per-key 429s: %d", code)
	}
}

func TestOnboardingAnalyzeGlobalAnonLimiter_LoggedInSkipsGlobal(t *testing.T) {
	perKey := OnboardingAnalyzePerKeyLimiter(1, time.Hour)
	global := OnboardingAnalyzeGlobalAnonLimiter(1, time.Hour)
	app := fiber.New()
	uid := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	auth := func(c *fiber.Ctx) error {
		if c.Get("X-Auth-Test") == "user" {
			c.Locals(LocalsUserID, uid)
		}
		return c.Next()
	}
	app.Post("/", auth, perKey, global, func(c *fiber.Ctx) error { return c.SendStatus(http.StatusOK) })

	if code := postRailway(app, "192.0.2.1", "192.0.2.1"); code != http.StatusOK {
		t.Fatalf("anon: %d", code)
	}
	if code := postRailway(app, "192.0.2.2", "192.0.2.2"); code != http.StatusTooManyRequests {
		t.Fatalf("global cap: %d", code)
	}
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("X-Real-IP", "192.0.2.2")
	req.Header.Set("X-Auth-Test", "user")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("logged-in should skip global cap: %d", resp.StatusCode)
	}
}

func TestOnboardingAnalyzeGlobalAnonLimiter_Cap(t *testing.T) {
	perKey := OnboardingAnalyzePerKeyLimiter(100, time.Hour)
	global := OnboardingAnalyzeGlobalAnonLimiter(2, time.Hour)
	app := fiber.New()
	app.Post("/", perKey, global, func(c *fiber.Ctx) error { return c.SendStatus(http.StatusOK) })
	for _, ip := range []string{"192.0.2.1", "192.0.2.2"} {
		if code := postRailway(app, ip, ip); code != http.StatusOK {
			t.Fatalf("%s: %d", ip, code)
		}
	}
	resp := postRailwayResponse(app, "192.0.2.99", "192.0.2.99")
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("global cap: %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatal(err)
	}
	if env.Error.Code != "rate_limited" {
		t.Fatalf("code %q", env.Error.Code)
	}
	if env.Error.Message != onboardingAnalyzeRateLimitMessage {
		t.Fatalf("message %q", env.Error.Message)
	}
	if !bytes.Contains(body, []byte("Bạn thử lại sau ít phút nhé")) {
		t.Fatalf("message %s", body)
	}
}

func postRailway(app *fiber.App, realIP, xff string) int {
	return postRailwayResponse(app, realIP, xff).StatusCode
}

func postRailwayResponse(app *fiber.App, realIP, xff string) *http.Response {
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("X-Real-IP", realIP)
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	resp, err := app.Test(req, 5000)
	if err != nil {
		panic(err)
	}
	return resp
}
