package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/lobby"
	"github.com/dadiary/backend/internal/middleware"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/fasthttp/websocket"
	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const aiBase = "/api/v1/mascot/ai-activities"

func aiModels() []any {
	return []any{
		&domain.User{}, &domain.UserCoinWallet{}, &domain.UserCoinLedger{},
		&domain.UserAIFriendship{}, &domain.AIQuizAnswer{}, &domain.AILostItemClaim{},
		&domain.AIWashSession{}, &domain.AIRoomVisit{}, &domain.AILobbyGreet{},
	}
}

type aiApp struct {
	app  *fiber.App
	db   *gorm.DB
	user uuid.UUID
	now  time.Time
	// as is the signed-in account; uuid.Nil is logged out.
	as    uuid.UUID
	email string
}

func newAIApp(t *testing.T) *aiApp {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:ai_http_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(aiModels()...); err != nil {
		t.Fatal(err)
	}
	a := &aiApp{db: db, now: time.Date(2026, 3, 4, 9, 0, 0, 0, streaktime.Location), email: "ai-admin@test.com"}
	a.user = a.newUser(t, a.email)
	a.as = a.user
	h := NewMascotHandler(nil, &config.Config{AdminEmails: []string{a.email}})
	h.AttachAIActivities(repository.NewAIActivityRepository(db))
	h.aiNow = func() time.Time { return a.now }
	a.app = fiber.New(fiber.Config{DisableStartupMessage: true})
	h.RegisterAIActivities(a.app.Group("/api/v1"), func(c *fiber.Ctx) error {
		if a.as != uuid.Nil {
			email := a.email
			if a.as != a.user {
				email = "someone@test.com"
			}
			c.Locals(middleware.LocalsUserID, a.as)
			c.Locals(middleware.LocalsUserEmail, email)
		}
		return c.Next()
	})
	return a
}

