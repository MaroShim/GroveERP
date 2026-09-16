package logger

import (
	"context"
	"os"
	"strings"
	"sync"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"grove/internal/tracer"
)

var (
	globalLogger *zap.Logger
	globalSugared *zap.SugaredLogger
	once         sync.Once
)

type Config struct {
	Level       string // "debug", "info", "warn", "error"
	Environment string // "dev" or "prod"
}

func init() {
	Init(Config{
		Level:       "info",
		Environment: "dev",
	})
}

// Init initializes the global Zap structured logger.
func Init(cfg Config) *zap.Logger {
	once.Do(func() {
		level := zapcore.InfoLevel
		switch strings.ToLower(cfg.Level) {
		case "debug":
			level = zapcore.DebugLevel
		case "warn":
			level = zapcore.WarnLevel
		case "error":
			level = zapcore.ErrorLevel
		}

		var encoder zapcore.Encoder
		if strings.ToLower(cfg.Environment) == "prod" {
			encCfg := zap.NewProductionEncoderConfig()
			encCfg.TimeKey = "timestamp"
			encCfg.EncodeTime = zapcore.ISO8601TimeEncoder
			encoder = zapcore.NewJSONEncoder(encCfg)
		} else {
			encCfg := zap.NewDevelopmentEncoderConfig()
			encCfg.EncodeLevel = zapcore.CapitalColorLevelEncoder
			encCfg.EncodeTime = zapcore.TimeEncoderOfLayout("15:04:05.000")
			encoder = zapcore.NewConsoleEncoder(encCfg)
		}

		core := zapcore.NewCore(encoder, zapcore.AddSync(os.Stdout), level)
		globalLogger = zap.New(core, zap.AddCaller(), zap.AddCallerSkip(1))
		globalSugared = globalLogger.Sugar()
	})
	return globalLogger
}

// L returns the global Zap Logger instance.
func L() *zap.Logger {
	if globalLogger == nil {
		Init(Config{Level: "info", Environment: "dev"})
	}
	return globalLogger
}

// S returns the global SugaredLogger instance.
func S() *zap.SugaredLogger {
	if globalSugared == nil {
		Init(Config{Level: "info", Environment: "dev"})
	}
	return globalSugared
}

// WithContext returns a logger enriched with trace_id and request_id extracted from ctx.
func WithContext(ctx context.Context) *zap.Logger {
	log := L()
	if ctx == nil {
		return log
	}

	var fields []zap.Field
	if traceID := tracer.TraceIDFromContext(ctx); traceID != "" {
		fields = append(fields, zap.String("trace_id", traceID))
	}
	if spanID := tracer.SpanIDFromContext(ctx); spanID != "" {
		fields = append(fields, zap.String("span_id", spanID))
	}

	if len(fields) > 0 {
		return log.With(fields...)
	}
	return log
}

// Info logs a message at InfoLevel.
func Info(msg string, fields ...zap.Field) {
	L().Info(msg, fields...)
}

// Error logs a message at ErrorLevel.
func Error(msg string, fields ...zap.Field) {
	L().Error(msg, fields...)
}

// Warn logs a message at WarnLevel.
func Warn(msg string, fields ...zap.Field) {
	L().Warn(msg, fields...)
}

// Debug logs a message at DebugLevel.
func Debug(msg string, fields ...zap.Field) {
	L().Debug(msg, fields...)
}

// Sync flushes any buffered log entries.
func Sync() error {
	if globalLogger != nil {
		return globalLogger.Sync()
	}
	return nil
}
