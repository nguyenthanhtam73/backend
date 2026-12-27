package handler

import (
	"strings"
	"time"

	"github.com/dadiary/backend/internal/caro"
	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/middleware"
	"github.com/dadiary/backend/internal/token"
	"github.com/dadiary/backend/pkg/response"
	"github.com/gofiber/fiber/v2"
)

// CaroGuestTokenHeader carries a guest token. Authorization: Bearer works too.
const CaroGuestTokenHeader = "X-Caro-Guest-Token"

// New links per account. Older unjoined links are cancelled past
// domain.CaroInviteMaxOpen.
const (
	caroInviteRateMax    = 10
	caroInviteRateWindow = time.Minute
)

const localsCaroGuest = "caro_guest_pass"

// CaroInviteHandler serves friend invite links: the inviter's routes take the
// access JWT, the guest's match routes take only the scoped guest token.
type CaroInviteHandler struct {
	caro   *CaroHandler
	tokens *token.Service
}

// NewCaroInviteHandler wraps the live tables.
func NewCaroInviteHandler(tables *caro.Manager, cfg *config.Config, tokens *token.Service) *CaroInviteHandler {
	return &CaroInviteHandler{caro: NewCaroHandler(tables, cfg), tokens: tokens}
}

// Register mounts the routes under /mascot/caro/invites. jwtOptional serves
// the public preview and join, which need no account.
func (h *CaroInviteHandler) Register(r fiber.Router, jwt, jwtOptional fiber.Handler) {
	const base = "/mascot/caro/invites"
	r.Post(base, jwt, middleware.AILimiter(caroInviteRateMax, caroInviteRateWindow), h.Create)
	r.Get(base+"/:code", jwtOptional, h.Lookup)
	r.Delete(base+"/:code", jwt, h.Cancel)
	r.Post(base+"/:code/accept", jwt, h.Accept)
	r.Post(base+"/:code/join", jwtOptional, h.Join)

	r.Get(base+"/:code/match", h.guest, h.Match)
	r.Post(base+"/:code/moves", h.guest, h.Move)
	r.Post(base+"/:code/forfeit", h.guest, h.Forfeit)
	r.Post(base+"/:code/fallback-bot", h.guest, h.FallbackBot)
}

// Create is POST /api/v1/mascot/caro/invites. It takes no body.
func (h *CaroInviteHandler) Create(c *fiber.Ctx) error {
	uid, ok := h.caro.allow(c)
	if !ok {
		return nil
	}
	view, err := h.caro.tables.CreateInvite(c.UserContext(), uid)
	return caroReply(c, fiber.StatusCreated, view, err)
}

// Lookup is GET /api/v1/mascot/caro/invites/:code: the public preview, or the
// full link for its inviter.
func (h *CaroInviteHandler) Lookup(c *fiber.Ctx) error {
	view, err := h.caro.tables.LookupInvite(c.UserContext(), middleware.UserIDFromLocals(c), c.Params("code"))
	return caroReply(c, fiber.StatusOK, view, err)
}

// Cancel is DELETE /api/v1/mascot/caro/invites/:code.
func (h *CaroInviteHandler) Cancel(c *fiber.Ctx) error {
	uid, ok := h.caro.allow(c)
	if !ok {
		return nil
	}
	view, err := h.caro.tables.CancelInvite(c.UserContext(), uid, c.Params("code"))
	return caroReply(c, fiber.StatusOK, view, err)
}

// Accept is POST /api/v1/mascot/caro/invites/:code/accept.
func (h *CaroInviteHandler) Accept(c *fiber.Ctx) error {
	uid, ok := h.caro.allow(c)
	if !ok {
		return nil
	}
	view, err := h.caro.tables.AcceptInvite(c.UserContext(), uid, c.Params("code"))
	return caroReply(c, fiber.StatusOK, view, err)
}

type caroGuestSession struct {
	caro.GuestView
	GuestToken          string    `json:"guest_token"`
	GuestTokenExpiresAt time.Time `json:"guest_token_expires_at"`
}

