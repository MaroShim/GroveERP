package transport

import (
	"github.com/gofiber/fiber/v2"
)

// ProtocolMiddleware handles Content-Type and Accept headers for JSON.
func ProtocolMiddleware() fiber.Handler {
	return func(c *fiber.Ctx) error {
		// Default to JSON
		c.Locals("protocol", JSON)
		return c.Next()
	}
}

// ParseBody parses the request body based on the Content-Type header.
func ParseBody(c *fiber.Ctx, out interface{}) error {
	return c.BodyParser(out)
}

// SendResponse is a helper to send response based on detected protocol.
func SendResponse(c *fiber.Ctx, status int, data interface{}) error {
	// Fiber uses sonic as configured in NewGatewayServer
	return c.Status(status).JSON(data)
}


