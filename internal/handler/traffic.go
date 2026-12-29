package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/middleware"
	"github.com/dadiary/backend/internal/traffic"
	trafficuc "github.com/dadiary/backend/internal/usecase/traffic"
	"github.com/dadiary/backend/pkg/response"
	"github.com/gofiber/fiber/v2"
)

const trafficMaxBodyBytes = 4 * 1024

// Per-IP is generous because mobile carriers put many visitors behind one
// address. The process-wide cap bounds what a spoofed or rotating address can do.
const (
	trafficIPRateMax     = 120
	trafficGlobalRateMax = 1200
	trafficRateWindow    = time.Minute
)

// TrafficHandler serves POST /api/v1/analytics/events.
type TrafficHandler struct {
	svc *trafficuc.Service
}

// NewTrafficHandler constructs the handler.
func NewTrafficHandler(svc *trafficuc.Service) *TrafficHandler {
	return &TrafficHandler{svc: svc}
}

// trafficEventHandlers is the route chain. Bots are answered first so they do
// not spend the rate budget of real visitors.
func trafficEventHandlers(h *TrafficHandler, ipMax, globalMax int, window time.Duration) []fiber.Handler {
	return []fiber.Handler{
		ignoreBots,
		middleware.ClientIPLimiter(ipMax, window),
		middleware.FunnelEventGlobalLimiter(globalMax, window),
		h.Log,
	}
}

func ignoreBots(c *fiber.Ctx) error {
	if traffic.IsBot(c.Get(fiber.HeaderUserAgent)) {
		return c.SendStatus(fiber.StatusNoContent)
	}
	return c.Next()
}

// Log records one event and answers 204. No auth is read.
func (h *TrafficHandler) Log(c *fiber.Ctx) error {
	// The raw body: a compressed one is not expanded on this public route.
	raw := c.Request().Body()
	if len(raw) > trafficMaxBodyBytes {
		return response.Error(c, fiber.StatusBadRequest, "invalid_event", "body is too large")
	}
	// Content-Type is ignored so navigator.sendBeacon can post text/plain,
	// which needs no CORS preflight.
	var body dto.TrafficEventRequest
	if err := json.Unmarshal(raw, &body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_json", "body must be valid JSON")
	}
	if err := h.svc.Record(c.UserContext(), body); err != nil {
		var invalid *trafficuc.ValidationError
		if errors.As(err, &invalid) {
			return response.Error(c, fiber.StatusBadRequest, "invalid_event", invalid.Message)
		}
		slog.Warn("traffic_event_insert_failed", "err", err)
		return response.Error(c, fiber.StatusInternalServerError, "event_error", "could not record event")
	}
	return c.SendStatus(fiber.StatusNoContent)
}
