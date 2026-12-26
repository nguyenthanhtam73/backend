package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/streaktime"
	"github.com/google/uuid"
)

func vnAt(day, hour int) time.Time {
	return time.Date(2026, 3, day, hour, 0, 0, 0, streaktime.Location)
}

func TestAIQuizBankIsWellFormed(t *testing.T) {
	if n := len(aiQuizBank); n < 28 || n > 30 {
		t.Fatalf("bank has %d questions", n)
	}
	ids, prompts := map[string]bool{}, map[string]bool{}
	correctAt := map[int]int{}
	for _, q := range aiQuizBank {
		if q.ID == "" || len(q.ID) > 64 || ids[q.ID] || prompts[q.Prompt] {
			t.Fatalf("duplicate or bad id/prompt: %q", q.ID)
		}
		ids[q.ID], prompts[q.Prompt] = true, true
		if len(q.Options) < 3 || len(q.Options) > 4 {
			t.Fatalf("%s has %d options", q.ID, len(q.Options))
		}
		labels := map[string]bool{}
		for i, o := range q.Options {
			if o.ID != string(rune('a'+i)) || strings.TrimSpace(o.Label) == "" || labels[o.Label] {
				t.Fatalf("%s option %d: %+v", q.ID, i, o)
			}
			labels[o.Label] = true
		}
		if q.Correct < 0 || q.Correct >= len(q.Options) || q.Explanation == "" {
			t.Fatalf("%s correct %d", q.ID, q.Correct)
		}
		correctAt[q.Correct]++
	}
	for position, n := range correctAt {
		if n > len(aiQuizBank)/2 {
			t.Fatalf("answer %d is correct in %d questions", position, n)
		}
	}
}

func TestAIDailyQuizRotatesByVietnamDay(t *testing.T) {
	seen := map[string]bool{}
	var last string
	for i := 0; i < len(aiQuizBank); i++ {
		q, host := AIDailyQuiz(vnAt(1+i, 9))
		if q.ID == last || seen[q.ID] {
			t.Fatalf("day %d repeats %s", i, q.ID)
		}
		if _, ok := AICompanionByID(host.ID); !ok {
			t.Fatalf("host %q", host.ID)
		}
		seen[q.ID], last = true, q.ID
	}
	// 23:59 and 00:00 Vietnam time are different days; 16:59Z and 17:00Z.
	before, _ := AIDailyQuiz(time.Date(2026, 3, 4, 16, 59, 59, 0, time.UTC))
	after, _ := AIDailyQuiz(time.Date(2026, 3, 4, 17, 0, 0, 0, time.UTC))
	morning, _ := AIDailyQuiz(vnAt(5, 0))
	if before.ID == after.ID || after.ID != morning.ID {
		t.Fatalf("day boundary %s %s %s", before.ID, after.ID, morning.ID)
	}
	if AIActivityDay(time.Date(2026, 3, 4, 17, 0, 0, 0, time.UTC)) != "2026-03-05" {
		t.Fatal("activity day is not the Vietnam date")
	}
}

func TestAIDailyLostItemIsStablePerAccountAndDay(t *testing.T) {
	items, owners, spots := map[string]bool{}, map[string]bool{}, map[int]bool{}
	for i := 0; i < 400; i++ {
		user := uuid.New()
		item, owner, spot := AIDailyLostItem(user, vnAt(4, 1), 25)
		again, owner2, spot2 := AIDailyLostItem(user, vnAt(4, 23), 25)
		if item.ID != again.ID || owner.ID != owner2.ID || spot != spot2 || spot < 0 || spot >= 25 {
			t.Fatal("not stable within a day")
		}
		items[item.ID], owners[owner.ID], spots[spot] = true, true, true
	}
	if len(items) != len(aiLostItems) || len(owners) != len(aiCompanions) || len(spots) != 25 {
		t.Fatalf("spread items %d owners %d spots %d", len(items), len(owners), len(spots))
	}
	for _, item := range aiLostItems {
		hint := item.HintFor(aiCompanions[0], "gần đài phun nước")
		if strings.Contains(hint, "{") || item.Name == "" || len(item.ID) > 32 {
			t.Fatalf("item %+v hint %q", item, hint)
		}
	}
}

