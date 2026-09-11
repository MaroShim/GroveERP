package observability

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// Logger is the global logger instance
var Logger zerolog.Logger

func init() {
	// Default configuration: JSON to stdout for maximum performance
	zerolog.TimeFieldFormat = zerolog.TimeFormatUnix

	var output io.Writer

	// Console Writer for Dev
	if os.Getenv("GO_ENV") != "production" {
		output = zerolog.ConsoleWriter{Out: os.Stdout, TimeFormat: time.RFC3339}
	} else {
		output = os.Stdout
	}

	// Loki Integration
	if lokiURL := os.Getenv("LOKI_URL"); lokiURL != "" {
		lw, err := NewLokiWriter(lokiURL)
		if err != nil {
			fmt.Printf("Failed to initialize Loki logger: %v\n", err)
		} else {
			output = zerolog.MultiLevelWriter(output, lw)
		}
	}

	Logger = zerolog.New(output).With().Timestamp().Logger()

	// Replace global log
	log.Logger = Logger
}

// Info logs an info message
func Info() *zerolog.Event {
	return Logger.Info()
}

// Error logs an error message
func Error() *zerolog.Event {
	return Logger.Error()
}

// Warn logs a warning message
func Warn() *zerolog.Event {
	return Logger.Warn()
}

// Debug logs a debug message
func Debug() *zerolog.Event {
	return Logger.Debug()
}

// Fatal logs a fatal message and exits
func Fatal() *zerolog.Event {
	return Logger.Fatal()
}

// WithContext returns a logger with context info (like TraceID)
func WithContext(ctx context.Context) zerolog.Logger {
	l := Logger.With()
	if traceID := GetTraceID(ctx); traceID != "" {
		l = l.Str("trace_id", traceID)
	}
	return l.Logger()
}

// Trace ID helpers (keeping from previous version)
func WithTraceID(ctx context.Context, traceID string) context.Context {
	return context.WithValue(ctx, "trace_id", traceID)
}

func GetTraceID(ctx context.Context) string {
	if val, ok := ctx.Value("trace_id").(string); ok {
		return val
	}
	return ""
}


