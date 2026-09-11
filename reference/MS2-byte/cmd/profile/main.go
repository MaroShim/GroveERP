package main

import (
	"context"

	"github.com/rs/zerolog/log"

	"ms2/internal/profile"
	profiledb "ms2/internal/profile/db"
	"ms2/kitex_gen/profile/v1/profileservice"
	"ms2/pkg/cache"
	"ms2/pkg/config"
	"ms2/pkg/db"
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
		ServiceName: "ms2-profile-service",
	})

	log.Info().Msg("🚀 Starting Profile Service (Kitex Netpoll & shmipc/UDS IPC)...")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	dbConn, err := db.NewPostgres(ctx, cfg.DB)
	if err != nil {
		log.Warn().Err(err).Msg("Database connection failed")
	}

	cacheClient, _ := cache.NewCache(cfg.Cache)

	var queries *profiledb.Queries
	if dbConn != nil {
		queries = profiledb.New(dbConn.Pool)
	}

	profileSvc := profile.NewService(queries, cacheClient)

	// Kitex RPC Server 기동 (shmipc/UDS 지원)
	serverOpt := transport.GetServerOption("profile-service", 9091)
	svr := profileservice.NewServer(profileSvc, serverOpt)

	log.Info().Msg("✨ Profile Kitex Netpoll/IPC server ready")

	if err := svr.Run(); err != nil {
		log.Error().Err(err).Msg("Profile server failed")
	}
}
