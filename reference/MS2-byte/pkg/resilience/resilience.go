package resilience

import (
	"time"

	"github.com/failsafe-go/failsafe-go"
	"github.com/failsafe-go/failsafe-go/circuitbreaker"
	"github.com/failsafe-go/failsafe-go/retrypolicy"
	"github.com/failsafe-go/failsafe-go/timeout"
	"github.com/rs/zerolog/log"
)

// CircuitBreakerConfig 서킷 브레이커 설정
type CircuitBreakerConfig struct {
	FailureThreshold uint          `env:"CB_FAILURE_THRESHOLD" envDefault:"5"`
	SuccessThreshold uint          `env:"CB_SUCCESS_THRESHOLD" envDefault:"2"`
	Delay            time.Duration `env:"CB_DELAY" envDefault:"5s"`
}

// NewCircuitBreaker Failsafe Circuit Breaker 생성
func NewCircuitBreaker[R any](name string, cfg CircuitBreakerConfig) circuitbreaker.CircuitBreaker[R] {
	cb := circuitbreaker.NewBuilder[R]().
		WithFailureThreshold(cfg.FailureThreshold).
		WithSuccessThreshold(cfg.SuccessThreshold).
		WithDelay(cfg.Delay).
		OnStateChanged(func(event circuitbreaker.StateChangedEvent) {
			log.Warn().
				Str("breaker", name).
				Str("old_state", event.OldState.String()).
				Str("new_state", event.NewState.String()).
				Msg("Circuit breaker state changed")
		}).
		Build()

	return cb
}

// NewRetryPolicy 재시도 정책 생성 (지수 백오프)
func NewRetryPolicy[R any](maxRetries int, delay time.Duration) retrypolicy.RetryPolicy[R] {
	return retrypolicy.NewBuilder[R]().
		WithMaxRetries(maxRetries).
		WithBackoff(delay, delay*5).
		OnRetry(func(event failsafe.ExecutionEvent[R]) {
			log.Warn().
				Int("attempts", event.Attempts()).
				Err(event.LastError()).
				Msg("Retrying execution due to error")
		}).
		Build()
}

// NewTimeout 타임아웃 정책 생성
func NewTimeout[R any](duration time.Duration) timeout.Timeout[R] {
	return timeout.New[R](duration)
}
