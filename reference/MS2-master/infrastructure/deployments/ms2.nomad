job "ms2-platform" {
  datacenters = ["dc1"]
  type        = "service"

  # Gateway Service
  group "gateway" {
    count = 1

    network {
      port "http" {
        static = 3000
      }
    }

    service {
      name = "ms2-gateway"
      port = "http"
      tags = [
        "traefik.enable=true",
        "traefik.http.routers.ms2-gw.rule=PathPrefix(`/`)",
        "traefik.http.routers.ms2-gw.entrypoints=web"
      ]
      check {
        type     = "http"
        path     = "/health"
        interval = "10s"
        timeout  = "2s"
      }
    }

    task "gateway" {
      driver = "raw_exec"
      config {
        command = "gateway.exe"
      }
      env {
        PORT = "${NOMAD_PORT_http}"
        # Point to services (Localhost since raw_exec)
        PROFILE_SERVICE_ADDR = "localhost:50051" 
        BILLING_SERVICE_ADDR = "localhost:50052"
        EXCHANGE_SERVICE_ADDR = "localhost:50053"
        STORE_SERVICE_ADDR = "localhost:50054"
        VALKEY_ADDR = "localhost:6379"
      }
    }
  }

  # Profile Service
  group "profile" {
    count = 1
    network {
      port "grpc" {
        static = 50051
      }
    }
    service {
      name = "ms2-profile"
      port = "grpc"
      check {
        type     = "tcp"
        interval = "10s"
        timeout  = "2s"
      }
    }
    task "profile" {
      driver = "raw_exec"
      config {
        command = "profile.exe"
      }
      env {
        PROFILE_PORT = "${NOMAD_PORT_grpc}"
        VALKEY_ADDR = "localhost:6379"
      }
    }
  }

  # Billing Service
  group "billing" {
    count = 1
    network {
      port "grpc" {
        static = 50052
      }
    }
    service {
      name = "ms2-billing"
      port = "grpc"
      check {
        type     = "tcp"
        interval = "10s"
        timeout  = "2s"
      }
    }
    task "billing" {
      driver = "raw_exec"
      config {
        command = "billing.exe"
      }
      env {
        BILLING_PORT = "${NOMAD_PORT_grpc}"
        VALKEY_ADDR = "localhost:6379"
      }
    }
  }

  # Exchange Service
  group "exchange" {
    count = 1
    network {
      port "grpc" {
        static = 50053
      }
    }
    service {
      name = "ms2-exchange"
      port = "grpc"
      check {
        type     = "tcp"
        interval = "10s"
        timeout  = "2s"
      }
    }
    task "exchange" {
      driver = "raw_exec"
      config {
        command = "exchange.exe"
      }
      env {
        EXCHANGE_PORT = "${NOMAD_PORT_grpc}"
      }
    }
  }

  # Store Service
  group "store" {
    count = 1
    network {
      port "grpc" {
        static = 50054
      }
    }
    service {
      name = "ms2-store"
      port = "grpc"
      check {
        type     = "tcp"
        interval = "10s"
        timeout  = "2s"
      }
    }
    task "store" {
      driver = "raw_exec"
      config {
        command = "store.exe"
      }
      env {
        STORE_PORT = "${NOMAD_PORT_grpc}"
      }
    }
  }

  # Mono Service
  group "mono" {
    count = 1
    network {
      port "http" {
        static = 3001
      }
    }
    service {
      name = "ms2-mono"
      port = "http"
      tags = [
        "traefik.enable=true",
        "traefik.http.routers.ms2-mono.rule=PathPrefix(`/mono`)",
        "traefik.http.routers.ms2-mono.middlewares=mono-strip",
        "traefik.http.middlewares.mono-strip.stripprefix.prefixes=/mono"
      ]
      check {
        type     = "http"
        path     = "/health"
        interval = "10s"
        timeout  = "2s"
      }
    }
    task "mono" {
      driver = "docker"
      config {
        image = "ms2/mono:latest"
        ports = ["http"]
      }
      env {
        PORT = "${NOMAD_PORT_http}"
        VALKEY_ADDR = "localhost:6379"
        PGBOUNCER_URL = "postgres://user:password@localhost:6432/ms2db?sslmode=disable"
        OTEL_EXPORTER_OTLP_ENDPOINT = "localhost:4317"
      }
    }
  }
}
