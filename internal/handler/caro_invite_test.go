package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/token"
	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var anonymous = caroPlayer{}

// offline is an account that is not in the lobby.
func (a *caroApp) offline(displayName string, xu int64) caroPlayer {
	a.t.Helper()
	id := uuid.New()
	u := &domain.User{ID: id, Email: id.String() + "@caro.test", Username: "caro-" + id.String(), DisplayName: displayName, IsActive: true}
	if err := a.db.Create(u).Error; err != nil {
		a.t.Fatal(err)
	}
	if err := a.db.Create(&domain.UserCoinWallet{UserID: id, Balance: xu, EarnedBalance: xu, UpdatedAt: time.Now()}).Error; err != nil {
		a.t.Fatal(err)
	}
	return caroPlayer{id: id, peer: &caroPeer{}}
}

func (a *caroApp) invite(p caroPlayer) string {
	a.t.Helper()
	return a.ok(201, p, http.MethodPost, "/invites", "")["code"].(string)
}

// guest calls a route as the holder of a guest token.
func (a *caroApp) guest(token, method, path, body string) (int, map[string]any) {
	a.t.Helper()
	return mascotCallHeader(a.t, a.app, method, "/api/v1/mascot/caro"+path, body,
		map[string]string{CaroGuestTokenHeader: token})
}

func (a *caroApp) guestOK(want int, token, method, path, body string) map[string]any {
	a.t.Helper()
	status, env := a.guest(token, method, path, body)
	if status != want {
		a.t.Fatalf("%s %s: %d %v", method, path, status, env)
	}
	return mascotData(a.t, env)
}

func (a *caroApp) guestFail(want int, code, token, method, path, body string) {
	a.t.Helper()
	status, env := a.guest(token, method, path, body)
	if status != want || mascotCode(a.t, env) != code {
		a.t.Fatalf("%s %s: %d %v, want %d %s", method, path, status, env, want, code)
	}
}

// join opens a link with no account and returns the view and guest token.
func (a *caroApp) join(code, body string) (map[string]any, string) {
	a.t.Helper()
	data := a.ok(201, anonymous, http.MethodPost, "/invites/"+code+"/join", body)
	tok, _ := data["guest_token"].(string)
	if tok == "" || data["guest_token_expires_at"] == nil {
		a.t.Fatalf("no guest token: %v", data)
	}
	return data, tok
}

func (a *caroApp) noXuMoved() {
	a.t.Helper()
	var n int64
	if err := a.db.Model(&domain.UserCoinLedger{}).Count(&n).Error; err != nil {
		a.t.Fatal(err)
	}
	if n != 0 {
		a.t.Fatalf("%d ledger rows", n)
	}
}

func moveBody(row, col int) string { return fmt.Sprintf(`{"row":%d,"col":%d}`, row, col) }

