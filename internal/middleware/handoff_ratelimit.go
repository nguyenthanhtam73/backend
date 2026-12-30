package middleware

import (
	"fmt"
	"net"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/google/uuid"

	"github.com/dadiary/backend/pkg/response"
)

// ClientNetwork is ClientIP with an IPv6 address reduced to its /64, the block
// one subscriber usually holds.
func ClientNetwork(c *fiber.Ctx) string {
	raw := ClientIP(c)
	ip := net.ParseIP(raw)
	if ip == nil || ip.To4() != nil {
		return raw
	}
	return ip.Mask(net.CIDRMask(64, 128)).String()
}

// HandoffLimiter caps one browser handoff route, per signed-in user when the
// route runs after JWT and per client network otherwise. Counts are held in
// memory by this instance.
func HandoffLimiter(max int, window time.Duration) fiber.Handler {
	mins := int(window / time.Minute)
	message := fmt.Sprintf("Bạn thử nhiều lần quá. Đợi %d phút rồi thử lại nhé.", mins)
	return limiter.New(limiter.Config{
		Max:        max,
		Expiration: window,
		KeyGenerator: func(c *fiber.Ctx) string {
			if id, ok := c.Locals(LocalsUserID).(uuid.UUID); ok && id != uuid.Nil {
				return "handoff-u:" + id.String()
			}
			return "handoff-ip:" + ClientNetwork(c)
		},
		LimitReached: func(c *fiber.Ctx) error {
			return response.Error(c, fiber.StatusTooManyRequests, "rate_limited", message)
		},
	})
}
