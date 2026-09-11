package main

import (
	"context"
	"time"

	"github.com/rs/zerolog/log"

	"ms2/internal/worker"
	"ms2/pkg/bootstrap"
	"ms2/pkg/cache"
	"ms2/pkg/config"
	"ms2/pkg/eventbus"
	"ms2/pkg/logger"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}

	logger.Init(logger.Config{
		Level:       "debug",
		Pretty:      cfg.App.Env == "development",
		ServiceName: "ms2-worker-service",
	})

	log.Info().Msg("🚀 Starting Async Worker Service...")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cacheClient, err := cache.NewCache(cfg.Cache)
	if err != nil {
		log.Fatal().Err(err).Msg("Cache/Redis connection required for worker")
	}

	eventBus := eventbus.NewRedisEventBus(cacheClient.RawClient(), cfg.EventBus)
	w := worker.NewWorker(eventBus)

	if err := w.Start(ctx); err != nil {
		log.Fatal().Err(err).Msg("Failed to start worker")
	}

	log.Info().Msg("✨ Worker is actively polling event streams...")

	bootstrap.WaitShutdown(5*time.Second, func(shutdownCtx context.Context) {
		log.Info().Msg("Shutting down Worker Service...")
		w.Stop()
		cacheClient.Close()
	})
}
