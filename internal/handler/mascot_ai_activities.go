package handler

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/lobby"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/pkg/response"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// AttachAIActivities serves the AI Companion activities behind the same Bé Da
// gate as the other mascot routes.
func (h *MascotHandler) AttachAIActivities(repo *repository.AIActivityRepository) {
	if h != nil {
		h.ai = repo
	}
}

// RegisterAIActivities mounts /mascot/ai-activities.
func (h *MascotHandler) RegisterAIActivities(api fiber.Router, jwt fiber.Handler) {
	const base = "/mascot/ai-activities"
	api.Get(base, jwt, h.AIActivities)
	api.Get(base+"/quiz", jwt, h.AIQuiz)
	api.Post(base+"/quiz/answer", jwt, h.AnswerAIQuiz)
	api.Get(base+"/lost-item", jwt, h.AILostItem)
	api.Post(base+"/lost-item/claim", jwt, h.ClaimAILostItem)
	api.Post(base+"/wash-timer/start", jwt, h.StartAIWash)
	api.Post(base+"/wash-timer/complete", jwt, h.CompleteAIWash)
	api.Get(base+"/companions", jwt, h.AICompanions)
	api.Get(base+"/room-visitor", jwt, h.AIRoomVisitor)
	api.Post(base+"/room-visitor/greet", jwt, h.GreetAIRoomVisitor)
}

func (h *MascotHandler) allowAI(c *fiber.Ctx) (uuid.UUID, bool) {
	if h == nil || h.ai == nil {
		_ = response.Error(c, fiber.StatusServiceUnavailable, "service_unavailable", "mascot unavailable")
		return uuid.Nil, false
	}
	return h.allow(c)
}

func (h *MascotHandler) aiClock() time.Time {
	if h != nil && h.aiNow != nil {
		return h.aiNow()
	}
	return time.Now()
}

// aiSnapshot loads today's progress for a read endpoint.
func (h *MascotHandler) aiSnapshot(c *fiber.Ctx, uid uuid.UUID, now time.Time) (repository.AIActivityState, bool) {
	state, err := h.ai.State(c.UserContext(), uid, now)
	if err != nil {
		_ = writeAIActivityErr(c, err)
		return state, false
	}
	return state, true
}

// AIActivities is GET /api/v1/mascot/ai-activities.
func (h *MascotHandler) AIActivities(c *fiber.Ctx) error {
	uid, ok := h.allowAI(c)
	if !ok {
		return nil
	}
	now := h.aiClock()
	state, ok := h.aiSnapshot(c, uid, now)
	if !ok {
		return nil
	}
	return response.JSON(c, fiber.StatusOK, dto.AIActivitySummary{
		Day:         domain.AIActivityDay(now),
		CoinBalance: state.CoinBalance,
		Quiz:        aiQuizView(now, state),
		LostItem:    aiLostItemView(uid, now, state),
		WashTimer: dto.AIWashTimerView{
			TargetSeconds:      domain.AIWashTargetSeconds,
			MinSeconds:         domain.AIWashMinSeconds,
			RewardCoins:        domain.AIWashTimerCoins,
			DailyRewardClaimed: state.WashRewarded,
		},
		Companions:  aiCompanionStates(now, state),
		RoomVisitor: aiRoomVisitorView(uid, now, state),
	})
}

// AIQuiz is GET /api/v1/mascot/ai-activities/quiz.
func (h *MascotHandler) AIQuiz(c *fiber.Ctx) error {
	uid, ok := h.allowAI(c)
	if !ok {
		return nil
	}
	now := h.aiClock()
	state, ok := h.aiSnapshot(c, uid, now)
	if !ok {
		return nil
	}
	return response.JSON(c, fiber.StatusOK, aiQuizView(now, state))
}

