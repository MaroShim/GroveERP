package main

import (
	"context"

	"github.com/rs/zerolog/log"

	"ms2/internal/billing"
	billingdb "ms2/internal/billing/db"
	"ms2/kitex_gen/billing/v1/billingservice"
	"ms2/pkg/cache"
	"ms2/pkg/config"
	"ms2/pkg/db"
	"ms2/pkg/eventbus"
	"ms2/pkg/logger"
	"ms2/pkg/transport"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}

	logger.Init(logger.Config{
		Level:       "debug",
		Pretty:      cfg.App.Env == "development",
		ServiceName: "ms2-billing-service",
	})

	log.Info().Msg("🚀 Starting Billing Service (Kitex Netpoll & shmipc/UDS IPC)...")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	dbConn, err := db.NewPostgres(ctx, cfg.DB)
	if err != nil {
		log.Warn().Err(err).Msg("Database connection failed")
	}

	cacheClient, _ := cache.NewCache(cfg.Cache)

	var eventBus eventbus.EventBus
	if cacheClient != nil {
		eventBus = eventbus.NewRedisEventBus(cacheClient.RawClient(), cfg.EventBus)
	}

	var queries *billingdb.Queries
	if dbConn != nil {
		queries = billingdb.New(dbConn.Pool)
	}

	billingSvc := billing.NewService(queries, eventBus)

	// Kitex RPC Server 기동 (shmipc/UDS 지원)
	serverOpt := transport.GetServerOption("billing-service", 9092)
	svr := billingservice.NewServer(billingSvc, serverOpt)

	log.Info().Msg("✨ Billing Kitex Netpoll/IPC server ready")

	if err := svr.Run(); err != nil {
		log.Error().Err(err).Msg("Billing server failed")
	}
}
