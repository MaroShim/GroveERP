# MS2-byte: Bytedance CloudWeGo (Hertz & Kitex) 전환 완료

`MS2-byte` 프로젝트에 **Bytedance의 엔터프라이즈급 오픈소스 프레임워크 CloudWeGo (Hertz & Kitex)**를 성공적으로 도입했습니다.

---

## 🌟 핵심 변동 사항

### 1. HTTP Gateway ➡️ Bytedance Hertz (`github.com/cloudwego/hertz`)
- **Netpoll 네트워크 엔진**: epoll / kqueue 기반의 Zero-Copy 이벤트 루프로 높은 동시성 처리
- **Sonic JSON 네이티브 통합**: C-Go / AVX2 / NEON 어셈블리 SIMD 가속 직렬화
- **Hertz 미들웨어**: `cors`, `recovery`, `AuthMiddleware` (Rueidis CSC L1/L2 캐시 기반 초고속 토큰 검증)

### 2. 마이크로서비스 RPC 레이어 ➡️ Bytedance Kitex (`github.com/cloudwego/kitex`)
- **Kitex Protobuf RPC**: Frugal / Protobuf 고속 바이너리 인코딩 및 Netpoll 네트워크 I/O
- **간결한 RPC 인터페이스**: 표준 Go 순수 함수 시그니처(`func(ctx, req) (res, err)`)로 래퍼 오버헤드 제거
- `ProfileService` 및 `BillingService`를 Kitex Server / Client로 완벽 전환

### 3. 하이브리드 Bridge Pattern 연동 (`pkg/bridge`)
- **Monolith 모드 (`bin/ms2`)**: Gateway 내부에서 Profile, Billing 서비스를 인메모리 함수로 직접 호출 (지연 시간 0ms)
- **Microservice 모드 (`bin/gateway`)**: `Kitex Client`를 통해 `bin/profile`, `bin/billing` 서버로 Netpoll RPC 네트워크 호출
- `APP_MODE=monolith` vs `microservice` 설정에 따라 투명하게 자동 전환

---

## 📁 MS2-byte 프로젝트 빌드 산출물 (`bin/`)

```
MS2-byte/bin/
├── ms2      (Hertz 기반 통합 Hybrid Monolith 바이너리)
├── gateway  (Hertz 기반 MSA Gateway 바이너리)
├── profile  (Kitex Netpoll Profile RPC 서버)
├── billing  (Kitex Netpoll Billing RPC 서버)
└── worker   (Redis Streams 비동기 컨슈머 워커)
```

---

## 🛠️ 실행 및 테스트 방법

```bash
# 1. 인프라 실행 (Docker Compose)
make run-infra

# 2. 전체 테스트 실행
make test

# 3. Hertz 통합 모놀리스 실행
make run-monolith
# 또는 ./bin/ms2

# 4. 전체 바이너리 일괄 빌드
make build-all
```
