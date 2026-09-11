package gateway_test

import (
	"testing"

	"github.com/cloudwego/hertz/pkg/common/ut"

	"ms2/internal/gateway"
	"ms2/pkg/bridge"
	"ms2/pkg/config"
)

func BenchmarkHertzGatewayHealth(b *testing.B) {
	cfg := &config.Config{
		App: config.AppConfig{
			Mode:     config.RunModeMonolith,
			HTTPPort: 8080,
		},
	}

	profileBridge := bridge.NewLocalProfileBridge(&mockProfileService{})
	billingBridge := bridge.NewLocalBillingBridge(&mockBillingService{})
	authHandler := gateway.NewAuthHandler(nil, nil, nil)
	server := gateway.NewServer(cfg, authHandler, profileBridge, billingBridge)

	engine := server.Hertz().Engine

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = ut.PerformRequest(engine, "GET", "/api/v1/health", nil)
	}
}
