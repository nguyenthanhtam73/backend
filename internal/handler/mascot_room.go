package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/lobby"
	"github.com/dadiary/backend/internal/middleware"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/usecase/roomcare"
	"github.com/dadiary/backend/internal/usecase/roomquest"
	"github.com/dadiary/backend/internal/usecase/roomtree"
	"github.com/dadiary/backend/pkg/response"
	"github.com/dadiary/backend/pkg/usermsg"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// liveRooms drops a socket when someone leaves a room over REST and
// copies a refreshed care streak onto live seats.
type liveRooms interface {
	LeaveLive(userID uuid.UUID, code string)
	NoteCareStreaks(code string, streaks map[uuid.UUID]int)
	RefreshRoomBuddy(code string)
}

// MascotRoomHandler is the REST API for an 8-person invite room.
// Members leave themselves. The creator cannot kick, ban, or remove anyone.
type MascotRoomHandler struct {
	repo  *repository.MascotRoomRepository
	cfg   *config.Config
	live  liveRooms
	care  *roomcare.Cache
	quest *roomquest.Service
	tree  *roomtree.Service
	// now dresses the AI buddy. Nil is time.Now.
	now func() time.Time
}

// NewMascotRoomHandler constructs the room routes.
func NewMascotRoomHandler(repo *repository.MascotRoomRepository, cfg *config.Config, live liveRooms, care *roomcare.Cache) *MascotRoomHandler {
	return &MascotRoomHandler{repo: repo, cfg: cfg, live: live, care: care}
}

// mascotRoomCreatesPerMinute is the per-account cap on POST /mascot/rooms.
const mascotRoomCreatesPerMinute = 5

// Register attaches create, mine, get, join, leave, and the AI buddy under /api/v1.
// /mine is registered before /:code so the list is not read as a room code.
func (h *MascotRoomHandler) Register(r fiber.Router, jwt fiber.Handler) {
	if jwt == nil {
		return
	}
	r.Get("/mascot/tree-types", jwt, h.TreeCatalog)
	r.Get("/mascot/gift-boxes/rates", jwt, h.GiftBoxRates)
	r.Get("/mascot/gift-boxes", jwt, h.GiftBoxes)
	r.Post("/mascot/gift-boxes/:id/open", jwt, h.OpenGiftBox)
	r.Get("/mascot/seed-bag", jwt, h.SeedBag)
	r.Post("/mascot/seed-bag/trade", jwt, h.TradeShards)
	r.Post("/mascot/seed-bag/buy", jwt, h.BuyShard)
	r.Post("/mascot/rooms", jwt, middleware.AILimiter(mascotRoomCreatesPerMinute, time.Minute), h.Create)
	r.Get("/mascot/rooms/mine", jwt, h.Mine)
	r.Get("/mascot/rooms/:code/tree", jwt, h.Tree)
	r.Post("/mascot/rooms/:code/tree/water", jwt, h.WaterTree)
	r.Post("/mascot/rooms/:code/tree/rewards/seen", jwt, h.MarkTreeRewardsSeen)
	r.Post("/mascot/rooms/:code/tree/draw", jwt, h.DrawTree)
	r.Get("/mascot/rooms/:code/board", jwt, h.Board)
	r.Get("/mascot/rooms/:code/quest", jwt, h.Quest)
	r.Post("/mascot/rooms/:code/quest/claim", jwt, h.Claim)
	r.Get("/mascot/rooms/:code/today", jwt, h.Today)
	r.Post("/mascot/rooms/:code/nudge", jwt, h.Nudge)
	r.Get("/mascot/rooms/:code", jwt, h.Get)
	r.Post("/mascot/rooms/:code/join", jwt, h.Join)
	r.Post("/mascot/rooms/:code/leave", jwt, h.Leave)
	r.Post("/mascot/rooms/:code/ai-buddy", jwt, h.AddAIBuddy)
	r.Delete("/mascot/rooms/:code/ai-buddy", jwt, h.RemoveAIBuddy)
}