func TestCaroInviteCreateAndCancel(t *testing.T) {
	a := newCaroApp(t)
	p, other := a.player("Mây Hồng", 5), a.player("Gió Xanh", 5)

	a.fail(401, "unauthorized", anonymous, http.MethodPost, "/invites", "")
	made := a.ok(201, p, http.MethodPost, "/invites", "")
	code := made["code"].(string)
	inviter := made["inviter"].(map[string]any)
	expires, err := time.Parse(time.RFC3339, made["expires_at"].(string))
	if len(code) != 12 || made["status"] != "waiting" || made["share_path"] != "/caro/invite/"+code ||
		inviter["id"] != p.id.String() || inviter["display_name"] != "Mây Hồng" || made["match_id"] != nil ||
		err != nil || time.Until(expires) < 23*time.Hour || time.Until(expires) > domain.CaroInviteTTL {
		t.Fatalf("%v", made)
	}

	// Only the newest CaroInviteMaxOpen links stay open.
	codes := []string{code}
	for range domain.CaroInviteMaxOpen {
		codes = append(codes, a.invite(p))
	}
	for i, c := range codes {
		want := "waiting"
		if i == 0 {
			want = "canceled"
		}
		if got := a.ok(200, anonymous, http.MethodGet, "/invites/"+c, ""); got["status"] != want {
			t.Fatalf("link %d is %v", i, got["status"])
		}
	}

	last := codes[len(codes)-1]
	a.fail(404, "invite_not_found", other, http.MethodDelete, "/invites/"+last, "")
	a.fail(401, "unauthorized", anonymous, http.MethodDelete, "/invites/"+last, "")
	for range 2 {
		if got := a.ok(200, p, http.MethodDelete, "/invites/"+last, ""); got["status"] != "canceled" {
			t.Fatalf("%v", got)
		}
	}
	a.fail(410, "invite_canceled", anonymous, http.MethodPost, "/invites/"+last+"/join", "")
	a.fail(410, "invite_canceled", p, http.MethodPost, "/invites/"+last+"/accept", "")

	stale := codes[len(codes)-2]
	a.fail(409, "invite_not_joined", p, http.MethodPost, "/invites/"+stale+"/accept", "")
	if err := a.db.Model(&domain.CaroInvite{}).Where("code = ?", stale).
		Update("expires_at", time.Now().UTC().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	if got := a.ok(200, anonymous, http.MethodGet, "/invites/"+stale, ""); got["status"] != "expired" {
		t.Fatalf("%v", got)
	}
	a.fail(410, "invite_expired", anonymous, http.MethodPost, "/invites/"+stale+"/join", "")
	a.fail(410, "invite_expired", p, http.MethodDelete, "/invites/"+stale, "")
	a.fail(410, "invite_expired", p, http.MethodPost, "/invites/"+stale+"/accept", "")

	for _, bad := range []string{"AAAAAAAAAAAA", "nope"} {
		a.fail(404, "invite_not_found", anonymous, http.MethodGet, "/invites/"+bad, "")
		a.fail(404, "invite_not_found", anonymous, http.MethodPost, "/invites/"+bad+"/join", "")
		a.fail(404, "invite_not_found", p, http.MethodDelete, "/invites/"+bad, "")
	}
}

func TestCaroInviteCreateIsRateLimited(t *testing.T) {
	a := newCaroApp(t)
	p := a.player("Mây Hồng", 0)
	for range caroInviteRateMax {
		a.invite(p)
	}
	a.fail(429, "rate_limited", p, http.MethodPost, "/invites", "")
}

func TestCaroInvitePreviewHidesIdentity(t *testing.T) {
	a := newCaroApp(t)
	p := a.offline("Nguyễn Thị Mây", 0)
	code := a.invite(p)

	got := a.ok(200, anonymous, http.MethodGet, "/invites/"+code, "")
	want := []string{"code", "expires_at", "inviter_name", "inviter_online", "match_mode", "status"}
	if keys := slices.Sorted(maps.Keys(got)); !slices.Equal(keys, want) {
		t.Fatalf("keys %v", keys)
	}
	if got["inviter_name"] != "Mây" || got["inviter_online"] != false || got["match_mode"] != nil {
		t.Fatalf("%v", got)
	}
	// Another account sees what anyone sees.
	stranger := a.player("Gió Xanh", 0)
	if seen := a.ok(200, stranger, http.MethodGet, "/invites/"+code, ""); seen["inviter"] != nil || seen["match_id"] != nil {
		t.Fatalf("%v", seen)
	}
	if mine := a.ok(200, p, http.MethodGet, "/invites/"+code, ""); mine["inviter"].(map[string]any)["id"] != p.id.String() {
		t.Fatalf("%v", mine)
	}

	online := a.player("Lá Non", 0)
	code = a.invite(online)
	a.join(code, "")
	got = a.ok(200, anonymous, http.MethodGet, "/invites/"+code, "")
	raw, _ := json.Marshal(got)
	for _, secret := range []string{online.id.String(), online.card.ID, "@caro.test", "match_id", "guest"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("preview leaks %q: %s", secret, raw)
		}
	}
	mascot := got["inviter_mascot"].(map[string]any)
	if got["inviter_online"] != true || got["status"] != "active" || got["match_mode"] != "pvp" || mascot["outfit"] != "outfit_pajamas" {
		t.Fatalf("%v", got)
	}

	// An email used as a name is never shown.
	nameless := a.offline("someone@example.org", 0)
	if got := a.ok(200, anonymous, http.MethodGet, "/invites/"+a.invite(nameless), ""); got["inviter_name"] != "Bạn DaDiary" {
		t.Fatalf("%v", got)
	}
}

