package middleware

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
)

func TestGzipMiddleware(t *testing.T) {
	h := server.Default(server.WithHostPorts(":0"))
	h.Use(Gzip())

	// Endpoint returning large content (> 1KB)
	largeHTML := strings.Repeat("<tr><td>Product Item</td><td>10,000 KRW</td><td>In Stock</td></tr>\n", 50)
	h.GET("/large", func(_ context.Context, c *app.RequestContext) {
		c.Header("Content-Type", "text/html; charset=utf-8")
		c.String(http.StatusOK, largeHTML)
	})

	// Endpoint returning tiny content (< 1KB)
	smallHTML := "<span>Status: Active</span>"
	h.GET("/small", func(_ context.Context, c *app.RequestContext) {
		c.Header("Content-Type", "text/html; charset=utf-8")
		c.String(http.StatusOK, smallHTML)
	})

	// Endpoint returning image-like path (.jpg)
	h.GET("/assets/photo.jpg", func(_ context.Context, c *app.RequestContext) {
		c.Header("Content-Type", "image/jpeg")
		c.String(http.StatusOK, largeHTML) // large body but excluded extension
	})

	// Endpoint already compressed
	h.GET("/precompressed", func(_ context.Context, c *app.RequestContext) {
		c.Header("Content-Encoding", "br")
		c.String(http.StatusOK, largeHTML)
	})

	t.Run("compresses responses >= 1KB when client accepts gzip", func(t *testing.T) {
		w := ut.PerformRequest(h.Engine, http.MethodGet, "/large", nil,
			ut.Header{Key: "Accept-Encoding", Value: "gzip, deflate, br"})
		resp := w.Result()

		if resp.Header.Get("Content-Encoding") != "gzip" {
			t.Errorf("expected Content-Encoding: gzip, got %q", resp.Header.Get("Content-Encoding"))
		}
		if !strings.Contains(resp.Header.Get("Vary"), "Accept-Encoding") {
			t.Errorf("expected Vary: Accept-Encoding, got %q", resp.Header.Get("Vary"))
		}

		rawBody := resp.Body()
		if len(rawBody) >= len(largeHTML) {
			t.Errorf("compressed body (%d bytes) should be significantly smaller than original (%d bytes)", len(rawBody), len(largeHTML))
		}

		// Verify decompression matches original content exactly
		gr, err := gzip.NewReader(bytes.NewReader(rawBody))
		if err != nil {
			t.Fatalf("failed to create gzip reader: %v", err)
		}
		defer gr.Close()
		decompressed, err := io.ReadAll(gr)
		if err != nil {
			t.Fatalf("failed to read decompressed data: %v", err)
		}
		if string(decompressed) != largeHTML {
			t.Errorf("decompressed content does not match original HTML")
		}
	})

	t.Run("skips compression when client does not accept gzip", func(t *testing.T) {
		w := ut.PerformRequest(h.Engine, http.MethodGet, "/large", nil)
		resp := w.Result()

		if resp.Header.Get("Content-Encoding") != "" {
			t.Errorf("expected no Content-Encoding without Accept-Encoding, got %q", resp.Header.Get("Content-Encoding"))
		}
		if string(resp.Body()) != largeHTML {
			t.Errorf("body should remain uncompressed plain text")
		}
	})

	t.Run("skips compression when response size is below 1KB threshold", func(t *testing.T) {
		w := ut.PerformRequest(h.Engine, http.MethodGet, "/small", nil,
			ut.Header{Key: "Accept-Encoding", Value: "gzip"})
		resp := w.Result()

		if resp.Header.Get("Content-Encoding") != "" {
			t.Errorf("small response (< 1KB) should not be compressed, got %q", resp.Header.Get("Content-Encoding"))
		}
		if string(resp.Body()) != smallHTML {
			t.Errorf("expected plain small HTML, got %q", string(resp.Body()))
		}
	})

	t.Run("skips compression for excluded extensions like .jpg", func(t *testing.T) {
		w := ut.PerformRequest(h.Engine, http.MethodGet, "/assets/photo.jpg", nil,
			ut.Header{Key: "Accept-Encoding", Value: "gzip"})
		resp := w.Result()

		if resp.Header.Get("Content-Encoding") != "" {
			t.Errorf(".jpg should be excluded from compression, got %q", resp.Header.Get("Content-Encoding"))
		}
	})

	t.Run("skips compression if response already has Content-Encoding", func(t *testing.T) {
		w := ut.PerformRequest(h.Engine, http.MethodGet, "/precompressed", nil,
			ut.Header{Key: "Accept-Encoding", Value: "gzip"})
		resp := w.Result()

		if resp.Header.Get("Content-Encoding") != "br" {
			t.Errorf("pre-encoded response should retain original Content-Encoding 'br', got %q", resp.Header.Get("Content-Encoding"))
		}
	})
}
