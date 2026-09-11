.PHONY: all build build-all clean run-infra stop-infra run-monolith test proto

# Default: Run all tests and build monolith
all: proto test build

# Generate Proto & Connect-RPC
proto:
	@echo "==> Generating Protobuf & Connect-RPC code..."
	@export PATH=$$PATH:$$HOME/go/bin && buf generate

# Build Monolith Binary (ms2)
build:
	@echo "==> Building MS2 Hybrid Monolith binary..."
	@go build -o bin/ms2 cmd/ms2/main.go

# Build All Standalone Microservice Binaries
build-all: build
	@echo "==> Building all standalone microservice binaries..."
	@go build -o bin/gateway cmd/gateway/main.go
	@go build -o bin/profile cmd/profile/main.go
	@go build -o bin/billing cmd/billing/main.go
	@go build -o bin/worker cmd/worker/main.go

# Run Infrastructure (PostgreSQL, PgBouncer, Valkey, Consul, Traefik)
run-infra:
	@echo "==> Starting infrastructure via Docker Compose..."
	@docker compose -f deployments/docker/docker-compose.yml up -d

# Stop Infrastructure
stop-infra:
	@echo "==> Stopping infrastructure..."
	@docker compose -f deployments/docker/docker-compose.yml down

# Run Hybrid Monolith
run-monolith: build
	@echo "==> Running MS2 Hybrid Monolith..."
	@./bin/ms2

# Run Tests
test:
	@echo "==> Running all unit & integration tests..."
	@go test -v ./pkg/... ./internal/...

clean:
	@rm -rf bin/
