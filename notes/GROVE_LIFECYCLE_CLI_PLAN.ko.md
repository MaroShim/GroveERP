# 로컬 데몬 라이프사이클 CLI 설계 계획서 (`GROVE_LIFECYCLE_CLI_PLAN.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **위치**: `notes/GROVE_LIFECYCLE_CLI_PLAN.ko.md`
> - **상태**: 구현 완료 및 검증 통과 (Implemented & Verified)
> - **대상 명령어**: `grove start`, `grove stop`, `grove restart`, `grove status`
> - **적용 범위**: **로컬 개발(Local Dev) 및 온보딩/데모 편의 전용** (운영 클러스터는 Nomad 오케스트레이션 유지)
> - **엔지니어링 원칙**: Execve 안전성(Rule 3), 아토믹 파일 쓰기(Rule 1), 클린 프로세스 종료(Rule 4), XDG 표준(Rule 39)

---

## 1. 추진 배경 및 목적

1. **개발자 및 데모 온보딩 경험 혁신**:
   - 기존 `grove run`은 포그라운드 프로세스로 동작하여 터미널 세션을 점유하거나 별도 백그라운드 관리 스크립트가 필요했습니다.
   - LionSQL의 간결한 CLI 경험과 마찬가지로, 로컬 환경에서 단 한 줄로 데몬을 띄우고(`grove start`), 상태를 점검하고(`grove status`), 종료 및 재시작(`grove stop`, `grove restart`)할 수 있는 표준 라이프사이클 명령을 제공합니다.
2. **명확한 책임 경계 (Scope Invariant)**:
   - 본 CLI 명령어는 **오직 로컬 개발자 머신 및 데모 실행 편의를 위한 경량 라이프사이클 관리자**입니다.
   - 실제 프로덕션 분산 환경(Nomad, Consul, Traefik)의 롤링 배포 및 프로세스 관리는 기존 표준인 Nomad 잡 디스패치(`grove deploy`)가 담당합니다.

---

## 2. 세부 설계 및 핵심 불변식

### 2.1 프로세스 분리 및 보안 (Rules 3, 4, 39)
- **Shell Injection 방지 (Rule 3)**:
  - 쉘 스트링(`sh -c`)을 거치지 않고, `os.Executable()`을 통해 현재 바이너리를 인자 벡터(`exec.Command(exe, "run", ...args)`)로 직접 실행합니다.
  - POSIX 세션 분리(`Setsid: true`)를 적용하여 터미널 종료 후에도 백그라운드에서 데몬이 안정적으로 유지됩니다.
- **XDG 디렉토리 표준 준수 (Rule 39)**:
  - 상태 파일(`grove.pid`) 및 로그 파일(`grove.log`)은 `$XDG_CACHE_HOME/grove/` (기본값: `~/.cache/grove/`)에 저장됩니다.
- **아토믹 상태 저장 (Rule 1)**:
  - PID, 포트, 구동 인자, 시작 시각을 JSON으로 직렬화한 뒤 임시 파일 생성 후 `os.Rename`으로 아토믹하게 교체합니다.

### 2.2 4대 명령어 규격

| 명령어 | 동작 원리 및 종료 코드 |
|---|---|
| `grove start` | 중복 실행 검사 후 백그라운드 프로세스 기동. `/livez` 헬스체크 성공 시까지 최대 10초 대기 후 대시보드 URL 출력. 이미 실행 중이면 Exit Code 2. |
| `grove stop` | 프로세스에 `SIGTERM` 전송 후 최대 10초 Graceful 대기(Invariant 10). 타임아웃 초과 시 `SIGKILL` 에스컬레이션(Rule 4). 상태 파일 정리. |
| `grove restart` | 기존 실행 인자를 기억하여 `stop` ➔ `start` 순차 실행. 새로운 플래그 입력 시 인자 갱신. |
| `grove status` | PID 생존 여부, 가동 시간(Uptime), `/livez` HTTP 헬스 상태, 로그 파일 경로 출력. 비실행 시 Exit Code 3. |

### 2.3 프로세스 식별 및 Stale PID 방어
- 단순 PID 존재 여부만 체크하지 않고, `ps -p <pid> -o command=`를 검사하여 다른 프로세스가 해당 PID를 재사용(PID Recycle)했을 경우 Stale PID 파일로 판정하고 자동 청소합니다.

---

## 3. 검증 결과

- `cmd/grove/lifecycle_test.go`: 플래그 파싱, 헬스 포트 판별, 아토믹 직렬화/역직렬화, Stale PID 자동 복구, 프로세스 활성 검증 100% PASS.
- `grove test --hermetic` 및 전체 패키지 Race 검증 통과.