// AnswerAIQuiz is POST /api/v1/mascot/ai-activities/quiz/answer with
// {"option_index":0}. One answer per Vietnam day; a second is 409.
func (h *MascotHandler) AnswerAIQuiz(c *fiber.Ctx) error {
	uid, ok := h.allowAI(c)
	if !ok {
		return nil
	}
	var body dto.AIQuizAnswerRequest
	if len(c.Body()) == 0 || decodeStrict(c.Body(), &body) != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", "body must be valid JSON")
	}
	if body.OptionIndex == nil {
		return writeAIActivityErr(c, repository.ErrAIQuizBadOption)
	}
	now := h.aiClock()
	got, err := h.ai.AnswerQuiz(c.UserContext(), uid, *body.OptionIndex, now)
	if err != nil {
		return writeAIActivityErr(c, err)
	}
	return response.JSON(c, fiber.StatusOK, dto.AIQuizAnswerResponse{
		Day:           got.Answer.Day,
		QuestionID:    got.Question.ID,
		HostPersona:   got.Answer.HostPersona,
		SelectedIndex: got.Answer.SelectedIndex,
		Correct:       got.Answer.Correct,
		CorrectIndex:  got.Question.Correct,
		Explanation:   got.Question.Explanation,
		CoinsAwarded:  got.Coins,
		CoinBalance:   got.Balance,
		Friendship:    aiFriendshipView(got.Friendship),
	})
}

// AILostItem is GET /api/v1/mascot/ai-activities/lost-item.
func (h *MascotHandler) AILostItem(c *fiber.Ctx) error {
	uid, ok := h.allowAI(c)
	if !ok {
		return nil
	}
	now := h.aiClock()
	state, ok := h.aiSnapshot(c, uid, now)
	if !ok {
		return nil
	}
	return response.JSON(c, fiber.StatusOK, aiLostItemView(uid, now, state))
}

// ClaimAILostItem is POST /api/v1/mascot/ai-activities/lost-item/claim. It
// takes no body. A repeat answers already_claimed and pays nothing.
func (h *MascotHandler) ClaimAILostItem(c *fiber.Ctx) error {
	uid, ok := h.allowAI(c)
	if !ok {
		return nil
	}
	now := h.aiClock()
	got, err := h.ai.ClaimLostItem(c.UserContext(), uid, now)
	if err != nil {
		return writeAIActivityErr(c, err)
	}
	owner, _ := domain.AICompanionByID(got.Claim.OwnerPersona)
	item, _ := domain.AILostItemByID(got.Claim.ItemID)
	return response.JSON(c, fiber.StatusOK, dto.AILostItemClaimResponse{
		Day:            got.Claim.Day,
		ItemID:         got.Claim.ItemID,
		ItemName:       item.Name,
		OwnerPersona:   owner.ID,
		OwnerName:      owner.Name,
		CoinsAwarded:   got.Coins,
		CoinBalance:    got.Balance,
		AlreadyClaimed: got.AlreadyClaimed,
		ReplyMessage:   domain.AILostItemThanks(owner, item, now),
		Friendship:     aiFriendshipView(got.Friendship),
	})
}

// StartAIWash is POST /api/v1/mascot/ai-activities/wash-timer/start with
// {"persona":"be_may"}. An empty body or persona means Minh Anh (be_may).
func (h *MascotHandler) StartAIWash(c *fiber.Ctx) error {
	uid, ok := h.allowAI(c)
	if !ok {
		return nil
	}
	var body dto.AIWashStartRequest
	if len(c.Body()) > 0 {
		if err := decodeStrict(c.Body(), &body); err != nil {
			return response.Error(c, fiber.StatusBadRequest, "invalid_body", "body must be valid JSON")
		}
	}
	persona := strings.TrimSpace(body.Persona)
	if persona == "" {
		persona = domain.AICompanionMay
	}
	companion, ok := domain.AICompanionByID(persona)
	if !ok {
		return response.Error(c, fiber.StatusBadRequest, "bad_persona", "Chọn một bé trong sáu bé nhé.")
	}
	session, rewarded, err := h.ai.StartWash(c.UserContext(), uid, companion.ID, h.aiClock())
	if err != nil {
		return writeAIActivityErr(c, err)
	}
	lines := domain.AIWashCoaching(companion)
	coaching := make([]dto.AIWashCoachLine, len(lines))
	for i, l := range lines {
		coaching[i] = dto.AIWashCoachLine{AtSecond: l.AtSecond, Text: l.Text}
	}
	return response.JSON(c, fiber.StatusOK, dto.AIWashStartResponse{
		SessionID:          session.ID.String(),
		Persona:            companion.ID,
		PersonaName:        companion.Name,
		StartedAt:          session.StartedAt.UTC().Format(time.RFC3339Nano),
		ExpiresAt:          session.StartedAt.Add(domain.AIWashSessionTTL).UTC().Format(time.RFC3339Nano),
		TargetSeconds:      session.TargetSeconds,
		MinSeconds:         session.MinSeconds,
		DailyRewardClaimed: rewarded,
		CoachingLines:      coaching,
	})
}

