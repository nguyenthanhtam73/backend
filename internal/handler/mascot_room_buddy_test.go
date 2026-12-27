package handler

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/lobby"
	"github.com/dadiary/backend/internal/middleware"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/token"
	"github.com/fasthttp/websocket"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

type buddyRig struct {
	store  inviteStore
	hub    *lobby.Hub
	api    string
	ws     string
	tok    *token.Service
	users  []*domain.User
	tokens []string
}

// newBuddyRig wires the room routes and the lobby socket the way NewRouter does.
func newBuddyRig(t *testing.T, people int) *buddyRig {
	t.Helper()
	store := openInviteStore(t)
	if err := store.db.AutoMigrate(&domain.UserCoinWallet{}, &domain.UserCoinLedger{}); err != nil {
		t.Fatal(err)
	}
	tok, err := token.NewService(config.JWTConfig{Secret: "test-secret-for-ai-buddy-32byte!", AccessTTL: time.Hour, RefreshTTL: 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	r := &buddyRig{store: store, tok: tok}
	byID := map[uuid.UUID]*domain.User{}
	cfg := &config.Config{}
	for i := 0; i < people; i++ {
		u := store.user(t)
		byID[u.ID] = u
		cfg.AdminEmails = append(cfg.AdminEmails, u.Email)
		access, err := tok.SignAccess(u.ID)
		if err != nil {
			t.Fatal(err)
		}
		r.users, r.tokens = append(r.users, u), append(r.tokens, access)
	}
	lookup := func(_ context.Context, id uuid.UUID) (*domain.User, error) { return byID[id], nil }

	r.hub = lobby.NewHub(lobby.Config{MessagesPerSec: 100, Companions: true})
	r.hub.Start()
	t.Cleanup(r.hub.Stop)
	r.hub.SetRoomGate(newMascotRoomGate(store.repo))
	r.hub.SetRoomBuddyLookup(store.repo.AIBuddy)
	r.hub.SetCompanionGifts(companionGiftGate{repo: repository.NewCompanionGiftRepository(store.db)})

	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	v1 := app.Group("/api/v1")
	NewLobbyHandler(r.hub, tok, cfg, lookup).Register(v1)
	NewMascotRoomHandler(store.repo, cfg, r.hub, nil).Register(v1, middleware.RequireAccessJWT(tok, lookup))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Listener(ln) }()
	t.Cleanup(func() { _ = app.Shutdown() })
	r.api = "http://" + ln.Addr().String() + "/api/v1"
	r.ws = "ws://" + ln.Addr().String() + lobby.PublicPath
	return r
}

func (r *buddyRig) call(t *testing.T, who int, method, path, body string) (int, string) {
	t.Helper()
	return roomJSONCall(t, method, r.api+path, r.tokens[who], body)
}

func (r *buddyRig) dial(t *testing.T, who int, frame []byte) (*websocket.Conn, map[string]any) {
	t.Helper()
	conn := dialLobby(t, r.ws, http.Header{"Authorization": []string{"Bearer " + r.tokens[who]}})
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.WriteMessage(websocket.TextMessage, frame); err != nil {
		t.Fatal(err)
	}
	return conn, readUntil(t, conn, "hello")
}

func wireBots(list any) []map[string]any {
	var out []map[string]any
	people, _ := list.([]any)
	for _, item := range people {
		if p, ok := item.(map[string]any); ok && p["is_bot"] == true {
			out = append(out, p)
		}
	}
	return out
}

func TestRoomAIBuddyREST(t *testing.T) {
	r := newBuddyRig(t, 3)
	code := r.store.room(t, r.users[0].ID, 1)
	path := "/mascot/rooms/" + code
	if status, body := r.call(t, 1, http.MethodPost, path+"/join", ""); status != http.StatusOK {
		t.Fatalf("join %d %s", status, body)
	}

	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		if status, body := r.call(t, 2, method, path+"/ai-buddy", ""); status != http.StatusForbidden || roomCodeOf(t, body) != "not_a_member" {
			t.Fatalf("stranger %s %d %s", method, status, body)
		}
		if status, body := roomJSONCall(t, method, r.api+path+"/ai-buddy", "", ""); status != http.StatusUnauthorized {
			t.Fatalf("logged out %s %d %s", method, status, body)
		}
	}
	if status, body := r.call(t, 0, http.MethodPost, path+"/ai-buddy", `{`); status != http.StatusBadRequest || roomCodeOf(t, body) != "invalid_body" {
		t.Fatalf("body %d %s", status, body)
	}
	if status, body := r.call(t, 0, http.MethodPost, path+"/ai-buddy", `{"persona":"be_x"}`); status != http.StatusBadRequest || roomCodeOf(t, body) != "bad_persona" {
		t.Fatalf("persona %d %s", status, body)
	}

	status, body := r.call(t, 1, http.MethodPost, path+"/ai-buddy", `{"persona":"be_cam"}`)
	if status != http.StatusCreated {
		t.Fatalf("add %d %s", status, body)
	}
	cam, _ := domain.AICompanionByID(domain.AICompanionCam)
	look := cam.LookAt(time.Now())
	check := func(body string) {
		t.Helper()
		data := roomData(t, body)
		bots := wireBots(data["members"])
		if len(bots) != 1 || len(data["members"].([]any)) != 3 || data["member_count"] != float64(2) {
			t.Fatalf("room %s", body)
		}
		buddy, _ := data["ai_buddy"].(map[string]any)
		for _, got := range []map[string]any{bots[0], buddy} {
			if got["kind"] != "ai" || got["is_bot"] != true || got["persona"] != "be_cam" || got["nickname"] != "Bé Cam" ||
				got["care_streak"] != float64(0) || got["outfit"] != look.Outfit || got["hair"] != look.Hair || got["accessory"] != look.Accessory {
				t.Fatalf("buddy %#v", got)
			}
		}
		if strings.Contains(body, cam.MemberID.String()) {
			t.Fatalf("leaked the member id %s", body)
		}
		for _, item := range data["members"].([]any) {
			person := item.(map[string]any)
			if person["is_bot"] == nil && len(person) != 2 {
				t.Fatalf("human row grew %#v", person)
			}
		}
	}
	check(body)
	status, body = r.call(t, 0, http.MethodGet, path, "")
	if status != http.StatusOK {
		t.Fatalf("get %d %s", status, body)
	}
	check(body)
	if status, body = r.call(t, 0, http.MethodGet, path+"/board", ""); status != http.StatusOK || strings.Contains(body, "be_cam") || strings.Contains(body, "Bé Cam") {
		t.Fatalf("board %d %s", status, body)
	}
	if status, body = r.call(t, 0, http.MethodPost, path+"/ai-buddy", ""); status != http.StatusConflict || roomCodeOf(t, body) != "ai_buddy_exists" {
		t.Fatalf("second %d %s", status, body)
	}

	// The buddy is in the live room, and leaves it on DELETE.
	conn, hello := r.dial(t, 0, roomFrame(code, "join"))
	bots := wireBots(hello["people"])
	if len(bots) != 1 || hello["count"] != float64(1) || bots[0]["persona"] != "be_cam" || bots[0]["kind"] != "ai" {
		t.Fatalf("presence %#v", hello)
	}
	for i := 0; i < 2; i++ {
		status, body = r.call(t, 0, http.MethodDelete, path+"/ai-buddy", "")
		if status != http.StatusOK || roomData(t, body)["ai_buddy"] != nil || len(wireBots(roomData(t, body)["members"])) != 0 {
			t.Fatalf("delete %d %s", status, body)
		}
	}
	for {
		tick := readUntil(t, conn, "tick")
		if left, _ := tick["left"].([]any); len(left) == 1 && left[0] == bots[0]["id"] {
			break
		}
	}
}

