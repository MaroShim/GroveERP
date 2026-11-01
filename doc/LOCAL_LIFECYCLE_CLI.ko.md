# 로컬 데몬 라이프사이클 CLI 운영 가이드 (`LOCAL_LIFECYCLE_CLI.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **적용 대상**: `cmd/grove/` (`start`, `stop`, `restart`, `status`)
> - **엔지니어링 원칙**: Radical KISS, Execve Safety(Rule 3), Atomic State(Rule 1), Clean Teardown(Rule 4)
> - **운영 경계**: **로컬 개발(Local Dev) 및 평가/데모 전용** (프로덕션 배포는 HashiCorp Nomad 오케스트레이션 유지)

---

## 1. 개요 및 스코프 정의

GroveERP는 단일 바이너리(`bin/grove`)로 모놀리스 및 마이크로서비스 런타임을 모두 지원합니다.  
로컬 개발 환경과 시연(Demo) 시 터미널을 점유하지 않고 백그라운드에서 편리하게 서버를 제어할 수 있도록 **4가지 경량 라이프사이클 명령어(`start`, `stop`, `restart`, `status`)**를 제공합니다.

> [!IMPORTANT]
> **프로덕션 환경 배포 경계 (Nomad First)**  
> 본 명령어는 로컬 머신에서의 신속한 개발과 시연을 위한 편의 기능입니다. 실제 운영(Production) 환경에서는 본 CLI 대신 **HashiCorp Nomad 잡 스케줄러(`grove deploy`)와 Consul 서비스 디스커버리**를 통해 무중단 롤링 배포 및 프로세스 감시를 수행하십시오.

---

## 2. 명령어 사용법 (Usage)

### 2.1 서버 백그라운드 시작 (`grove start`)

기본 모놀리스 모드로 Grove 서버를 백그라운드 데몬으로 기동합니다.

```bash
# 기본 모놀리스 실행 (포트 :8080)
grove start

# 출력 예시:
# [Grove] Started (pid 14523)
#   log: /Users/username/.cache/grove/grove.log
#   dashboard: http://localhost:8080/dashboard
```

`grove run`과 동일한 모든 플래그를 그대로 전달할 수 있습니다:

```bash
# 커스텀 포트 및 특정 드라이버 지정
grove start --port=9090 --driver=postgres

# 마이크로서비스 모드로 백그라운드 기동
grove start --mode=microservice --service=inventory --port=8882
```

- **중복 기동 방지**: 이미 Grove 데몬이 실행 중인 경우 에러 메시지와 함께 **Exit Code 2**를 반환합니다.
- **헬스체크 대기**: 백그라운드 프로세스가 `/livez` HTTP 200 OK를 반환할 때까지 최대 10초간 폴링 대기한 후 성공을 보고합니다.

---

### 2.2 서버 상태 점검 (`grove status`)

현재 백그라운드에서 구동 중인 데몬의 프로세스 ID, 가동 시간, HTTP 헬스 상태 및 로그 파일 경로를 확인합니다.

```bash
grove status

# 출력 예시 (정상 실행 중):
# [Grove] Running
#   pid:     14523
#   uptime:  2m14s
#   health:  healthy (/livez 200)
#   args:    --port=8080
#   log:     /Users/username/.cache/grove/grove.log

# 출력 예시 (미실행 시):
# [Grove] Not running
```

- **스크립트 친화적 종료 코드**:
  - 정상 구동 중: `0`
  - 프로세스 미실행: `3` (systemctl 표준 규칙과 호환)

---

### 2.3 서버 안전 종료 (`grove stop`)

구동 중인 데몬에 `SIGTERM` 시그널을 전달하여 안전하게 트랜잭션을 마무리하고 종료합니다.

```bash
grove stop

# 출력 예시:
# [Grove] Stopped (pid 14523)
```

- **10초 Graceful Teardown**: Invariant 10에 정의된 10초 유예 시간 동안 진행 중인 HTTP 연결 및 트랜잭션의 커밋을 기다립니다.
- **SIGKILL 에스컬레이션**: 10초 이내에 프로세스가 종료되지 않으면 Rule 4에 따라 즉각 `SIGKILL`을 발행하여 좀비 프로세스를 차단합니다.

---

### 2.4 서버 재시작 (`grove restart`)

데몬을 정상 종료한 후 다시 기동합니다.

```bash
# 기존 실행 인자를 그대로 계승하여 재시작
grove restart

# 인자를 변경하여 재시작할 수도 있습니다
grove restart --port=8081
```

---

## 3. 내부 아키텍처 및 무결성 원칙

1. **Execve 프로세스 분리 (Rule 3)**:
   - 취약한 쉘 인터프리터(`sh -c`)를 거치지 않고, `os.Executable()`을 통해 현재 Go 바이너리를 인자 배열로 직접 호출합니다.
   - POSIX `Setsid`를 적용하여 독립 세션을 구성하므로 터미널 창을 닫아도 프로세스가 종료되지 않습니다.
2. **XDG Base Directory 표준 (Rule 39)**:
   - `$XDG_CACHE_HOME/grove/` (기본값: `~/.cache/grove/`)에 격리 보관됩니다.
   - `grove.pid`: 현재 활성 데몬의 PID, 포트, 인자, 구동 시각이 기록된 상태 파일 (아토믹 임시 파일 생성 후 Rename 교체).
   - `grove.log`: 표준 출력 및 표준 에러가 실시간 누적되는 롤링 로그 파일.
3. **Stale PID 자동 자가 치유**:
   - 운영체제 비정상 재부팅 등으로 인해 실제 프로세스는 죽었으나 `grove.pid` 파일만 남아있거나, OS가 동일한 PID를 다른 프로세스에 재할당했을 경우, 프로세스 명칭(`ps -p <pid> -o command=`)을 교차 검증하여 안전하게 Stale 상태 파일을 자동 청소합니다.
4. **플랫폼 호환성 (Rule 35)**:
   - macOS 및 Linux 환경에서 100% 동일한 세션 분리 및 시그널링을 지원하며, Windows 환경에서는 빌드 태그를 통해 명시적인 가이드 메시지와 함께 안전하게 차단됩니다.