// CompleteAIWash is POST /api/v1/mascot/ai-activities/wash-timer/complete with
// {"session_id":"..."}.
func (h *MascotHandler) CompleteAIWash(c *fiber.Ctx) error {
	uid, ok := h.allowAI(c)
	if !ok {
		return nil
	}
	var body dto.AIWashCompleteRequest
	if len(c.Body()) == 0 || decodeStrict(c.Body(), &body) != nil {
		return response.Error(c, fiber.StatusBadRequest, "invalid_body", "body must be valid JSON")
	}
	sessionID, err := uuid.Parse(strings.TrimSpace(body.SessionID))
	if err != nil {
		return writeAIActivityErr(c, repository.ErrAIWashNotFound)
	}
	now := h.aiClock()
	got, err := h.ai.CompleteWash(c.UserContext(), uid, sessionID, now)
	if err != nil {
		return writeAIActivityErr(c, err)
	}
	companion, _ := domain.AICompanionByID(got.Persona)
	return response.JSON(c, fiber.StatusOK, dto.AIWashCompleteResponse{
		SessionID:          sessionID.String(),
		Persona:            got.Persona,
		Completed:          true,
		CoinsAwarded:       got.Coins,
		CoinBalance:        got.Balance,
		DailyRewardClaimed: true,
		ReplyMessage:       domain.AIWashDoneLine(companion, now),
		Friendship:         aiFriendshipView(got.Friendship),
	})
}

// AICompanions is GET /api/v1/mascot/ai-activities/companions.
func (h *MascotHandler) AICompanions(c *fiber.Ctx) error {
	uid, ok := h.allowAI(c)
	if !ok {
		return nil
	}
	now := h.aiClock()
	state, ok := h.aiSnapshot(c, uid, now)
	if !ok {
		return nil
	}
	return response.JSON(c, fiber.StatusOK, dto.AICompanionsResponse{
		Day:        domain.AIActivityDay(now),
		Companions: aiCompanionStates(now, state),
	})
}

// AIRoomVisitor is GET /api/v1/mascot/ai-activities/room-visitor.
func (h *MascotHandler) AIRoomVisitor(c *fiber.Ctx) error {
	uid, ok := h.allowAI(c)
	if !ok {
		return nil
	}
	now := h.aiClock()
	state, ok := h.aiSnapshot(c, uid, now)
	if !ok {
		return nil
	}
	return response.JSON(c, fiber.StatusOK, aiRoomVisitorView(uid, now, state))
}

// GreetAIRoomVisitor is POST /api/v1/mascot/ai-activities/room-visitor/greet.
// It takes no body and touches no room, routine, or check-in.
func (h *MascotHandler) GreetAIRoomVisitor(c *fiber.Ctx) error {
	uid, ok := h.allowAI(c)
	if !ok {
		return nil
	}
	now := h.aiClock()
	got, err := h.ai.GreetRoomVisitor(c.UserContext(), uid, now)
	if err != nil {
		return writeAIActivityErr(c, err)
	}
	companion, _ := domain.AICompanionByID(got.Persona)
	return response.JSON(c, fiber.StatusOK, dto.AIRoomGreetResponse{
		Day:            domain.AIActivityDay(now),
		Persona:        companion.ID,
		Name:           companion.Name,
		Gender:         companion.Gender,
		AlreadyGreeted: got.AlreadyGreeted,
		ReplyMessage:   domain.AIRoomReply(companion, now),
		CoinsAwarded:   got.Friendship.MilestoneCoins,
		CoinBalance:    got.Balance,
		Friendship:     aiFriendshipView(got.Friendship),
	})
}