func TestMaleCompanionsNeverLoseWomensItems(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 2000; i++ {
		item, owner, _ := AIDailyLostItem(uuid.New(), vnAt(4, 9), 25)
		if owner.Gender == MascotGenderMale {
			if item.femaleOnly {
				t.Fatalf("%s lost a %s", owner.ID, item.ID)
			}
			seen[owner.ID] = true
		}
	}
	if !seen[AICompanionGio] || !seen[AICompanionMam] {
		t.Fatalf("male owners %v", seen)
	}
}

func TestAIVoicesAreCompleteAndRotate(t *testing.T) {
	for _, c := range AICompanions() {
		v, ok := aiVoices[c.ID]
		if !ok {
			t.Fatalf("no voice for %s", c.ID)
		}
		distinct := map[string]bool{}
		for _, s := range v.stories {
			distinct[s] = true
		}
		if len(distinct) != len(v.stories) || len(v.stories) < 10 || len(v.stories) > 14 {
			t.Fatalf("%s has %d stories, %d distinct", c.ID, len(v.stories), len(distinct))
		}
		for _, lines := range [][]string{v.greetings, v.visitReply, v.thanks, v.washDone, v.washCoaches[:]} {
			if len(lines) < 4 {
				t.Fatalf("%s short pool %v", c.ID, lines)
			}
		}
		if AIDailyStory(c, vnAt(4, 9)) == AIDailyStory(c, vnAt(5, 9)) {
			t.Fatalf("%s story does not rotate", c.ID)
		}
		if AIDailyStory(c, vnAt(4, 0)) != AIDailyStory(c, vnAt(4, 23)) {
			t.Fatalf("%s story changes inside a day", c.ID)
		}
		lines := AIWashCoaching(c)
		if len(lines) != 4 || lines[0].AtSecond != 0 || lines[3].AtSecond != 60 {
			t.Fatalf("%s coaching %+v", c.ID, lines)
		}
		thanks := AILostItemThanks(c, aiLostItems[0], vnAt(4, 9))
		if thanks == "" || strings.Contains(thanks, "{") {
			t.Fatalf("thanks %q", thanks)
		}
	}
}

func TestAIFriendshipLadder(t *testing.T) {
	for _, c := range []struct{ points, level int }{
		{0, 1}, {29, 1}, {30, 2}, {79, 2}, {80, 3}, {159, 3}, {160, 4}, {279, 4}, {280, 5}, {9999, 5},
	} {
		if got := AIFriendshipLevelFor(c.points); got != c.level {
			t.Fatalf("points %d level %d, want %d", c.points, got, c.level)
		}
	}
	if next, ok := AIFriendshipNextPoints(1); !ok || next != 30 {
		t.Fatalf("next from 1: %d %v", next, ok)
	}
	if _, ok := AIFriendshipNextPoints(AIFriendshipMaxLevel); ok {
		t.Fatal("level 5 has no next level")
	}
}

func TestAIRoomVisitorPrefersTheBestFriend(t *testing.T) {
	user := uuid.New()
	points := map[string]int{AICompanionMay: 20, AICompanionTra: 45, AICompanionSuong: 5}
	for d := 1; d <= 20; d++ {
		if got := AIRoomVisitorFor(user, vnAt(d, 9), points); got.ID != AICompanionTra {
			t.Fatalf("day %d visitor %s", d, got.ID)
		}
	}
	tied := map[string]int{AICompanionCam: 30, AICompanionSuong: 30, AICompanionMay: 10}
	seen := map[string]bool{}
	for d := 1; d <= 28; d++ {
		first := AIRoomVisitorFor(user, vnAt(d, 1), tied)
		if again := AIRoomVisitorFor(user, vnAt(d, 22), tied); again.ID != first.ID {
			t.Fatal("tie-break is not stable within a day")
		}
		seen[first.ID] = true
	}
	if len(seen) != 2 || !seen[AICompanionCam] || !seen[AICompanionSuong] {
		t.Fatalf("tie visitors %v", seen)
	}
	fresh := map[string]bool{}
	for i := 0; i < 200; i++ {
		fresh[AIRoomVisitorFor(uuid.New(), vnAt(1, 9), nil).ID] = true
	}
	if len(fresh) != len(aiCompanions) {
		t.Fatalf("day one visitors %v", fresh)
	}
}