func (h *MascotRoomHandler) Create(c *fiber.Ctx) error {
	if h == nil || h.repo == nil {
		return response.Error(c, fiber.StatusServiceUnavailable, "service_unavailable", "mascot unavailable")
	}
	uid, ok := h.allow(c)
	if !ok {
		return nil
	}
	treeType, err := treeTypeFromCreate(c)
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", "body must be valid JSON")
	}
	view, err := h.repo.CreateWithTree(c.UserContext(), uid, treeType)
	if err != nil {
		return writeRoomErr(c, err)
	}
	return h.writeRoom(c, fiber.StatusCreated, view)
}

// Mine is GET /api/v1/mascot/rooms/mine.
// Logged-out callers get 401 from the JWT middleware. The list is the active
// rooms this account owns or still belongs to. Each row has the room code,
// member count, capacity, and ends_at. Ended rooms are omitted. The rows stay
// in the database.
func (h *MascotRoomHandler) Mine(c *fiber.Ctx) error {
	if h == nil || h.repo == nil {
		return response.Error(c, fiber.StatusServiceUnavailable, "service_unavailable", "mascot unavailable")
	}
	uid, ok := h.allow(c)
	if !ok {
		return nil
	}
	rooms, err := h.repo.ListOpenForUser(c.UserContext(), uid)
	if err != nil {
		return writeRoomErr(c, err)
	}
	body := make([]fiber.Map, 0, len(rooms))
	for _, view := range rooms {
		body = append(body, roomJSON(view))
	}
	return response.JSON(c, fiber.StatusOK, fiber.Map{"rooms": body})
}

func (h *MascotRoomHandler) Get(c *fiber.Ctx) error {
	if h == nil || h.repo == nil {
		return response.Error(c, fiber.StatusServiceUnavailable, "service_unavailable", "mascot unavailable")
	}
	uid, ok := h.allow(c)
	if !ok {
		return nil
	}
	view, err := h.repo.Get(c.UserContext(), uid, c.Params("code"))
	if err != nil {
		return writeRoomErr(c, err)
	}
	return h.writeRoom(c, fiber.StatusOK, view)
}

func (h *MascotRoomHandler) Join(c *fiber.Ctx) error {
	if h == nil || h.repo == nil {
		return response.Error(c, fiber.StatusServiceUnavailable, "service_unavailable", "mascot unavailable")
	}
	uid, ok := h.allow(c)
	if !ok {
		return nil
	}
	view, err := h.repo.Join(c.UserContext(), uid, c.Params("code"))
	if err != nil {
		return writeRoomErr(c, err)
	}
	// Joining the last seat makes the AI buddy step aside.
	h.refreshBuddy(view.Code)
	return h.writeRoom(c, fiber.StatusOK, view)
}

// AddAIBuddy is POST /api/v1/mascot/rooms/:code/ai-buddy.
// Members only. The body is optional: {"persona":"be_may"}.
func (h *MascotRoomHandler) AddAIBuddy(c *fiber.Ctx) error {
	if h == nil || h.repo == nil {
		return response.Error(c, fiber.StatusServiceUnavailable, "service_unavailable", "mascot unavailable")
	}
	uid, ok := h.allow(c)
	if !ok {
		return nil
	}
	var req struct {
		Persona string `json:"persona"`
	}
	if raw := bytes.TrimSpace(c.Body()); len(raw) > 0 {
		if err := json.Unmarshal(raw, &req); err != nil {
			return response.Error(c, fiber.StatusBadRequest, "invalid_body", "body must be valid JSON")
		}
	}
	view, err := h.repo.AddAIBuddy(c.UserContext(), uid, c.Params("code"), req.Persona)
	if err != nil {
		return writeRoomErr(c, err)
	}
	h.refreshBuddy(view.Code)
	return h.writeRoom(c, fiber.StatusCreated, view)
}

// RemoveAIBuddy is DELETE /api/v1/mascot/rooms/:code/ai-buddy.
// Members only. A room without a buddy still answers 200.
func (h *MascotRoomHandler) RemoveAIBuddy(c *fiber.Ctx) error {
	if h == nil || h.repo == nil {
		return response.Error(c, fiber.StatusServiceUnavailable, "service_unavailable", "mascot unavailable")
	}
	uid, ok := h.allow(c)
	if !ok {
		return nil
	}
	view, err := h.repo.RemoveAIBuddy(c.UserContext(), uid, c.Params("code"))
	if err != nil {
		return writeRoomErr(c, err)
	}
	h.refreshBuddy(view.Code)
	return h.writeRoom(c, fiber.StatusOK, view)
}

