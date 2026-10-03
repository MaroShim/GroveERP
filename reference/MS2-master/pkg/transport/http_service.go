package transport

import (
	"context"
	"ms2/infrastructure/observability"
	"net/http"
)

// HttpService implements lifestyle.Service for net/http servers (Connect RPC).
type HttpService struct {
	Name    string
	Port    string
	Handler http.Handler
}

func (s *HttpService) Start(ctx context.Context) error {
	addr := ":" + s.Port
	observability.Info().Str("name", s.Name).Str("addr", addr).Msg("Starting RPC Service")

	server := &http.Server{
		Addr:    addr,
		Handler: s.Handler,
	}

	go func() {
		<-ctx.Done()
		observability.Info().Str("name", s.Name).Msg("Context cancelled: shutting down RPC service...")
		server.Shutdown(context.Background())
	}()

	err := server.ListenAndServe()
	if err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}
