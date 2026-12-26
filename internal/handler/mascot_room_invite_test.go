package handler

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/lobby"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/token"
	"github.com/fasthttp/websocket"
	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type inviteStore struct {
	db    *gorm.DB
	repo  *repository.MascotRoomRepository
	users *repository.GormUserRepository
}

// openInviteStore uses a file database whose transactions take the write lock
// at BEGIN, so concurrent joins queue instead of returning SQLITE_BUSY.
func openInviteStore(t *testing.T) inviteStore {
	t.Helper()
	dsn := "file:" + filepath.Join(t.TempDir(), "invite.db") + "?_txlock=immediate&_pragma=busy_timeout(8000)&_pragma=journal_mode(WAL)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&domain.User{}, &domain.MascotRoom{}, &domain.MascotRoomMember{}, &domain.MascotRoomMemberLeave{}, &domain.MascotRoomActiveSeat{}); err != nil {
		t.Fatal(err)
	}
	return inviteStore{db: db, repo: repository.NewMascotRoomRepository(db), users: repository.NewUserRepository(db)}
}

func (s inviteStore) user(t *testing.T) *domain.User {
	t.Helper()
	u := &domain.User{Email: "invite-" + uuid.NewString() + "@example.com", Username: "invite-" + uuid.NewString(), IsActive: true}
	if err := s.users.Create(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	return u
}

func (s inviteStore) room(t *testing.T, owner uuid.UUID, members int) string {
	t.Helper()
	view, err := s.repo.Create(context.Background(), owner)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < members; i++ {
		if _, err := s.repo.Join(context.Background(), s.user(t).ID, view.Code); err != nil {
			t.Fatal(err)
		}
	}
	return view.Code
}

func (s inviteStore) count(t *testing.T, code string) int {
	t.Helper()
	rows, err := s.repo.ListMembers(context.Background(), code)
	if err != nil {
		t.Fatal(err)
	}
	return len(rows)
}

// invitePeer has a field so that two peers never share an address.
type invitePeer struct{ _ byte }

func (*invitePeer) Send([]byte) bool { return true }
func (*invitePeer) Close()           {}

type inviteSeat struct {
	peer lobby.Peer
	user uuid.UUID
	sid  string
}

func inviteJoin(t *testing.T, hub *lobby.Hub, user uuid.UUID) inviteSeat {
	t.Helper()
	seat := inviteSeat{peer: &invitePeer{}, user: user}
	out := hub.Handle(seat.peer, user, lobbyJoinFrame())
	if len(out.Self) != 1 {
		t.Fatalf("join replies %d", len(out.Self))
	}
	seat.sid, _ = inviteDecode(t, out.Self[0])["session_id"].(string)
	return seat
}

func lobbyJoinFrame() []byte {
	return []byte(`{"v":1,"channel":"lobby","op":"join","nickname":"Ban","outfit":"outfit_pajamas","hair":"hair_sleep_buns"}`)
}

func inviteFrameFor(sid string) []byte {
	return []byte(`{"v":1,"channel":"lobby","op":"invite","target":"` + sid + `"}`)
}

func acceptFrame(id string) []byte {
	return []byte(`{"v":1,"channel":"lobby","op":"invite-reply","invite_id":"` + id + `","decision":"accept"}`)
}

func inviteDecode(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func inviteHub(store inviteStore) *lobby.Hub {
	hub := lobby.NewHub(lobby.Config{MessagesPerSec: 100})
	hub.SetRoomGate(newMascotRoomGate(store.repo))
	return hub
}

func sendInvite(t *testing.T, hub *lobby.Hub, from, to inviteSeat) string {
	t.Helper()
	out := hub.Handle(from.peer, from.user, inviteFrameFor(to.sid))
	if len(out.Self) != 1 || out.Notify != to.peer {
		t.Fatalf("invite %s", out.Self)
	}
	id, _ := inviteDecode(t, out.Self[0])["invite_id"].(string)
	return id
}

func TestLobbyInviteAcceptAfterRoomChanged(t *testing.T) {
	cases := []struct {
		name   string
		change func(t *testing.T, s inviteStore, code string, inviter, target uuid.UUID)
		code   string
	}{
		{"last seat taken", func(t *testing.T, s inviteStore, code string, _, _ uuid.UUID) {
			if _, err := s.repo.Join(context.Background(), s.user(t).ID, code); err != nil {
				t.Fatal(err)
			}
		}, lobby.CodeRoomFull},
		{"room ended", func(t *testing.T, s inviteStore, code string, _, _ uuid.UUID) {
			err := s.db.Model(&domain.MascotRoom{}).Where("code = ?", code).Update("ends_at", time.Now().UTC().Add(-time.Minute)).Error
			if err != nil {
				t.Fatal(err)
			}
		}, lobby.CodeRoomEnded},
		{"target made a room", func(t *testing.T, s inviteStore, _ string, _, target uuid.UUID) {
			s.room(t, target, 1)
		}, lobby.CodeAlreadyInRoom},
		{"inviter left", func(t *testing.T, s inviteStore, code string, inviter, _ uuid.UUID) {
			if err := s.repo.Leave(context.Background(), inviter, code); err != nil {
				t.Fatal(err)
			}
		}, lobby.CodeInviteExpired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := openInviteStore(t)
			hub := inviteHub(store)
			a, b := store.user(t), store.user(t)
			code := store.room(t, a.ID, lobby.RoomCap-1)
			from, to := inviteJoin(t, hub, a.ID), inviteJoin(t, hub, b.ID)
			id := sendInvite(t, hub, from, to)
			tc.change(t, store, code, a.ID, b.ID)

			out := hub.Handle(to.peer, to.user, acceptFrame(id))
			if len(out.Self) != 1 || out.Notify != nil {
				t.Fatalf("replies %s", out.Self)
			}
			body := string(out.Self[0])
			if got := inviteDecode(t, out.Self[0]); got["op"] != "error" || got["code"] != tc.code {
				t.Fatalf("got %s want %s", body, tc.code)
			}
			if strings.Contains(body, code) || strings.Contains(body, a.ID.String()) || strings.Contains(body, b.ID.String()) {
				t.Fatalf("leaked %s", body)
			}
			rows, err := store.repo.ListMembers(context.Background(), code)
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				if row.UserID == b.ID {
					t.Fatal("refused target was seated")
				}
			}
		})
	}
}