func (h *MascotRoomHandler) refreshBuddy(code string) {
	if h.live != nil {
		h.live.RefreshRoomBuddy(code)
	}
}

// Board is GET /api/v1/mascot/rooms/:code/board.
// Members only. Sorted by care_streak descending, then nickname ascending.
// Each row is nickname and care_streak.
func (h *MascotRoomHandler) Board(c *fiber.Ctx) error {
	if h == nil || h.repo == nil {
		return response.Error(c, fiber.StatusServiceUnavailable, "service_unavailable", "mascot unavailable")
	}
	uid, ok := h.allow(c)
	if !ok {
		return nil
	}
	view, err := h.repo.Get(c.UserContext(), uid, c.Params("code"))
	if err != nil {
		return writeRoomErr(c, err)
	}
	if !view.Joined {
		return response.Error(c, fiber.StatusForbidden, "not_a_member", "not a room member")
	}
	members, streaks, err := h.memberCare(c.UserContext(), view)
	if err != nil {
		return writeRoomErr(c, err)
	}
	members = slices.DeleteFunc(members, func(m dto.RoomMemberCare) bool { return m.RoomAIBuddy != nil })
	sort.SliceStable(members, func(i, j int) bool {
		if members[i].CareStreak != members[j].CareStreak {
			return members[i].CareStreak > members[j].CareStreak
		}
		return members[i].Nickname < members[j].Nickname
	})
	if h.live != nil {
		h.live.NoteCareStreaks(view.Code, streaks)
	}
	return response.JSON(c, fiber.StatusOK, dto.RoomBoardResponse{Members: members})
}

func (h *MascotRoomHandler) Leave(c *fiber.Ctx) error {
	if h == nil || h.repo == nil {
		return response.Error(c, fiber.StatusServiceUnavailable, "service_unavailable", "mascot unavailable")
	}
	uid, ok := h.allow(c)
	if !ok {
		return nil
	}
	code := c.Params("code")
	if err := h.repo.Leave(c.UserContext(), uid, code); err != nil {
		return writeRoomErr(c, err)
	}
	if h.live != nil {
		h.live.LeaveLive(uid, code)
		h.live.RefreshRoomBuddy(code)
	}
	if h.tree != nil {
		_ = h.tree.Sync(c.UserContext(), code)
	}
	return response.JSON(c, fiber.StatusOK, fiber.Map{"left": true})
}

func (h *MascotRoomHandler) allow(c *fiber.Ctx) (uuid.UUID, bool) {
	uid := middleware.UserIDFromLocals(c)
	if uid == uuid.Nil {
		_ = response.Error(c, fiber.StatusUnauthorized, "unauthorized", "missing user")
		return uuid.Nil, false
	}
	var cfg *config.Config
	if h != nil {
		cfg = h.cfg
	}
	if mascotOpen(c, cfg) {
		return uid, true
	}
	_ = response.Error(c, fiber.StatusNotFound, "not_found", "not found")
	return uuid.Nil, false
}

func (h *MascotRoomHandler) writeRoom(c *fiber.Ctx, status int, view repository.MascotRoomView) error {
	members, streaks, err := h.memberCare(c.UserContext(), view)
	if err != nil {
		return writeRoomErr(c, err)
	}
	if h.live != nil && view.Joined {
		h.live.NoteCareStreaks(view.Code, streaks)
	}
	body := roomJSON(view)
	body["members"] = members
	for _, m := range members {
		if m.RoomAIBuddy != nil {
			body["ai_buddy"] = m
		}
	}
	return response.JSON(c, status, body)
}

