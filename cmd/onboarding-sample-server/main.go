// Command onboarding-sample-server is a throwaway Railway helper for batch
// onboarding vision runs on sample faces. Not for production API traffic.
package main

import (
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/gofiber/fiber/v2"
)

func main() {
	batchToken := strings.TrimSpace(os.Getenv("BATCH_TOKEN"))
	if batchToken == "" {
		slog.Error("refusing to start: BATCH_TOKEN is empty")
		os.Exit(1)
	}

	cfg, err := loadSampleServerConfig()
	if err != nil {
		slog.Error("config load failed", "error", err)
		os.Exit(1)
	}

	app := fiber.New(fiber.Config{
		BodyLimit: 12 * 1024 * 1024,
	})
	srv := newSampleServer(cfg, batchToken, nil)
	srv.onShutdown = func() { os.Exit(0) }
	srv.register(app)

	addr := ":8080"
	if cfg.HTTP.Port > 0 {
		addr = fmt.Sprintf(":%d", cfg.HTTP.Port)
	}
	slog.Info("onboarding sample server listening", "addr", addr)
	if err := app.Listen(addr); err != nil {
		slog.Error("listen failed", "error", err)
		os.Exit(1)
	}
}
