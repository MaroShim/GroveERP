# MS2 System Architecture Diagram

This diagram visualizes the hybrid paradigm of the MS2 platform.

```mermaid
graph TD
    User(["fa:fa-user User/Client"])
    
    subgraph Infrastructure [Ingress & Mesh]
        User --> Traefik["fa:fa-door-open Traefik Ingress"]
        Traefik --> Nomad["fa:fa-cubes Nomad Orchestrator"]
    end

    subgraph MS2Node [MS2 Hybrid Node]
        direction TB
        Nomad --> Gateway["fa:fa-torii-gate MS2 Gateway"]
        
        subgraph Services [Domain Services]
            Auth["fa:fa-shield-halved Auth (Co-located)"]
            Payment["fa:fa-wallet Payment/Wallet"]
            Store["fa:fa-cart-shopping Store"]
            Exchange["fa:fa-chart-line Exchange"]
        end

        Gateway --> Auth
        Gateway -- "Local Call" --> Payment
        Gateway -- "Local Call" --> Store
        Gateway -- "Local Call" --> Exchange
        
        Gateway -. "Connect RPC" .-> Payment
        Gateway -. "Connect RPC" .-> Store
        Gateway -. "Connect RPC" .-> Exchange
    end

    subgraph Persistence [Persistence Tier]
        Payment --> DB[("fa:fa-database PostgreSQL")]
        Store --> DB
        Exchange --> DB
        
        Auth --> Cache[("fa:fa-bolt Redis/Valkey")]
        Payment --> Cache
        Exchange --> Cache
        
        Cache -. "CSC Invalidation" .-> Gateway
    end

    subgraph Observability [Observability Stack]
        Gateway -- "Zerolog" --> Loki["fa:fa-file-lines Grafana Loki"]
        Gateway -- "Prom" --> Prom["fa:fa-chart-simple Prometheus"]
        Loki --> Grafana["fa:fa-desktop Grafana"]
        Prom --> Grafana
    end

    %% Styling
    classDef infra fill:#f5f5f5,stroke:#333
    classDef node fill:#e1f5fe,stroke:#01579b
    classDef service fill:#fff,stroke:#0288d1
    classDef db fill:#e8f5e9,stroke:#2e7d32
    classDef obs fill:#fff9c4,stroke:#fbc02d

    class Traefik,Nomad infra
    class MS2Node,Gateway node
    class Auth,Payment,Store,Exchange service
    class DB,Cache db
    class Loki,Prom,Grafana obs
```

### Architectural Key Concepts
- **Hybrid Bridge**: Seamlessly switches between local function calls and Remote RPC.
- **Co-location**: Auth service is always local to the Gateway for performance.
- **Persistence**: Hybrid PostgreSQL storage with Valkey/Redis client-side caching (CSC).
