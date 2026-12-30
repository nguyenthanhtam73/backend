package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/middleware"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/token"
)

// Optional auth and the lobby socket read the access JWT on their own paths, so
// each has to honour a password reset too.
func TestAccessTokenFromBeforePasswordReset(t *testing.T) {
	a := newCodeApp(t, 0)
	access, _ := a.register("lan@example.com", "password1")
	tok, err := token.NewService(config.JWTConfig{Secret: handlerAuthSecret, AccessTTL: time.Hour, RefreshTTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	lookup := repository.NewUserRepository(a.db).GetByID
	app := fiber.New()
	app.Get("/optional", middleware.OptionalAccessJWT(tok, lookup), func(c *fiber.Ctx) error {
		if middleware.UserIDFromLocals(c) == uuid.Nil {
			return c.SendStatus(http.StatusNoContent)
		}
		return c.SendStatus(http.StatusOK)
	})
	lobbyH := NewLobbyHandler(nil, tok, &config.Config{}, lookup)
	ok := func(c *fiber.Ctx) error { return c.SendStatus(http.StatusOK) }
	app.Get("/halls", lobbyH.AuthorizeHTTP, ok)
	app.Get("/socket", lobbyH.Authorize, ok)

	status := func(path string) int {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+access)
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	if got := status("/optional"); got != http.StatusOK {
		t.Fatalf("optional before reset: %d", got)
	}
	// 426 means the socket accepted the token and only the upgrade is missing.
	live := map[string]int{"/halls": http.StatusOK, "/socket": http.StatusUpgradeRequired}
	for path, want := range live {
		if got := status(path); got != want {
			t.Fatalf("%s before reset: %d", path, got)
		}
	}

	// Same second as the token was issued: the version decides, not the clock.
	if err := a.db.Model(&domain.User{}).Where("email = ?", "lan@example.com").
		Update("password_version", 1).Error; err != nil {
		t.Fatal(err)
	}
	if got := status("/optional"); got != http.StatusNoContent {
		t.Fatalf("optional after reset: %d", got)
	}
	for path := range live {
		if got := status(path); got != http.StatusUnauthorized {
			t.Fatalf("%s after reset: %d", path, got)
		}
	}
}
