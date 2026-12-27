package handler

import (
	"errors"
	"log/slog"

	"github.com/dadiary/backend/internal/caro"
	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/middleware"
	"github.com/dadiary/backend/pkg/response"
	"github.com/dadiary/backend/pkg/usermsg"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// CaroHandler is Cờ Caro Bé Da: xu-wager matches against an AI companion or
// another lobby member. Live events go over the lobby socket; every action is
// one of these routes.
type CaroHandler struct {
	tables *caro.Manager
	cfg    *config.Config
}

// NewCaroHandler wraps the live tables.
func NewCaroHandler(tables *caro.Manager, cfg *config.Config) *CaroHandler {
	return &CaroHandler{tables: tables, cfg: cfg}
}

// Register mounts the routes under /mascot/caro.
func (h *CaroHandler) Register(r fiber.Router, jwt fiber.Handler) {
	r.Get("/mascot/caro/status", jwt, h.Status)
	r.Get("/mascot/caro/leaderboard", jwt, h.Leaderboard)
	r.Post("/mascot/caro/daily-quest/claim", jwt, h.ClaimDailyQuest)
	r.Post("/mascot/caro/matches", jwt, h.StartBot)
	r.Get("/mascot/caro/matches/:id", jwt, h.Get)
	r.Post("/mascot/caro/matches/:id/moves", jwt, h.Move)
	r.Post("/mascot/caro/matches/:id/forfeit", jwt, h.Forfeit)
	r.Post("/mascot/caro/challenges", jwt, h.Challenge)
	r.Post("/mascot/caro/challenges/:id/accept", jwt, h.Accept)
	r.Post("/mascot/caro/challenges/:id/decline", jwt, h.Decline)
	r.Delete("/mascot/caro/challenges/:id", jwt, h.Cancel)
}

func (h *CaroHandler) allow(c *fiber.Ctx) (uuid.UUID, bool) {
	uid := middleware.UserIDFromLocals(c)
	if uid == uuid.Nil {
		_ = response.Error(c, fiber.StatusUnauthorized, "unauthorized", "missing user")
		return uuid.Nil, false
	}
	if h == nil || h.tables == nil {
		_ = response.Error(c, fiber.StatusServiceUnavailable, "caro_unavailable", "caro unavailable")
		return uuid.Nil, false
	}
	if !mascotOpen(c, h.cfg) {
		_ = response.Error(c, fiber.StatusNotFound, "not_found", "not found")
		return uuid.Nil, false
	}
	return uid, true
}

func (h *CaroHandler) allowMatch(c *fiber.Ctx) (uuid.UUID, uuid.UUID, bool) {
	uid, ok := h.allow(c)
	if !ok {
		return uuid.Nil, uuid.Nil, false
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		_ = writeCaroErr(c, domain.NewCaroError(domain.CaroCodeMatchNotFound))
		return uuid.Nil, uuid.Nil, false
	}
	return uid, id, true
}

func caroBody(c *fiber.Ctx, dest any) bool {
	if err := decodeStrict(c.Body(), dest); err != nil {
		_ = response.Error(c, fiber.StatusBadRequest, "invalid_body", "body must be valid JSON")
		return false
	}
	return true
}

func caroReply(c *fiber.Ctx, status int, data any, err error) error {
	if err != nil {
		return writeCaroErr(c, err)
	}
	return response.JSON(c, status, data)
}

// Status is GET /api/v1/mascot/caro/status.
func (h *CaroHandler) Status(c *fiber.Ctx) error {
	uid, ok := h.allow(c)
	if !ok {
		return nil
	}
	view, err := h.tables.Status(c.UserContext(), uid)
	return caroReply(c, fiber.StatusOK, view, err)
}

// Leaderboard is GET /api/v1/mascot/caro/leaderboard?limit=10.
func (h *CaroHandler) Leaderboard(c *fiber.Ctx) error {
	uid, ok := h.allow(c)
	if !ok {
		return nil
	}
	view, err := h.tables.Leaderboard(c.UserContext(), uid, c.QueryInt("limit"))
	return caroReply(c, fiber.StatusOK, view, err)
}

// ClaimDailyQuest is POST /api/v1/mascot/caro/daily-quest/claim. It takes no
// body: the server decides whether today's quest is done and what it pays.
func (h *CaroHandler) ClaimDailyQuest(c *fiber.Ctx) error {
	uid, ok := h.allow(c)
	if !ok {
		return nil
	}
	view, err := h.tables.ClaimDailyQuest(c.UserContext(), uid)
	return caroReply(c, fiber.StatusOK, view, err)
}

// StartBot is POST /api/v1/mascot/caro/matches.
func (h *CaroHandler) StartBot(c *fiber.Ctx) error {
	uid, ok := h.allow(c)
	if !ok {
		return nil
	}
	var body struct {
		Persona string `json:"persona"`
		Stake   *int   `json:"stake"`
	}
	if !caroBody(c, &body) {
		return nil
	}
	if body.Stake == nil {
		return writeCaroErr(c, domain.NewCaroError(domain.CaroCodeInvalidStake))
	}
	view, err := h.tables.StartBot(c.UserContext(), uid, body.Persona, *body.Stake)
	return caroReply(c, fiber.StatusCreated, view, err)
}

// Get is GET /api/v1/mascot/caro/matches/:id.
func (h *CaroHandler) Get(c *fiber.Ctx) error {
	uid, id, ok := h.allowMatch(c)
	if !ok {
		return nil
	}
	view, err := h.tables.Get(c.UserContext(), uid, id)
	return caroReply(c, fiber.StatusOK, view, err)
}

// Move is POST /api/v1/mascot/caro/matches/:id/moves.
func (h *CaroHandler) Move(c *fiber.Ctx) error {
	uid, id, ok := h.allowMatch(c)
	if !ok {
		return nil
	}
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
	view, err := h.tables.Move(c.UserContext(), uid, id, *body.Row, *body.Col)
	return caroReply(c, fiber.StatusOK, view, err)
}

// Forfeit is POST /api/v1/mascot/caro/matches/:id/forfeit.
func (h *CaroHandler) Forfeit(c *fiber.Ctx) error {
	uid, id, ok := h.allowMatch(c)
	if !ok {
		return nil
	}
	view, err := h.tables.Forfeit(c.UserContext(), uid, id)
	return caroReply(c, fiber.StatusOK, view, err)
}

// Challenge is POST /api/v1/mascot/caro/challenges. target is the person's id
// from the lobby's hello, people, or upsert payloads.
func (h *CaroHandler) Challenge(c *fiber.Ctx) error {
	uid, ok := h.allow(c)
	if !ok {
		return nil
	}
	var body struct {
		Target string `json:"target"`
		Stake  *int   `json:"stake"`
	}
	if !caroBody(c, &body) {
		return nil
	}
	if body.Stake == nil {
		return writeCaroErr(c, domain.NewCaroError(domain.CaroCodeInvalidStake))
	}
	view, err := h.tables.Challenge(c.UserContext(), uid, body.Target, *body.Stake)
	return caroReply(c, fiber.StatusCreated, view, err)
}

// Accept is POST /api/v1/mascot/caro/challenges/:id/accept.
func (h *CaroHandler) Accept(c *fiber.Ctx) error {
	uid, ok := h.allow(c)
	if !ok {
		return nil
	}
	view, err := h.tables.Accept(c.UserContext(), uid, c.Params("id"))
	return caroReply(c, fiber.StatusCreated, view, err)
}

// Decline is POST /api/v1/mascot/caro/challenges/:id/decline.
func (h *CaroHandler) Decline(c *fiber.Ctx) error {
	uid, ok := h.allow(c)
	if !ok {
		return nil
	}
	err := h.tables.Decline(uid, c.Params("id"))
	return caroReply(c, fiber.StatusOK, fiber.Map{"declined": true}, err)
}

// Cancel is DELETE /api/v1/mascot/caro/challenges/:id.
func (h *CaroHandler) Cancel(c *fiber.Ctx) error {
	uid, ok := h.allow(c)
	if !ok {
		return nil
	}
	err := h.tables.Cancel(uid, c.Params("id"))
	return caroReply(c, fiber.StatusOK, fiber.Map{"cancelled": true}, err)
}

func caroStatus(code string) int {
	switch code {
	case domain.CaroCodeInvalidStake, domain.CaroCodeUnknownPersona, domain.CaroCodeOutOfBounds, domain.CaroCodeCannotChallengeBot,
		domain.CaroCodeInvalidJoinMode:
		return fiber.StatusBadRequest
	case domain.CaroCodeGuestTokenMismatch:
		return fiber.StatusForbidden
	case domain.CaroCodeUnknownTarget, domain.CaroCodeMatchNotFound, domain.CaroCodeChallengeNotFound,
		domain.CaroCodeInviteNotFound:
		return fiber.StatusNotFound
	case domain.CaroCodeInviteExpired, domain.CaroCodeInviteCanceled:
		return fiber.StatusGone
	case domain.CaroCodeChallengeCooldown, domain.CaroCodeChallengeRateLimited:
		return fiber.StatusTooManyRequests
	default:
		return fiber.StatusConflict
	}
}

func writeCaroErr(c *fiber.Ctx, err error) error {
	var refused *domain.CaroError
	if !errors.As(err, &refused) {
		slog.Error("caro request failed", "path", c.Route().Path, "error", err)
		return response.Error(c, fiber.StatusInternalServerError, "caro_error", "could not do that")
	}
	body := fiber.Map{"code": refused.Code, "message": usermsg.Plain(refused.Message())}
	switch refused.Code {
	case domain.CaroCodeInsufficientXu:
		body["required_xu"] = refused.RequiredXu
		body["balance_xu"] = refused.BalanceXu
	case domain.CaroCodeDailyWinCap:
		body["daily_win_xu"] = refused.DailyWinXu
		body["daily_win_cap"] = domain.CaroDailyWinCap
	case domain.CaroCodeOpponentDailyLimit:
		body["limit"] = domain.CaroOpponentDailyPaidLimit
	}
	if refused.MatchID != uuid.Nil {
		body["match_id"] = refused.MatchID
	}
	if refused.RetryAfterMs > 0 {
		body["retry_after_ms"] = refused.RetryAfterMs
	}
	return c.Status(caroStatus(refused.Code)).JSON(fiber.Map{"success": false, "error": body})
}
