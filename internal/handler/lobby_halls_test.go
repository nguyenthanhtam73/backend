package handler

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/lobby"
	"github.com/google/uuid"
)

func TestLobbyHallsUnauthorized(t *testing.T) {
	admin := &domain.User{ID: uuid.New(), Email: "admin@example.com", IsActive: true}
	_, httpBase, _, _ := startLobbyServer(t, false, admin)
	hallsURL := strings.Replace(httpBase, lobby.PublicPath, lobby.HallsPath, 1)
	status, _ := lobbyHTTP(t, hallsURL, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("status %d want 401", status)
	}
}

func TestLobbyHallsREST(t *testing.T) {
	admin := &domain.User{ID: uuid.New(), Email: "admin@example.com", IsActive: true}
	_, httpBase, tok, hub := startLobbyServer(t, false, admin)
	access, err := tok.SignAccess(admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	peer := &lobbyTestPeer{}
	hub.Attach(peer, admin.ID)
	joinBody := []byte(`{"v":1,"channel":"lobby","op":"join","nickname":"Mây Hồng","outfit":"outfit_pajamas","hair":"hair_sleep_buns","accessory":"accessory_star_clip","x":0.4,"y":0.6,"facing":"right"}`)
	out := hub.Handle(peer, admin.ID, joinBody)
	if len(out.Self) == 0 || !strings.Contains(string(out.Self[0]), `"op":"hello"`) {
		t.Fatalf("join %+v", out.Self)
	}
	_, _, present := hub.Sizes()
	if present != 1 {
		t.Fatalf("present %d", present)
	}

	hallsURL := strings.Replace(httpBase, lobby.PublicPath, lobby.HallsPath, 1)
	status, body := lobbyHTTP(t, hallsURL, map[string]string{
		"Authorization": "Bearer " + access,
	})
	if status != http.StatusOK {
		t.Fatalf("status %d body %s", status, body)
	}
	var res struct {
		Success bool `json:"success"`
		Data    struct {
			Halls []lobby.Count `json:"halls"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &res); err != nil {
		t.Fatal(err)
	}
	if !res.Success || len(res.Data.Halls) != 1 || res.Data.Halls[0].Lobby != 1 || res.Data.Halls[0].Count != 1 {
		t.Fatalf("halls %+v body %s", res.Data.Halls, body)
	}
}

// lobbyTestPeer is a minimal hub peer for REST-only hall list tests.
type lobbyTestPeer struct{}

func (lobbyTestPeer) Send([]byte) bool { return true }
func (lobbyTestPeer) Close()           {}