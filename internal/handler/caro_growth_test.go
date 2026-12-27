package handler

import (
	"net/http"
	"sync"
	"testing"
)

// playPvP has p beat a second player by five in a row and returns p's final view.
func (a *caroApp) playPvP(p, other caroPlayer) map[string]any {
	a.t.Helper()
	c := a.ok(201, p, http.MethodPost, "/challenges", `{"target":"`+other.card.ID+`","stake":0}`)
	match := a.ok(201, other, http.MethodPost, "/challenges/"+c["challenge_id"].(string)+"/accept", "")
	path := "/matches/" + match["match_id"].(string) + "/moves"
	move := func(who caroPlayer, row, col int) map[string]any {
		return a.ok(200, who, http.MethodPost, path, `{"row":`+string(rune('0'+row))+`,"col":`+string(rune('0'+col))+`}`)
	}
	pFirst := match["you"] != "x"
	if !pFirst {
		// other moves first; its stone is far from p's line.
		move(other, 9, 9)
	}
	for col := range 4 {
		move(p, 0, col)
		move(other, 5, col*2)
	}
	return move(p, 0, 4)
}

func TestCaroDailyQuestOverREST(t *testing.T) {
	a := newCaroApp(t)
	alice, bob := a.player("Mây Hồng", 0), a.player("Gió Xanh", 0)

	quest := a.ok(200, alice, http.MethodGet, "/status", "")["daily_quest"].(map[string]any)
	if quest["target_wins"] != 1.0 || quest["wins_today"] != 0.0 || quest["reward_xu"] != 10.0 ||
		quest["completed"] != false || quest["claimed"] != false || quest["can_claim"] != false || quest["claimed_at"] != nil {
		t.Fatalf("%v", quest)
	}
	errBody := a.fail(409, "daily_quest_not_ready", alice, http.MethodPost, "/daily-quest/claim", "")
	if errBody["message"] == "" {
		t.Fatalf("%v", errBody)
	}

	done := a.playPvP(alice, bob)
	if done["winner"] == "" || done["result"].(map[string]any)["daily_quest_ready"] != true {
		t.Fatalf("%v", done)
	}

	claim := a.ok(200, alice, http.MethodPost, "/daily-quest/claim", "")
	quest = claim["daily_quest"].(map[string]any)
	if claim["claimed"] != true || claim["reward_xu"] != 10.0 || claim["balance_xu"] != 10.0 ||
		quest["claimed"] != true || quest["can_claim"] != false || quest["claimed_at"] == nil || quest["wins_today"] != 1.0 {
		t.Fatalf("%v", claim)
	}
	a.fail(409, "daily_quest_already_claimed", alice, http.MethodPost, "/daily-quest/claim", "")
	a.fail(409, "daily_quest_not_ready", bob, http.MethodPost, "/daily-quest/claim", "")
	if status := a.ok(200, alice, http.MethodGet, "/status", ""); status["balance_xu"] != 10.0 {
		t.Fatalf("%v", status)
	}
	if status, _ := a.call(caroPlayer{}, http.MethodPost, "/daily-quest/claim", ""); status != http.StatusUnauthorized {
		t.Fatalf("anonymous %d", status)
	}
}

func TestCaroDailyQuestDoubleClickOverREST(t *testing.T) {
	a := newCaroApp(t)
	// Shared-cache memory SQLite reports lock conflicts instead of waiting, so
	// the requests share one connection. The repository tests race the rows.
	sqlDB, err := a.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	alice, bob := a.player("Mây Hồng", 0), a.player("Gió Xanh", 0)
	a.playPvP(alice, bob)

	codes := make([]int, 6)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = a.call(alice, http.MethodPost, "/daily-quest/claim", "")
		}()
	}
	wg.Wait()
	paid := 0
	for _, code := range codes {
		if code == http.StatusOK {
			paid++
		} else if code != http.StatusConflict {
			t.Fatalf("status %v", codes)
		}
	}
	if status := a.ok(200, alice, http.MethodGet, "/status", ""); paid != 1 || status["balance_xu"] != 10.0 {
		t.Fatalf("paid %d times: %v", paid, status["balance_xu"])
	}
}

func TestCaroLeaderboardOverREST(t *testing.T) {
	a := newCaroApp(t)
	alice, bob := a.player("Mây Hồng", 0), a.player("Gió Xanh", 0)
	a.playPvP(alice, bob)

	board := a.ok(200, bob, http.MethodGet, "/leaderboard?limit=50", "")
	top := board["top"].([]any)
	if board["week_key"] == "" || board["resets_at"] == "" || len(top) != 1 {
		t.Fatalf("%v", board)
	}
	first := top[0].(map[string]any)
	if first["rank"] != 1.0 || first["display_name"] != "Mây Hồng" || first["wins"] != 1.0 ||
		first["is_you"] != false || first["badge"] != "top1" || first["current_streak"] != 1.0 || first["best_streak"] != 1.0 {
		t.Fatalf("%v", first)
	}
	me := board["me"].(map[string]any)
	if me["rank"] != 0.0 || me["display_name"] != "Gió Xanh" || me["is_you"] != true || me["wins"] != 0.0 {
		t.Fatalf("%v", me)
	}

	weekly := a.ok(200, alice, http.MethodGet, "/status", "")["weekly"].(map[string]any)
	if weekly["week_key"] != board["week_key"] || weekly["resets_at"] != board["resets_at"] ||
		weekly["rank"] != 1.0 || weekly["wins"] != 1.0 || weekly["badge"] != "top1" {
		t.Fatalf("%v", weekly)
	}
	// The winner's lobby card picked the rank up when the match settled.
	if card, _ := a.hub.PersonFor(alice.id); card.CaroWeeklyRank != 1 || card.CaroWinStreak != 0 {
		t.Fatalf("%+v", card)
	}
	if status, _ := a.call(caroPlayer{}, http.MethodGet, "/leaderboard", ""); status != http.StatusUnauthorized {
		t.Fatalf("anonymous %d", status)
	}
}
