package lobby

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAutoJoinLowestOpenHall(t *testing.T) {
	h, _ := testHub(t)
	peers := make([]*memPeer, 29)
	users := make([]uuid.UUID, 29)
	for i := 0; i < 28; i++ {
		peers[i] = &memPeer{}
		users[i] = uuid.New()
		out := h.Handle(peers[i], users[i], joinRaw(nick(i), nil))
		if decodeHello(t, only(t, out)).Lobby != 1 {
			t.Fatalf("person %d not in hall 1", i)
		}
	}
	peers[28] = &memPeer{}
	users[28] = uuid.New()
	out := h.Handle(peers[28], users[28], joinRaw(nick(28), nil))
	hello := decodeHello(t, out.Self[1])
	if hello.Lobby != 2 {
		t.Fatalf("29th in lobby %d", hello.Lobby)
	}
}

func TestEmptyMiddleHallClosesWithoutRenumbering(t *testing.T) {
	h, _ := testHub(t)
	fillHall(t, h, 1, 3)
	fillHall(t, h, 3, 2)
	// Open hall 2 with one person then leave.
	p2 := &memPeer{}
	u2 := uuid.New()
	lobby2 := 2
	h.Handle(p2, u2, joinRaw("Hall2", &lobby2))
	h.Handle(p2, u2, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "leave"}))
	pruneHub(t, h)

	halls := h.OpenHalls(context.Background(), uuid.New())
	for _, c := range halls {
		if c.Lobby == 2 {
			t.Fatalf("empty hall 2 still listed %+v", halls)
		}
	}
	var saw1, saw3 bool
	for _, c := range halls {
		if c.Lobby == 1 && c.Count == 3 {
			saw1 = true
		}
		if c.Lobby == 3 && c.Count == 2 {
			saw3 = true
		}
	}
	if !saw1 || !saw3 {
		t.Fatalf("counts %+v", halls)
	}
	// When lower halls are full, a new Sảnh uses the lowest missing number (2).
	lob1, lob3 := 1, 3
	for i := 0; i < 25; i++ {
		h.Handle(&memPeer{}, uuid.New(), joinRaw(nick(100+i), &lob1))
	}
	for i := 0; i < 26; i++ {
		h.Handle(&memPeer{}, uuid.New(), joinRaw(nick(200+i), &lob3))
	}
	pNew := &memPeer{}
	uNew := uuid.New()
	out := h.Handle(pNew, uNew, joinRaw("NewHall", nil))
	hello2 := decodeHello(t, out.Self[len(out.Self)-1])
	if hello2.Lobby != 2 {
		t.Fatalf("new user auto lobby %d want 2", hello2.Lobby)
	}
}

func pruneHub(t *testing.T, hub *Hub) {
	t.Helper()
	hub.mu.Lock()
	hub.pruneLocked()
	hub.mu.Unlock()
}

func fillHall(t *testing.T, h *Hub, lobby, n int) {
	t.Helper()
	lob := lobby
	for i := 0; i < n; i++ {
		p := &memPeer{}
		h.Handle(p, uuid.New(), joinRaw(nick(i)+itoa(lobby), &lob))
	}
}

func packLobby(t *testing.T, h *Hub, lobby, n int) {
	t.Helper()
	lob := lobby
	for i := 0; i < n; i++ {
		p := &memPeer{}
		out := h.Handle(p, uuid.New(), joinRaw(nick(i)+itoa(lobby), &lob))
		hello := decodeHello(t, out.Self[len(out.Self)-1])
		if hello.Lobby != lobby {
			t.Fatalf("pack person %d lobby %d want %d", i, hello.Lobby, lobby)
		}
	}
}

func TestSwitchFullHallStays(t *testing.T) {
	h, clock := testHub(t)
	packLobby(t, h, 1, 28)
	p := &memPeer{}
	u := uuid.New()
	out := h.Handle(p, u, joinRaw("B", nil))
	if len(out.Self) != 2 {
		t.Fatalf("join replies %d", len(out.Self))
	}
	hello := decodeHello(t, out.Self[1])
	if hello.Lobby != 2 {
		t.Fatalf("landed %d", hello.Lobby)
	}
	clock.Advance(4 * time.Second)
	sw := h.Handle(p, u, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "switch", "lobby": 1}))
	full := decodeFull(t, only(t, sw))
	if full.Op != OpLobbyFull {
		t.Fatalf("got %+v", full)
	}
	if lobby, ok := h.sessionLobby(p); !ok || lobby != 2 {
		t.Fatalf("moved to %d", lobby)
	}
}

