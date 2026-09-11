.PHONY: help dev-up dev-down dev-status dev-logs dev-clean test tidy

COMPOSE_FILE := deploy/docker/docker-compose.yml

help: ## 사용 가능한 명령어 목록 출력
	@echo "Grove Platform Makefile"
	@echo "-----------------------"
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-16s\033[0m %s\n", $$1, $$2}'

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

tidy: ## Go 모듈 의존성 정리
	@go mod tidy

test: ## 단위 및 통합 테스트 실행
	@go test -v -race ./...
