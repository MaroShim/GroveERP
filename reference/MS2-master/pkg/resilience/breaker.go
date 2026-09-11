package resilience

import (
	"context"
	"errors"
	"ms2/infrastructure/observability"

	"connectrpc.com/connect"
	"github.com/sony/gobreaker"
)

// NewCircuitBreakerInterceptor creates a Connect interceptor using sony/gobreaker.
func NewCircuitBreakerInterceptor(serviceName string) connect.UnaryInterceptorFunc {
	st := gobreaker.Settings{
		Name: serviceName,
		ReadyToTrip: func(counts gobreaker.Counts) bool {
			// Trip if >= 5 requests and failure ratio >= 60%
			failureRatio := float64(counts.TotalFailures) / float64(counts.Requests)
			return counts.Requests >= 5 && failureRatio >= 0.6
		},
		OnStateChange: func(name string, from gobreaker.State, to gobreaker.State) {
			observability.Warn().
				Str("service", name).
				Str("from", from.String()).
				Str("to", to.String()).
				Msg("Circuit Breaker State Changed")
		},
	}
	cb := gobreaker.NewCircuitBreaker(st)

	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			result, err := cb.Execute(func() (interface{}, error) {
				return next(ctx, req)
			})

			if err != nil {
				if errors.Is(err, gobreaker.ErrOpenState) {
					return nil, connect.NewError(connect.CodeUnavailable, errors.New("service unavailable (circuit open)"))
				}
				return nil, err
			}
			return result.(connect.AnyResponse), nil
		}
	}
}