func TestCaroInviteOfflineInviterPlaysBot(t *testing.T) {
	a := newCaroApp(t)
	p := a.offline("Mây", 30)
	code := a.invite(p)
	match := "/invites/" + code

	view, tok := a.join(code, `{"guest_name":"  Bảo  "}`)
	if view["is_bot_fallback"] != true || view["waiting_for_inviter"] != false || view["invite_status"] != "active" ||
		view["status"] != "active" || view["mode"] != "bot" || view["you"] != "x" || view["turn"] != "x" ||
		view["stake"] != 0.0 || view["guest_name"] != "Bảo" || view["inviter_name"] != "Mây" {
		t.Fatalf("%v", view)
	}
	a.fail(409, "invite_already_used", anonymous, http.MethodPost, match+"/join", "")

	// The same guest reloading gets the same match and token.
	status, env := a.guest(tok, http.MethodPost, match+"/join", "")
	if again := mascotData(t, env); status != 200 || again["match_id"] != view["match_id"] || again["guest_token"] != tok ||
		again["guest_token_expires_at"] != view["guest_token_expires_at"] {
		t.Fatalf("resume %d %v", status, env)
	}
	// Authorization: Bearer works like the header.
	status, env = mascotCallHeader(t, a.app, http.MethodGet, "/api/v1/mascot/caro"+match+"/match", "",
		map[string]string{"Authorization": "Bearer " + tok})
	if status != 200 || mascotData(t, env)["match_id"] != view["match_id"] {
		t.Fatalf("bearer %d %v", status, env)
	}

	a.guestFail(400, "out_of_bounds", tok, http.MethodPost, match+"/moves", `{"row":10,"col":0}`)
	a.guestFail(400, "invalid_body", tok, http.MethodPost, match+"/moves", `{"row":1,"col":1,"match_id":"x"}`)
	got := view
	for moves := 0; got["status"] == "active" && moves < 60; moves++ {
		row, col := firstEmpty(t, got)
		got = a.guestOK(200, tok, http.MethodPost, match+"/moves", moveBody(row, col))
	}
	result, _ := got["result"].(map[string]any)
	if got["status"] != "finished" || got["invite_status"] != "completed" || result["outcome"] == "" ||
		result["net_xu"] != 0.0 || result["payout_xu"] != 0.0 || result["balance_xu"] != 0.0 {
		t.Fatalf("%v", got)
	}
	a.guestFail(409, "match_over", tok, http.MethodPost, match+"/moves", moveBody(0, 0))
	if seen := a.ok(200, anonymous, http.MethodGet, match, ""); seen["status"] != "completed" || seen["match_mode"] != "bot" {
		t.Fatalf("%v", seen)
	}

	code = a.invite(p)
	_, tok = a.join(code, "")
	done := a.guestOK(200, tok, http.MethodPost, "/invites/"+code+"/forfeit", "")
	if done["winner"] != "o" || done["end_reason"] != "forfeit" || done["result"].(map[string]any)["outcome"] != "loss" {
		t.Fatalf("%v", done)
	}
	a.guestFail(409, "match_over", tok, http.MethodPost, "/invites/"+code+"/forfeit", "")

	var entries int64
	a.db.Model(&domain.CaroEntry{}).Count(&entries)
	if entries != 0 {
		t.Fatalf("%d entries for guest bot games", entries)
	}
	a.noXuMoved()
}

func firstEmpty(t *testing.T, view map[string]any) (int, int) {
	t.Helper()
	for r, row := range view["board"].([]any) {
		for c, cell := range row.([]any) {
			if cell == "" {
				return r, c
			}
		}
	}
	t.Fatal("board full")
	return 0, 0
}

// friends joins p's new link while p is online and has p accept.
func (a *caroApp) friends(p caroPlayer) (code, tok, matchID string) {
	a.t.Helper()
	code = a.invite(p)
	view, tok := a.join(code, "")
	matchID = view["match_id"].(string)
	a.ok(200, p, http.MethodPost, "/invites/"+code+"/accept", "")
	return code, tok, matchID
}

// line plays a match to five in a row on row 0 for one side. The guest is X
// and moves first; the loser scatters on rows 7 and 9.
func (a *caroApp) line(p caroPlayer, code, tok, matchID string, guestWins bool) (last map[string]any) {
	a.t.Helper()
	scatter := [][2]int{{9, 0}, {9, 2}, {9, 4}, {9, 6}, {7, 1}}
	for i := range 5 {
		x, o := [2]int{0, i}, scatter[i]
		if !guestWins {
			x, o = scatter[i], [2]int{0, i}
		}
		last = a.guestOK(200, tok, http.MethodPost, "/invites/"+code+"/moves", moveBody(x[0], x[1]))
		if guestWins && i == 4 {
			return last
		}
		last = a.ok(200, p, http.MethodPost, "/matches/"+matchID+"/moves", moveBody(o[0], o[1]))
	}
	return last
}

