package main

import (
	"context"
	"net/http"
	"time"

	"github.com/rs/zerolog/log"

	gatewaydb "ms2/internal/gateway/db"
	"ms2/internal/gateway"
	"ms2/pkg/bootstrap"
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
		Msg("🚀 Starting MS2 Gateway (Microservice Mode)...")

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

	// Remote Connect-RPC Bridges
	httpClient := &http.Client{Timeout: 5 * time.Second}
	profileBridge := bridge.NewRemoteProfileBridge(httpClient, cfg.Services.ProfileURL)
	billingBridge := bridge.NewRemoteBillingBridge(httpClient, cfg.Services.BillingURL)

	gwServer := gateway.NewServer(cfg, authHandler, profileBridge, billingBridge)

	go func() {
		if err := gwServer.Start(); err != nil {
			log.Info().Err(err).Msg("Gateway stopped")
		}
	}()

	bootstrap.WaitShutdown(5*time.Second, func(shutdownCtx context.Context) {
		log.Info().Msg("Shutting down Gateway...")
		_ = gwServer.Shutdown()
		if cacheClient != nil {
			cacheClient.Close()
		}
		if dbConn != nil {
			dbConn.Close()
		}
	})
}
