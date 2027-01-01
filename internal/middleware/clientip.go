package middleware

import (
	"net"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// ClientIP returns the caller's address for per-IP limits.
//
// The app runs behind Railway's edge, where c.IP() is the proxy and would put
// every visitor in one bucket. Railway sets X-Real-IP to the remote client.
// X-Forwarded-For is not read because a client can prepend to it. Without a
// proxy (local dev) the header is absent and c.IP() is the peer.
func ClientIP(c *fiber.Ctx) string {
	if ip := net.ParseIP(strings.TrimSpace(c.Get("X-Real-IP"))); ip != nil {
		return ip.String()
	}
	return c.IP()
}