func (a *caroApp) weekly(p caroPlayer) int {
	a.t.Helper()
	var rows []domain.CaroWeeklyStat
	if err := a.db.Where("user_id = ?", p.id).Find(&rows).Error; err != nil {
		a.t.Fatal(err)
	}
	wins := 0
	for _, r := range rows {
		wins += r.Wins
	}
	return wins
}

func TestCaroInviteOnlineInviterAccepts(t *testing.T) {
	a := newCaroApp(t)
	p, stranger := a.player("Mây Hồng", 30), a.player("Gió Xanh", 30)
	code := a.invite(p)
	invite := "/invites/" + code

	view, tok := a.join(code, "")
	matchID := view["match_id"].(string)
	if view["status"] != "waiting" || view["waiting_for_inviter"] != true || view["is_bot_fallback"] != false ||
		view["guest_name"] != "Bạn mới" || view["turn"] != "" {
		t.Fatalf("%v", view)
	}
	notice := p.peer.find("caro_invite_join")
	if !strings.Contains(notice, code) || !strings.Contains(notice, matchID) || strings.Contains(notice, tok) {
		t.Fatalf("ws %s", notice)
	}
	if mine := a.ok(200, p, http.MethodGet, invite, ""); mine["waiting_for_inviter"] != true || mine["match_id"] != matchID || mine["guest_name"] != "Bạn mới" {
		t.Fatalf("%v", mine)
	}
	a.guestFail(409, "waiting_for_inviter", tok, http.MethodPost, invite+"/moves", moveBody(0, 0))
	a.fail(404, "invite_not_found", stranger, http.MethodPost, invite+"/accept", "")
	a.fail(409, "invite_already_used", p, http.MethodDelete, invite, "")

	accepted := a.ok(200, p, http.MethodPost, invite+"/accept", "")
	if accepted["match_id"] != matchID || accepted["you"] != "o" || accepted["mode"] != "pvp" || accepted["pot"] != 0.0 {
		t.Fatalf("%v", accepted)
	}
	if again := a.ok(200, p, http.MethodPost, invite+"/accept", ""); again["match_id"] != matchID {
		t.Fatalf("%v", again)
	}
	if status := a.ok(200, p, http.MethodGet, "/status", ""); status["active_match"].(map[string]any)["match_id"] != matchID {
		t.Fatalf("%v", status)
	}
	a.fail(404, "match_not_found", stranger, http.MethodGet, "/matches/"+matchID, "")
	live := a.guestOK(200, tok, http.MethodGet, invite+"/match", "")
	players := live["players"].(map[string]any)
	if live["status"] != "active" || live["is_bot_fallback"] != false || players["o"].(map[string]any)["id"] != nil ||
		players["o"].(map[string]any)["nickname"] != "Mây Hồng" || live["turn"] != "x" {
		t.Fatalf("%v", live)
	}

	// The guest wins.
	done := a.line(p, code, tok, matchID, true)
	if done["winner"] != "x" || done["invite_status"] != "completed" || done["result"].(map[string]any)["outcome"] != "win" {
		t.Fatalf("%v", done)
	}
	mine := a.ok(200, p, http.MethodGet, "/matches/"+matchID, "")
	if res := mine["result"].(map[string]any); res["outcome"] != "loss" || res["net_xu"] != 0.0 || res["balance_xu"] != 30.0 {
		t.Fatalf("%v", mine)
	}
	if seen := a.ok(200, anonymous, http.MethodGet, invite, ""); seen["status"] != "completed" || seen["match_mode"] != "pvp" {
		t.Fatalf("%v", seen)
	}

	// A guest giving up is not a ranked win: anyone can be their own guest.
	code, tok, matchID = a.friends(p)
	a.guestOK(200, tok, http.MethodPost, "/invites/"+code+"/forfeit", "")
	mine = a.ok(200, p, http.MethodGet, "/matches/"+matchID, "")
	if res := mine["result"].(map[string]any); res["outcome"] != "win" || res["daily_quest_ready"] == true || a.weekly(p) != 0 {
		t.Fatalf("%v weekly %d", mine, a.weekly(p))
	}
	quest := a.ok(200, p, http.MethodGet, "/status", "")["daily_quest"].(map[string]any)
	before, _ := json.Marshal(quest)

	// Five in a row against a guest counts like any win.
	code, tok, matchID = a.friends(p)
	won := a.line(p, code, tok, matchID, false)
	if won["result"].(map[string]any)["outcome"] != "win" || a.weekly(p) != 1 {
		t.Fatalf("%v weekly %d", won, a.weekly(p))
	}
	after, _ := json.Marshal(a.ok(200, p, http.MethodGet, "/status", "")["daily_quest"])
	if string(before) == string(after) {
		t.Fatalf("quest did not move: %s", after)
	}

	// The inviter gives up.
	code, tok, matchID = a.friends(p)
	a.ok(200, p, http.MethodPost, "/matches/"+matchID+"/forfeit", "")
	got := a.guestOK(200, tok, http.MethodGet, "/invites/"+code+"/match", "")
	if got["winner"] != "x" || got["result"].(map[string]any)["outcome"] != "win" || got["invite_status"] != "completed" {
		t.Fatalf("%v", got)
	}
	a.noXuMoved()
}

