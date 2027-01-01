package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

func TestOnboardingAnalyzePerKeyLimiter_SeparateBucketsAndSixth429(t *testing.T) {
	perKey := OnboardingAnalyzePerKeyLimiter(5, time.Hour)
	app := fiber.New()
	app.Post("/", perKey, func(c *fiber.Ctx) error { return c.SendStatus(http.StatusOK) })

	for i := 0; i < 5; i++ {
		if code := postWithXFF(app, "203.0.113.1, 198.51.100.10"); code != http.StatusOK {
			t.Fatalf("req %d: %d", i, code)
		}
	}
	if code := postWithXFF(app, "203.0.113.1, 198.51.100.10"); code != http.StatusTooManyRequests {
		t.Fatalf("6th same IP: %d", code)
	}
	if code := postWithXFF(app, "203.0.113.2, 198.51.100.11"); code != http.StatusOK {
		t.Fatal("different last XFF should be separate bucket")
	}
}

func TestOnboardingAnalyzePerKeyLimiter_XRealIPIgnored(t *testing.T) {
	perKey := OnboardingAnalyzePerKeyLimiter(5, time.Hour)
	app := fiber.New()
	app.Post("/", perKey, func(c *fiber.Ctx) error { return c.SendStatus(http.StatusOK) })
	xff := "1.1.1.1, 192.0.2.44"
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.Header.Set("X-Forwarded-For", xff)
		req.Header.Set("X-Real-IP", "10.0.0.99")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("req %d: %d", i, resp.StatusCode)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("X-Forwarded-For", xff)
	req.Header.Set("X-Real-IP", "10.0.0.1")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("bucket uses last XFF not X-Real-IP: %d", resp.StatusCode)
	}
}

func TestOnboardingAnalyzePerKeyLimiter_SpoofedLeadingXFFSameLast(t *testing.T) {
	perKey := OnboardingAnalyzePerKeyLimiter(5, time.Hour)
	app := fiber.New()
	app.Post("/", perKey, func(c *fiber.Ctx) error { return c.SendStatus(http.StatusOK) })
	for i := 0; i < 5; i++ {
		if code := postWithXFF(app, "8.8.8.8, 192.0.2.55"); code != http.StatusOK {
			t.Fatal(i)
		}
	}
	if code := postWithXFF(app, "9.9.9.9, 192.0.2.55"); code != http.StatusTooManyRequests {
		t.Fatalf("same last XFF shares bucket: %d", code)
	}
}

func TestOnboardingAnalyzeGlobalAnonLimiter_Cap(t *testing.T) {
	global := OnboardingAnalyzeGlobalAnonLimiter(2, time.Hour)
	perKey := OnboardingAnalyzePerKeyLimiter(100, time.Hour)
	app := fiber.New()
	app.Post("/", global, perKey, func(c *fiber.Ctx) error { return c.SendStatus(http.StatusOK) })
	for _, xff := range []string{"192.0.2.1", "192.0.2.2"} {
		if code := postWithXFF(app, xff); code != http.StatusOK {
			t.Fatalf("%s: %d", xff, code)
		}
	}
	resp := postWithXFFResponse(app, "192.0.2.99")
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
	if !bytes.Contains(body, []byte("Bạn thử lại sau ít phút nhé")) {
		t.Fatalf("message %s", body)
	}
}

func postWithXFF(app *fiber.App, xff string) int {
	resp := postWithXFFResponse(app, xff)
	return resp.StatusCode
}

func postWithXFFResponse(app *fiber.App, xff string) *http.Response {
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("X-Forwarded-For", xff)
	resp, err := app.Test(req)
	if err != nil {
		panic(err)
	}
	return resp
}
