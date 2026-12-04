# GroveERP DB 계층 벤치마크 및 회귀 검증 가이드 (`doc/DB_BENCHMARK_GUIDE.ko.md`)

> - **작성일**: 2026-12-04
> - **대상 코드**: [`internal/db/tds_pgwire_bench_test.go`](../internal/db/tds_pgwire_bench_test.go), [`internal/db/realistic_bench_test.go`](../internal/db/realistic_bench_test.go), [`internal/db/atomic_regression_test.go`](../internal/db/atomic_regression_test.go)
> - **비교 대상**: Native PostgreSQL 16 (비관적 행 잠금, `READ COMMITTED`) vs LionSQL PGWire (포트 `5433`, WiredTiger 스냅샷 격리) vs LionSQL TDS (포트 `1433`, T-SQL Stored Procedure)

---

## 1. 목적 및 벤치마크 스위트 구성

GroveERP의 데이터 플레인(`internal/db`)은 두 가지 상이한 운영 시나리오를 분리해 검증합니다:

1. **고경합 핫스팟 스트레스 테스트 ([`tds_pgwire_bench_test.go`](../internal/db/tds_pgwire_bench_test.go))**:
   - **조건**: 50 concurrent workers, **100 SKUs**, 100% Write, 워크로드별 5초
   - **목적**: 인기 SKU 편중·배치 몰림 등 최악의 동시 경합 상황에서 충돌(`40001`/`1205`) 방어력, 백오프 재시도(`retryOnConflict`), 프로토콜별(PGWire CTE vs TDS SP) 한계 성능 검증
2. **현실적 ERP 운영 혼합 벤치마크 ([`realistic_bench_test.go`](../internal/db/realistic_bench_test.go))**:
   - **조건**: 50 concurrent workers, **5,000 SKUs**, **80% Read (`Inventories.Get`) : 20% Write (`ReserveWithTxReturning` / E2E 주문)**, 워크로드별 5초
   - **목적**: 실제 라이브 평시 트래픽과 유사한 품목 분산 및 읽기/쓰기 비율에서 Native PostgreSQL 16, LionSQL PGWire, LionSQL TDS의 체감 처리량과 지연 시간 비교
3. **라이브 원자성·다건·SP 회귀 테스트 ([`atomic_regression_test.go`](../internal/db/atomic_regression_test.go))**:
   - **목적**: PGWire `CreateOrderAtomic` Single-CTE 원자성/멱등성, 다건 품목 `CreateWithOutbox` CTE, TDS `sp_CreateOrderAtomic` 롤백 정합성 검증

---

## 2. 실행 방법 (환경변수 게이트)

모든 라이브 벤치마크와 회귀 테스트는 기본 `go test ./...` 실행 시 자동 Skip되며, 환경변수 플래그를 명시할 때만 실행됩니다.

| 테스트 함수 | 환경변수 | 비교 대상 / 설명 |
| :--- | :--- | :--- |
| `TestLivePGWireVsTDS` | `GROVE_LIVE_BENCH=1` | LionSQL PGWire(5433) vs TDS(1433) 단건 쓰기 비교 (`Reserve`, `Order+Outbox`, `AdjustBalance`) |
| `TestLiveE2E_PGWireVsTDS` | `GROVE_LIVE_E2E=1` | LionSQL E2E 비교 (`PGWire 4-Step UOW`, `TDS 4-Step UOW`, `PGWire Single-CTE`, `TDS Single-SP Atomic`) |
| `TestLive3WayCompare` | `GROVE_LIVE_3WAY=1` | 100 SKU 고경합 3자 비교 (Native PG 16 vs LionSQL PGWire vs LionSQL TDS) |
| `TestLiveRealisticERP3WayCompare` | `GROVE_LIVE_REALISTIC=1` | 5,000 SKU 80:20 현실적 ERP 3자 비교 (Native PG 16 vs LionSQL PGWire vs LionSQL TDS) |
| `TestLiveAtomicOrderAndUnnestRegression` | `GROVE_LIVE_REGRESSION=1` | PGWire Single-CTE, 다건 `CreateWithOutbox`, TDS SP 롤백 회귀 검증 |

### 실행 예시

```bash
# 1. 현실적 5,000-SKU 80:20 3자 비교 (임시 PG16 또는 기존 PG16 DSN 지정)
PG16_DSN="postgres://postgres@localhost:5434/grove_db?sslmode=disable" \
GROVE_LIVE_REALISTIC=1 \
go test -v -count=1 ./internal/db -run TestLiveRealisticERP3WayCompare

# 2. 100-SKU 고경합 3자 비교
PG16_DSN="postgres://postgres@localhost:5434/grove_db?sslmode=disable" \
GROVE_LIVE_3WAY=1 \
go test -v -count=1 ./internal/db -run TestLive3WayCompare

# 3. LionSQL PGWire vs TDS 단건 & E2E 비교
GROVE_LIVE_BENCH=1 GROVE_LIVE_E2E=1 \
go test -v -count=1 ./internal/db -run "TestLivePGWireVsTDS|TestLiveE2E_PGWireVsTDS"

# 4. 라이브 원자성/다건/SP 회귀 테스트
GROVE_LIVE_REGRESSION=1 \
go test -v -timeout 30s -count=1 ./internal/db -run TestLiveAtomicOrderAndUnnestRegression
```

기본 연결 문자열은 환경변수 `PG16_DSN`, `LIONSQL_DSN` (`postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable`), `LIONSQL_TDS_DSN` (`sqlserver://sa:1234567890@localhost:1433?database=grove_db&encrypt=disable`)로 재정의할 수 있습니다.