func TestCaroInviteFallsBackToBot(t *testing.T) {
	a := newCaroApp(t)
	p := a.player("Mây Hồng", 0)
	code := a.invite(p)
	invite := "/invites/" + code
	view, tok := a.join(code, "")

	got := a.guestOK(200, tok, http.MethodPost, invite+"/fallback-bot", "")
	if got["is_bot_fallback"] != true || got["waiting_for_inviter"] != false || got["status"] != "active" ||
		got["mode"] != "bot" || got["match_id"] != view["match_id"] || got["turn"] != "x" {
		t.Fatalf("%v", got)
	}
	if p.peer.find("caro_invite_closed") == "" {
		t.Fatal("inviter not told")
	}
	a.fail(409, "invite_guest_gone", p, http.MethodPost, invite+"/accept", "")
	moved := a.guestOK(200, tok, http.MethodPost, invite+"/moves", moveBody(4, 4))
	if again := a.guestOK(200, tok, http.MethodPost, invite+"/fallback-bot", ""); again["move_count"] != moved["move_count"] {
		t.Fatalf("fallback reset the board: %v", again)
	}

	// Giving up while waiting just closes the link.
	code = a.invite(p)
	invite = "/invites/" + code
	_, tok = a.join(code, "")
	for range 2 {
		quit := a.guestOK(200, tok, http.MethodPost, invite+"/forfeit", "")
		if quit["status"] != "void" || quit["invite_status"] != "completed" || quit["waiting_for_inviter"] != false {
			t.Fatalf("%v", quit)
		}
	}
	a.fail(409, "invite_guest_gone", p, http.MethodPost, invite+"/accept", "")
	a.guestFail(409, "match_over", tok, http.MethodPost, invite+"/moves", moveBody(0, 0))
}

func TestCaroInviteJoinOptions(t *testing.T) {
	a := newCaroApp(t)
	p := a.player("Mây Hồng", 0)

	code := a.invite(p)
	view, _ := a.join(code, `{"mode":"bot","guest_name":"Một cái tên dài quá mức cho phép hiển thị"}`)
	if view["is_bot_fallback"] != true || len([]rune(view["guest_name"].(string))) > domain.CaroGuestNameMaxRunes {
		t.Fatalf("%v", view)
	}
	if p.peer.find("caro_invite_join") != "" {
		t.Fatal("bot join rang the inviter")
	}

	code = a.invite(p)
	a.fail(400, "invalid_mode", anonymous, http.MethodPost, "/invites/"+code+"/join", `{"mode":"pvp"}`)
	a.fail(400, "invalid_body", anonymous, http.MethodPost, "/invites/"+code+"/join", `{"stake":10}`)
	a.fail(409, "invite_own", p, http.MethodPost, "/invites/"+code+"/join", "")

	// A signed-in visitor joins as a guest under their own name.
	friend := a.player("Gió Xanh", 0)
	got := a.ok(201, friend, http.MethodPost, "/invites/"+code+"/join", `{"mode":"auto"}`)
	if got["guest_name"] != "Gió Xanh" || got["guest_token"] == "" {
		t.Fatalf("%v", got)
	}
}

