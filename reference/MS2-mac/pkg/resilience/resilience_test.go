package resilience_test

import (
	"errors"
	"testing"
	"time"

	"github.com/failsafe-go/failsafe-go"

	"ms2/pkg/resilience"
)

func TestCircuitBreaker(t *testing.T) {
	cfg := resilience.CircuitBreakerConfig{
		FailureThreshold: 2,
		SuccessThreshold: 1,
		Delay:            100 * time.Millisecond,
	}

	cb := resilience.NewCircuitBreaker[string]("test-breaker", cfg)
	executor := failsafe.With[string](cb)

	// 실행 실패 1회
	_, err := executor.Get(func() (string, error) {
		return "", errors.New("error 1")
	})
	if err == nil {
		t.Errorf("expected error, got nil")
	}

	// 실행 실패 2회 -> 서킷 오픈
	_, _ = executor.Get(func() (string, error) {
		return "", errors.New("error 2")
	})

	if !cb.IsOpen() {
		t.Errorf("expected circuit breaker to be open")
	}
}

func TestRetryPolicy(t *testing.T) {
	retry := resilience.NewRetryPolicy[string](3, 10*time.Millisecond)
	executor := failsafe.With[string](retry)

	attempts := 0
	result, err := executor.Get(func() (string, error) {
		attempts++
		if attempts < 3 {
			return "", errors.New("temporary error")
		}
		return "success", nil
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result != "success" || attempts != 3 {
		t.Errorf("expected 3 attempts and success result, got attempts=%d, result=%s", attempts, result)
	}
}