// memberCare is the join-ordered roster. Non-members get an empty list and
// no nicknames. Streaks come from the per-user per-day cache.
func (h *MascotRoomHandler) memberCare(ctx context.Context, view repository.MascotRoomView) ([]dto.RoomMemberCare, map[uuid.UUID]int, error) {
	if !view.Joined || h == nil || h.repo == nil {
		return []dto.RoomMemberCare{}, nil, nil
	}
	rows, err := h.repo.ListMembers(ctx, view.Code)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		if domain.RealRoomMember(row.Kind) {
			ids = append(ids, row.UserID)
		}
	}
	streaks := map[uuid.UUID]int{}
	if h.care != nil {
		streaks = h.care.Refresh(ctx, ids)
	}
	now := time.Now()
	if h.now != nil {
		now = h.now()
	}
	out := make([]dto.RoomMemberCare, 0, len(rows))
	for _, row := range rows {
		if domain.RealRoomMember(row.Kind) {
			out = append(out, dto.RoomMemberCare{Nickname: row.Nickname, CareStreak: streaks[row.UserID]})
			continue
		}
		persona, ok := domain.AICompanionByMemberID(row.UserID)
		if !ok {
			continue
		}
		look := persona.LookAt(now)
		out = append(out, dto.RoomMemberCare{Nickname: persona.Name, RoomAIBuddy: &dto.RoomAIBuddy{
			Kind: domain.RoomMemberAI, IsBot: true, Persona: persona.ID, Gender: persona.Gender,
			Outfit: look.Outfit, Hair: look.Hair, Accessory: look.Accessory,
		}})
	}
	return out, streaks, nil
}

func roomJSON(view repository.MascotRoomView) fiber.Map {
	body := fiber.Map{
		"code":         view.Code,
		"cap":          view.Cap,
		"member_count": view.MemberCount,
		"joined":       view.Joined,
		"owner":        view.Owner,
		"invite_url":   lobby.RoomInvite(view.Code),
	}
	if !view.CreatedAt.IsZero() {
		body["created_at"] = view.CreatedAt.UTC().Format(time.RFC3339)
	}
	if !view.EndsAt.IsZero() {
		body["ends_at"] = view.EndsAt.UTC().Format(time.RFC3339)
	}
	if view.TreeType != "" {
		body["tree_type"] = view.TreeType
	}
	if view.TreeName != "" {
		body["tree_name"] = view.TreeName
	}
	if view.ImageKey != "" {
		body["image_key"] = view.ImageKey
	}
	if view.Revealed {
		body["revealed"] = true
	}
	return body
}

func writeRoomErr(c *fiber.Ctx, err error) error {
	var taken *repository.AlreadyInRoomError
	if errors.As(err, &taken) {
		return writeAlreadyInRoom(c, taken)
	}
	switch {
	case errors.Is(err, repository.ErrMascotRoomNotFound):
		return response.Error(c, fiber.StatusNotFound, "room_not_found", "room not found")
	case errors.Is(err, repository.ErrMascotRoomFull):
		return response.Error(c, fiber.StatusConflict, "room_full", "room is full")
	case errors.Is(err, repository.ErrMascotRoomEnded):
		return response.Error(c, fiber.StatusConflict, "room_ended", "this room has ended")
	case errors.Is(err, repository.ErrMascotRoomNotMember):
		return response.Error(c, fiber.StatusForbidden, "not_a_member", "not a room member")
	case errors.Is(err, repository.ErrAIBuddyExists):
		return response.Error(c, fiber.StatusConflict, "ai_buddy_exists", "this room already has an ai buddy")
	case errors.Is(err, repository.ErrAIBuddyPersona):
		return response.Error(c, fiber.StatusBadRequest, "bad_persona", "unknown ai buddy persona")
	case errors.Is(err, repository.ErrMascotRoomBadCode):
		return response.Error(c, fiber.StatusBadRequest, "bad_code", "invite code is not valid")
	case errors.Is(err, repository.ErrTreeTypeUnknown):
		return response.Error(c, fiber.StatusBadRequest, "bad_tree_type", err.Error())
	case errors.Is(err, repository.ErrTreeTypeUnavailable):
		return response.Error(c, fiber.StatusBadRequest, "tree_type_unavailable", err.Error())
	case errors.Is(err, repository.ErrNeedSeed):
		return response.Error(c, fiber.StatusConflict, "need_seed", err.Error())
	default:
		return response.Error(c, fiber.StatusServiceUnavailable, "database_unavailable", "database is not available")
	}
}

