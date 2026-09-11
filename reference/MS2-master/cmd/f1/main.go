package main

import (
	"context"
	"ms2/infrastructure/observability"
	"ms2/internal/gateway"
	"ms2/internal/lib/bootstrap"
	"ms2/internal/lib/bridge"
	"ms2/pkg/lifestyle"
	"ms2/pkg/transport"
	"os"

	"github.com/spf13/cobra"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
)

var (
	baseCfg *bootstrap.Config
	gCfg    bootstrap.GlobalConfig
	rootCmd *cobra.Command
)

func main() {
	baseCfg = bootstrap.NewConfig()
	gCfg = baseCfg.Load()

	rootCmd = &cobra.Command{
		Use:   "f1",
		Short: "Project F1: Single Box Microservice Framework",
	}

	f := rootCmd.PersistentFlags()
	f.StringVarP(&gCfg.Port, "port", "p", gCfg.Port, "Port")
	f.StringVar(&gCfg.DBUrl, "db", gCfg.DBUrl, "DB URL")
	f.StringVar(&gCfg.ValkeyAddr, "valkey", gCfg.ValkeyAddr, "Valkey")
	f.StringVar(&gCfg.AuthSecret, "secret", gCfg.AuthSecret, "Secret")
	f.StringVar(&gCfg.OtelAddr, "otel", gCfg.OtelAddr, "OTEL")
	f.BoolVar(&gCfg.EnableEmail, "email-worker", gCfg.EnableEmail, "Email worker")

	rootCmd.AddCommand(&cobra.Command{
		Use:   "mono",
		Short: "Run all services integrated",
		Run: func(cmd *cobra.Command, args []string) {
			runServe(bridge.AllServices)
		},
	})

	rootCmd.AddCommand(&cobra.Command{
		Use:   "micro [services...]",
		Short: "Run selected services",
		Run: func(cmd *cobra.Command, args []string) {
			if len(args) == 0 {
				cmd.Help()
				return
			}
			runServe(args)
		},
	})

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func runServe(args []string) {
	observability.InitTracer("Project F1", gCfg.OtelAddr)

	b := bridge.New(baseCfg)
	defer b.Close()

	selected := make(map[string]bool)
	for _, a := range args {
		selected[a] = true
	}

	if selected[bridge.SvcAuth] && !selected[bridge.SvcGateway] {
		observability.Error().Msg("Strategic Decision Violation: Auth service cannot be run as a standalone process. It must be co-located with Gateway.")
		os.Exit(1)
	}

	b.Init(selected)

	var services []lifestyle.Service
	if selected[bridge.SvcGateway] {
		// Gateway needs the cache for CSC invalidation
		services = append(services, gateway.NewServer(baseCfg, b.GetCache(), b.Services()))
	} else {
		services = append(services, &transport.HttpService{
			Name:    "Micro-RPC",
			Port:    gCfg.Port,
			Handler: h2c.NewHandler(b.GetHandlers(), &http2.Server{}),
		})
	}

	if b.Services().Email != nil && selected[bridge.SvcEmail] {
		services = append(services, b.Services().Email)
	}

	if err := lifestyle.Run(context.Background(), services...); err != nil {
		observability.Error().Err(err).Msg("Application execution failed")
		os.Exit(1)
	}
}
