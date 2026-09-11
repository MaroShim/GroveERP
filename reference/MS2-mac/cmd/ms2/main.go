package main

import (
	"context"
	"time"

	"github.com/rs/zerolog/log"

	billingdb "ms2/internal/billing/db"
	gatewaydb "ms2/internal/gateway/db"
	profiledb "ms2/internal/profile/db"

	"ms2/internal/billing"
	"ms2/internal/gateway"
	"ms2/internal/profile"
	"ms2/internal/worker"
	"ms2/pkg/bootstrap"
	"ms2/pkg/bridge"
	"ms2/pkg/cache"
	"ms2/pkg/config"
	"ms2/pkg/db"
	"ms2/pkg/eventbus"
	"ms2/pkg/logger"
)

func main() {
	// 1. Config & Logger 초기화
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}

	logger.Init(logger.Config{
		Level:       "debug",
		Pretty:      cfg.App.Env == "development",
		ServiceName: "ms2-monolith",
	})

	log.Info().
		Str("mode", string(cfg.App.Mode)).
		Int("http_port", cfg.App.HTTPPort).
		Bool("prefork", cfg.App.Prefork).
		Msg("🚀 Starting MS2 Hybrid Monolith...")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 2. Database Connection Pool (Shared Pool)
	dbConn, err := db.NewPostgres(ctx, cfg.DB)
	if err != nil {
		log.Warn().Err(err).Msg("Database connection failed (running in offline/mock mode if needed)")
	}

	// 3. Cache Client (Rueidis CSC)
	cacheClient, err := cache.NewCache(cfg.Cache)
	if err != nil {
		log.Warn().Err(err).Msg("Cache connection failed (continuing without CSC)")
	}

	// 4. EventBus (Redis Streams)
	var eventBus eventbus.EventBus
	if cacheClient != nil {
		eventBus = eventbus.NewRedisEventBus(cacheClient.RawClient(), cfg.EventBus)
	}

	// 5. Initialize Services (In-Process Direct Handlers)
	var profileService *profile.Service
	var billingService *billing.Service
	var authHandler *gateway.AuthHandler

	if dbConn != nil {
		profileQueries := profiledb.New(dbConn.Pool)
		billingQueries := billingdb.New(dbConn.Pool)
		gatewayQueries := gatewaydb.New(dbConn.Pool)

		profileService = profile.NewService(profileQueries, cacheClient)
		billingService = billing.NewService(billingQueries, eventBus)
		authHandler = gateway.NewAuthHandler(gatewayQueries, cacheClient, eventBus)
	} else {
		// Mock queries for standalone testing
		authHandler = gateway.NewAuthHandler(nil, cacheClient, eventBus)
	}

	// 6. Bridge Setup (Local In-Memory Bridges for Monolith)
	profileBridge := bridge.NewProfileBridge(cfg, profileService, nil)
	billingBridge := bridge.NewBillingBridge(cfg, billingService, nil)

	// 7. Background Worker Start
	if eventBus != nil {
		w := worker.NewWorker(eventBus)
		if err := w.Start(ctx); err != nil {
			log.Error().Err(err).Msg("Failed to start worker")
		}
	}

	// 8. Gateway Server Init
	gwServer := gateway.NewServer(cfg, authHandler, profileBridge, billingBridge)

	go func() {
		if err := gwServer.Start(); err != nil {
			log.Info().Err(err).Msg("Gateway HTTP server stopped")
		}
	}()

	log.Info().Int("port", cfg.App.HTTPPort).Msg("✨ MS2 Gateway ready for incoming requests")

	// 9. Graceful Shutdown
	bootstrap.WaitShutdown(5*time.Second, func(shutdownCtx context.Context) {
		log.Info().Msg("Shutting down MS2 Monolith services...")
		_ = gwServer.Shutdown()
		if cacheClient != nil {
			cacheClient.Close()
		}
		if dbConn != nil {
			dbConn.Close()
		}
	})
}
