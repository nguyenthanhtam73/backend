package handler

import (
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/middleware"
	authuc "github.com/dadiary/backend/internal/usecase/auth"
	"github.com/dadiary/backend/pkg/response"
)

const (
	quickLinkConsumeRateMax = 30
	quickLinkConsumeWindow  = 15 * time.Minute
)

type quickLinkConsumeRequest struct {
	Token  string `json:"token"`
	Client string `json:"client,omitempty"`
}

// RegisterQuickLinkRoutes wires POST /auth/quick-link/consume (no GET).
func RegisterQuickLinkRoutes(api fiber.Router, auth *AuthHandler, links *authuc.QuickLinks) {
	if api == nil || auth == nil || links == nil {
		return
	}
	h := &authQuickLinkHandler{auth: auth, links: links}
	api.Post("/quick-link/consume", middleware.HandoffLimiter(quickLinkConsumeRateMax, quickLinkConsumeWindow),
		requireJSONBody, h.Consume)
}

type authQuickLinkHandler struct {
	auth  *AuthHandler
	links *authuc.QuickLinks
}

func (h *authQuickLinkHandler) Consume(c *fiber.Ctx) error {
	var body quickLinkConsumeRequest
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_json", "request body must be valid JSON")
	}
	client := authuc.ResolveClientKind(c.Get(authuc.ClientHeader), body.Client)
	res, err := h.links.Consume(c.UserContext(), body.Token, client)
	if err != nil {
		return mapQuickLinkError(c, err)
	}
	h.auth.enrichOnboardingStatus(c.UserContext(), &res.User)
	setAccessCookie(c, res.Tokens.AccessToken, time.Now().UTC().Add(time.Duration(res.Tokens.ExpiresIn)*time.Second))
	return response.JSONWithMessage(c, fiber.StatusOK, fiber.Map{
		"tokens": res.Tokens,
		"user":   res.User,
	}, "logged_in")
}

func mapQuickLinkError(c *fiber.Ctx, err error) error {
	var app *domain.AppError
	if errors.As(err, &app) {
		switch app.Code {
		case "quick_link_invalid":
			return response.Error(c, fiber.StatusGone, app.Code, app.Message)
		case "quick_link_malformed":
			return response.Error(c, fiber.StatusBadRequest, app.Code, app.Message)
		}
		return response.FromAppError(c, app)
	}
	var retry *authuc.RetryAfterError
	if errors.As(err, &retry) {
		seconds := max(int(math.Ceil(retry.After.Seconds())), 1)
		return response.ErrorWithRetryAfter(c, http.StatusTooManyRequests, "rate_limited", retry.Error(), seconds)
	}
	return response.Error(c, fiber.StatusBadRequest, "quick_link_invalid", "Liên kết không hợp lệ.")
}
