package handler

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/caro"
	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/lobby"
	"github.com/dadiary/backend/internal/middleware"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/token"
	"github.com/fasthttp/websocket"
	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type caroPeer struct {
	mu     sync.Mutex
	frames []string
}

func (p *caroPeer) Send(b []byte) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.frames = append(p.frames, string(b))
	return true
}

func (p *caroPeer) Close() {}

func (p *caroPeer) find(op string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := len(p.frames) - 1; i >= 0; i-- {
		if strings.Contains(p.frames[i], `"op":"`+op+`"`) {
			return p.frames[i]
		}
	}
	return ""
}

type caroPlayer struct {
	id   uuid.UUID
	peer *caroPeer
	card lobby.Person
}

type caroApp struct {
	t      *testing.T
	app    *fiber.App
	db     *gorm.DB
	hub    *lobby.Hub
	m      *caro.Manager
	tokens *token.Service
}

// newCaroApp signs a request in as the account named by X-User, an admin
// unless X-Plain is set.
func newCaroApp(t *testing.T) *caroApp {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:caro_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&domain.User{}, &domain.UserCoinWallet{}, &domain.UserCoinLedger{},
		&domain.CaroMatch{}, &domain.CaroEntry{}, &domain.CaroBossWin{},
		&domain.CaroDailyQuestClaim{}, &domain.CaroWeeklyStat{}, &domain.CaroInvite{}); err != nil {
		t.Fatal(err)
	}
	hub := lobby.NewHub(lobby.Config{Companions: true})
	m := caro.NewManager(repository.NewCaroRepository(db), hub, caro.Config{
		ThinkDelay: func(caro.Tier) time.Duration { return 0 },
	})
	t.Cleanup(m.Shutdown)
	const adminEmail = "admin@caro.test"
	app := fiber.New()
	auth := func(c *fiber.Ctx) error {
		if id, err := uuid.Parse(c.Get("X-User")); err == nil {
			c.Locals(middleware.LocalsUserID, id)
			email := adminEmail
			if c.Get("X-Plain") != "" {
				email = "someone@caro.test"
			}
			c.Locals(middleware.LocalsUserEmail, email)
		}
		return c.Next()
	}
	tokens, err := token.NewService(config.JWTConfig{Secret: "test-secret-for-caro-guests-32b!", AccessTTL: time.Hour, RefreshTTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{AdminEmails: []string{adminEmail}}
	NewCaroHandler(m, cfg).Register(app.Group("/api/v1"), auth)
	NewCaroInviteHandler(m, cfg, tokens).Register(app.Group("/api/v1"), auth, auth)
	return &caroApp{t: t, app: app, db: db, hub: hub, m: m, tokens: tokens}
}

func (a *caroApp) player(nickname string, xu int64) caroPlayer {
	a.t.Helper()
	id := uuid.New()
	u := &domain.User{ID: id, Email: id.String() + "@caro.test", Username: "caro-" + id.String(), IsActive: true}
	if err := a.db.Create(u).Error; err != nil {
		a.t.Fatal(err)
	}
	if err := a.db.Create(&domain.UserCoinWallet{UserID: id, Balance: xu, EarnedBalance: xu, UpdatedAt: time.Now()}).Error; err != nil {
		a.t.Fatal(err)
	}
	p := caroPlayer{id: id, peer: &caroPeer{}}
	a.hub.Attach(p.peer, id)
	body := `{"v":1,"channel":"lobby","op":"join","nickname":"` + nickname + `","outfit":"outfit_pajamas","hair":"hair_sleep_buns","accessory":"accessory_star_clip","x":0.4,"y":0.6,"facing":"right"}`
	for _, frame := range a.hub.Handle(p.peer, id, []byte(body)).Self {
		p.peer.Send(frame)
	}
	card, ok := a.hub.PersonFor(id)
	if !ok {
		a.t.Fatal("did not join")
	}
	p.card = card
	return p
}

func (a *caroApp) call(p caroPlayer, method, path, body string, headers ...string) (int, map[string]any) {
	a.t.Helper()
	h := map[string]string{"X-User": p.id.String()}
	if len(headers) > 0 {
		h["X-Plain"] = "1"
	}
	return mascotCallHeader(a.t, a.app, method, "/api/v1/mascot/caro"+path, body, h)
}

func (a *caroApp) ok(want int, p caroPlayer, method, path, body string) map[string]any {
	a.t.Helper()
	status, env := a.call(p, method, path, body)
	if status != want {
		a.t.Fatalf("%s %s: %d %v", method, path, status, env)
	}
	return mascotData(a.t, env)
}

func (a *caroApp) fail(want int, code string, p caroPlayer, method, path, body string) map[string]any {
	a.t.Helper()
	status, env := a.call(p, method, path, body)
	if status != want || mascotCode(a.t, env) != code {
		a.t.Fatalf("%s %s: %d %v, want %d %s", method, path, status, env, want, code)
	}
	return env["error"].(map[string]any)
}

func TestCaroBotMatchOverREST(t *testing.T) {
	a := newCaroApp(t)
	p := a.player("Mây Hồng", 12)

	status := a.ok(200, p, http.MethodGet, "/status", "")
	if status["balance_xu"] != 12.0 || status["daily_win_cap"] != 60.0 || status["daily_win_xu"] != 0.0 ||
		status["opponent_daily_limit"] != 3.0 || status["turn_seconds"] != 20.0 || status["has_caro_crown"] != false {
		t.Fatalf("%v", status)
	}

	errBody := a.fail(409, "insufficient_xu", p, http.MethodPost, "/matches", `{"persona":"be_may","stake":20}`)
	if errBody["required_xu"] != 20.0 || errBody["balance_xu"] != 12.0 || errBody["message"] == "" {
		t.Fatalf("%v", errBody)
	}

	match := a.ok(201, p, http.MethodPost, "/matches", `{"persona":"be_may","stake":10}`)
	id := match["match_id"].(string)
	if match["you"] != "x" || match["turn"] != "x" || match["size"] != 10.0 || match["win_length"] != 5.0 {
		t.Fatalf("%v", match)
	}
	if _, has := match["is_boss_match"].(bool); !has {
		t.Fatal("no is_boss_match")
	}
	if got := p.peer.find("caro_match_start"); !strings.Contains(got, id) || !strings.Contains(got, `"channel":"lobby"`) {
		t.Fatalf("ws %s", got)
	}
	if errBody := a.fail(409, "already_in_match", p, http.MethodPost, "/matches", `{"persona":"be_gio","stake":0}`); errBody["match_id"] != id {
		t.Fatalf("%v", errBody)
	}

	moved := a.ok(200, p, http.MethodPost, "/matches/"+id+"/moves", `{"row":4,"col":4}`)
	board := moved["board"].([]any)
	if board[4].([]any)[4] != "x" || moved["move_count"] != 2.0 {
		t.Fatalf("%v", moved)
	}
	if got := p.peer.find("caro_move"); !strings.Contains(got, `"last_move":{"row":`) || strings.Contains(got, p.id.String()) {
		t.Fatalf("ws %s", got)
	}
	a.fail(409, "cell_taken", p, http.MethodPost, "/matches/"+id+"/moves", `{"row":4,"col":4}`)
	a.fail(400, "out_of_bounds", p, http.MethodPost, "/matches/"+id+"/moves", `{"row":10,"col":0}`)
	a.fail(400, "out_of_bounds", p, http.MethodPost, "/matches/"+id+"/moves", `{"row":1}`)
	a.fail(400, "invalid_body", p, http.MethodPost, "/matches/"+id+"/moves", `{"row":1,"col":1,"extra":1}`)

	done := a.ok(200, p, http.MethodPost, "/matches/"+id+"/forfeit", "")
	result := done["result"].(map[string]any)
	if done["winner"] != "o" || done["end_reason"] != "forfeit" || result["net_xu"] != -10.0 || result["balance_xu"] != 2.0 {
		t.Fatalf("%v", done)
	}
	expr := done["expressions"].(map[string]any)
	if expr["winner"] == "" || expr["loser"] == "" || p.peer.find("caro_match_end") == "" {
		t.Fatalf("%v", expr)
	}
	a.fail(409, "match_over", p, http.MethodPost, "/matches/"+id+"/moves", `{"row":0,"col":0}`)
	got := a.ok(200, p, http.MethodGet, "/matches/"+id, "")
	if got["end_reason"] != "forfeit" {
		t.Fatalf("%v", got)
	}
}

func TestCaroChallengeOverREST(t *testing.T) {
	a := newCaroApp(t)
	alice, bob := a.player("Mây Hồng", 30), a.player("Gió Xanh", 30)

	c := a.ok(201, alice, http.MethodPost, "/challenges", `{"target":"`+bob.card.ID+`","stake":5}`)
	id := c["challenge_id"].(string)
	got := bob.peer.find("caro_challenge")
	if !strings.Contains(got, id) || strings.Contains(got, alice.id.String()) || !strings.Contains(got, "Mây Hồng") {
		t.Fatalf("ws %s", got)
	}
	a.fail(409, "challenge_pending", alice, http.MethodPost, "/challenges", `{"target":"`+bob.card.ID+`","stake":0}`)
	a.fail(404, "unknown_target", bob, http.MethodPost, "/challenges", `{"target":"nobody","stake":0}`)
	a.fail(400, "invalid_stake", bob, http.MethodPost, "/challenges", `{"target":"`+alice.card.ID+`"}`)

	match := a.ok(201, bob, http.MethodPost, "/challenges/"+id+"/accept", "")
	matchID := match["match_id"].(string)
	if match["mode"] != "pvp" || match["pot"] != 10.0 || match["is_boss_match"] != false {
		t.Fatalf("%v", match)
	}
	first, second := alice, bob
	if match["you"] == "x" {
		first, second = bob, alice
	}
	a.fail(409, "not_your_turn", second, http.MethodPost, "/matches/"+matchID+"/moves", `{"row":0,"col":0}`)
	for col := range 4 {
		a.ok(200, first, http.MethodPost, "/matches/"+matchID+"/moves", `{"row":0,"col":`+string(rune('0'+col))+`}`)
		a.ok(200, second, http.MethodPost, "/matches/"+matchID+"/moves", `{"row":5,"col":`+string(rune('0'+col))+`}`)
	}
	done := a.ok(200, first, http.MethodPost, "/matches/"+matchID+"/moves", `{"row":0,"col":4}`)
	if done["winner"] != "x" || len(done["winning_cells"].([]any)) != 5 || done["result"].(map[string]any)["balance_xu"] != 35.0 {
		t.Fatalf("%v", done)
	}
	var end struct {
		Match caro.MatchView `json:"match"`
	}
	if err := json.Unmarshal([]byte(second.peer.find("caro_match_end")), &end); err != nil || end.Match.Result.BalanceXu != 25 || end.Match.Result.Outcome != "loss" {
		t.Fatalf("%+v %v", end.Match.Result, err)
	}

	// Rematch: the other player moves first.
	c = a.ok(201, second, http.MethodPost, "/challenges", `{"target":"`+first.card.ID+`","stake":0}`)
	again := a.ok(201, first, http.MethodPost, "/challenges/"+c["challenge_id"].(string)+"/accept", "")
	if again["you"] != "o" {
		t.Fatalf("rematch gave X to the same player: %v", again["you"])
	}
	a.ok(200, first, http.MethodPost, "/matches/"+again["match_id"].(string)+"/forfeit", "")

	carol, dan := a.player("Lá Non", 0), a.player("Nắng Mai", 0)
	c = a.ok(201, carol, http.MethodPost, "/challenges", `{"target":"`+dan.card.ID+`","stake":0}`)
	a.ok(200, dan, http.MethodPost, "/challenges/"+c["challenge_id"].(string)+"/decline", "")
	if carol.peer.find("caro_challenge_declined") == "" {
		t.Fatal("no declined event")
	}
	c = a.ok(201, dan, http.MethodPost, "/challenges", `{"target":"`+carol.card.ID+`","stake":0}`)
	a.ok(200, dan, http.MethodDelete, "/challenges/"+c["challenge_id"].(string), "")
	if carol.peer.find("caro_challenge_cancelled") == "" {
		t.Fatal("no cancelled event")
	}
	a.fail(404, "challenge_not_found", carol, http.MethodPost, "/challenges/"+c["challenge_id"].(string)+"/accept", "")
}

func TestCaroGates(t *testing.T) {
	a := newCaroApp(t)
	p := a.player("Mây Hồng", 0)
	if status, _ := a.call(caroPlayer{}, http.MethodGet, "/status", ""); status != http.StatusUnauthorized {
		t.Fatalf("anonymous %d", status)
	}
	// The same features.mascot gate as the rest of Bé Da.
	status, _ := a.call(p, http.MethodGet, "/status", "", "plain")
	want := http.StatusNotFound
	if domain.MascotVisibleFor(false, false) {
		want = http.StatusOK
	}
	if status != want {
		t.Fatalf("non-admin %d, want %d", status, want)
	}
	a.fail(404, "match_not_found", p, http.MethodGet, "/matches/nope", "")
	a.fail(404, "match_not_found", p, http.MethodGet, "/matches/"+uuid.NewString(), "")
	a.fail(400, "unknown_persona", p, http.MethodPost, "/matches", `{"persona":"nobody","stake":0}`)
	a.fail(400, "invalid_stake", p, http.MethodPost, "/matches", `{"persona":"be_may"}`)
	a.fail(400, "invalid_body", p, http.MethodPost, "/matches", `nope`)

	var bot string
	for _, frame := range p.peer.frames {
		var hello struct {
			People []lobby.Person `json:"people"`
		}
		if json.Unmarshal([]byte(frame), &hello) == nil {
			for _, person := range hello.People {
				if person.IsBot {
					bot = person.ID
				}
			}
		}
	}
	if bot == "" {
		t.Fatal("no companion in the hall")
	}
	a.fail(400, "cannot_challenge_bot", p, http.MethodPost, "/challenges", `{"target":"`+bot+`","stake":0}`)

	outsider := caroPlayer{id: uuid.New()}
	a.fail(409, "not_in_lobby", outsider, http.MethodPost, "/challenges", `{"target":"`+p.card.ID+`","stake":0}`)
	if _, err := a.m.Status(context.Background(), outsider.id); err != nil {
		t.Fatal(err)
	}
}

type socketCaro struct {
	mu    sync.Mutex
	left  []uuid.UUID
	until time.Time
}

func (s *socketCaro) CrownUntil(context.Context, uuid.UUID) time.Time { return s.until }

func (s *socketCaro) Leave(userID uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.left = append(s.left, userID)
}

func (s *socketCaro) leavers() []uuid.UUID {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]uuid.UUID(nil), s.left...)
}

