package middleware

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/compress"
)

// DefaultMinCompressLength is 1024 bytes (1KB). Responses smaller than 1KB
// are not compressed to avoid compression overhead on tiny payloads (e.g. htmx partial swaps).
const DefaultMinCompressLength = 1024

// CompressConfig configures HTTP response compression.
type CompressConfig struct {
	// MinLength is the minimum response body size in bytes to trigger gzip compression. Default is 1024 (1KB).
	MinLength int
	// CompressionLevel is the gzip compression level (1-9, or DefaultCompression).
	CompressionLevel int
	// ExcludedExtensions are file extensions to skip from compression (e.g. images, archives).
	ExcludedExtensions map[string]bool
	// ExcludedPaths are exact request paths to skip.
	ExcludedPaths map[string]bool
}

// DefaultExcludedExtensions are file extensions that are already compressed or binary formats.
var DefaultExcludedExtensions = map[string]bool{
	".png":   true,
	".jpg":   true,
	".jpeg":  true,
	".gif":   true,
	".webp":  true,
	".svgz":  true,
	".ico":   true,
	".woff":  true,
	".woff2": true,
	".zip":   true,
	".gz":    true,
	".tar":   true,
	".mp4":   true,
	".mp3":   true,
	".pdf":   true,
}

// Gzip returns a middleware that compresses responses with gzip when the client supports it
// and the response size is at least DefaultMinCompressLength (1KB).
func Gzip() app.HandlerFunc {
	return GzipWithConfig(CompressConfig{
		MinLength:          DefaultMinCompressLength,
		CompressionLevel:   compress.CompressDefaultCompression,
		ExcludedExtensions: DefaultExcludedExtensions,
	})
}

// GzipWithConfig returns a compression middleware with custom settings.
func GzipWithConfig(cfg CompressConfig) app.HandlerFunc {
	if cfg.MinLength <= 0 {
		cfg.MinLength = DefaultMinCompressLength
	}
	if cfg.CompressionLevel <= 0 || cfg.CompressionLevel > 9 {
		cfg.CompressionLevel = compress.CompressDefaultCompression
	}
	if cfg.ExcludedExtensions == nil {
		cfg.ExcludedExtensions = DefaultExcludedExtensions
	}

	return func(ctx context.Context, c *app.RequestContext) {
		c.Next(ctx)

		// 1. Check if client accepts gzip
		acceptEncoding := c.Request.Header.Get("Accept-Encoding")
		if !strings.Contains(acceptEncoding, "gzip") && strings.TrimSpace(acceptEncoding) != "*" {
			return
		}

		// 2. Skip WebSocket upgrades or Server-Sent Events (SSE)
		if strings.Contains(c.Request.Header.Get("Connection"), "Upgrade") ||
			strings.Contains(c.Response.Header.Get("Content-Type"), "text/event-stream") {
			return
		}

		// 3. Skip if already compressed
		if c.Response.Header.Get("Content-Encoding") != "" {
			return
		}

		// 4. Skip excluded file extensions (e.g. .jpg, .png)
		path := string(c.Request.URI().Path())
		ext := strings.ToLower(filepath.Ext(path))
		if cfg.ExcludedExtensions[ext] {
			return
		}
		if cfg.ExcludedPaths != nil && cfg.ExcludedPaths[path] {
			return
		}

		// 5. Check response size against minimum threshold (default 1KB)
		body := c.Response.Body()
		if len(body) < cfg.MinLength {
			return
		}

		// 6. Compress with gzip and set response headers
		c.Response.Header.Set("Content-Encoding", "gzip")
		c.Response.Header.Add("Vary", "Accept-Encoding")

		compressed := compress.AppendGzipBytesLevel(nil, body, cfg.CompressionLevel)
		c.Response.SetBody(compressed)
		c.Response.Header.SetContentLength(len(compressed))
	}
}