func TestLobbyInviteLastSeatRace(t *testing.T) {
	store := openInviteStore(t)
	hub := inviteHub(store)
	a := store.user(t)
	code := store.room(t, a.ID, lobby.RoomCap-1)
	from := inviteJoin(t, hub, a.ID)
	const n = 4
	seats := make([]inviteSeat, n)
	ids := make([]string, n)
	for i := range seats {
		seats[i] = inviteJoin(t, hub, store.user(t).ID)
		ids[i] = sendInvite(t, hub, from, seats[i])
	}

	replies := make([][]byte, n)
	var wg sync.WaitGroup
	for i := range seats {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out := hub.Handle(seats[i].peer, seats[i].user, acceptFrame(ids[i]))
			if len(out.Self) == 1 {
				replies[i] = out.Self[0]
			}
		}()
	}
	wg.Wait()

	joined := 0
	for _, raw := range replies {
		got := inviteDecode(t, raw)
		switch {
		case got["op"] == "invite_joined" && got["room_code"] == code:
			joined++
		case got["code"] == lobby.CodeRoomFull:
		default:
			t.Fatalf("reply %s", raw)
		}
	}
	if joined != 1 || store.count(t, code) != lobby.RoomCap {
		t.Fatalf("joined %d members %d", joined, store.count(t, code))
	}
}

func TestLobbyInviteOverWebSocket(t *testing.T) {
	store := openInviteStore(t)
	a, b := store.user(t), store.user(t)
	code := store.room(t, a.ID, 1)
	tok, err := token.NewService(config.JWTConfig{Secret: "test-secret-for-room-invite-32b!", AccessTTL: time.Hour, RefreshTTL: 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[uuid.UUID]*domain.User{a.ID: a, b.ID: b}
	cfg := &config.Config{AdminEmails: []string{a.Email, b.Email}}
	hub := inviteHub(store)
	hub.Start()
	t.Cleanup(hub.Stop)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	NewLobbyHandler(hub, tok, cfg, func(_ context.Context, id uuid.UUID) (*domain.User, error) {
		return byID[id], nil
	}).Register(app.Group("/api/v1"))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Listener(ln) }()
	t.Cleanup(func() { _ = app.Shutdown() })

	var wire []string
	read := func(conn *websocket.Conn, op string) map[string]any {
		t.Helper()
		for {
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			_, raw, err := conn.ReadMessage()
			if err != nil {
				t.Fatalf("waiting for %s: %v", op, err)
			}
			wire = append(wire, string(raw))
			if got := inviteDecode(t, raw); got["op"] == op {
				return got
			}
		}
	}
	write := func(conn *websocket.Conn, raw []byte) {
		t.Helper()
		if err := conn.WriteMessage(websocket.TextMessage, raw); err != nil {
			t.Fatal(err)
		}
	}
	dial := func(u *domain.User) (*websocket.Conn, string) {
		t.Helper()
		access, err := tok.SignAccess(u.ID)
		if err != nil {
			t.Fatal(err)
		}
		conn := dialLobby(t, "ws://"+ln.Addr().String()+lobby.PublicPath, http.Header{"Authorization": []string{"Bearer " + access}})
		t.Cleanup(func() { _ = conn.Close() })
		write(conn, lobbyJoinFrame())
		sid, _ := read(conn, "hello")["session_id"].(string)
		return conn, sid
	}
	connA, sidA := dial(a)
	connB, sidB := dial(b)

	write(connA, inviteFrameFor(sidB))
	id, _ := read(connA, "invite_sent")["invite_id"].(string)
	popup := read(connB, "invite_received")
	if popup["invite_id"] != id || popup["from"] != sidA {
		t.Fatalf("popup %v", popup)
	}
	if strings.Contains(strings.Join(wire, ""), code) {
		t.Fatal("room code sent before accept")
	}

	write(connB, acceptFrame(id))
	if got := read(connB, "invite_joined"); got["room_code"] != code {
		t.Fatalf("joined %v", got)
	}
	accepted := read(connA, "invite_accepted")
	if accepted["from"] != sidB || accepted["room_code"] != nil {
		t.Fatalf("accepted %v", accepted)
	}
	if store.count(t, code) != 2 {
		t.Fatalf("members %d", store.count(t, code))
	}
	var seat domain.MascotRoomActiveSeat
	if err := store.db.Where("user_id = ?", b.ID).Take(&seat).Error; err != nil || seat.RoomCode != code {
		t.Fatalf("active seat %+v %v", seat, err)
	}
	write(connB, roomFrame(code, "join"))
	if got := read(connB, "hello"); got["channel"] != "room" || got["code"] != code {
		t.Fatalf("room hello %v", got)
	}

	all := strings.Join(wire, "\n")
	for _, forbidden := range []string{a.ID.String(), b.ID.String(), a.Email, b.Email, "user_id", "email"} {
		if strings.Contains(all, forbidden) {
			t.Fatalf("wire leaked %q in %s", forbidden, all)
		}
	}
}
