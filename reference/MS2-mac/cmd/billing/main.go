package main

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/rs/zerolog/log"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	"ms2/gen/billing/v1/billingv1connect"
	"ms2/internal/billing"
	billingdb "ms2/internal/billing/db"
	"ms2/pkg/bootstrap"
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
		ServiceName: "ms2-billing-service",
	})

	log.Info().Msg("🚀 Starting Billing Service (Connect-RPC)...")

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

	// Connect-RPC Handler 등록
	mux := http.NewServeMux()
	path, handler := billingv1connect.NewBillingServiceHandler(billingSvc)
	mux.Handle(path, handler)

	port := 9092
	server := &http.Server{
		Addr:    fmt.Sprintf(":%d", port),
		Handler: h2c.NewHandler(mux, &http2.Server{}),
	}

	go func() {
		log.Info().Int("port", port).Msg("✨ Billing Connect-RPC server listening")
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error().Err(err).Msg("Billing server failed")
		}
	}()

	bootstrap.WaitShutdown(5*time.Second, func(shutdownCtx context.Context) {
		log.Info().Msg("Shutting down Billing Service...")
		_ = server.Shutdown(shutdownCtx)
		if cacheClient != nil {
			cacheClient.Close()
		}
		if dbConn != nil {
			dbConn.Close()
		}
	})
}