---

## 3. 실측 결과 기록 (2026-12-04 기준)

### 3.1 현실적 운영 혼합 벤치마크 (`TestLiveRealisticERP3WayCompare`: 5,000 SKUs, 80% Read : 20% Write, 50 workers)

| 워크로드 | 대상 | Ops | Errors | TPS | P50 | P95 | P99 | PG 16 대비 TPS |
| :--- | :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| **5K-80/20 Reserve** | Native PG 16 | 275,127 | 0 | **54,955.3** | 540µs | 2.25ms | 6.48ms | 100.0% |
| | LionSQL PGWire (5433) | 75,586 | 0 | **15,104.0** | 2.2ms | 9.62ms | 20.53ms | **27.5%** |
| | LionSQL TDS (1433) | 58,760 | 0 | **11,741.5** | 3.12ms | 11.45ms | 20.99ms | **21.4%** |
| **5K-80/20 E2E** | Native PG 16 (`4-Step`) | 85,077 | 0 | **17,003.9** | 960µs | 10.29ms | 28.76ms | 100.0% |
| | LionSQL PGWire (`4-Step`) | 25,438 | 0 | **5,031.5** | 4.01ms | 40.04ms | 67.9ms | **29.6%** |
| | LionSQL TDS (`Single-SP`) | 33,949 | 0 | **6,780.2** | 4.14ms | 20.7ms | 70.55ms | **39.9%** |

- **전 구간 `0 err`**: 5,000 SKU 분산 및 80:20 읽기/쓰기 혼합 조건에서는 Native PG 16, LionSQL PGWire, LionSQL TDS 모두 충돌 에러 0건으로 완주했습니다.

### 3.2 고경합 스트레스 벤치마크 (`TestLive3WayCompare` & 최신 LionSQL 튜닝 측정치: 100 SKUs, 100% Write, 50 workers)

| 워크로드 | 대상 | TPS | Errors | P50 | 비고 |
| :--- | :--- | ---: | ---: | ---: | :--- |
| **Reserve** | Native PG 16 (`TestLive3WayCompare`) | **43,634.1** | 0 | 680µs | 행 잠금 큐잉 |
| | LionSQL PGWire (5433) | **4,657.8** | 3 | 6.53ms | `pgRouter.retryOnConflict` 적용 후 (`TestLivePGWireVsTDS`) |
| | LionSQL TDS (1433) | **4,072.8** | 5 | 7.41ms | `retryOnTDSConflict` 적용 (`TestLivePGWireVsTDS`) |
| **Order+Outbox** | Native PG 16 (`TestLive3WayCompare`) | **26,012.9** | 0 | 810µs | - |
| | LionSQL PGWire (5433) | **4,960.3** | 0 | 6.32ms | `TestLivePGWireVsTDS` |
| | LionSQL TDS (1433) | **8,353.8** | 0 | 4.16ms | `sp_CreateOrderWithOutbox` (`TestLivePGWireVsTDS`) |
| **E2E 주문** | Native PG 16 (`4-Step UOW`, `TestLive3WayCompare`) | **4,966.1** | 0 | 5.94ms | - |
| | LionSQL TDS (`Single-SP Atomic`, `TestLiveE2E_PGWireVsTDS`) | **1,647.8** | 62 | 29.05ms | 3자 비교 시점 `2,530.6 TPS` (1 err) |
| | LionSQL PGWire (`4-Step UOW`, `TestLiveE2E_PGWireVsTDS`) | **1,296.5** | 165 | 29.03ms | - |
| | LionSQL PGWire (`Single-CTE`, `TestLiveE2E_PGWireVsTDS`) | **294.6** | 179 | 114.09ms | 8-CTE AST 플래닝 오버헤드 |

---

## 4. 엔지니어링 인사이트 및 주의사항

1. **스냅샷 격리(WiredTiger)에서는 고경합 `UPDATE` 선행이 유리**:
   - [`sp_CreateOrderAtomic`](../internal/db/migrations/lionsql_sp/001_core_procedures.sql)에서 `UPDATE inventories`를 트랜잭션 끝으로 미루면 스냅샷 age가 길어져 `1205` 충돌이 증가하므로(`0 err` -> `70 err`), 고경합 `UPDATE`를 트랜잭션 맨 앞에 배치해 충돌 윈도우를 최소화합니다.
2. **LionSQL PGWire에서는 거대 8-CTE 대신 경량 CTE 또는 TDS SP 사용**:
   - LionSQL PGWire는 1~3개 테이블 수준의 Writable CTE(`ReserveWithTxReturning`, `CreateWithOutbox`)는 빠르지만, 8개 테이블을 엮은 `Single-CTE`는 AST 플래닝 비용으로 `294.6 TPS`(P50 `114.09ms`)에 그쳤습니다.
   - 다건 품목 `CreateWithOutbox` 역시 LionSQL PGWire가 다중 인자 `UNNEST($8::text[], ...)`를 지원하지 않으므로([`buildMultiItemOutboxCTE`](../internal/db/repo_postgres.go)) 표준 다중 행 `VALUES (...)` CTE를 사용합니다.
3. **공통 충돌 재시도 규칙**:
   - [`retryOnConflict`](../internal/db/uow.go)가 `40001`/`40P01`/`1205`에 대한 지수 백오프(`250µs -> 500µs -> 1ms -> 2ms`)를 단일 구현으로 제공하며, 외부 트랜잭션 내부에서는 `attempts = 1`로 두어 바깥 UOW가 전체 트랜잭션을 재시도하도록 분리합니다.
