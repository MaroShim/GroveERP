package main

import (
	"context"

	"github.com/rs/zerolog/log"

	"ms2/internal/gateway"
	gatewaydb "ms2/internal/gateway/db"
	"ms2/pkg/bridge"
	"ms2/pkg/cache"
	"ms2/pkg/config"
	"ms2/pkg/db"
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
		ServiceName: "ms2-gateway",
	})

	log.Info().
		Int("port", cfg.App.HTTPPort).
		Str("profile_url", cfg.Services.ProfileURL).
		Str("billing_url", cfg.Services.BillingURL).
		Msg("🚀 Starting MS2 Gateway (Hertz + Kitex Remote)...")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// DB (Auth 전용 또는 공유)
	dbConn, _ := db.NewPostgres(ctx, cfg.DB)
	var authHandler *gateway.AuthHandler

	// Cache (L1/L2 CSC for Auth Token & Edge caching)
	cacheClient, _ := cache.NewCache(cfg.Cache)

	var eventBus eventbus.EventBus
	if cacheClient != nil {
		eventBus = eventbus.NewRedisEventBus(cacheClient.RawClient(), cfg.EventBus)
	}

	if dbConn != nil {
		gatewayQueries := gatewaydb.New(dbConn.Pool)
		authHandler = gateway.NewAuthHandler(gatewayQueries, cacheClient, eventBus)
	} else {
		authHandler = gateway.NewAuthHandler(nil, cacheClient, eventBus)
	}

	// Remote Kitex RPC Bridges
	profileBridge, err := bridge.NewRemoteProfileBridge(cfg.Services.ProfileURL)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to initialize Profile Kitex client")
	}

	billingBridge, err := bridge.NewRemoteBillingBridge(cfg.Services.BillingURL)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to initialize Billing Kitex client")
	}

	gwServer := gateway.NewServer(cfg, authHandler, profileBridge, billingBridge)

	log.Info().Int("port", cfg.App.HTTPPort).Msg("✨ Hertz Gateway listening for traffic")
	gwServer.Spin()
}
