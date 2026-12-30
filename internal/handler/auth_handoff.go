package handler

import (
	"mime"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/middleware"
	authuc "github.com/dadiary/backend/internal/usecase/auth"
	"github.com/dadiary/backend/pkg/response"
)

// Browser handoff limits. The token has 256 random bits, so these bound load
// rather than guessing. The per-network numbers leave room for carrier NAT.
const (
	handoffMintRateMax     = 10
	handoffPreviewRateMax  = 60
	handoffExchangeRateMax = 30
	handoffRateWindow      = 10 * time.Minute
)

// AuthHandoffHandler serves /auth/handoff*. Request bodies and responses carry
// tokens and are never logged.
type AuthHandoffHandler struct {
	auth     *AuthHandler
	handoffs *authuc.Handoffs
}

// NewAuthHandoffHandler constructs the handler. auth supplies the login
// response enrichment.
func NewAuthHandoffHandler(auth *AuthHandler, handoffs *authuc.Handoffs) *AuthHandoffHandler {
	return &AuthHandoffHandler{auth: auth, handoffs: handoffs}
}

// Register mounts the routes. Each call creates its own limiter buckets.
func (h *AuthHandoffHandler) Register(api fiber.Router, jwt, jwtOptional fiber.Handler) {
	api.Post("/auth/handoff", noStore, jwt,
		middleware.HandoffLimiter(handoffMintRateMax, handoffRateWindow), h.Mint)
	// The limiters come before jwtOptional so they stay keyed by network.
	api.Post("/auth/handoff/preview", noStore,
		middleware.HandoffLimiter(handoffPreviewRateMax, handoffRateWindow), requireJSONBody, jwtOptional, h.Preview)
	api.Post("/auth/handoff/exchange", noStore,
		middleware.HandoffLimiter(handoffExchangeRateMax, handoffRateWindow), requireJSONBody, jwtOptional, h.Exchange)
}

func noStore(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.Next()
}

// requireJSONBody refuses form posts. Another site can submit a form without a
// CORS preflight, and the exchange response sets the access cookie.
func requireJSONBody(c *fiber.Ctx) error {
	media, _, err := mime.ParseMediaType(c.Get(fiber.HeaderContentType))
	if err != nil || media != fiber.MIMEApplicationJSON {
		return response.Error(c, fiber.StatusUnsupportedMediaType, "unsupported_media_type", "Dữ liệu gửi lên chưa đúng. Bạn thử lại nhé.")
	}
	return c.Next()
}

// currentAccount is the account signed in on the receiving browser. A token
// that is sent but not valid is an error: ignoring it would skip the
// other-account check for someone whose access token only expired.
func currentAccount(c *fiber.Ctx) (uuid.UUID, bool) {
	id := middleware.UserIDFromLocals(c)
	return id, id != uuid.Nil || c.Get(fiber.HeaderAuthorization) == ""
}

// Mint handles POST /auth/handoff (JWT required).
func (h *AuthHandoffHandler) Mint(c *fiber.Ctx) error {
	uid := middleware.UserIDFromLocals(c)
	if uid == uuid.Nil {
		return response.Error(c, fiber.StatusUnauthorized, "unauthorized", "user context missing")
	}
	var body dto.HandoffMintRequest
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_json", "request body must be valid JSON")
	}
	out, err := h.handoffs.Mint(c.UserContext(), uid, body, middleware.ClientNetwork(c))
	if err != nil {
		return mapAuthError(c, err)
	}
	return response.JSONWithMessage(c, fiber.StatusCreated, out, "handoff_created")
}

// Preview handles POST /auth/handoff/preview (public).
func (h *AuthHandoffHandler) Preview(c *fiber.Ctx) error {
	current, ok := currentAccount(c)
	if !ok {
		return response.Error(c, fiber.StatusUnauthorized, "invalid_token", "Phiên đăng nhập hết hạn. Bạn đăng nhập lại nhé.")
	}
	var body dto.HandoffPreviewRequest
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_json", "request body must be valid JSON")
	}
	out, err := h.handoffs.Preview(c.UserContext(), body.Token, current, middleware.ClientNetwork(c))
	if err != nil {
		return mapAuthError(c, err)
	}
	return response.JSONWithMessage(c, fiber.StatusOK, out, "handoff_preview")
}

// Exchange handles POST /auth/handoff/exchange (public). The response is the
// login response plus return_path.
func (h *AuthHandoffHandler) Exchange(c *fiber.Ctx) error {
	current, ok := currentAccount(c)
	if !ok {
		return response.Error(c, fiber.StatusUnauthorized, "invalid_token", "Phiên đăng nhập hết hạn. Bạn đăng nhập lại nhé.")
	}
	var body dto.HandoffExchangeRequest
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_json", "request body must be valid JSON")
	}
	res, returnPath, err := h.handoffs.Exchange(c.UserContext(), body, current)
	if err != nil {
		return mapAuthError(c, err)
	}
	h.auth.enrichOnboardingStatus(c.UserContext(), &res.User)
	setAccessCookie(c, res.Tokens.AccessToken, time.Now().UTC().Add(time.Duration(res.Tokens.ExpiresIn)*time.Second))
	return response.JSONWithMessage(c, fiber.StatusOK, fiber.Map{
		"tokens":      res.Tokens,
		"user":        res.User,
		"return_path": returnPath,
	}, "logged_in")
}
