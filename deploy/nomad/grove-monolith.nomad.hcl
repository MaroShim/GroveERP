job "grove-monolith" {
  datacenters = ["dc1"]
  type        = "service"

  update {
    max_parallel     = 1
    min_healthy_time = "10s"
    healthy_deadline = "3m"
    progress_deadline = "10m"
    auto_revert      = true
  }

  group "monolith-app" {
    count = 1

    network {
      port "http" {
        static = 8080
      }
    }

    service {
      name = "grove-monolith"
      port = "http"
      tags = [
        "traefik.enable=true",
        "traefik.http.routers.grove.rule=PathPrefix(`/`)",
        "traefik.http.routers.grove.entrypoints=web",
        "traefik.http.services.grove.loadbalancer.server.port=8080",
        "env=prod",
        "role=monolith",
      ]

      check {
        name     = "Grove Monolith Liveness"
        type     = "http"
        path     = "/livez"
        interval = "10s"
        timeout  = "2s"
      }

      check {
        name     = "Grove Monolith Readiness"
        type     = "http"
        path     = "/readyz"
        interval = "10s"
        timeout  = "2s"
      }
    }

    restart {
      attempts = 3
      interval = "2m"
      delay    = "15s"
      mode     = "fail"
    }

    task "grove" {
      driver = "docker"

      config {
        image = "grove:latest"
        args  = [
          "run",
          "--mode=monolith",
          "--port=8080",
          "--driver=postgres",
          "--service-host=${NOMAD_IP_http}",
        ]
      }

      env {
        GROVE_ENV      = "prod"
        DB_DRIVER      = "postgres"
        POSTGRES_DSN   = "postgres://postgres:postgrespassword@host.docker.internal:5432/grove_db?sslmode=disable"
        NATS_URL       = "nats://host.docker.internal:4222"
        CONSUL_URL     = "http://host.docker.internal:8500"
        ENABLE_CONSUL  = "true"
        ENABLE_SHMIPC  = "true"
        GROVE_TRACER_ENABLED       = "true"
        OTEL_EXPORTER_OTLP_ENDPOINT = "http://host.docker.internal:4317"
      }

      resources {
        cpu    = 500
        memory = 256
      }
    }
  }
}