func TestRoomAIBuddyTakesEveryPersona(t *testing.T) {
	r := newBuddyRig(t, 1)
	code := r.store.room(t, r.users[0].ID, 1)
	path := "/mascot/rooms/" + code + "/ai-buddy"
	for _, c := range domain.AICompanions() {
		status, body := r.call(t, 0, http.MethodPost, path, `{"persona":"`+c.ID+`"}`)
		if status != http.StatusCreated {
			t.Fatalf("add %s %d %s", c.ID, status, body)
		}
		data := roomData(t, body)
		buddy, _ := data["ai_buddy"].(map[string]any)
		bots := wireBots(data["members"])
		if len(bots) != 1 {
			t.Fatalf("members %s", body)
		}
		for _, got := range []map[string]any{bots[0], buddy} {
			if got["persona"] != c.ID || got["nickname"] != c.Name || got["gender"] != c.Gender {
				t.Fatalf("%s buddy %#v", c.ID, got)
			}
		}
		conn, hello := r.dial(t, 0, roomFrame(code, "join"))
		live := wireBots(hello["people"])
		if len(live) != 1 || live[0]["persona"] != c.ID || live[0]["gender"] != c.Gender {
			t.Fatalf("%s presence %#v", c.ID, hello)
		}
		_ = conn.Close()
		if status, body = r.call(t, 0, http.MethodDelete, path, ""); status != http.StatusOK {
			t.Fatalf("delete %s %d %s", c.ID, status, body)
		}
	}
}

