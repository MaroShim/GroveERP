2026.01.19
AntiGravity를 이용하여 다른 폴더에 있는 MicroService에서 여러가지 시도를 했던 것을 바탕으로, 다시 MS2를 시작한다.

1단계(필수)
마이크로서비스를 위한 프레임워크를 만들려고 한다. go 언어를 이용하고, go fiber를 이용한다. 고성능을 추구한다. prefork 적용한다.
gateway는 성능을 위해 auth 서비스와 일체형으로 구현한다. 모든 마이크로서비스는 gateway를 통해서 연결된다.
다른 마이크로서비스들, profile, billing 등은 옵션에 따라 gateway와 일체형인 monolith와 microservice 두 가지 모드가 둘 다 가능하도록 한다. 
microservice의 경우에 bridge pattern을 통해 연결한다. 
mono.exe는 모든 서비스를 포함하고, gateway와 개별 서비스의 .exe는 마이크로서비스 용도로 분리된 형태
외부 통신은 성능을 위해 JSON과 MsgPack 프로토콜을 제공하고, gateway에서 마이크로서비스를 호출하는 것은 gRPC의 일종인 Connect를 이용한다.
JSON sonic 활용
Redis를 fork한 ValKey를 Cache 용도로 이용한다. Cache는 CSC 기능을 최대한 활용한다. Rueidis 활용한다. ValKey 클러스터 적용한다.
Redis Stream을 비동기 통신 용도로 이용한다. 비동기 통신에도 JSON과 MsgPack 프로토콜을 제공한다. protobuf 이용한다.
데이터베이스는 postgres를 이용하고, supabase를 이용할 수 있도록 하되, supabase의 전용 기능을 이용하지는 않는다. 
sqlc를 이용한다. pgBouncer 이용한다.
마이크로서비스들을 실행하도록 하기 위해 Hashicorp의 Consul, Nomad를 이용한다.
외부 API는 Traefik을 통해서 gateway에 연결된다.
Docker Compose를 이용하여, 여기서 언급한 infrastructure 서버들을 실행한 다음에 gateway 실행파일을 실행한다. 실행파일 이름은 ms2.exe로 한다.

2단계(선택)
각 서비스들은 graceful shutdown이 되어야 하며, 서비스들의 bootstrap 공통 코드를 별도로 정리한다.
서비스들의 연결이 끊어졌을 때 circuit break 기능, 한꺼번에 많은 요청이 오는 것을 방지하는 기능도 있어야 한다.
log를 저장하고, 분석을 위해 clickhouse까지 연결한다. trace와 observability를 위한 기능을 제공한다. prometheus.
nosql로 mongodb, message queue로 nats를 연결한다.
아이템 판매를 위한 store, 주식형 거래를 위한 exchange 서비스를 제공한다. 
billing을 비롯하여 마이크로서비스에 사용자의 실수로 단시간에 중복 처리가 되지 않도록 해야 한다.

여기까지 입력하고 실행했는데, 그 다음에 명시적으로 추가로 입력한 것들은...

docker compose를 위해 rancher desktop이 설치되어 있다.
CSC L1 캐시를 위해 Rueidis를 이용하도록 한다.
JSON 성능을 위해 Sonic JSON을 적용하도록 하자.
go fiber의 prefork를 적용한다!
valkey 클러스터 적용
connection pooling을 위해 postgres 앞에 pgbouncer를 붙인다!
postgres와 각종 서버의 성능 파라미터 튜닝. 실행을 통해.
롤링 업데이트를 위한 각 서버의 nomad 설정 변경
zerolog 이용 (zap 대신에)

pg 드라이버를 pgx로 교체
fiber에 옵션 적용
middleware/compress: Enable Gzip/Brotli compression for JSON responses.
middleware/limiter: Add rate limiting to prevent abuse.
gobreaker를 failsafe-go로 교체

redis streams를 이용하여 비동기 메시징을 제공하도록 해줘 event bus
외부 사용자 json의 경우에도 msgpack도 처리할 수 있도록 해줘 - msgpack은 protobuf (buf)로 변경할 수 있는 것은 변경. 에효 msgpack은 제외하자. sonic을 믿고.

Prometheus 
Jaeger, Clickhouse는 나중에 적용해도 될듯

==============================================================================
MicroService vs MS2 비교 분석

기존 MicroService(Legacy)와 현재 MS2(New)를 비교분석한 결과입니다.

1. 근본적인 아키텍처 차이
Legacy: Event-Driven Microservices
Redis Streams(또는 NATS)를 통한 비동기 메시징 중심.
서비스 간 결합도가 매우 낮으나, 운영 복잡도가 높음.
MS2: Hybrid Monolith (Gateway Pattern)
gRPC(Connect)를 통한 Direct Call 중심.
"단일 바이너리"로 컴파일 가능하여 개발/디버깅 속도가 압도적으로 빠름.

2. MS2에서 빠진 기능 (Missing Parts)
MS2가 더 효율적이지만, Legacy에서 의도적으로 제거되었거나 아직 구현되지 않은 부분들입니다.

A. 서비스 (Services)

