package main

import (
	"context"

	"github.com/rs/zerolog/log"

	"ms2/internal/billing"
	billingdb "ms2/internal/billing/db"
	"ms2/internal/gateway"
	gatewaydb "ms2/internal/gateway/db"
	"ms2/internal/profile"
	profiledb "ms2/internal/profile/db"
	"ms2/internal/worker"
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
		ServiceName: "ms2-byte-monolith",
	})

	log.Info().
		Str("mode", string(cfg.App.Mode)).
		Int("http_port", cfg.App.HTTPPort).
		Msg("🚀 Starting MS2-byte Monolith (Hertz Engine)...")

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
		authHandler = gateway.NewAuthHandler(nil, cacheClient, eventBus)
	}

	// 6. Bridge Setup (Local In-Memory Bridges for Monolith)
	profileBridge, _ := bridge.NewProfileBridge(cfg, profileService)
	billingBridge, _ := bridge.NewBillingBridge(cfg, billingService)

	// 7. Background Worker Start
	if eventBus != nil {
		w := worker.NewWorker(eventBus)
		if err := w.Start(ctx); err != nil {
			log.Error().Err(err).Msg("Failed to start worker")
		}
	}

	// 8. Hertz Gateway Server Init
	gwServer := gateway.NewServer(cfg, authHandler, profileBridge, billingBridge)

	log.Info().Int("port", cfg.App.HTTPPort).Msg("✨ MS2-byte Hertz Gateway ready for incoming requests")
	gwServer.Spin()
}