func TestRoomAIBuddyYieldsOnRESTJoinAndRoomFull(t *testing.T) {
	r := newBuddyRig(t, 2)
	code := r.store.room(t, r.users[0].ID, 7)
	path := "/mascot/rooms/" + code
	if status, body := r.call(t, 0, http.MethodPost, path+"/ai-buddy", ""); status != http.StatusCreated {
		t.Fatalf("add %d %s", status, body)
	}
	status, body := r.call(t, 1, http.MethodPost, path+"/join", "")
	if status != http.StatusOK {
		t.Fatalf("eighth %d %s", status, body)
	}
	data := roomData(t, body)
	if data["member_count"] != float64(8) || data["ai_buddy"] != nil || len(data["members"].([]any)) != 8 {
		t.Fatalf("eighth %s", body)
	}
	if status, body = r.call(t, 0, http.MethodPost, path+"/ai-buddy", ""); status != http.StatusConflict || roomCodeOf(t, body) != "room_full" {
		t.Fatalf("full %d %s", status, body)
	}
}

func TestRoomAIBuddyYieldsOnLobbyInvite(t *testing.T) {
	r := newBuddyRig(t, 2)
	code := r.store.room(t, r.users[0].ID, 7)
	if status, body := r.call(t, 0, http.MethodPost, "/mascot/rooms/"+code+"/ai-buddy", ""); status != http.StatusCreated {
		t.Fatalf("add %d %s", status, body)
	}
	host := inviteJoin(t, r.hub, r.users[0].ID)
	guest := inviteJoin(t, r.hub, r.users[1].ID)
	id := sendInvite(t, r.hub, host, guest)
	out := r.hub.Handle(guest.peer, guest.user, acceptFrame(id))
	if len(out.Self) == 0 || inviteDecode(t, out.Self[0])["op"] != lobby.OpInviteJoined {
		t.Fatalf("accept %s", out.Self)
	}
	if n := r.store.count(t, code); n != 8 {
		t.Fatalf("rows %d", n)
	}
	if persona, err := r.store.repo.AIBuddy(context.Background(), code); err != nil || persona != "" {
		t.Fatalf("buddy stayed %q %v", persona, err)
	}
}

func TestLobbyAIGiftOverWebSocket(t *testing.T) {
	r := newBuddyRig(t, 1)
	conn, hello := r.dial(t, 0, lobbyJoinFrame())
	bots := wireBots(hello["people"])
	if len(bots) != len(domain.AICompanions()) {
		t.Fatalf("residents %#v", hello["people"])
	}
	bot := bots[0]
	wave := []byte(`{"v":1,"channel":"lobby","op":"wave","target":"` + bot["id"].(string) + `"}`)
	if err := conn.WriteMessage(websocket.TextMessage, wave); err != nil {
		t.Fatal(err)
	}
	gift := readUntil(t, conn, lobby.OpAIGift)
	if gift["channel"] != "lobby" || gift["coins"] != float64(5) || gift["balance"] != float64(5) ||
		gift["from"] != bot["id"] || gift["persona"] != bot["persona"] || gift["name"] != bot["nickname"] ||
		gift["vn_date"] == "" || gift["message"] == "" {
		t.Fatalf("gift %#v", gift)
	}
	var wallet domain.UserCoinWallet
	if err := r.store.db.Where("user_id = ?", r.users[0].ID).Take(&wallet).Error; err != nil || wallet.Balance != 5 {
		t.Fatalf("wallet %+v %v", wallet, err)
	}
}
