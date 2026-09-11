package lifestyle

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"ms2/infrastructure/observability"
)

// Service defines a component that can be started.
type Service interface {
	Start(ctx context.Context) error
}

// Run starts a set of services and waits for a termination signal.
func Run(ctx context.Context, services ...Service) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	errChan := make(chan error, len(services))
	for _, s := range services {
		if s == nil {
			errChan <- nil
			continue
		}
		go func(svc Service) {
			errChan <- svc.Start(ctx)
		}(s)
	}

	for i := 0; i < len(services); i++ {
		if err := <-errChan; err != nil {
			return err
		}
	}

	observability.Info().Msg("All services started. Waiting for termination signal...")
	<-ctx.Done()
	observability.Info().Msg("Shutdown signal received. Terminating...")

	return nil
}
