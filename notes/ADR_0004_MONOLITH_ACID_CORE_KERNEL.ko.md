# GroveERP 아키텍처 대전환 디스커션: 분산 마이크로서비스의 환상에서 단일 RDBMS ACID 코어 커널로의 회귀

> - **문서 ID**: `ADR-0004` (Architecture Decision Record)
> - **최초 작성일**: 2026-11-10
> - **상태**: 승인됨 (Approved) / 구현 착수 예정
> - **결정자**: 프로젝트 리드 & 핵심 엔지니어링 팀
> - **핵심 원칙**: Radical KISS, Deletion-First, RDBMS ACID Primacy, Single-Source-of-Truth

---

## 1. 배경 및 문제 제기 (Context & Problem Statement)

### 1.1 초기 설계의 이상과 현실의 괴리
GroveERP는 프로젝트 초기 **"Develop as a Monolith, Deploy as Microservices (Hybrid Bridge Pattern)"**라는 슬로건 아래 출발했습니다. 각 도메인 모듈(`order`, `inventory`, `billing`, `procurement`, `payroll`)이 언제든 독립된 컨테이너와 독립된 데이터베이스로 쪼개져 배포될 수 있도록:
- 교차 도메인 물리적 외래키(Cross-Domain Foreign Key)를 전면 제거하고 (`00005_decouple_cross_domain_fks.sql`),
- 도메인 간 데이터 동기화를 **Transactional Outbox 패턴**, **NATS JetStream**, **3단계 DLQ(Dead Letter Queue)**, **Saga 분산 보상 트랜잭션**, **Valkey 분산 락**을 통해 해결하도록 설계했습니다.

### 1.2 전 코드베이스 적대적 감사(Adversarial Audit)가 드러낸 민낯
그러나 시스템 전수 조사를 위한 `Dual AI (Antigravity × Claude) Adversarial Genesis Audit` (Scope A ~ Scope F)을 진행하면서, 분산 아키텍처가 초래한 **치명적 결함(P1)들의 80% 이상이 바로 이 '분산 트랜잭션' 구조에서 필연적으로 발생**하고 있음이 드러났습니다:

1. **`CancelOrder` 스플릿브레인 (Scope D, P1)**:
   - 주문 테이블의 상태 변경(`orders.status = 'CANCELLED'`)과 Outbox 취소 이벤트 삽입(`outboxRepo.Create`)이 서로 다른 DB 호출로 쪼개져 있어, Outbox 삽입 실패 시 주문은 취소되었으나 재고 복원과 회계 역분개가 영구히 증발함.
2. **`ApprovePayrollRun` 비원자적 전표 기표 (Scope B, P1)**:
   - 급여 대장 상태 승인과 회계 분개장 전표(`journal_entries`) 발행이 별개의 DB 호출로 분리되어, 직후 타임아웃 발생 시 장부만 올라가고 대장은 DRAFT로 남아 재승인 시 수억 원의 급여 전표가 이중 기표됨.
3. **`ReceiveGoods` 3-Way Matching 분산 파괴 (Scope F, P1)**:
   - 실물 입고 검수 시 `재고 증가(inventory)` ➔ `외상매입금 전표 기표(billing)` ➔ `입고증 생성(procurement)`이 3개의 원격 네트워크 호출로 쪼개져 있어, 3단계 실패 시 앞 단계 롤백이 불가능하여 회계와 실물 재고가 영구 불일치함.
4. **`RestoreStock` 멱등성 누락에 따른 무한 재고 증식 (Scope E, P1)**:
   - 비동기 NATS 큐의 At-least-once 재전송 특성으로 인해, 취소 이벤트가 재전송될 때마다 유령 재고가 끝없이 늘어남.

---

## 2. 근본적 성찰: "ERP에서 분산 결과적 일관성(Eventual Consistency)은 왜 죄악인가?"

### 2.1 SNS/이커머스와 ERP의 결정적 차이
- **트위터/인스타그램/쇼핑몰 주문 접수**:
  - 초당 수만 건의 트래픽을 감당해야 하며, "좋아요" 수가 1초 뒤에 반영되거나 피드가 약간 늦게 떠도(결과적 일관성) 비즈니스가 망하지 않습니다.