// companionFriendGate adapts lobby greetings to friendship points. It does
// not log the account id.
type companionFriendGate struct {
	repo *repository.AIActivityRepository
}

func (g companionFriendGate) GreetCompanion(userID uuid.UUID, persona string, now time.Time) (lobby.CompanionFriendship, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	got, err := g.repo.GreetInLobby(ctx, userID, persona, now)
	if err != nil {
		return lobby.CompanionFriendship{}, err
	}
	return lobby.CompanionFriendship{
		Counted:        got.Counted,
		PointsAdded:    got.Friendship.PointsAdded,
		Points:         got.Friendship.Points,
		Level:          got.Friendship.Level,
		LeveledUp:      got.Friendship.LeveledUp,
		MilestoneCoins: got.Friendship.MilestoneCoins,
		Balance:        got.Balance,
		Day:            domain.AIActivityDay(now),
	}, nil
}

func aiQuizView(now time.Time, state repository.AIActivityState) dto.AIQuizView {
	question, host := domain.AIDailyQuiz(now)
	answer := state.QuizAnswer
	if answer != nil {
		if q, ok := domain.AIQuizByID(answer.QuestionID); ok {
			question = q
		}
		if c, ok := domain.AICompanionByID(answer.HostPersona); ok {
			host = c
		}
	}
	options := make([]dto.AIQuizOption, len(question.Options))
	for i, o := range question.Options {
		options[i] = dto.AIQuizOption{ID: o.ID, Label: o.Label}
	}
	view := dto.AIQuizView{
		Day:         domain.AIActivityDay(now),
		QuestionID:  question.ID,
		HostPersona: host.ID,
		HostName:    host.Name,
		Prompt:      question.Prompt,
		Options:     options,
	}
	if answer != nil {
		view.Answered = true
		view.SelectedIndex = &answer.SelectedIndex
		view.Correct = &answer.Correct
		view.CorrectIndex = &question.Correct
		view.Explanation = question.Explanation
		view.CoinsAwarded = &answer.Coins
	}
	return view
}

func aiLostItemView(userID uuid.UUID, now time.Time, state repository.AIActivityState) dto.AILostItemView {
	spots := lobby.ParkSpots()
	item, owner, index := domain.AIDailyLostItem(userID, now, len(spots))
	if claim := state.LostClaim; claim != nil {
		if it, ok := domain.AILostItemByID(claim.ItemID); ok {
			item = it
		}
		if c, ok := domain.AICompanionByID(claim.OwnerPersona); ok {
			owner = c
		}
	}
	spot := spots[index]
	return dto.AILostItemView{
		Day:          domain.AIActivityDay(now),
		ItemID:       item.ID,
		ItemName:     item.Name,
		OwnerPersona: owner.ID,
		OwnerName:    owner.Name,
		Hint:         item.HintFor(owner, spot.Area),
		X:            spot.X,
		Y:            spot.Y,
		Claimed:      state.LostClaim != nil,
	}
}

func aiCompanionStates(now time.Time, state repository.AIActivityState) []dto.AICompanionState {
	day := domain.AIActivityDay(now)
	companions := domain.AICompanions()
	out := make([]dto.AICompanionState, 0, len(companions))
	for _, c := range companions {
		f := state.Friendships[c.ID]
		level := max(f.Level, 1)
		var milestones []dto.AIMilestone
		for _, step := range domain.AIFriendshipLevels() {
			if step.Coins > 0 {
				milestones = append(milestones, dto.AIMilestone{
					Level: step.Level, Points: step.Points, Coins: step.Coins, Unlocked: level >= step.Level,
				})
			}
		}
		out = append(out, dto.AICompanionState{
			Persona:         c.ID,
			Name:            c.Name,
			Gender:          c.Gender,
			Look:            aiLook(c, now),
			Level:           level,
			Points:          f.Points,
			NextLevelPoints: aiNextPoints(level),
			DailyPoints:     f.DailyPointsOn(day),
			DailyPointsCap:  domain.AIFriendDailyXPCap,
			TodayStory:      domain.AIDailyStory(c, now),
			Milestones:      milestones,
		})
	}
	return out
}