func (a *aiApp) newUser(t *testing.T, email string) uuid.UUID {
	t.Helper()
	u := &domain.User{Email: email, Username: "ai-" + uuid.NewString(), IsActive: true}
	if err := repository.NewUserRepository(a.db).Create(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	return u.ID
}

func (a *aiApp) get(t *testing.T, path string) map[string]any {
	t.Helper()
	status, env := mascotCall(t, a.app, http.MethodGet, aiBase+path, "")
	if status != http.StatusOK {
		t.Fatalf("GET %s: %d %#v", path, status, env)
	}
	return mascotData(t, env)
}

func (a *aiApp) post(t *testing.T, path, body string) map[string]any {
	t.Helper()
	status, env := mascotCall(t, a.app, http.MethodPost, aiBase+path, body)
	if status != http.StatusOK {
		t.Fatalf("POST %s: %d %#v", path, status, env)
	}
	return mascotData(t, env)
}

func (a *aiApp) fail(t *testing.T, path, body string, status int, code string) map[string]any {
	t.Helper()
	got, env := mascotCall(t, a.app, http.MethodPost, aiBase+path, body)
	if got != status || mascotCode(t, env) != code {
		t.Fatalf("POST %s %s: %d %#v, want %d %s", path, body, got, env, status, code)
	}
	raw, _ := json.Marshal(env)
	var out struct {
		Error map[string]any `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out.Error
}

func (a *aiApp) balance(t *testing.T) int64 {
	t.Helper()
	var w []domain.UserCoinWallet
	if err := a.db.Where("user_id = ?", a.user).Find(&w).Error; err != nil {
		t.Fatal(err)
	}
	if len(w) == 0 {
		return 0
	}
	return w[0].Balance
}

func aiField(t *testing.T, data map[string]any, key string) map[string]any {
	t.Helper()
	v, ok := data[key].(map[string]any)
	if !ok {
		t.Fatalf("%s missing in %#v", key, data)
	}
	return v
}

func aiExpect(t *testing.T, data map[string]any, want map[string]any) {
	t.Helper()
	for k, v := range want {
		got, ok := data[k]
		if !ok || got != v {
			t.Fatalf("%s = %#v, want %#v in %#v", k, got, v, data)
		}
	}
}

func TestAIActivitiesAreBehindTheMascotGate(t *testing.T) {
	a := newAIApp(t)
	stranger := a.newUser(t, "someone@test.com")
	routes := []struct{ method, path string }{
		{http.MethodGet, ""}, {http.MethodGet, "/quiz"}, {http.MethodPost, "/quiz/answer"},
		{http.MethodGet, "/lost-item"}, {http.MethodPost, "/lost-item/claim"},
		{http.MethodPost, "/wash-timer/start"}, {http.MethodPost, "/wash-timer/complete"},
		{http.MethodGet, "/companions"}, {http.MethodGet, "/room-visitor"},
		{http.MethodPost, "/room-visitor/greet"},
	}
	for _, r := range routes {
		a.as = uuid.Nil
		status, env := mascotCall(t, a.app, r.method, aiBase+r.path, "")
		if status != http.StatusUnauthorized || mascotCode(t, env) != "unauthorized" {
			t.Fatalf("anon %s %s: %d", r.method, r.path, status)
		}
		a.as = stranger
		status, env = mascotCall(t, a.app, r.method, aiBase+r.path, "")
		if status == http.StatusNotFound && mascotCode(t, env) == "not_found" {
			t.Fatalf("signed-in user blocked at gate %s %s", r.method, r.path)
		}
	}
	a.as = stranger
	status, env := mascotCall(t, a.app, http.MethodGet, aiBase+"/quiz", "")
	if status != http.StatusOK {
		t.Fatalf("stranger quiz %d %#v", status, env)
	}
}

func TestAIQuizHTTP(t *testing.T) {
	a := newAIApp(t)
	question, host := domain.AIDailyQuiz(a.now)

	before := a.get(t, "/quiz")
	aiExpect(t, before, map[string]any{
		"day": "2026-03-04", "question_id": question.ID, "host_persona": host.ID,
		"host_name": host.Name, "answered": false,
	})
	for _, secret := range []string{"correct_index", "explanation", "correct", "selected_index", "coins_awarded"} {
		if _, leaked := before[secret]; leaked {
			t.Fatalf("%s leaked before answering: %#v", secret, before)
		}
	}
	if n := len(before["options"].([]any)); n != len(question.Options) {
		t.Fatalf("options %d", n)
	}

	a.fail(t, "/quiz/answer", "", http.StatusBadRequest, "invalid_body")
	a.fail(t, "/quiz/answer", `{"option_index":0,"coins":99}`, http.StatusBadRequest, "invalid_body")
	a.fail(t, "/quiz/answer", `{}`, http.StatusBadRequest, "bad_option")
	a.fail(t, "/quiz/answer", `{"option_index":-1}`, http.StatusBadRequest, "bad_option")
	a.fail(t, "/quiz/answer", `{"option_index":4}`, http.StatusBadRequest, "bad_option")

	right := `{"option_index":` + string(rune('0'+question.Correct)) + `}`
	got := a.post(t, "/quiz/answer", right)
	aiExpect(t, got, map[string]any{
		"correct": true, "correct_index": float64(question.Correct), "coins_awarded": float64(10),
		"coin_balance": float64(10), "explanation": question.Explanation, "host_persona": host.ID,
	})
	aiExpect(t, aiField(t, got, "friendship"), map[string]any{
		"persona": host.ID, "points": float64(10), "points_added": float64(10), "level": float64(1),
		"next_level_points": float64(30), "daily_points": float64(10), "daily_points_cap": float64(30),
		"leveled_up": false, "new_level": nil, "milestone_coins_awarded": float64(0),
	})

	a.fail(t, "/quiz/answer", right, http.StatusConflict, "already_answered")
	if a.balance(t) != 10 {
		t.Fatalf("duplicate answer paid: %d", a.balance(t))
	}
	aiExpect(t, a.get(t, "/quiz"), map[string]any{
		"answered": true, "selected_index": float64(question.Correct), "correct": true,
		"correct_index": float64(question.Correct), "coins_awarded": float64(10),
		"explanation": question.Explanation,
	})

	a.now = a.now.AddDate(0, 0, 1)
	next, _ := domain.AIDailyQuiz(a.now)
	wrong := (next.Correct + 1) % len(next.Options)
	got = a.post(t, "/quiz/answer", `{"option_index":`+string(rune('0'+wrong))+`}`)
	aiExpect(t, got, map[string]any{
		"question_id": next.ID, "correct": false, "coins_awarded": float64(3), "coin_balance": float64(13),
	})
	var ledger []domain.UserCoinLedger
	if err := a.db.Where("user_id = ? AND reason = ?", a.user, "ai_quiz_daily").Order("id").Find(&ledger).Error; err != nil {
		t.Fatal(err)
	}
	if len(ledger) != 2 || ledger[0].ID != "ai_quiz_daily:"+a.user.String()+":2026-03-04" {
		t.Fatalf("ledger %+v", ledger)
	}
}

func TestAILostItemHTTP(t *testing.T) {
	a := newAIApp(t)
	item := a.get(t, "/lost-item")
	wantItem, owner, spot := domain.AIDailyLostItem(a.user, a.now, len(lobby.ParkSpots()))
	at := lobby.ParkSpots()[spot]
	aiExpect(t, item, map[string]any{
		"day": "2026-03-04", "item_id": wantItem.ID, "item_name": wantItem.Name,
		"owner_persona": owner.ID, "owner_name": owner.Name, "x": at.X, "y": at.Y,
		"hint": wantItem.HintFor(owner, at.Area), "claimed": false,
	})

	got := a.post(t, "/lost-item/claim", "")
	aiExpect(t, got, map[string]any{
		"item_id": wantItem.ID, "owner_persona": owner.ID, "coins_awarded": float64(5),
		"coin_balance": float64(5), "already_claimed": false,
	})
	reply := got["reply_message"].(string)
	if reply == "" {
		t.Fatal("no thank-you")
	}
	aiExpect(t, aiField(t, got, "friendship"), map[string]any{"persona": owner.ID, "points": float64(10), "points_added": float64(10)})

	again := a.post(t, "/lost-item/claim", "")
	aiExpect(t, again, map[string]any{
		"already_claimed": true, "coins_awarded": float64(0), "coin_balance": float64(5), "reply_message": reply,
	})
	aiExpect(t, aiField(t, again, "friendship"), map[string]any{"points": float64(10), "points_added": float64(0)})
	aiExpect(t, a.get(t, "/lost-item"), map[string]any{"claimed": true, "x": at.X, "y": at.Y})

	a.now = a.now.AddDate(0, 0, 1)
	aiExpect(t, a.get(t, "/lost-item"), map[string]any{"day": "2026-03-05", "claimed": false})
	aiExpect(t, a.post(t, "/lost-item/claim", ""), map[string]any{"coins_awarded": float64(5), "coin_balance": float64(10)})
}

func TestAIWashTimerHTTP(t *testing.T) {
	a := newAIApp(t)
	a.fail(t, "/wash-timer/start", `{"persona":"be_na"}`, http.StatusBadRequest, "bad_persona")
	a.fail(t, "/wash-timer/start", `{"persona":`, http.StatusBadRequest, "invalid_body")

	start := a.post(t, "/wash-timer/start", "")
	aiExpect(t, start, map[string]any{
		"persona": "be_may", "persona_name": "Bé Mây", "target_seconds": float64(60),
		"min_seconds": float64(55), "daily_reward_claimed": false,
		"started_at": "2026-03-04T02:00:00Z", "expires_at": "2026-03-04T02:15:00Z",
	})
	if lines := start["coaching_lines"].([]any); len(lines) != 4 || lines[1].(map[string]any)["at_second"] != float64(20) {
		t.Fatalf("coaching %#v", lines)
	}
	id := start["session_id"].(string)
	body := `{"session_id":"` + id + `"}`

	a.now = a.now.Add(54*time.Second + 500*time.Millisecond)
	early := a.fail(t, "/wash-timer/complete", body, http.StatusBadRequest, "too_early")
	if early["remaining_seconds"] != float64(1) || early["message"] == "" {
		t.Fatalf("early %#v", early)
	}
	if a.balance(t) != 0 {
		t.Fatal("too early paid")
	}
	a.now = a.now.Add(500 * time.Millisecond)
	done := a.post(t, "/wash-timer/complete", body)
	aiExpect(t, done, map[string]any{
		"session_id": id, "persona": "be_may", "completed": true, "coins_awarded": float64(5),
		"coin_balance": float64(5), "daily_reward_claimed": true,
	})
	aiExpect(t, aiField(t, done, "friendship"), map[string]any{"persona": "be_may", "points": float64(10)})
	a.fail(t, "/wash-timer/complete", body, http.StatusConflict, "session_already_completed")

	second := a.post(t, "/wash-timer/start", `{"persona":"be_tra"}`)
	aiExpect(t, second, map[string]any{"persona": "be_tra", "daily_reward_claimed": true})
	a.now = a.now.Add(time.Minute)
	done = a.post(t, "/wash-timer/complete", `{"session_id":"`+second["session_id"].(string)+`"}`)
	aiExpect(t, done, map[string]any{
		"completed": true, "coins_awarded": float64(0), "coin_balance": float64(5), "daily_reward_claimed": true,
	})
	aiExpect(t, aiField(t, done, "friendship"), map[string]any{"persona": "be_tra", "points_added": float64(10)})

	// Starting again replaces the unfinished session.
	stale := a.post(t, "/wash-timer/start", "")["session_id"].(string)
	fresh := a.post(t, "/wash-timer/start", "{}")["session_id"].(string)
	a.now = a.now.Add(time.Minute)
	a.fail(t, "/wash-timer/complete", `{"session_id":"`+stale+`"}`, http.StatusNotFound, "session_not_found")
	a.fail(t, "/wash-timer/complete", `{"session_id":"nope"}`, http.StatusNotFound, "session_not_found")
	a.fail(t, "/wash-timer/complete", `{"session_id":"`+uuid.NewString()+`"}`, http.StatusNotFound, "session_not_found")
	a.fail(t, "/wash-timer/complete", "", http.StatusBadRequest, "invalid_body")

	a.now = a.now.Add(domain.AIWashSessionTTL)
	a.fail(t, "/wash-timer/complete", `{"session_id":"`+fresh+`"}`, http.StatusConflict, "session_expired")

	a.now = time.Date(2026, 3, 5, 7, 0, 0, 0, streaktime.Location)
	next := a.post(t, "/wash-timer/start", "")
	aiExpect(t, next, map[string]any{"daily_reward_claimed": false})
	a.now = a.now.Add(55 * time.Second)
	aiExpect(t, a.post(t, "/wash-timer/complete", `{"session_id":"`+next["session_id"].(string)+`"}`),
		map[string]any{"coins_awarded": float64(5), "coin_balance": float64(10)})
}

func TestAIWashSessionBelongsToItsOwner(t *testing.T) {
	a := newAIApp(t)
	id := a.post(t, "/wash-timer/start", "")["session_id"].(string)
	other := a.newUser(t, "other-admin@test.com")
	a.now = a.now.Add(time.Minute)
	repo := repository.NewAIActivityRepository(a.db)
	_, err := repo.CompleteWash(context.Background(), other, uuid.MustParse(id), a.now)
	if err != repository.ErrAIWashNotFound {
		t.Fatalf("another account: %v", err)
	}
}

func TestAICompanionsRoomVisitorAndSummaryHTTP(t *testing.T) {
	a := newAIApp(t)
	list := a.get(t, "/companions")["companions"].([]any)
	if len(list) != 6 {
		t.Fatalf("companions %d", len(list))
	}
	for i, c := range domain.AICompanions() {
		got := list[i].(map[string]any)
		look := c.LookAt(a.now)
		aiExpect(t, got, map[string]any{
			"persona": c.ID, "name": c.Name, "gender": c.Gender, "level": float64(1), "points": float64(0),
			"next_level_points": float64(30), "daily_points": float64(0), "daily_points_cap": float64(30),
			"today_story": domain.AIDailyStory(c, a.now),
		})
		aiExpect(t, aiField(t, got, "look"), map[string]any{"outfit": look.Outfit, "hair": look.Hair, "accessory": look.Accessory})
		milestones := got["milestones"].([]any)
		if len(milestones) != 4 {
			t.Fatalf("milestones %#v", milestones)
		}
		aiExpect(t, milestones[0].(map[string]any), map[string]any{
			"level": float64(2), "points": float64(30), "coins": float64(10), "unlocked": false,
		})
	}

	// Suong is the best friend, so she visits.
	if err := a.db.Create(&domain.UserAIFriendship{
		UserID: a.user, Persona: domain.AICompanionSuong, Points: 278, Level: 4,
		LastInteractionAt: a.now, UpdatedAt: a.now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	visitor := a.get(t, "/room-visitor")
	aiExpect(t, visitor, map[string]any{"persona": "be_suong", "name": "Bé Sương", "gender": "female", "level": float64(4), "greeted_today": false})
	if _, ok := visitor["reply_message"]; ok || visitor["greeting"] == "" {
		t.Fatalf("visitor %#v", visitor)
	}

	got := a.post(t, "/room-visitor/greet", "")
	aiExpect(t, got, map[string]any{
		"persona": "be_suong", "gender": "female", "already_greeted": false, "coins_awarded": float64(30), "coin_balance": float64(30),
	})
	aiExpect(t, aiField(t, got, "friendship"), map[string]any{
		"points": float64(283), "points_added": float64(5), "level": float64(5), "leveled_up": true,
		"new_level": float64(5), "milestone_coins_awarded": float64(30), "next_level_points": nil,
	})
	reply := got["reply_message"].(string)
	again := a.post(t, "/room-visitor/greet", "")
	aiExpect(t, again, map[string]any{
		"already_greeted": true, "coins_awarded": float64(0), "coin_balance": float64(30), "reply_message": reply,
	})
	aiExpect(t, aiField(t, again, "friendship"), map[string]any{"points": float64(283), "points_added": float64(0)})
	aiExpect(t, a.get(t, "/room-visitor"), map[string]any{"greeted_today": true, "reply_message": reply})

	summary := a.get(t, "")
	aiExpect(t, summary, map[string]any{"day": "2026-03-04", "coin_balance": float64(30)})
	aiExpect(t, aiField(t, summary, "quiz"), map[string]any{"answered": false})
	if _, leaked := summary["quiz"].(map[string]any)["correct_index"]; leaked {
		t.Fatal("summary leaks the answer")
	}
	aiExpect(t, aiField(t, summary, "lost_item"), map[string]any{"claimed": false})
	aiExpect(t, aiField(t, summary, "wash_timer"), map[string]any{
		"target_seconds": float64(60), "min_seconds": float64(55), "reward_coins": float64(5), "daily_reward_claimed": false,
	})
	aiExpect(t, aiField(t, summary, "room_visitor"), map[string]any{"persona": "be_suong", "greeted_today": true})
	suong := summary["companions"].([]any)[5].(map[string]any)
	aiExpect(t, suong, map[string]any{"persona": "be_suong", "level": float64(5), "next_level_points": nil, "daily_points": float64(5)})
}

func TestMaleCompanionActivitiesHTTP(t *testing.T) {
	for _, persona := range []string{domain.AICompanionGio, domain.AICompanionMam} {
		t.Run(persona, func(t *testing.T) {
			a := newAIApp(t)
			c, _ := domain.AICompanionByID(persona)

			start := a.post(t, "/wash-timer/start", `{"persona":"`+persona+`"}`)
			aiExpect(t, start, map[string]any{"persona": persona, "persona_name": c.Name})
			if lines := start["coaching_lines"].([]any); len(lines) != 4 {
				t.Fatalf("coaching %#v", lines)
			}
			a.now = a.now.Add(time.Minute)
			done := a.post(t, "/wash-timer/complete", `{"session_id":"`+start["session_id"].(string)+`"}`)
			aiExpect(t, done, map[string]any{"persona": persona, "completed": true})
			if done["reply_message"] == "" {
				t.Fatalf("no completion line %#v", done)
			}

			if err := a.db.Model(&domain.UserAIFriendship{}).Where("user_id = ? AND persona = ?", a.user, persona).
				Update("points", 100).Error; err != nil {
				t.Fatal(err)
			}
			visitor := a.get(t, "/room-visitor")
			aiExpect(t, visitor, map[string]any{"persona": persona, "name": c.Name, "gender": "male"})
			aiExpect(t, aiField(t, visitor, "look"), map[string]any{"hair": c.Hair})
			greet := a.post(t, "/room-visitor/greet", "")
			aiExpect(t, greet, map[string]any{"persona": persona, "gender": "male", "already_greeted": false})
			if visitor["greeting"] == "" || greet["reply_message"] == "" {
				t.Fatalf("silent visit %#v %#v", visitor, greet)
			}
		})
	}
}

func TestLobbyAIFriendshipOverWebSocket(t *testing.T) {
	r := newBuddyRig(t, 1)
	if err := r.store.db.AutoMigrate(aiModels()...); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewAIActivityRepository(r.store.db)
	r.hub.SetCompanionFriends(companionFriendGate{repo: repo})
	conn, hello := r.dial(t, 0, lobbyJoinFrame())
	bot := wireBots(hello["people"])[0]
	wave := []byte(`{"v":1,"channel":"lobby","op":"wave","target":"` + bot["id"].(string) + `"}`)
	if err := conn.WriteMessage(websocket.TextMessage, wave); err != nil {
		t.Fatal(err)
	}
	got := readUntil(t, conn, lobby.OpAIFriendship)
	aiExpect(t, got, map[string]any{
		"channel": "lobby", "from": bot["id"], "persona": bot["persona"], "name": bot["nickname"],
		"points_added": float64(5), "points": float64(5), "level": float64(1), "leveled_up": false,
		"milestone_coins_awarded": float64(0), "balance": float64(5),
	})
	if day := got["vn_date"].(string); day == "" || strings.Count(day, "-") != 2 {
		t.Fatalf("day %q", day)
	}
	var f domain.UserAIFriendship
	if err := r.store.db.Where("user_id = ? AND persona = ?", r.users[0].ID, bot["persona"]).Take(&f).Error; err != nil || f.Points != 5 {
		t.Fatalf("friendship %+v %v", f, err)
	}
}
