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

// ClientIPFromLastXForwardedFor returns the last valid IP in X-Forwarded-For (Railway appends
// the real client last; earlier hops may be spoofed). Does not trust X-Real-IP. Falls back to c.IP().
func ClientIPFromLastXForwardedFor(c *fiber.Ctx) string {
	xff := strings.TrimSpace(c.Get("X-Forwarded-For"))
	if xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			candidate := strings.TrimSpace(parts[i])
			if ip := net.ParseIP(candidate); ip != nil {
				return ip.String()
			}
		}
	}
	return c.IP()
}
