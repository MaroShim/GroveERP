package transport

import (
	"context"
	"errors"
	"ms2/infrastructure/observability"
	"time"

	"connectrpc.com/connect"
)

// NewErrorInterceptor handles domain errors and converts them to Connect errors.
func NewErrorInterceptor() connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			resp, err := next(ctx, req)
			if err != nil {
				var connectErr *connect.Error
				if errors.As(err, &connectErr) {
					return nil, err
				}
				observability.Error().Err(err).Msg("RPC Error caught by interceptor")
				return nil, connect.NewError(connect.CodeInternal, err)
			}
			return resp, nil
		}
	}
}

// NewLoggingInterceptor logs RPC requests.
func NewLoggingInterceptor() connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			start := time.Now()
			resp, err := next(ctx, req)
			duration := time.Since(start)

			logger := observability.Info().
				Str("procedure", req.Spec().Procedure).
				Str("protocol", req.Peer().Protocol).
				Dur("duration", duration)

			if err != nil {
				logger.Err(err).Msg("RPC Failed")
			} else {
				logger.Msg("RPC Success")
			}
			return resp, err
		}
	}
}

// StandardServerOptions returns default server options.
func StandardServerOptions() []connect.HandlerOption {
	return []connect.HandlerOption{
		connect.WithCodec(ProtobufEncoder{}),
		connect.WithCodec(JSONEncoder{}),
		connect.WithInterceptors(
			NewLoggingInterceptor(),
			NewErrorInterceptor(),
		),
	}
}


