package handler

import (
	"context"
	"net/http"

	"github.com/cloudwego/hertz/pkg/app"
)

// OpenAPISpecJSON defines the OpenAPI 3.0.3 specification for Grove REST Gateway APIs.
const OpenAPISpecJSON = `{
  "openapi": "3.0.3",
  "info": {
    "title": "GroveERP Cloud-Native Hybrid Platform API",
    "description": "High-performance enterprise ERP API gateway powered by ByteDance CloudWeGo Hertz, Kitex, and HashiCorp infrastructure.",
    "version": "1.0.0",
    "contact": {
      "name": "GroveERP Team",
      "url": "https://groveerp.com"
    }
  },
  "servers": [
    {
      "url": "/",
      "description": "Current Grove Gateway Host"
    }
  ],
  "tags": [
    { "name": "Health", "description": "Platform liveness and readiness health checks" },
    { "name": "Auth", "description": "PocketBase IdP authentication and JWT token issuance" },
    { "name": "Product", "description": "Product catalog management via Kitex Netpoll RPC" },
    { "name": "Order", "description": "End-to-end 5-step backbone order processing flow" },
    { "name": "Events", "description": "Dead Letter Queue (DLQ) inspection, retry control, and pipeline audit" }
  ],
  "paths": {
    "/livez": {
      "get": {
        "tags": ["Health"],
        "summary": "Liveness Probe",
        "description": "Returns OK if the process is alive and responding.",
        "responses": {
          "200": {
            "description": "Process is alive",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "status": { "type": "string", "example": "ok" }
                  }
                }
              }
            }
          }
        }
      }
    },
    "/readyz": {
      "get": {
        "tags": ["Health"],
        "summary": "Readiness Probe",
        "description": "Returns OK if the service is ready to accept incoming traffic.",
        "responses": {
          "200": {
            "description": "Service is ready",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "status": { "type": "string", "example": "ready" }
                  }
                }
              }
            }
          }
        }
      }
    },
    "/api/auth/token": {
      "post": {
        "tags": ["Auth"],
        "summary": "Issue JWT Token (Manual / Service)",
        "description": "Issues a signed HMAC-SHA256 JWT token for test or service integration.",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "properties": {
                  "user_id": { "type": "string", "example": "usr_admin" },
                  "email": { "type": "string", "example": "admin@grove.io" },
                  "role": { "type": "string", "enum": ["admin", "operator", "viewer"], "example": "admin" }
                }
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Token successfully issued",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "token": { "type": "string" },
                    "token_type": { "type": "string", "example": "Bearer" },
                    "expires_in": { "type": "integer", "example": 86400 }
                  }
                }
              }
            }
          }
        }
      }
    },
    "/api/auth/login": {
      "post": {
        "tags": ["Auth"],
        "summary": "Authenticate User with Credentials",
        "description": "Authenticates against PocketBase IdP (or offline demo accounts) and sets session cookie & returns JWT.",
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["email", "password"],
                "properties": {
                  "email": { "type": "string", "example": "admin@grove.io" },
                  "password": { "type": "string", "example": "grove1234!" }
                }
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Authentication successful",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "token": { "type": "string" },
                    "token_type": { "type": "string", "example": "Bearer" },
                    "expires_in": { "type": "integer", "example": 86400 },
                    "user": {
                      "type": "object",
                      "properties": {
                        "user_id": { "type": "string" },
                        "email": { "type": "string" },
                        "role": { "type": "string" }
                      }
                    }
                  }
                }
              }
            }
          },
          "401": { "description": "Invalid credentials" }
        }
      }
    },
    "/api/auth/logout": {
      "post": {
        "tags": ["Auth"],
        "summary": "Logout User",
        "description": "Clears the authentication session cookie.",
        "responses": {
          "200": {
            "description": "Successfully logged out",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "status": { "type": "string", "example": "logged_out" }
                  }
                }
              }
            }
          }
        }
      }
    },
    "/api/products": {
      "get": {
        "tags": ["Product"],
        "summary": "List Products",
        "description": "Retrieves cataloged products with pagination.",
        "security": [{ "BearerAuth": [] }],
        "parameters": [
          { "name": "limit", "in": "query", "schema": { "type": "integer", "default": 20 } },
          { "name": "offset", "in": "query", "schema": { "type": "integer", "default": 0 } }
        ],
        "responses": {
          "200": {
            "description": "List of products",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "products": { "type": "array", "items": { "$ref": "#/components/schemas/Product" } },
                    "total": { "type": "integer" }
                  }
                }
              }
            }
          },
          "401": { "description": "Unauthorized" }
        }
      },
      "post": {
        "tags": ["Product"],
        "summary": "Create Product",
        "description": "Adds a new product to the catalog. Requires Operator or Admin role.",
        "security": [{ "BearerAuth": [] }],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["sku", "name", "price"],
                "properties": {
                  "sku": { "type": "string", "example": "LAPTOP-M3" },
                  "name": { "type": "string", "example": "MacBook Pro M3 Max" },
                  "price": { "type": "integer", "example": 3500000 },
                  "description": { "type": "string", "example": "Apple Silicon Workstation" }
                }
              }
            }
          }
        },
        "responses": {
          "201": {
            "description": "Product created",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/Product" }
              }
            }
          },
          "401": { "description": "Unauthorized" },
          "403": { "description": "Forbidden (Requires Operator or Admin role)" }
        }
      }
    },
    "/api/products/{id}": {
      "get": {
        "tags": ["Product"],
        "summary": "Get Product by ID or SKU",
        "security": [{ "BearerAuth": [] }],
        "parameters": [
          { "name": "id", "in": "path", "required": true, "schema": { "type": "string" }, "description": "Product ID or SKU" }
        ],
        "responses": {
          "200": {
            "description": "Product details",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/Product" }
              }
            }
          },
          "404": { "description": "Product not found" }
        }
      }
    },
    "/api/orders": {
      "post": {
        "tags": ["Order"],
        "summary": "Dispatch Order (5-Step Backbone Flow)",
        "description": "Executes full transaction: Idempotency Check -> Stock Reservation -> DB Outbox Commit -> NATS Dispatch.",
        "security": [{ "BearerAuth": [] }],
        "parameters": [
          { "name": "Idempotency-Key", "in": "header", "required": false, "schema": { "type": "string" }, "description": "Optional UUID for idempotency enforcement" }
        ],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["customer_id", "items"],
                "properties": {
                  "customer_id": { "type": "string", "example": "cust_corp_42" },
                  "items": {
                    "type": "array",
                    "items": {
                      "type": "object",
                      "required": ["item_id", "quantity", "unit_price"],
                      "properties": {
                        "item_id": { "type": "string", "example": "ITEM-101" },
                        "quantity": { "type": "integer", "example": 2 },
                        "unit_price": { "type": "integer", "example": 50000 }
                      }
                    }
                  }
                }
              }
            }
          }
        },
        "responses": {
          "201": {
            "description": "Order successfully created and committed to Outbox",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/Order" }
              }
            }
          },
          "401": { "description": "Unauthorized" },
          "403": { "description": "Forbidden (Requires Operator or Admin role)" }
        }
      }
    },
    "/api/orders/{id}": {
      "get": {
        "tags": ["Order"],
        "summary": "Get Order by ID",
        "security": [{ "BearerAuth": [] }],
        "parameters": [
          { "name": "id", "in": "path", "required": true, "schema": { "type": "string" }, "description": "Order ID" }
        ],
        "responses": {
          "200": {
            "description": "Order details",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/Order" }
              }
            }
          },
          "404": { "description": "Order not found" }
        }
      }
    },
    "/api/orders/{id}/cancel": {
      "post": {
        "tags": ["Order"],
        "summary": "Cancel Order and Trigger Saga Compensation",
        "description": "Cancels an active order, emits order.cancelled outbox event, and initiates distributed Saga compensation (restores deducted inventory and records accounting reversal journal entry).",
        "security": [{ "BearerAuth": [] }],
        "parameters": [
          { "name": "id", "in": "path", "required": true, "schema": { "type": "string" }, "description": "Order ID to cancel" }
        ],
        "requestBody": {
          "required": false,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "properties": {
                  "reason": { "type": "string", "example": "customer_cancellation_request" }
                }
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Order successfully cancelled and Saga compensation initiated",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/Order" }
              }
            }
          },
          "400": { "description": "Bad Request (e.g. order already cancelled or invalid input)" },
          "401": { "description": "Unauthorized" },
          "403": { "description": "Forbidden (Requires Operator or Admin role)" },
          "404": { "description": "Order not found" }
        }
      }
    },
    "/api/events/dlq": {
      "get": {
        "tags": ["Events"],
        "summary": "List Dead Letter Queue Records",
        "description": "Retrieves all dead-lettered event records currently isolated in JetStream KV storage.",
        "security": [{ "BearerAuth": [] }],
        "responses": {
          "200": {
            "description": "List of Dead Letter Queue records",
            "content": {
              "application/json": {
                "schema": {
                  "type": "array",
                  "items": { "$ref": "#/components/schemas/DeadLetterRecord" }
                }
              }
            }
          },
          "401": { "description": "Unauthorized" }
        }
      },
      "delete": {
        "tags": ["Events"],
        "summary": "Purge Dead Letter Queue Records",
        "description": "Purges all records from the Dead Letter Queue. Requires Admin role.",
        "security": [{ "BearerAuth": [] }],
        "responses": {
          "200": { "description": "Successfully purged all records" },
          "401": { "description": "Unauthorized" },
          "403": { "description": "Forbidden (Requires Admin role)" }
        }
      }
    },
    "/api/events/dlq/{id}": {
      "get": {
        "tags": ["Events"],
        "summary": "Get Dead Letter Record Details",
        "description": "Returns full details and payload of a specific dead-lettered message.",
        "security": [{ "BearerAuth": [] }],
        "parameters": [
          { "name": "id", "in": "path", "required": true, "schema": { "type": "string" }, "description": "DLQ Record ID" }
        ],
        "responses": {
          "200": {
            "description": "Dead Letter Record details",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/DeadLetterRecord" }
              }
            }
          },
          "401": { "description": "Unauthorized" },
          "404": { "description": "Record not found" }
        }
      }
    },
    "/api/events/dlq/{id}/replay": {
      "post": {
        "tags": ["Events"],
        "summary": "Replay Dead Letter Record",
        "description": "Re-injects the dead-lettered event payload back into its original NATS subject for immediate retry. Requires Operator or Admin role.",
        "security": [{ "BearerAuth": [] }],
        "parameters": [
          { "name": "id", "in": "path", "required": true, "schema": { "type": "string" }, "description": "DLQ Record ID to replay" }
        ],
        "responses": {
          "200": {
            "description": "Message successfully replayed",
            "content": {
              "application/json": {
                "schema": { "$ref": "#/components/schemas/DeadLetterRecord" }
              }
            }
          },
          "400": { "description": "Bad Request" },
          "401": { "description": "Unauthorized" },
          "403": { "description": "Forbidden (Requires Operator or Admin role)" },
          "404": { "description": "Record not found" },
          "500": { "description": "Replay failed" }
        }
      }
    }
  },
  "components": {
    "securitySchemes": {
      "BearerAuth": {
        "type": "http",
        "scheme": "bearer",
        "bearerFormat": "JWT",
        "description": "Provide valid Grove JWT token (e.g. obtain from /api/auth/login or /api/auth/token)"
      }
    },
    "schemas": {
      "DeadLetterRecord": {
        "type": "object",
        "properties": {
          "id": { "type": "string", "example": "dlq_01M54S6..." },
          "original_subject": { "type": "string", "example": "grove.events.order.created" },
          "error_message": { "type": "string", "example": "connection refused" },
          "error_type": { "type": "string", "enum": ["transient", "permanent"], "example": "transient" },
          "deliver_attempts": { "type": "integer", "example": 5 },
          "auto_replay_count": { "type": "integer", "example": 1 },
          "max_auto_replays": { "type": "integer", "example": 3 },
          "next_retry_at": { "type": "string" },
          "status": { "type": "string", "enum": ["PENDING_RETRY", "FROZEN_MANUAL", "REPLAYED"], "example": "PENDING_RETRY" },
          "failed_at": { "type": "string" },
          "updated_at": { "type": "string" },
          "trace_id": { "type": "string", "example": "req_01M..." }
        }
      },
      "Product": {
        "type": "object",
        "properties": {
          "id": { "type": "string", "example": "prod_101" },
          "sku": { "type": "string", "example": "KEYBOARD-RGB" },
          "name": { "type": "string", "example": "Mechanical Keyboard" },
          "price": { "type": "integer", "example": 89000 },
          "description": { "type": "string" },
          "created_at": { "type": "string" },
          "updated_at": { "type": "string" }
        }
      },
      "Order": {
        "type": "object",
        "properties": {
          "id": { "type": "string", "example": "ord_1001" },
          "customer_id": { "type": "string", "example": "cust_corp_42" },
          "total_amount": { "type": "integer", "example": 178000 },
          "status": { "type": "string", "enum": ["PENDING", "CONFIRMED", "CANCELLED"], "example": "CONFIRMED" },
          "idempotency_key": { "type": "string" },
          "items": {
            "type": "array",
            "items": {
              "type": "object",
              "properties": {
                "id": { "type": "string" },
                "item_id": { "type": "string" },
                "quantity": { "type": "integer" },
                "unit_price": { "type": "integer" }
              }
            }
          },
          "created_at": { "type": "string" },
          "updated_at": { "type": "string" }
        }
      }
    }
  }
}`

