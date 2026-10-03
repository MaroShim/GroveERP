package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
)

func TestGatewayMultiplexing(t *testing.T) {
	// Setup a minimal Fiber app
	app := fiber.New()
	app.Get("/rest", func(c *fiber.Ctx) error {
		return c.SendString("fiber-rest")
	})

	// Setup a minimal Connect mux (mocked)
	connectMux := http.NewServeMux()
	connectMux.HandleFunc("/ms2.test/Call", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/connect+proto")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("connect-response"))
	})

	fiberHandler := adaptor.FiberApp(app)

	// Multiplexer logic from Start()
	rootHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ct := r.Header.Get("Content-Type")
		if r.ProtoMajor == 2 && (ct == "application/grpc" ||
			strings.HasPrefix(ct, "application/grpc") ||
			strings.HasPrefix(ct, "application/connect")) {
			connectMux.ServeHTTP(w, r)
			return
		}
		fiberHandler.ServeHTTP(w, r)
	})

	h2cHandler := h2c.NewHandler(rootHandler, &http2.Server{})

	t.Run("REST Request", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/rest", nil)
		rec := httptest.NewRecorder()
		h2cHandler.ServeHTTP(rec, req)

		if rec.Body.String() != "fiber-rest" {
			t.Errorf("expected fiber-rest, got %s", rec.Body.String())
		}
	})

	t.Run("Connect Request", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/ms2.test/Call", nil)
		req.ProtoMajor = 2
		req.Header.Set("Content-Type", "application/connect+proto")
		rec := httptest.NewRecorder()
		h2cHandler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("expected 200, got %d", rec.Code)
		}
		if rec.Body.String() != "connect-response" {
			t.Errorf("expected connect-response, got %s", rec.Body.String())
		}
	})
}



