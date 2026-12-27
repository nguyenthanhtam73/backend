package lobby

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
)

func TestPersonCaroBadgesOnTheWire(t *testing.T) {
	raw, err := json.Marshal(Person{ID: "a"})
	if err != nil || strings.Contains(string(raw), "caro_") {
		t.Fatalf("%s %v", raw, err)
	}
	raw, err = json.Marshal(Person{ID: "a", CaroWeeklyRank: 3, CaroWinStreak: 4})
	if err != nil || !strings.Contains(string(raw), `"caro_weekly_rank":3`) || !strings.Contains(string(raw), `"caro_win_streak":4`) {
		t.Fatalf("%s %v", raw, err)
	}
}

// personIn is the card with id inside a hello or tick frame.
func personIn(t *testing.T, frame []byte, id string) map[string]any {
	t.Helper()
	var body struct {
		People  []map[string]any `json:"people"`
		Upserts []map[string]any `json:"upserts"`
	}
	if err := json.Unmarshal(frame, &body); err != nil {
		t.Fatal(err)
	}
	for _, p := range append(body.People, body.Upserts...) {
		if p["id"] == id {
			return p
		}
	}
	t.Fatalf("%s is not in %s", id, frame)
	return nil
}

func TestCaroBadgesFollowTheSnapshot(t *testing.T) {
	h, clock := testHub(t)
	_, userID, card := joinCaro(t, h, "Mây")
	watcher, _, _ := joinCaro(t, h, "Gió")
	h.Flush()
	watcher.drain()
	until := clock.Now().Add(time.Hour)

	h.SetCaroBadges(map[uuid.UUID]domain.CaroBadge{userID: {WeeklyRank: 1, WinStreak: 3}}, until)
	h.Flush()
	if got := personIn(t, watcher.last(), card.ID); got["caro_weekly_rank"] != 1.0 || got["caro_win_streak"] != 3.0 {
		t.Fatalf("%v", got)
	}

	// An unchanged snapshot sends nothing.
	watcher.drain()
	h.SetCaroBadges(map[uuid.UUID]domain.CaroBadge{userID: {WeeklyRank: 1, WinStreak: 3}}, until)
	h.Flush()
	if n := len(watcher.inbox); n != 0 {
		t.Fatalf("%d frames for no change", n)
	}

	// A later joiner sees it without another store read.
	late, _, _ := joinCaro(t, h, "Lá")
	if got := personIn(t, late.inbox[0], card.ID); got["caro_weekly_rank"] != 1.0 {
		t.Fatalf("%v", got)
	}

	h.Flush()
	watcher.drain()
	h.SetCaroBadges(map[uuid.UUID]domain.CaroBadge{userID: {WeeklyRank: 2}}, until)
	h.Flush()
	got := personIn(t, watcher.last(), card.ID)
	if _, has := got["caro_win_streak"]; has || got["caro_weekly_rank"] != 2.0 {
		t.Fatalf("%v", got)
	}

	// The week ending clears the badge.
	watcher.drain()
	clock.Advance(time.Hour)
	h.Flush()
	got = personIn(t, watcher.last(), card.ID)
	for _, key := range []string{"caro_weekly_rank", "caro_win_streak"} {
		if _, has := got[key]; has {
			t.Fatalf("%s outlived the week: %v", key, got)
		}
	}
	// A snapshot read before the reset is ignored after it.
	h.SetCaroBadges(map[uuid.UUID]domain.CaroBadge{userID: {WeeklyRank: 1}}, until)
	if card, _ = h.PersonFor(userID); card.CaroWeeklyRank != 0 {
		t.Fatalf("%+v", card)
	}
}

func TestCaroBadgesShowInFriendRoom(t *testing.T) {
	h, clock := testHub(t)
	peer, userID := &memPeer{}, uuid.New()
	gate := &memberGate{}
	gate.allow("ABC234", userID)
	h.SetRoomGate(gate)
	h.SetCaroBadges(map[uuid.UUID]domain.CaroBadge{userID: {WinStreak: 5}}, clock.Now().Add(time.Hour))
	h.Attach(peer, userID)
	out := h.Handle(peer, userID, mustRaw(map[string]any{
		"v": 1, "channel": "room", "op": "join", "code": "ABC234",
		"nickname": "Mây", "outfit": "outfit_pajamas", "hair": "hair_sleep_buns",
		"accessory": "accessory_star_clip", "x": 0.4, "y": 0.6, "facing": "right",
	}))
	card, ok := h.PersonFor(userID)
	if !ok || card.CaroWinStreak != 5 || card.CaroWeeklyRank != 0 {
		t.Fatalf("%v %+v", ok, card)
	}
	if got := personIn(t, out.Self[0], card.ID); got["caro_win_streak"] != 5.0 {
		t.Fatalf("%v", got)
	}
}
