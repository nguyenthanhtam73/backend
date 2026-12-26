package lobby

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/google/uuid"
)

type fakeFriends struct {
	mu    sync.Mutex
	seen  map[string]bool
	calls int
	fail  error
}

func (f *fakeFriends) GreetCompanion(userID uuid.UUID, persona string, now time.Time) (CompanionFriendship, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.fail != nil {
		return CompanionFriendship{}, f.fail
	}
	day := streaktime.DateOf(now).Format("2006-01-02")
	if f.seen == nil {
		f.seen = map[string]bool{}
	}
	key := userID.String() + persona + day
	if f.seen[key] {
		return CompanionFriendship{}, nil
	}
	f.seen[key] = true
	return CompanionFriendship{Counted: true, PointsAdded: 5, Points: 5, Level: 1, Day: day}, nil
}

func (f *fakeFriends) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type friendFrame struct {
	Op          string `json:"op"`
	Channel     string `json:"channel"`
	From        string `json:"from"`
	Persona     string `json:"persona"`
	PointsAdded int    `json:"points_added"`
	Level       int    `json:"level"`
	Day         string `json:"vn_date"`
}

func framesByOp(t *testing.T, out Outcome) map[string][]friendFrame {
	t.Helper()
	got := map[string][]friendFrame{}
	for _, raw := range out.Self {
		var f friendFrame
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatal(err)
		}
		got[f.Op] = append(got[f.Op], f)
	}
	return got
}

func TestLobbyGreetingGrowsFriendshipOncePerPersonaPerDay(t *testing.T) {
	h, clock := companionHub(t, wednesdayNoon)
	gifts, friends := &fakeGifts{}, &fakeFriends{}
	h.SetCompanionGifts(gifts)
	h.SetCompanionFriends(friends)
	peer, user, hello := enterHall(t, h)
	may := botByPersona(t, hello.People, domain.AICompanionMay)
	cam := botByPersona(t, hello.People, domain.AICompanionCam)

	greet := func(op, target string) map[string][]friendFrame {
		clock.Advance(3 * time.Second)
		return framesByOp(t, h.Handle(peer, user, emoteRaw(op, target)))
	}

	got := greet("wave", may.ID)
	if len(got[OpAIGift]) != 1 || len(got[OpAIFriendship]) != 1 {
		t.Fatalf("first wave %+v", got)
	}
	f := got[OpAIFriendship][0]
	if f.Channel != ChannelLobby || f.From != may.ID || f.Persona != domain.AICompanionMay ||
		f.PointsAdded != 5 || f.Level != 1 || f.Day != "2026-03-04" {
		t.Fatalf("frame %+v", f)
	}
	if got := greet("heart", may.ID); len(got) != 0 || friends.callCount() != 1 {
		t.Fatalf("same persona %+v calls %d", got, friends.callCount())
	}
	// Cheer reaches residents through the lobby too; the daily gift is spent.
	got = greet("cheer", cam.ID)
	if len(got[OpAIFriendship]) != 1 || len(got[OpAIGift]) != 0 || friends.callCount() != 2 {
		t.Fatalf("second persona %+v calls %d", got, friends.callCount())
	}

	// A wave at nobody in particular does not count.
	if got := greet("wave", ""); len(got) != 0 || friends.callCount() != 2 {
		t.Fatalf("untargeted %+v", got)
	}

	clock.Advance(24 * time.Hour)
	if got := greet("wave", may.ID); len(got[OpAIFriendship]) != 1 || got[OpAIFriendship][0].Day != "2026-03-05" {
		t.Fatalf("next day %+v", got)
	}
}

func TestLobbyFriendshipRetriesAfterAFailure(t *testing.T) {
	h, clock := companionHub(t, wednesdayNoon)
	friends := &fakeFriends{fail: errors.New("down")}
	h.SetCompanionFriends(friends)
	peer, user, hello := enterHall(t, h)
	may := botByPersona(t, hello.People, domain.AICompanionMay)

	clock.Advance(3 * time.Second)
	if out := h.Handle(peer, user, emoteRaw("wave", may.ID)); len(out.Self) != 0 {
		t.Fatalf("failed greet sent %s", out.Self)
	}
	friends.mu.Lock()
	friends.fail = nil
	friends.mu.Unlock()
	clock.Advance(3 * time.Second)
	got := framesByOp(t, h.Handle(peer, user, emoteRaw("wave", may.ID)))
	if len(got[OpAIFriendship]) != 1 || friends.callCount() != 2 {
		t.Fatalf("retry %+v calls %d", got, friends.callCount())
	}
}

func TestLobbyGreetingWithoutAFriendGateSendsNothing(t *testing.T) {
	h, clock := companionHub(t, wednesdayNoon)
	peer, user, hello := enterHall(t, h)
	may := botByPersona(t, hello.People, domain.AICompanionMay)
	clock.Advance(3 * time.Second)
	if out := h.Handle(peer, user, emoteRaw("wave", may.ID)); len(out.Self) != 0 {
		t.Fatalf("frames %s", out.Self)
	}
}