func TestLobbySocketRestoresCrownAndReportsLeave(t *testing.T) {
	user := &domain.User{ID: uuid.New(), Email: "admin@example.com", IsActive: true}
	tok, err := token.NewService(config.JWTConfig{Secret: "test-secret-for-lobby-ws-32b!", AccessTTL: time.Hour, RefreshTTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	hub := lobby.NewHub(lobby.Config{})
	t.Cleanup(hub.Stop)
	tables := &socketCaro{until: time.Now().Add(time.Hour)}
	h := NewLobbyHandler(hub, tok, &config.Config{AdminEmails: []string{user.Email}}, func(context.Context, uuid.UUID) (*domain.User, error) {
		return user, nil
	})
	h.AttachCaro(tables)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	h.Register(app.Group("/api/v1"))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Listener(ln) }()
	t.Cleanup(func() { _ = app.Shutdown() })
	access, err := tok.SignAccess(user.ID)
	if err != nil {
		t.Fatal(err)
	}

	conn := dialLobby(t, "ws://"+ln.Addr().String()+lobby.PublicPath, http.Header{"Authorization": {"Bearer " + access}})
	t.Cleanup(func() { _ = conn.Close() })
	hello, err := json.Marshal(joinAndHello(t, conn))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(hello), `"has_caro_crown":true`) {
		t.Fatalf("hello %s", hello)
	}
	if len(tables.leavers()) != 0 {
		t.Fatal("left before leaving")
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"v":1,"channel":"lobby","op":"leave"}`)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for len(tables.leavers()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := tables.leavers(); len(got) != 1 || got[0] != user.ID {
		t.Fatalf("leave %v", got)
	}
}