func TestCaroGuestTokenIsScoped(t *testing.T) {
	a := newCaroApp(t)
	p := a.offline("Mây", 0)
	first, second := a.invite(p), a.invite(p)
	_, tokA := a.join(first, "")
	_, tokB := a.join(second, "")

	for _, route := range [][2]string{
		{http.MethodGet, "/match"}, {http.MethodPost, "/moves"},
		{http.MethodPost, "/forfeit"}, {http.MethodPost, "/fallback-bot"},
	} {
		body := ""
		if route[1] == "/moves" {
			body = moveBody(0, 0)
		}
		a.guestFail(403, "guest_token_mismatch", tokA, route[0], "/invites/"+second+route[1], body)
		a.guestFail(401, "unauthorized", "", route[0], "/invites/"+first+route[1], body)
		a.guestFail(401, "invalid_token", tokB+"x", route[0], "/invites/"+second+route[1], body)
		access, err := a.tokens.SignAccess(p.id)
		if err != nil {
			t.Fatal(err)
		}
		a.guestFail(401, "invalid_token", access, route[0], "/invites/"+first+route[1], body)
	}

	// A token for the right code but another match or guest is refused.
	g, err := a.tokens.ParseCaroGuest(tokA)
	if err != nil {
		t.Fatal(err)
	}
	for _, forged := range []token.CaroGuest{
		{InviteCode: first, MatchID: uuid.New(), GuestID: g.GuestID},
		{InviteCode: first, MatchID: g.MatchID, GuestID: uuid.New()},
	} {
		raw, _, err := a.tokens.SignCaroGuest(forged, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		a.guestFail(403, "guest_token_mismatch", raw, http.MethodGet, "/invites/"+first+"/match", "")
	}
	expired, _, err := a.tokens.SignCaroGuest(g, -time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	a.guestFail(401, "invalid_token", expired, http.MethodGet, "/invites/"+first+"/match", "")
}

// A guest token opens nothing an anonymous caller cannot already open, on any
// route of the real router.
func TestCaroGuestTokenGrantsNothingElsewhere(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:router_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&domain.User{}, &domain.UserCoinWallet{}, &domain.CaroMatch{},
		&domain.CaroEntry{}, &domain.CaroInvite{}, &domain.CaroWeeklyStat{}); err != nil {
		t.Fatal(err)
	}
	tok, err := token.NewService(config.JWTConfig{Secret: "test-secret-for-caro-router-32b!", AccessTTL: time.Hour, RefreshTTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	Router(app, &config.Config{}, db, tok, nil)
	t.Cleanup(func() { _ = app.Shutdown() })

	p := &domain.User{ID: uuid.New(), Email: "mai@caro.test", Username: "mai", IsActive: true}
	if err := repository.NewUserRepository(db).Create(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	guest, _, err := tok.SignCaroGuest(token.CaroGuest{InviteCode: "AAAAAAAAAAAA", MatchID: uuid.New(), GuestID: uuid.New()}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	status := func(method, path, bearer string) int {
		req := httptest.NewRequest(method, path, nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
			req.Header.Set(CaroGuestTokenHeader, bearer)
		}
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}

	guarded := map[string]bool{}
	for _, route := range app.GetRoutes(true) {
		if route.Method == http.MethodHead || strings.Contains(route.Path, "/invites/:code/") {
			continue
		}
		path := strings.NewReplacer(":userId", uuid.NewString(), ":id", uuid.NewString(), ":slug", "x", ":code", "AAAAAAAAAAAA").Replace(route.Path)
		if status(route.Method, path, "") != http.StatusUnauthorized {
			continue
		}
		guarded[route.Method+" "+route.Path] = true
		if got := status(route.Method, path, guest); got != http.StatusUnauthorized {
			t.Errorf("%s %s accepted a guest token: %d", route.Method, route.Path, got)
		}
	}
	for _, must := range []string{
		"GET /api/v1/me", "DELETE /api/v1/me", "GET /api/v1/me/mascot", "POST /api/v1/mascot/shop/buy",
		"POST /api/v1/skin-checks", "GET /api/v1/mascot/caro/status", "GET /api/v1/mascot/caro/matches/:id",
		"POST /api/v1/mascot/caro/matches/:id/moves", "POST /api/v1/mascot/caro/invites",
		"DELETE /api/v1/mascot/caro/invites/:code",
	} {
		if !guarded[must] {
			t.Errorf("%s was not checked", must)
		}
	}
	// The same routes exist on the invite side and do answer the right token.
	if got := status(http.MethodGet, "/api/v1/mascot/caro/invites/AAAAAAAAAAAA/match", guest); got != http.StatusNotFound {
		t.Fatalf("guest route: %d", got)
	}
	if _, _, _, err := tok.ParseRefreshToken(guest); err == nil {
		t.Fatal("guest token works as a refresh token")
	}
}
