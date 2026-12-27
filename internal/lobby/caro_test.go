package lobby

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func joinCaro(t *testing.T, h *Hub, name string) (*memPeer, uuid.UUID, Person) {
	t.Helper()
	peer, userID := &memPeer{}, uuid.New()
	h.Attach(peer, userID)
	for _, frame := range h.Handle(peer, userID, joinRaw(name, nil)).Self {
		peer.Send(frame)
	}
	card, ok := h.PersonFor(userID)
	if !ok {
		t.Fatalf("%s did not join", name)
	}
	return peer, userID, card
}

func TestCaroCrownShowsUntilItExpires(t *testing.T) {
	h, clock := testHub(t)
	peer, userID, card := joinCaro(t, h, "Mây")
	watcher, _, _ := joinCaro(t, h, "Gió")
	h.Flush()
	watcher.drain()

	until := clock.Now().Add(time.Hour)
	h.SetCrown(userID, until)
	h.Flush()
	frame := string(watcher.last())
	if !strings.Contains(frame, `"has_caro_crown":true`) || !strings.Contains(frame, card.ID) {
		t.Fatalf("upsert %s", frame)
	}

	// A later joiner sees it in hello, and it survives a reconnect.
	late, _, _ := joinCaro(t, h, "Lá")
	if !strings.Contains(string(late.inbox[0]), `"has_caro_crown":true`) {
		t.Fatalf("hello %s", late.inbox[0])
	}
	h.Handle(peer, userID, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "leave"}))
	again := &memPeer{}
	h.Attach(again, userID)
	h.Handle(again, userID, joinRaw("Mây", nil))
	if card, _ = h.PersonFor(userID); !card.HasCaroCrown {
		t.Fatal("crown lost on rejoin")
	}

	h.Flush()
	watcher.drain()
	clock.Advance(time.Hour)
	h.Flush()
	if card, _ = h.PersonFor(userID); card.HasCaroCrown {
		t.Fatal("crown outlived its day")
	}
	if frame := string(watcher.last()); !strings.Contains(frame, card.ID) || strings.Contains(frame, "has_caro_crown") {
		t.Fatalf("expiry upsert %s", frame)
	}
	h.SetCrown(userID, clock.Now())
	if card, _ = h.PersonFor(userID); card.HasCaroCrown {
		t.Fatal("an expired crown was shown")
	}
}

func TestCaroCrownShowsInFriendRoom(t *testing.T) {
	h, clock := testHub(t)
	peer, userID := &memPeer{}, uuid.New()
	gate := &memberGate{}
	gate.allow("ABC234", userID)
	h.SetRoomGate(gate)
	h.SetCrown(userID, clock.Now().Add(time.Hour))
	h.Attach(peer, userID)
	h.Handle(peer, userID, mustRaw(map[string]any{
		"v": 1, "channel": "room", "op": "join", "code": "ABC234",
		"nickname": "Mây", "outfit": "outfit_pajamas", "hair": "hair_sleep_buns",
		"accessory": "accessory_star_clip", "x": 0.4, "y": 0.6, "facing": "right",
	}))
	card, ok := h.PersonFor(userID)
	if !ok || !card.HasCaroCrown {
		t.Fatalf("%v %+v", ok, card)
	}
	if !h.SendToUser(userID, func(channel string) []byte { return []byte(channel) }) || string(peer.last()) != "room" {
		t.Fatalf("channel %q", peer.last())
	}
}

func TestCaroTargetAndDelivery(t *testing.T) {
	h, _ := testHub(t)
	a, aID, aCard := joinCaro(t, h, "Mây")
	_, bID, bCard := joinCaro(t, h, "Gió")

	got, err := h.CaroTargetFor(aID, bCard.ID)
	if err != nil || got.ToUserID != bID || got.From.ID != aCard.ID || got.To.ID != bCard.ID || got.Hidden {
		t.Fatalf("%+v %v", got, err)
	}
	for target, want := range map[string]error{
		aCard.ID: ErrCaroUnknownTarget, "nope": ErrCaroUnknownTarget,
		strings.Repeat("0", len(aCard.ID)): ErrCaroUnknownTarget,
	} {
		if _, err := h.CaroTargetFor(aID, target); !errors.Is(err, want) {
			t.Fatalf("%s: %v", target, err)
		}
	}
	if _, err := h.CaroTargetFor(uuid.New(), bCard.ID); !errors.Is(err, ErrCaroNotJoined) {
		t.Fatal(err)
	}
	h.Handle(a, aID, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "hide", "hide": []string{bCard.ID}}))
	if got, err := h.CaroTargetFor(bID, aCard.ID); err != nil || !got.Hidden {
		t.Fatalf("%+v %v", got, err)
	}
	if !h.SendToUser(aID, func(channel string) []byte { return []byte(channel) }) || string(a.last()) != "lobby" {
		t.Fatalf("%q", a.last())
	}
	if !h.Present(aID) || h.Present(uuid.New()) {
		t.Fatal("presence")
	}
	if h.SendToUser(uuid.New(), func(string) []byte { return nil }) {
		t.Fatal("sent to a stranger")
	}

	out := h.Handle(a, aID, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "leave"}))
	if !out.Left {
		t.Fatal("leave was not reported")
	}
	if _, ok := h.PersonFor(aID); ok {
		t.Fatal("still here")
	}
}

func TestCaroBotsAreNotChallengedAndCarryNoTier(t *testing.T) {
	h := NewHub(Config{Clock: newFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), Companions: true})
	if got := h.ResidentPersonas(); got != nil {
		t.Fatalf("empty hall lists %v", got)
	}
	peer, userID, _ := joinCaro(t, h, "Mây")
	personas := h.ResidentPersonas()
	if len(personas) == 0 {
		t.Fatal("no residents in Hall 1")
	}
	h.Flush()

	var hello struct {
		People []map[string]any `json:"people"`
	}
	if err := json.Unmarshal(peer.inbox[0], &hello); err != nil {
		t.Fatal(err)
	}
	bots := 0
	allowed := []string{"id", "nickname", "outfit", "hair", "accessory", "bubble", "gender", "x", "y", "facing", "action", "is_bot", "kind", "persona"}
	for _, p := range hello.People {
		if p["is_bot"] != true {
			continue
		}
		bots++
		for key := range p {
			if !slices.Contains(allowed, key) {
				t.Fatalf("companion card exposes %q", key)
			}
		}
		_, err := h.CaroTargetFor(userID, p["id"].(string))
		if !errors.Is(err, ErrCaroBotTarget) {
			t.Fatalf("challenge a companion: %v", err)
		}
	}
	if bots != len(personas) {
		t.Fatalf("%d companions in hello, %d listed", bots, len(personas))
	}
	for _, frame := range peer.inbox {
		for _, secret := range []string{"tap_su", "quen_tay", "cao_thu", "trum", "boss", "tier", "crown"} {
			if strings.Contains(string(frame), secret) {
				t.Fatalf("presence mentions %q: %s", secret, frame)
			}
		}
	}
}