// writeAlreadyInRoom is 409 already_in_room.
// room.code is the invite code (rooms have no separate name). ends_at is
// RFC3339 UTC. When the account is already in several active rooms, room is
// the one that ends last and active_room_count is greater than 1. Those
// memberships are not removed.
func writeAlreadyInRoom(c *fiber.Ctx, taken *repository.AlreadyInRoomError) error {
	count := 1
	if taken != nil && taken.Count > 0 {
		count = taken.Count
	}
	body := fiber.Map{
		"code":              "already_in_room",
		"message":           usermsg.Plain("already in a room"),
		"active_room_count": count,
	}
	if taken != nil && taken.Code != "" {
		body["room"] = fiber.Map{
			"code":    taken.Code,
			"ends_at": taken.EndsAt.UTC().Format(time.RFC3339),
		}
	}
	return c.Status(fiber.StatusConflict).JSON(fiber.Map{
		"success": false,
		"error":   body,
	})
}

// companionGiftGate adapts the coin wallet to the lobby socket.
// It does not log the account id.
type companionGiftGate struct {
	repo *repository.CompanionGiftRepository
}

func (g companionGiftGate) ClaimCompanionGift(userID uuid.UUID, now time.Time) (lobby.CompanionGift, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	granted, balance, day, err := g.repo.ClaimDaily(ctx, userID, now)
	if err != nil {
		return lobby.CompanionGift{}, err
	}
	return lobby.CompanionGift{Granted: granted, Coins: domain.AIBuddyGiftCoins, Balance: balance, Day: day}, nil
}

// mascotRoomGate adapts the room table to the lobby socket.
// It does not log the account id.
type mascotRoomGate struct {
	repo *repository.MascotRoomRepository
}

func newMascotRoomGate(repo *repository.MascotRoomRepository) lobby.RoomGate {
	return mascotRoomGate{repo: repo}
}

func mascotLobbyMateLookup(repo *repository.MascotRoomRepository) lobby.MateLookup {
	if repo == nil {
		return nil
	}
	return func(ctx context.Context, viewer uuid.UUID) map[uuid.UUID]struct{} {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		ids, err := repo.ListLobbyMateIDs(ctx, viewer)
		if err != nil || len(ids) == 0 {
			return nil
		}
		out := make(map[uuid.UUID]struct{}, len(ids))
		for _, id := range ids {
			if id != viewer {
				out[id] = struct{}{}
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	}
}

func (g mascotRoomGate) Enter(userID uuid.UUID, code string) error {
	if g.repo == nil {
		return errors.New("room store unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return lobbyRoomErr(g.repo.CanEnter(ctx, userID, code))
}

func (g mascotRoomGate) InviteRoom(inviter, target uuid.UUID) (string, error) {
	if g.repo == nil {
		return "", errors.New("room store unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	code, err := g.repo.InviteRoom(ctx, inviter, target)
	var taken *repository.AlreadyInRoomError
	switch {
	case errors.As(err, &taken):
		return "", lobby.ErrTargetInRoom
	case errors.Is(err, repository.ErrMascotRoomAlreadyMember):
		return "", lobby.ErrTargetInSameRoom
	case errors.Is(err, repository.ErrMascotRoomNotMember):
		return "", lobby.ErrNoActiveRoom
	}
	return code, lobbyRoomErr(err)
}

// AcceptInvite uses the same Join as POST /mascot/rooms/:code/join, so the
// seat, cap, and end-date rules are the same.
func (g mascotRoomGate) AcceptInvite(inviter, target uuid.UUID, code string) error {
	if g.repo == nil {
		return errors.New("room store unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := g.repo.CanEnter(ctx, inviter, code); err != nil {
		return lobbyRoomErr(err)
	}
	_, err := g.repo.Join(ctx, target, code)
	return lobbyRoomErr(err)
}

func lobbyRoomErr(err error) error {
	var taken *repository.AlreadyInRoomError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &taken):
		return lobby.ErrAlreadyInRoom
	case errors.Is(err, repository.ErrMascotRoomNotFound), errors.Is(err, repository.ErrMascotRoomBadCode):
		return lobby.ErrRoomNotFound
	case errors.Is(err, repository.ErrMascotRoomEnded):
		return lobby.ErrRoomEnded
	case errors.Is(err, repository.ErrMascotRoomNotMember):
		return lobby.ErrNotRoomMember
	case errors.Is(err, repository.ErrMascotRoomFull):
		return lobby.ErrRoomFull
	default:
		return err
	}
}
