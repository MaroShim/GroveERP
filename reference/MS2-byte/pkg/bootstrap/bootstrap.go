package bootstrap

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/rs/zerolog/log"
)

// WaitShutdown OS 시그널(SIGINT, SIGTERM) 수신 시까지 대기하고 Graceful Shutdown 콜백을 실행
func WaitShutdown(timeout time.Duration, cleanupFuncs ...func(ctx context.Context)) {
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM, syscall.SIGINT)

	sig := <-sigChan
	log.Info().Str("signal", sig.String()).Msg("Shutdown signal received, starting graceful shutdown...")

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	doneChan := make(chan struct{})
	go func() {
		for _, cleanup := range cleanupFuncs {
			if cleanup != nil {
				cleanup(ctx)
			}
		}
		close(doneChan)
	}()

	select {
	case <-doneChan:
		log.Info().Msg("Graceful shutdown completed successfully")
	case <-ctx.Done():
		log.Warn().Msg("Shutdown timed out, forcing exit")
	}
}