- **기업용 ERP (Enterprise Resource Planning)**:
  - **단 1원의 회계 오차도 세무조사와 감사 부적격을 초래**하며, 실물 창고 재고와 시스템 재고의 1개 차이가 공장 라인을 멈춥니다.
  - ERP의 핵심은 대규모 트래픽이 아니라 **"단 1마이크로초의 스플릿브레인도 허용하지 않는 절대적 정합성(Strict Consistency)"**입니다.

### 2.2 가짜 비동기의 대가 (Over-Engineering Tax)
실제 운영 환경의 99%는 **단일 PostgreSQL(또는 LionSQL, MariaDB) 고성능 인스턴스**에 붙어 실행됩니다.
그럼에도 불구하고 우리는:
- 물리적으로 같은 DB에 있으면서도 RDBMS의 가장 위대한 무기인 **`BEGIN ... COMMIT` (ACID 원자성)**을 스스로 금지하고,
- 이를 맞추기 위해 `Outbox 폴러`, `NATS 컨슈머`, `DLQ 격리`, `AutoReplayer`, `Saga 보상`, `Valkey 분산 락`이라는 수천 줄의 방어 코드를 짜며 막대한 엔지니어링 비용을 낭비하고 있었습니다.

---

## 3. 대안 탐색 및 논의 과정 (Discussion of Alternatives)

| 검토 옵션 | 아키텍처 개요 | 장점 | 치명적 단점 | 최종 판정 |
| :--- | :--- | :--- | :--- | :---: |
| **Option 1: 현행 마이크로서비스 유지 + Outbox 가드레일 전면 보강** | 모든 상태 변경에 `UpdateStatusWithOutbox` 단일 트랜잭션 적용, 멱등 테이블 전면 배치 | 마이크로서비스 독립 배포 환상 유지 | 복잡도 최고조, 분산 장애 가능성 상존, 성능 저하 | **기각 (Rejected)** |
| **Option 2: 2-Phase Commit (XA) 분산 트랜잭션 코디네이터 도입** | 분산 DB 간 XA 트랜잭션 매니저 도입 | 분산 환경에서도 원자성 보장 | RDBMS 커넥션 락 병목, 클러스터 장애 시 전체 마비 | **영구 제외 (Spec-Out)** |
| **Option 3: 단일 RDBMS ACID 코어 커널 (Modular Monolith)** | 코어 6대 도메인을 단일 RDBMS 트랜잭션으로 통합, NATS는 순수 알림용으로 격하 | **스플릿브레인 원천 소멸, 속도 0ms, 코드 수천 줄 삭제** | 독립 DB 물리 분리가 어려움 (ERP에선 불필요) | **만장일치 채택 (Adopted)** |

---

## 4. 최종 아키텍처 결정 (The Decision)

우리는 마이크로서비스의 환상을 버리고, **"단일 RDBMS ACID 커널 중심의 모듈러 모놀리스(Modular Monolith)"**로 전면 전환하기로 결정한다.

### 4.1 핵심 결정 사항 (Decisions)

1. **ERP 코어 커널(Core Kernel) 단일 트랜잭션 통합**:
   - `Order`(주문), `Inventory`(재고), `Billing`(회계), `Procurement`(조달), `Payroll`(급여), `Customer`(여신) 등 6대 핵심 도메인을 **단일 RDBMS 트랜잭션 경계(`*sql.Tx` / `pgx.Tx`)**로 묶는다.
   - 판매 확정/취소, 조달 3-Way 매칭, 급여 승인 등 수불/기표 행위는 **단 1개의 `BEGIN ... COMMIT`**으로 원자적으로 확정한다.
2. **도메인 모듈 경계(Code Boundary)는 유지 (Unit of Work 패턴)**:
   - 스파게티 코드를 방지하기 위해 각 도메인 패키지는 독립성을 유지하되, 상위 유스케이스가 주입하는 **공통 트랜잭션 핸들(`tx`)을 받아 실행하는 `Tx-Aware Interface`** 표준을 따른다.