func TestSwitchLeastFull(t *testing.T) {
	h, clock := testHub(t)
	fillHall(t, h, 1, 10)
	fillHall(t, h, 2, 3)
	p := &memPeer{}
	u := uuid.New()
	h.Handle(p, u, joinRaw("Me", nil))
	clock.Advance(4 * time.Second)
	sw := h.Handle(p, u, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "switch", "mode": "least_full"}))
	hello := decodeHello(t, only(t, sw))
	if hello.Lobby != 2 {
		t.Fatalf("least_full to %d want 2", hello.Lobby)
	}
}

func TestSwitchCooldown(t *testing.T) {
	h, clock := testHub(t)
	fillHall(t, h, 1, 2)
	fillHall(t, h, 2, 1)
	p := &memPeer{}
	u := uuid.New()
	h.Handle(p, u, joinRaw("Me", nil))
	clock.Advance(4 * time.Second)
	h.Handle(p, u, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "switch", "lobby": 2}))
	cool := h.Handle(p, u, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "switch", "lobby": 1}))
	errMsg := decodeSwitchCooldown(t, only(t, cool))
	if errMsg.Code != CodeSwitchCooldown || errMsg.RetryAfterMs <= 0 {
		t.Fatalf("cooldown %+v", errMsg)
	}
	if lobby, ok := h.sessionLobby(p); !ok || lobby != 2 {
		t.Fatalf("moved during cooldown %d", lobby)
	}
	clock.Advance(3 * time.Second)
	h.Handle(p, u, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "switch", "lobby": 1}))
	if lobby, ok := h.sessionLobby(p); !ok || lobby != 1 {
		t.Fatalf("after cooldown %d", lobby)
	}
}

type cooldownErr struct {
	Code         string `json:"code"`
	RetryAfterMs int    `json:"retry_after_ms"`
}

func decodeSwitchCooldown(t *testing.T, raw []byte) cooldownErr {
	t.Helper()
	var m struct {
		Op   string `json:"op"`
		Code string `json:"code"`
		RetryAfterMs int `json:"retry_after_ms"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m.Op != OpError {
		t.Fatalf("op %s", m.Op)
	}
	return cooldownErr{Code: m.Code, RetryAfterMs: m.RetryAfterMs}
}

func TestHasFriendFlag(t *testing.T) {
	h, clock := testHub(t)
	viewer := uuid.New()
	mate := uuid.New()
	stranger := uuid.New()
	h.SetMateLookup(func(_ context.Context, userID uuid.UUID) map[uuid.UUID]struct{} {
		if userID == viewer {
			return map[uuid.UUID]struct{}{mate: {}}
		}
		return nil
	})
	fillHall(t, h, 1, 1)
	pm := &memPeer{}
	h.Handle(pm, mate, joinRaw("Mate", ptr(1)))
	pv := &memPeer{}
	hello := decodeHello(t, only(t, h.Handle(pv, viewer, joinRaw("Viewer", ptr(2)))))
	clock.Advance(4 * time.Second)
	h.Handle(pv, viewer, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "switch", "lobby": 1}))
	hello = decodeHello(t, only(t, h.Handle(pv, viewer, joinRaw("Viewer", ptr(1)))))
	for _, c := range hello.Counts {
		if c.Lobby == 1 && !c.HasFriend {
			t.Fatalf("expected has_friend on hall 1 %+v", hello.Counts)
		}
		if c.Lobby == 2 && c.HasFriend {
			t.Fatal("stranger hall flagged")
		}
	}
	_ = stranger
	body, _ := json.Marshal(hello)
	if stringContains(string(body), viewer.String()) || stringContains(string(body), mate.String()) {
		t.Fatal("leaked user ids on wire")
	}
}

func ptr(n int) *int { return &n }

func stringContains(s, sub string) bool {
	return len(sub) > 0 && (s == sub || len(s) >= len(sub) && findSub(s, sub))
}

func findSub(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestOpenHallsAPI(t *testing.T) {
	h, _ := testHub(t)
	u := uuid.New()
	fillHall(t, h, 1, 2)
	halls := h.OpenHalls(context.Background(), u)
	if len(halls) != 1 || halls[0].Lobby != 1 || halls[0].Count != 2 {
		t.Fatalf("halls %+v", halls)
	}
}