func aiRoomVisitorView(userID uuid.UUID, now time.Time, state repository.AIActivityState) dto.AIRoomVisitorView {
	c := repository.AIRoomVisitor(userID, now, state.Friendships, state.RoomVisit)
	view := dto.AIRoomVisitorView{
		Day:          domain.AIActivityDay(now),
		Persona:      c.ID,
		Name:         c.Name,
		Gender:       c.Gender,
		Look:         aiLook(c, now),
		Level:        max(state.Friendships[c.ID].Level, 1),
		Greeting:     domain.AIRoomGreeting(c, now),
		GreetedToday: state.RoomVisit != nil,
	}
	if view.GreetedToday {
		view.ReplyMessage = domain.AIRoomReply(c, now)
	}
	return view
}

func aiFriendshipView(f repository.AIFriendshipChange) dto.AIFriendship {
	c, _ := domain.AICompanionByID(f.Persona)
	view := dto.AIFriendship{
		Persona:               f.Persona,
		Name:                  c.Name,
		Level:                 f.Level,
		Points:                f.Points,
		PointsAdded:           f.PointsAdded,
		NextLevelPoints:       aiNextPoints(f.Level),
		DailyPoints:           f.DailyPoints,
		DailyPointsCap:        domain.AIFriendDailyXPCap,
		LeveledUp:             f.LeveledUp,
		MilestoneCoinsAwarded: f.MilestoneCoins,
	}
	if f.LeveledUp {
		level := f.Level
		view.NewLevel = &level
	}
	return view
}

func aiNextPoints(level int) *int {
	points, ok := domain.AIFriendshipNextPoints(level)
	if !ok {
		return nil
	}
	return &points
}

func aiLook(c domain.AICompanion, now time.Time) dto.AILook {
	look := c.LookAt(now)
	return dto.AILook{Outfit: look.Outfit, Hair: look.Hair, Accessory: look.Accessory}
}

func writeAIActivityErr(c *fiber.Ctx, err error) error {
	var early *repository.AIWashTooEarlyError
	switch {
	case errors.As(err, &early):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"error": fiber.Map{
				"code":              "too_early",
				"message":           "Rửa thêm chút nữa nhé, chưa đủ một phút đâu.",
				"remaining_seconds": early.RemainingSeconds,
			},
		})
	case errors.Is(err, repository.ErrAIQuizBadOption):
		return response.Error(c, fiber.StatusBadRequest, "bad_option", "Chọn một đáp án trong danh sách nhé.")
	case errors.Is(err, repository.ErrAIQuizAnswered):
		return response.Error(c, fiber.StatusConflict, "already_answered", "Hôm nay bạn trả lời rồi, mai quay lại nha.")
	case errors.Is(err, repository.ErrAIWashNotFound):
		return response.Error(c, fiber.StatusNotFound, "session_not_found", "Không tìm thấy lượt rửa mặt này, mình bắt đầu lại nhé.")
	case errors.Is(err, repository.ErrAIWashCompleted):
		return response.Error(c, fiber.StatusConflict, "session_already_completed", "Lượt rửa mặt này đã xong rồi.")
	case errors.Is(err, repository.ErrAIWashExpired):
		return response.Error(c, fiber.StatusConflict, "session_expired", "Lượt rửa mặt này để lâu quá, mình bắt đầu lại nhé.")
	default:
		return response.Error(c, fiber.StatusServiceUnavailable, "database_unavailable", "database is not available")
	}
}