3. **내부 동기화용 Transactional Outbox 및 DLQ 폐기 (Radical KISS)**:
   - 주문 취소, 재고 차감, 회계 전표 기표를 큐로 주고받던 내부 Outbox 이벤트 발행 로직을 전면 제거한다.
   - 트랜잭션이 실패하면 DB가 스스로 `ROLLBACK`하므로 분산 보상(Saga) 및 DLQ가 불필요하다.
4. **NATS JetStream의 올바른 재배치**:
   - NATS는 비즈니스 정합성을 맞추는 짐을 내려놓고, **"htmx 실시간 화면 갱신 푸시", "웹소켓 알림", "외부 웹훅/알림 메일"** 등 순수 부가 브로드캐스팅 용도로만 가볍게 사용한다.
5. **독립 위성 서비스(Satellite Services) 분리 인정**:
   - 1원 단위의 회계/재고 장부와 무관한 `HRM`(인사/근태)과 `Auth`(사용자 인증/PocketBase)는 독립 서비스 및 별도 스토리지로 느슨하게 연동한다.

---

## 5. 기대 효과 및 시스템 변화

```
[Before: 분산 Outbox/Saga]
주문 취소 ➔ orders UPDATE ➔ Outbox INSERT ➔ (네트워크) ➔ NATS ➔ (네트워크) ➔ 워커 수신 
  ➔ Valkey 락 획득 ➔ inventories UPDATE ➔ (네트워크) ➔ Billing 워커 수신 ➔ journal_entries INSERT
  * 중간 어디서든 끊기면 회계 불일치 & DLQ 격리 & 수동 개입 필요 (처리 시간: 50~200ms)

[After: 단일 RDBMS ACID 코어 커널]
주문 취소 ➔ BEGIN ➔ orders CANCEL ➔ inventories RESTORE ➔ journal_entries REVERSAL ➔ COMMIT
  * 셋 중 하나라도 실패하면 100% 자동 롤백. 스플릿브레인 발생 확률 0%. (처리 시간: 1~2ms)
```

1. **치명적 결함(P1) 10여 개 아키텍처 수준 자연 소멸**:
   - 복잡한 분산 방어 패치 없이, 단일 트랜잭션으로 묶는 것만으로 모든 정합성 버그가 영구 해결됨.
2. **수천 라인의 인프라 부채 코드 삭제**:
   - Outbox 폴러, DLQ 3단계 파이프라인, AutoReplayer, 분산 락 핸들러 등 수많은 코드베이스를 덜어내어 유지보수성 극대화.
3. **압도적인 성능 및 지연 시간 단축**:
   - 큐와 네트워크를 오가던 지연이 사라지고, 프로세스 내 0ms 메모리 포인터 디스패치와 1회의 RDBMS 왕복으로 모든 비즈니스 트랜잭션 완결.

---

## 6. 구현 로드맵 및 단계별 계획 (Implementation Roadmap)

1. **Phase 1: 트랜잭션 인프라 구축 (`internal/db`)**
   - 단일 커넥션 풀 기반의 표준 `UnitOfWork` 및 `WithTransaction` 헬퍼 정립.
2. **Phase 2: 코어 트랜잭션 파이프라인 전환**
   - `Order` 취소: `CancelOrderTx` (주문취소 + 재고복원 + 역분개) 단일 트랜잭션화.
   - `Procurement` 입고: `ReceiveGoodsTx` (입고증 + 재고증가 + 매입전표) 단일 트랜잭션화.
   - `Payroll` 승인: `ApprovePayrollTx` (대장승인 + 급여전표) 단일 트랜잭션화.
3. **Phase 3: 불필요한 분산 레이어 청소 (Radical KISS)**
   - 내부 도메인 동기화용 Outbox 디스패처 및 Saga 보상 컨슈머 코드 제거.
   - NATS JetStream을 순수 외부/UI 알림 브로드캐스터로 단순화.
4. **Phase 4: Hermetic E2E 테스트 및 벤치마크 검증**
   - `grove test --hermetic` (< 1ms) 전체 회귀 테스트 통과 및 고처리량 TPS 실측.