// Join is POST /api/v1/mascot/caro/invites/:code/join. The body is optional.
// A visitor who sends their earlier guest token resumes their match.
func (h *CaroInviteHandler) Join(c *fiber.Ctx) error {
	if h.tokens == nil {
		return response.Error(c, fiber.StatusServiceUnavailable, "caro_unavailable", "caro unavailable")
	}
	var body struct {
		GuestName string `json:"guest_name"`
		Mode      string `json:"mode"`
	}
	if len(c.Body()) > 0 && !caroBody(c, &body) {
		return nil
	}
	req := caro.JoinRequest{
		Code: c.Params("code"), GuestName: body.GuestName, Mode: body.Mode,
		UserID: middleware.UserIDFromLocals(c),
	}
	raw := guestToken(c)
	if g, err := h.tokens.ParseCaroGuest(raw); err == nil {
		req.Pass = &caro.GuestPass{Code: g.InviteCode, MatchID: g.MatchID, GuestID: g.GuestID}
	}
	view, pass, err := h.caro.tables.JoinInvite(c.UserContext(), req)
	if err != nil {
		return writeCaroErr(c, err)
	}
	out := caroGuestSession{GuestView: view}
	status := fiber.StatusCreated
	if req.Pass != nil && *req.Pass == pass {
		// Resuming keeps the token and its expiry.
		status = fiber.StatusOK
		out.GuestToken = raw
		out.GuestTokenExpiresAt, err = h.tokens.CaroGuestExpiry(raw)
	} else {
		out.GuestToken, out.GuestTokenExpiresAt, err = h.tokens.SignCaroGuest(
			token.CaroGuest{InviteCode: pass.Code, MatchID: pass.MatchID, GuestID: pass.GuestID}, domain.CaroGuestTokenTTL)
	}
	return caroReply(c, status, out, err)
}

// guestToken reads X-Caro-Guest-Token, else the bearer token.
func guestToken(c *fiber.Ctx) string {
	if raw := strings.TrimSpace(c.Get(CaroGuestTokenHeader)); raw != "" {
		return raw
	}
	auth := strings.TrimSpace(c.Get(fiber.HeaderAuthorization))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	return ""
}

// guest admits only the guest token minted for the code in the path.
func (h *CaroInviteHandler) guest(c *fiber.Ctx) error {
	raw := guestToken(c)
	if raw == "" {
		return response.Error(c, fiber.StatusUnauthorized, "unauthorized", "missing or invalid Authorization header")
	}
	if h.tokens == nil {
		return response.Error(c, fiber.StatusServiceUnavailable, "caro_unavailable", "caro unavailable")
	}
	g, err := h.tokens.ParseCaroGuest(raw)
	if err != nil {
		return response.Error(c, fiber.StatusUnauthorized, "invalid_token", "Phiên chơi khách đã hết hạn.")
	}
	if g.InviteCode != c.Params("code") {
		return writeCaroErr(c, domain.NewCaroError(domain.CaroCodeGuestTokenMismatch))
	}
	c.Locals(localsCaroGuest, caro.GuestPass{Code: g.InviteCode, MatchID: g.MatchID, GuestID: g.GuestID})
	return c.Next()
}

func guestPass(c *fiber.Ctx) caro.GuestPass {
	pass, _ := c.Locals(localsCaroGuest).(caro.GuestPass)
	return pass
}

// Match is GET /api/v1/mascot/caro/invites/:code/match. Guests poll it: they
// have no lobby socket.
func (h *CaroInviteHandler) Match(c *fiber.Ctx) error {
	view, err := h.caro.tables.GuestMatch(c.UserContext(), guestPass(c))
	return caroReply(c, fiber.StatusOK, view, err)
}

// Move is POST /api/v1/mascot/caro/invites/:code/moves.
func (h *CaroInviteHandler) Move(c *fiber.Ctx) error {
	var body struct {
		Row *int `json:"row"`
		Col *int `json:"col"`
	}
	if !caroBody(c, &body) {
		return nil
	}
	if body.Row == nil || body.Col == nil {
		return writeCaroErr(c, domain.NewCaroError(domain.CaroCodeOutOfBounds))
	}
	view, err := h.caro.tables.GuestMove(c.UserContext(), guestPass(c), *body.Row, *body.Col)
	return caroReply(c, fiber.StatusOK, view, err)
}

// Forfeit is POST /api/v1/mascot/caro/invites/:code/forfeit.
func (h *CaroInviteHandler) Forfeit(c *fiber.Ctx) error {
	view, err := h.caro.tables.GuestForfeit(c.UserContext(), guestPass(c))
	return caroReply(c, fiber.StatusOK, view, err)
}

// FallbackBot is POST /api/v1/mascot/caro/invites/:code/fallback-bot.
func (h *CaroInviteHandler) FallbackBot(c *fiber.Ctx) error {
	view, err := h.caro.tables.GuestFallbackBot(c.UserContext(), guestPass(c))
	return caroReply(c, fiber.StatusOK, view, err)
}
