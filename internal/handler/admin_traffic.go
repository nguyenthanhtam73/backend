package handler

import (
	"log/slog"

	trafficuc "github.com/dadiary/backend/internal/usecase/traffic"
	"github.com/dadiary/backend/pkg/response"
	"github.com/gofiber/fiber/v2"
)

// AdminTrafficHandler serves GET /api/v1/admin/traffic-stats.
type AdminTrafficHandler struct {
	svc *trafficuc.Service
}

// NewAdminTrafficHandler constructs the handler.
func NewAdminTrafficHandler(svc *trafficuc.Service) *AdminTrafficHandler {
	return &AdminTrafficHandler{svc: svc}
}

// Get handles GET /api/v1/admin/traffic-stats?days=7|30 (default 7).
// Must run after RequireAccessJWT and RequireAdmin.
func (h *AdminTrafficHandler) Get(c *fiber.Ctx) error {
	if h == nil || h.svc == nil {
		return response.Error(c, fiber.StatusServiceUnavailable, "service_unavailable", "admin traffic stats unavailable")
	}
	var days int
	switch c.Query("days", "7") {
	case "7":
		days = 7
	case "30":
		days = 30
	default:
		return response.Error(c, fiber.StatusBadRequest, "invalid_days", "days must be 7 or 30")
	}
	out, err := h.svc.Stats(c.UserContext(), days)
	if err != nil {
		slog.Error("admin_traffic_stats_failed", "err", err)
		return response.Error(c, fiber.StatusInternalServerError, "traffic_stats_error", "could not load traffic stats")
	}
	return response.JSON(c, fiber.StatusOK, out)
}
