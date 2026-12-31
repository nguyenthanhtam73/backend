package handler

import (
	"errors"
	"math"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/middleware"
	authuc "github.com/dadiary/backend/internal/usecase/auth"
	"github.com/dadiary/backend/pkg/response"
	"github.com/dadiary/backend/pkg/usermsg"
)

type emailCodeRequest struct {
	Email string `json:"email"`
	// Locale picks the email language: "vi" (default) or "en".
	Locale string `json:"locale,omitempty"`
}

type emailCodeLoginRequest struct {
	Email  string `json:"email"`
	Code   string `json:"code"`
	Client string `json:"client,omitempty"`
}

type passwordResetConfirmRequest struct {
	Email       string `json:"email"`
	Code        string `json:"code"`
	NewPassword string `json:"new_password"`
}

// AttachEmailCodes enables emailed-code login and password reset.
func (h *AuthHandler) AttachEmailCodes(codes *authuc.EmailCodes) {
	if h == nil {
		return
	}
	h.emailCodes = codes
}

func (h *AuthHandler) registerEmailCodeRoutes(g fiber.Router) {
	g.Get("/methods", h.Methods)
	g.Post("/email-code/request", h.RequestLoginCode)
	g.Post("/email-code/login", h.LoginWithCode)
	g.Post("/password-reset/request", h.RequestPasswordReset)
	g.Post("/password-reset/confirm", h.ConfirmPasswordReset)
}

// Methods handles GET /auth/methods: which sign-in options the client can show.
func (h *AuthHandler) Methods(c *fiber.Ctx) error {
	enabled := h != nil && h.emailCodes.Enabled()
	c.Set(fiber.HeaderCacheControl, "no-store")
	return response.JSON(c, fiber.StatusOK, fiber.Map{
		"password":                true,
		"email_code":              enabled,
		"password_reset":          enabled,
		"code_length":             authuc.EmailCodeLength,
		"code_ttl_seconds":        int(authuc.EmailCodeTTL / time.Second),
		"resend_cooldown_seconds": int(authuc.EmailCodeResendCooldown / time.Second),
	})
}

// RequestLoginCode handles POST /auth/email-code/request.
func (h *AuthHandler) RequestLoginCode(c *fiber.Ctx) error {
	return h.requestCode(c, domain.AuthEmailPurposeLogin)
}

// RequestPasswordReset handles POST /auth/password-reset/request.
func (h *AuthHandler) RequestPasswordReset(c *fiber.Ctx) error {
	return h.requestCode(c, domain.AuthEmailPurposeReset)
}

// requestCode answers the same way whether or not the address has an account.
func (h *AuthHandler) requestCode(c *fiber.Ctx, purpose string) error {
	var body emailCodeRequest
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_json", "request body must be valid JSON")
	}
	if err := h.emailCodes.Request(c.UserContext(), purpose, body.Email, body.Locale, middleware.ClientIP(c)); err != nil {
		return mapEmailCodeError(c, body.Locale, err)
	}
	return response.JSONWithMessage(c, fiber.StatusOK, fiber.Map{
		"expires_in":   int(authuc.EmailCodeTTL / time.Second),
		"resend_after": int(authuc.EmailCodeResendCooldown / time.Second),
	}, "code_requested")
}

// LoginWithCode handles POST /auth/email-code/login. The success body and
// cookie are the same as POST /auth/login.
func (h *AuthHandler) LoginWithCode(c *fiber.Ctx) error {
	var body emailCodeLoginRequest
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_json", "request body must be valid JSON")
	}
	client := authuc.ResolveClientKind(c.Get(authuc.ClientHeader), body.Client)
	res, err := h.emailCodes.Login(c.UserContext(), body.Email, body.Code, client, middleware.ClientIP(c))
	if err != nil {
		return mapEmailCodeError(c, "", err)
	}
	h.enrichOnboardingStatus(c.UserContext(), &res.User)
	setAccessCookie(c, res.Tokens.AccessToken, time.Now().UTC().Add(time.Duration(res.Tokens.ExpiresIn)*time.Second))
	return response.JSONWithMessage(c, fiber.StatusOK, fiber.Map{
		"tokens": res.Tokens,
		"user":   res.User,
	}, "logged_in")
}

// ConfirmPasswordReset handles POST /auth/password-reset/confirm. It does not
// sign the caller in.
func (h *AuthHandler) ConfirmPasswordReset(c *fiber.Ctx) error {
	var body passwordResetConfirmRequest
	if err := c.BodyParser(&body); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_json", "request body must be valid JSON")
	}
	if err := h.emailCodes.ResetPassword(c.UserContext(), body.Email, body.Code, body.NewPassword, middleware.ClientIP(c)); err != nil {
		return mapEmailCodeError(c, "", err)
	}
	clearAccessCookie(c)
	return response.JSONWithMessage(c, fiber.StatusOK, fiber.Map{"password_reset": true}, "password_reset")
}

func mapEmailCodeError(c *fiber.Ctx, requestLocale string, err error) error {
	var limited *authuc.RetryAfterError
	if errors.As(err, &limited) {
		if ae, ok := domain.AsAppError(limited.Err); ok {
			seconds := max(int(math.Ceil(limited.After.Seconds())), 1)
			msg := ae.Message
			if authuc.EmailCodeLocale(requestLocale) != "en" {
				msg = usermsg.Plain(msg)
			}
			return response.ErrorWithRetryAfter(c, ae.HTTPStatus, ae.Code, msg, seconds)
		}
	}
	return mapAuthError(c, err)
}
