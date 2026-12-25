package handler

import (
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/middleware"
	paymentuc "github.com/dadiary/backend/internal/usecase/payment"
	"github.com/dadiary/backend/pkg/response"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// PaymentSePayHandler exposes SePay checkout + IPN webhook.
type PaymentSePayHandler struct {
	svc *paymentuc.Service
}

// NewPaymentSePayHandler constructs the handler.
func NewPaymentSePayHandler(svc *paymentuc.Service) *PaymentSePayHandler {
	return &PaymentSePayHandler{svc: svc}
}

// CreateCheckout handles POST /api/v1/payment/sepay/checkout (JWT).
// Persists payment_orders, returns checkout_url + signed form_fields for the FE.
func (h *PaymentSePayHandler) CreateCheckout(c *fiber.Ctx) error {
	if h == nil || h.svc == nil {
		return response.Error(c, fiber.StatusServiceUnavailable, "service_unavailable", "payment unavailable")
	}
	uid := middleware.UserIDFromLocals(c)
	if uid == uuid.Nil {
		return response.Error(c, fiber.StatusUnauthorized, "unauthorized", "missing user")
	}

	var req dto.CreateSePayCheckoutRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", "invalid JSON body")
	}

	out, err := h.svc.CreatePayment(c.UserContext(), uid, req)
	if err != nil {
		status, code, msg := paymentuc.MapError(err)
		return response.Error(c, status, code, msg)
	}
	return response.JSON(c, fiber.StatusOK, out)
}

// Webhook handles POST /api/v1/payment/sepay/webhook (public — SePay IPN).
//
// SePay checkout was decommissioned (2026-11-24). The route stays registered so
// leftover dashboard IPN deliveries get HTTP 200 and stop retrying; payload is
// not verified and no payment is fulfilled.
func (h *PaymentSePayHandler) Webhook(c *fiber.Ctx) error {
	_ = h // checkout path still uses svc; webhook is intentionally a no-op.
	return c.Status(fiber.StatusOK).JSON(fiber.Map{"success": true})
}
