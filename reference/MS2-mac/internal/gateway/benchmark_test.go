package gateway_test

import (
	"net/http/httptest"
	"testing"

	"ms2/internal/gateway"
	"ms2/pkg/bridge"
	"ms2/pkg/config"
)

func BenchmarkFiberGatewayHealth(b *testing.B) {
	cfg := &config.Config{
		App: config.AppConfig{
			Mode:     config.RunModeMonolith,
			HTTPPort: 8080,
		},
	}

	profileBridge := bridge.NewLocalProfileBridge(&mockProfileHandler{})
	billingBridge := bridge.NewLocalBillingBridge(&mockBillingHandler{})
	authHandler := gateway.NewAuthHandler(nil, nil, nil)
	server := gateway.NewServer(cfg, authHandler, profileBridge, billingBridge)

	req := httptest.NewRequest("GET", "/api/v1/health", nil)

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = server.Test(req, -1)
	}
}
