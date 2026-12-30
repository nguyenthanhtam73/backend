package handler

import (
	"log/slog"
	"strconv"

	retentionuc "github.com/dadiary/backend/internal/usecase/retention"
	"github.com/dadiary/backend/pkg/response"
	"github.com/gofiber/fiber/v2"
)

// AdminRetentionHandler serves GET /api/v1/admin/retention-stats.
type AdminRetentionHandler struct {
	svc *retentionuc.Service
}

// NewAdminRetentionHandler constructs the handler.
func NewAdminRetentionHandler(svc *retentionuc.Service) *AdminRetentionHandler {
	return &AdminRetentionHandler{svc: svc}
}

// Get handles GET /api/v1/admin/retention-stats?weeks=1..52 (default 12).
// Must run after RequireAccessJWT and RequireAdmin.
func (h *AdminRetentionHandler) Get(c *fiber.Ctx) error {
	if h == nil || h.svc == nil {
		return response.Error(c, fiber.StatusServiceUnavailable, "service_unavailable", "admin retention stats unavailable")
	}
	weeks, err := strconv.Atoi(c.Query("weeks", strconv.Itoa(retentionuc.DefaultWeeks)))
	if err != nil || weeks < 1 || weeks > retentionuc.MaxWeeks {
		return response.Error(c, fiber.StatusBadRequest, "invalid_weeks", "weeks must be between 1 and 52")
	}
	out, err := h.svc.Report(c.UserContext(), weeks)
	if err != nil {
		slog.Error("admin_retention_stats_failed", "err", err)
		return response.Error(c, fiber.StatusInternalServerError, "retention_stats_error", "could not load retention stats")
	}
	return response.JSON(c, fiber.StatusOK, out)
}
