.PHONY: help dev-up dev-down dev-status dev-logs dev-clean test test-hermetic verify tidy build migrate-pg migrate-mariadb sqlc-gen idl-gen run-monolith run-microservice

COMPOSE_FILE := deploy/docker/docker-compose.yml

help: ## 사용 가능한 명령어 목록 출력
	@echo "Grove Platform Makefile"
	@echo "-----------------------"
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-16s\033[0m %s\n", $$1, $$2}'

build: ## Grove 통합 CLI 바이너리 빌드
	@echo "Building Grove CLI..."
	@mkdir -p bin
	@go build -buildvcs=false -o bin/grove ./cmd/grove

dev-up: ## 7대 로컬 인프라 (PG, MariaDB, Valkey, NATS, Consul, Traefik, PocketBase) 구동
	@echo "Starting Grove local infrastructure..."
	docker compose -f $(COMPOSE_FILE) up -d
	@echo "Infrastructure started. Run 'make dev-status' to check health."

dev-down: ## 로컬 인프라 안전 정지
	@echo "Stopping Grove local infrastructure..."
	docker compose -f $(COMPOSE_FILE) down

dev-status: ## 로컬 인프라 컨테이너 상태 및 헬스체크 확인
	@docker compose -f $(COMPOSE_FILE) ps

dev-logs: ## 로컬 인프라 로그 실시간 모니터링
	@docker compose -f $(COMPOSE_FILE) logs -f

dev-clean: ## 로컬 인프라 및 영속 볼륨 완전 삭제 (초기화)
	@echo "Removing Grove containers and persistent volumes..."
	docker compose -f $(COMPOSE_FILE) down -v

migrate-pg: build ## PostgreSQL 마이그레이션 실행
	@./bin/grove db migrate --driver=postgres

migrate-mariadb: build ## MariaDB 마이그레이션 실행
	@./bin/grove db migrate --driver=mariadb

sqlc-gen: ## sqlc 쿼리 및 모델 코드 자동 생성
	@./bin/sqlc generate

idl-gen: build ## Protobuf SSOT로부터 Kitex RPC 및 gRPC 스텁 일괄 생성
	@./bin/grove idl gen

run-monolith: build ## 통합 모놀리스 바이너리 실행 (하이브리드 브릿지 0ms)
	@./bin/grove run --mode=monolith

run-microservice: build ## 분산 마이크로서비스 개별 실행 (사용법: make run-microservice SVC=product)
	@./bin/grove run --mode=microservice --service=$(or $(SVC),gateway)

tidy: ## Go 모듈 의존성 정리
	@go mod tidy

test: ## 단위 및 통합 테스트 실행
	@go test -v -race ./...

test-hermetic: build ## 외부 Docker 인프라 없는 초고속 인메모리 E2E 회귀 테스트 실행
	@./bin/grove test --hermetic

verify: build test-hermetic test ## 빌드 + Hermetic E2E + 전체 레이스 테스트 일괄 검증
	@echo "[verify] All Stage verification gates passed."