const swaggerUIHTML = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <title>GroveERP API - Swagger UI</title>
  <link rel="stylesheet" type="text/css" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css" />
  <style>
    html { box-sizing: border-box; overflow: -moz-scrollbars-vertical; overflow-y: scroll; }
    *, *:before, *:after { box-sizing: inherit; }
    body { margin: 0; background: #fafafa; }
    .topbar { display: none; }
    .swagger-ui .info .title { font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace; }
  </style>
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-standalone-preset.js"></script>
  <script>
    window.onload = function() {
      window.ui = SwaggerUIBundle({
        url: "/swagger/doc.json",
        dom_id: '#swagger-ui',
        deepLinking: true,
        presets: [
          SwaggerUIBundle.presets.apis,
          SwaggerUIStandalonePreset
        ],
        plugins: [
          SwaggerUIBundle.plugins.DownloadUrl
        ],
        layout: "StandaloneLayout"
      });
    };
  </script>
</body>
</html>`

type SwaggerHandler struct{}

func NewSwaggerHandler() *SwaggerHandler {
	return &SwaggerHandler{}
}

// ServeOpenAPISpec returns the OpenAPI 3.0.3 specification JSON.
func (h *SwaggerHandler) ServeOpenAPISpec(_ context.Context, c *app.RequestContext) {
	c.Header("Content-Type", "application/json; charset=utf-8")
	c.String(http.StatusOK, OpenAPISpecJSON)
}

// ServeSwaggerUI returns the interactive Swagger UI HTML page.
func (h *SwaggerHandler) ServeSwaggerUI(_ context.Context, c *app.RequestContext) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.String(http.StatusOK, swaggerUIHTML)
}
