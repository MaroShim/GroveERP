# Dual-Agent Cross-Audit Protocol (Antigravity & Claude 2중 감사 가이드)

> - **최초 작성일**: 2026-11-10
> - **적용 대상**: GroveERP 전체 서비스 및 인프라 파이프라인
> - **핵심 원칙**: 비대칭 역할 분담, 이전 전수조사 기준 증분 감사(Targeted Incremental Diff), 회계 및 고성능 불변식 수호

---

## 1. 개요 및 도입 목적

GroveERP는 복식부기 원장, 분산 Saga 보상, NATS 스트리밍, 고처리량(3,000+ TPS) DB 파이프라인이 유기적으로 결합된 엔터프라이즈 시스템입니다.
단일 AI 에이전트의 시각에만 의존할 경우 발생할 수 있는 회계 대차평형 오류, 동시성 교착상태(Deadlock), 아키텍처 규칙 위반을 원천 차단하기 위해 LionSQL 및 KittyEngine에서 검증된 **Antigravity(Gemini) + Claude 2중 감사 체계**를 표준 운영 절차로 확립합니다.

---

## 2. 에이전트별 비대칭 역할 분담 (Asymmetric Roles)

| 구분 | **Antigravity (Gemini)** | **Claude** |
| :--- | :--- | :--- |
| **주 역할** | **구현 주도, 툴체인/테스트 실행, 벤치마크 및 리팩토링** | **심층 아키텍처 감사, 정합성 검증, 엣지 케이스 공격 (Red Teaming)** |
| **주요 업무** | 1. Protobuf IDL 스텁 생성 및 sqlc 쿼리 파이프라인 연동<br>2. 도메인 모듈 비즈니스 로직 및 REST/htmx 핸들러 구현<br>3. 밀폐형 E2E 하네스 실행 (`./bin/grove test --hermetic`)<br>4. 3단계 무결성 파이프라인 (`go build`, `go test -race`) 통과<br>5. 대규모 파일 리팩토링 및 벤치마크 측정 | 1. 복식부기 대차평형(`Debit == Credit`) 및 WORM 불변식 감사<br>2. 주문 취소, 환불 등 Saga 보상 트랜잭션 멱등성 검증<br>3. 동시성 락 순서(Lock Hierarchy) 및 고루틴/컨텍스트 누수 검토<br>4. `[INVARIANT:HighThroughputBaseline]` 베이스라인 위반 탐지<br>5. 크로스 도메인 직접 참조 및 아키텍처 경계선 침범 감사 |

---

## 3. 감사 범위: 이전 전수조사 기준 증분(Incremental) 추출법

매 릴리즈마다 전체 레포지토리를 전수조사하지 않고, **이전 전수조사가 완료된 기준 커밋(또는 태그/릴리즈) 이후 변경된 파일들**을 대상으로 선별적 감사를 진행합니다.

### 3.1 변경 파일 목록 추출 명령어
```bash
# 이전 전수조사 기준 커밋(또는 태그)으로부터 HEAD까지 변경된 Go 및 스키마 파일 추출
git diff <LAST_AUDIT_COMMIT>..HEAD --name-only -- "*.go" "*.sql" "*.proto"
```

### 3.2 심층 Diff 요약 추출
```bash
# 리뷰용 상세 변경점 생성 (공백 제외)
git diff <LAST_AUDIT_COMMIT>..HEAD -w -- services/ internal/ gateway/
```

---

## 4. ERP 특화 5대 핵심 감사 체크리스트

Claude 감사 세션 진행 시 반드시 아래 5가지 관점에서 변경된 코드를 점검합니다:

### 1) 복식부기 회계 원장 무결성 (Accounting Law)
- [ ] 신규 분개 기표 시 차변 총액과 대변 총액이 정확히 일치하는가 (`sum(dr) == sum(cr)`)?
- [ ] 금액 계산 및 세금 로컬라이제이션 처리 시 반올림/소수점 절사 누수가 없는가?
- [ ] 원장 수정/삭제를 시도하는 코드가 없는가 (`00004_immutable_ledger.sql` WORM 트리거 준수)?

### 2) 고성능 베이스라인 준수 (`[INVARIANT:HighThroughputBaseline]`)
- [ ] 다중 테이블 쓰기가 단일 왕복 CTE(`1-Roundtrip Atomic CTE`)로 통합되어 있는가?
- [ ] 캐시 갱신 시 `Cache.Delete`로 캐시 미스 폭풍을 유발하지 않고, `UPDATE ... RETURNING *` 기반 Write-Through(`Cache.Set`)를 수행하는가?
- [ ] 쓰기 전 불필요한 선행 `SELECT`를 배제하고 RDBMS `UNIQUE` 충돌을 이용한 낙관적 멱등성을 지키고 있는가?

### 3) Saga 분산 트랜잭션 보상 및 멱등성 안전망
- [ ] 주문 실패/취소 시 재고 복원(`RestoreStock`)과 회계 역분개(`CreateReversal`)가 멱등하게 동작하는가?
- [ ] NATS 메시지 중복 수신 시 다른 주문의 재고 선점 수량을 탈취(Theft)하지 않는가?
- [ ] 3단계 DLQ 격리 및 AutoReplayer 재처리 시나리오가 고려되어 있는가?

### 4) 자급자족 모듈 경계 분리 (`[INVARIANT:SingleGoModMonorepo]`)
- [ ] `services/` 하위 모듈 간에 패키지 직접 `import`가 발생하지 않았는가 (`boundary_test.go` 준수)?
- [ ] 교차 도메인 간 물리적 외래키(Foreign Key)가 DDL에 새로 추가되지 않았는가?
- [ ] 서비스 간 통신이 `internal/bridge` 인터페이스를 통해서만 이루어지는가?

### 5) 런타임 자원 위생 및 동시성 안전성
- [ ] 고루틴 생성 시 부모 `context.Context`와 바인딩되고 종료(`sync.WaitGroup`)가 보장되는가?
- [ ] 채널 전송 시 `select/default` 비차단 처리가 적용되어 컨슈머 지연으로 인한 블로킹이 없는가?
- [ ] 모든 파일, DB 행, 네트워크 연결에 `defer Close()`가 누락 없이 적용되어 있는가?

---

## 5. 실행 워크플로우 (Step-by-Step)

```
[Step 1: 구현 및 1차 검증 (Antigravity)]
  - 기능 개발 / 리팩토링 진행
  - ./bin/grove test --hermetic (0.5ms 패스트패스 100% 통과)
  - go test -v -race ./... (데이터 레이스 0건 검증)
       │
       ▼
[Step 2: 증분 변경점 추출]
  - git diff <LAST_AUDIT_COMMIT>..HEAD 파일 및 diff 준비
       │
       ▼
[Step 3: 2중 크로스 감사 (Claude)]
  - 5대 체크리스트 기반 정합성/아키텍처 감사 실행
  - 잠재 결함, 엣지 케이스, 불변식 위반 피드백 도출
       │
       ▼
[Step 4: 보완 및 최종 커밋 (Antigravity)]
  - 지적 사항 수정 및 테스트 재검증
  - 기준 감사 커밋 태그 갱신 및 최종 통합 커밋
```
