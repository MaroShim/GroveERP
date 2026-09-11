package logger_test

import (
	"testing"

	"ms2/pkg/logger"
)

func TestLoggerInit(t *testing.T) {
	cfg := logger.Config{
		Level:       "debug",
		Pretty:      true,
		ServiceName: "test-service",
	}

	l := logger.Init(cfg)
	l.Info().Msg("Logger initialized successfully")

	globalLogger := logger.Get()
	globalLogger.Debug().Str("test_key", "test_val").Msg("Debug message from global logger")
}
