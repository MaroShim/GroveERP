job "grove-microservices" {
  datacenters = ["dc1"]
  type        = "service"

  update {
    max_parallel     = 1
    min_healthy_time = "10s"
    healthy_deadline = "3m"
    progress_deadline = "10m"
    auto_revert      = true
  }

  # 1. API Gateway Task Group
  group "gateway-group" {
    count = 1

    network {
      port "http" {
        static = 8080
      }
    }

    service {
      name = "grove-gateway"
      port = "http"
      tags = [
        "traefik.enable=true",
        "traefik.http.routers.gateway.rule=PathPrefix(`/`)",
        "traefik.http.routers.gateway.entrypoints=web",
        "traefik.http.services.gateway.loadbalancer.server.port=8080",
        "env=prod",
        "role=gateway",
      ]

      check {
        name     = "Gateway Liveness"
        type     = "http"
        path     = "/livez"
        interval = "10s"
        timeout  = "2s"
      }
    }

    task "gateway" {
      driver = "docker"

      config {
        image = "grove:latest"
        args  = [
          "run",
          "--mode=microservice",
          "--service=gateway",
          "--port=8080",
          "--service-host=${NOMAD_IP_http}",
        ]
      }

      env {
        GROVE_ENV     = "prod"
        CONSUL_URL    = "http://host.docker.internal:8500"
        ENABLE_CONSUL = "true"
        ENABLE_SHMIPC = "true"
      }

      resources {
        cpu    = 300
        memory = 128
      }
    }
  }

  # 2. Product Catalog RPC Task Group
  group "product-group" {
    count = 1

    network {
      port "rpc" {
        static = 8881
      }
    }

    service {
      name = "product"
      port = "rpc"
      tags = ["rpc", "kitex", "env=prod"]

      check {
        name     = "Product RPC Port Check"
        type     = "tcp"
        interval = "10s"
        timeout  = "2s"
      }
    }

    task "product" {
      driver = "docker"

      config {
        image = "grove:latest"
        args  = [
          "run",
          "--mode=microservice",
          "--service=product",
          "--port=8881",
          "--driver=postgres",
          "--service-host=${NOMAD_IP_rpc}",
        ]
      }

      env {
        DB_DRIVER    = "postgres"
        POSTGRES_DSN = "postgres://postgres:postgrespassword@host.docker.internal:5432/grove_db?sslmode=disable"
        CONSUL_URL   = "http://host.docker.internal:8500"
        ENABLE_CONSUL = "true"
      }

      resources {
        cpu    = 200
        memory = 128
      }
    }
  }

  # 3. Inventory RPC Task Group
  group "inventory-group" {
    count = 1

    network {
      port "rpc" {
        static = 8882
      }
    }

    service {
      name = "inventory"
      port = "rpc"
      tags = ["rpc", "kitex", "env=prod"]

      check {
        name     = "Inventory RPC Port Check"
        type     = "tcp"
        interval = "10s"
        timeout  = "2s"
      }
    }

    task "inventory" {
      driver = "docker"

      config {
        image = "grove:latest"
        args  = [
          "run",
          "--mode=microservice",
          "--service=inventory",
          "--port=8882",
          "--driver=postgres",
          "--service-host=${NOMAD_IP_rpc}",
        ]
      }

      env {
        DB_DRIVER    = "postgres"
        POSTGRES_DSN = "postgres://postgres:postgrespassword@host.docker.internal:5432/grove_db?sslmode=disable"
        CONSUL_URL   = "http://host.docker.internal:8500"
        ENABLE_CONSUL = "true"
      }

      resources {
        cpu    = 200
        memory = 128
      }
    }
  }

  # 4. Order Backbone RPC Task Group
  group "order-group" {
    count = 1

    network {
      port "rpc" {
        static = 8883
      }
    }

    service {
      name = "order"
      port = "rpc"
      tags = ["rpc", "kitex", "env=prod"]

      check {
        name     = "Order RPC Port Check"
        type     = "tcp"
        interval = "10s"
        timeout  = "2s"
      }
    }

    task "order" {
      driver = "docker"

      config {
        image = "grove:latest"
        args  = [
          "run",
          "--mode=microservice",
          "--service=order",
          "--port=8883",
          "--driver=postgres",
          "--service-host=${NOMAD_IP_rpc}",
        ]
      }

      env {
        DB_DRIVER    = "postgres"
        POSTGRES_DSN = "postgres://postgres:postgrespassword@host.docker.internal:5432/grove_db?sslmode=disable"
        NATS_URL     = "nats://host.docker.internal:4222"
        CONSUL_URL   = "http://host.docker.internal:8500"
        ENABLE_CONSUL = "true"
      }

      resources {
        cpu    = 300
        memory = 128
      }
    }
  }

  # 5. Billing Ledger RPC Task Group
  group "billing-group" {
    count = 1

    network {
      port "rpc" {
        static = 8884
      }
    }

    service {
      name = "billing"
      port = "rpc"
      tags = ["rpc", "kitex", "env=prod"]

      check {
        name     = "Billing RPC Port Check"
        type     = "tcp"
        interval = "10s"
        timeout  = "2s"
      }
    }

    task "billing" {
      driver = "docker"

      config {
        image = "grove:latest"
        args  = [
          "run",
          "--mode=microservice",
          "--service=billing",
          "--port=8884",
          "--driver=postgres",
          "--service-host=${NOMAD_IP_rpc}",
        ]
      }

      env {
        DB_DRIVER    = "postgres"
        POSTGRES_DSN = "postgres://postgres:postgrespassword@host.docker.internal:5432/grove_db?sslmode=disable"
        NATS_URL     = "nats://host.docker.internal:4222"
        CONSUL_URL   = "http://host.docker.internal:8500"
        ENABLE_CONSUL = "true"
      }

      resources {
        cpu    = 200
        memory = 128
      }
    }
  }
}