email-worker (Missing) ⚠️ (완)
Legacy: 회원가입 시 이메일 발송 등을 백그라운드 Worker가 비동기로 처리.
MS2: 현재 비동기 작업 처리기가 없습니다. 이메일 발송 같은 긴 작업은 API 응답을 지연시킬 수 있습니다.
user-state-service (Missing) ~ 유저별 K/V storage로 만들려고…
Legacy: 사용자의 온라인/오프라인 상태 관리 추정.
MS2: 해당 기능 없음.
analytics-service (Refactored)
Legacy: 별도 서비스가 이벤트를 구독(Subscribe)해서 ClickHouse에 저장.
MS2: 각 서비스가 라이브러리 레벨(lib/observability)에서 직접 ClickHouse로 Async Batching 전송. (더 효율적 구조로 변경됨)

B. 인프라/라이브러리 (Infra/Libs)

Event Bus (Message Broker) ⚠️
Legacy: lib/events와 Redis Streams를 적극 사용.
MS2: 현재 gRPC 통신만 존재합니다. "이벤트 발행/구독" 패턴이 필요할 때(예: 결제 성공 -> 이메일 발송) 구현이 어렵습니다.
Distributed Lock:
Legacy: lib/lock 존재.
MS2: Billing 서비스 내부에 간단히 구현됨. 공통 라이브러리화 되지 않음.
3. 제언 (Recommendation)
MS2는 성능과 개발 생산성에 집중한 훌륭한 "Hybrid" 모델입니다. 다만, 시스템 완성도를 위해 다음 단계로 Event Bus (email-worker 부활) 도입을 고려하시길 추천합니다.


MS2 프로젝트를 분석해본 결과, **"Auth를 Gateway에 포함시킨 것"**은 성능과 구조적 단순함을 위한 매우 전략적인 선택이었습니다. 
(보통은 별도의 Auth Service로 분리하여 네트워크 홉을 하나 더 늘리기 쉽습니다.)
이와 동급으로 볼 수 있는, MS2 아키텍처의 다른 결정적인(Critical) 설계 판단들은 다음과 같습니다.
1. Hybrid Monolith 구조 (컴파일 타임 통합)
가장 큰 결정 중 하나입니다. services/gateway/server.go를 보면 profile, billing 같은 서비스 패키지를 직접 import하여 초기화(NewProfileService, NewBillingService)하고 있습니다.
일반적인 MSA: Gateway는 단순히 라우팅(Proxy)만 하고, 실제 로직은 별도 프로세스(컨테이너)로 띄워 네트워크로 통신합니다. (Gateway -> 네트워크 -> Profile Service)
MS2의 결정: 서비스 코드를 라이브러리처럼 Gateway 바이너리 내부에 포함(Embed) 시켰습니다.
임팩트: 내부 통신이 네트워크 호출(gRPC/REST)이 아닌 메모리 함수 호출로 바뀌어 지연 시간(Latency)이 0ms에 수렴합니다. "마이크로서비스의 유연성"을 유지하면서 "모놀리식의 성능"을 취하는 핵심 결정입니다.

2. DB 커넥션 공유 (Shared Connection Pool)
Gateway가 DB 커넥션을 맺고(bootstrap.InitPostgres), 이를 하위 서비스들에게 주입(Dependency Injection)해주고 있습니다.
일반적인 MSA: 각 서비스가 자신만의 DB 커넥션 풀을 관리합니다. (엄격한 격리)
MS2의 결정: 하나의 프로세스 안에서 실행될 때, DB 커넥션 풀을 공유합니다.
임팩트: 불필요한 커넥션 낭비를 막고 리소스를 효율적으로 씁니다. 하지만 서비스 간 DB 격리가 느슨해질 수 있다는 트레이드오프를 감수한 결정입니다.

3. Edge 레벨의 L1/L2 캐싱 전략 (Rueidis)
Gateway 미들웨어(AuthMiddleware)에서 캐시를 직접 조회하여 인증을 처리합니다.
일반적인 MSA: 각 서비스 내부나 별도의 데이터 저장소 계층에서 캐싱을 수행합니다.
MS2의 결정: 요청이 들어오는 최전선(Gateway)에서 L1(로컬 메모리) + L2(Redis) 캐싱을 수행합니다.
임팩트: "Remote Fetch" 자체를 없애버려 엄청난 성능 이득을 얻습니다. 특히 Auth처럼 모든 요청에 필요한 데이터가 Gateway 메모리에 있다는 것은 처리량(Throughput)에 지대한 영향을 줍니다.

4. 이벤트 버스(Event Bus)를 통한 비동기 결합
billing 서비스를 초기화할 때 bus (Redis Event Bus)를 주입하고 있습니다.
일반적인 MSA: 서비스 간 강결합된 HTTP/gRPC 동기 호출을 주로 사용하다가 나중에 메시지 큐를 도입합니다.
MS2의 결정: 처음부터 중요 비즈니스 로직(결제 등) 흐름에 이벤트 기반 비동기 통신을 고려하여 설계했습니다.
임팩트: 한 서비스가 죽어도 이벤트는 유실되지 않고 쌓여있게 되어 시스템 전체의 장애 전파를 막습니다.

요약
작성자님이 **"Auth를 Gateway에 넣었다"**고 하신 것은 단순히 코드를 어디에 두냐의 문제가 아니라, **"네트워크 홉(Hop)을 줄여 성능을 극대화하겠다"**는 의도가 담긴 결정입니다.
위의 4가지 결정들도 모두 **"논리적으로는 분리하되(MSA), 물리적으로는 가깝게(Monolith) 두어 성능을 잡는다"**는 일관된 철학(Hybrid Service)을 공유하고 있습니다.
