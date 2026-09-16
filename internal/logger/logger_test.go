package logger

import (
	"context"
	"testing"

	"go.uber.org/zap"
)

func TestLoggerInitAndMethods(t *testing.T) {
	log := L()
	if log == nil {
		t.Fatal("expected non-nil logger")
	}

	Info("test info message", zap.String("module", "test"))
	Warn("test warn message", zap.Int("code", 404))
	Debug("test debug message")
	Error("test error message", zap.String("reason", "test failure"))

	ctxLog := WithContext(context.Background())
	if ctxLog == nil {
		t.Fatal("expected non-nil context logger")
	}
	ctxLog.Info("context enriched log message")
}
