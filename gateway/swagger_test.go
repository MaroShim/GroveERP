package gateway

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"

	"grove/gateway/router"
	productv1 "grove/kitex_gen/product/v1"
)

func TestSwaggerUIAndOpenAPISpec(t *testing.T) {
	mb := &mockBridge{
		products:    []*productv1.Product{},
		inventories: make(map[string]int32),
	}

	h := server.Default(server.WithHostPorts(":0"))
	router.RegisterRoutes(h, mb)

	// 1. GET /swagger without auth credentials -> Must return 200 OK (Auth exempt)
	wSwagger := ut.PerformRequest(h.Engine, "GET", "/swagger", nil)
	if wSwagger.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from /swagger, got %d", wSwagger.Result().StatusCode())
	}
	body := string(wSwagger.Result().Body())
	if !strings.Contains(body, "Swagger UI") || !strings.Contains(body, "swagger-ui-bundle.js") {
		t.Errorf("expected Swagger UI HTML markup, got: %s", body)
	}

	// 2. GET /swagger/index.html -> 200 OK
	wIndex := ut.PerformRequest(h.Engine, "GET", "/swagger/index.html", nil)
	if wIndex.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from /swagger/index.html, got %d", wIndex.Result().StatusCode())
	}

	// 3. GET /swagger/doc.json -> 200 OK with valid OpenAPI 3.0 JSON
	wDoc := ut.PerformRequest(h.Engine, "GET", "/swagger/doc.json", nil)
	if wDoc.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from /swagger/doc.json, got %d", wDoc.Result().StatusCode())
	}

	var spec struct {
		OpenAPI string `json:"openapi"`
		Info    struct {
			Title   string `json:"title"`
			Version string `json:"version"`
		} `json:"info"`
		Paths      map[string]any `json:"paths"`
		Components struct {
			SecuritySchemes map[string]any `json:"securitySchemes"`
			Schemas         map[string]any `json:"schemas"`
		} `json:"components"`
	}

	if err := json.Unmarshal(wDoc.Result().Body(), &spec); err != nil {
		t.Fatalf("failed to parse OpenAPI doc JSON: %v", err)
	}

	if spec.OpenAPI != "3.0.3" {
		t.Errorf("expected openapi 3.0.3, got %s", spec.OpenAPI)
	}
	if !strings.Contains(spec.Info.Title, "Grove") {
		t.Errorf("expected Grove in title, got %s", spec.Info.Title)
	}

	// Verify required endpoint paths exist
	requiredPaths := []string{
		"/livez",
		"/readyz",
		"/api/auth/token",
		"/api/auth/login",
		"/api/auth/logout",
		"/api/products",
		"/api/products/{id}",
		"/api/orders",
		"/api/orders/{id}",
		"/api/orders/{id}/cancel",
		"/api/events/dlq",
		"/api/events/dlq/{id}",
		"/api/events/dlq/{id}/replay",
	}

	for _, p := range requiredPaths {
		if _, ok := spec.Paths[p]; !ok {
			t.Errorf("missing path %q in OpenAPI specification", p)
		}
	}

	// Verify BearerAuth security scheme
	if _, ok := spec.Components.SecuritySchemes["BearerAuth"]; !ok {
		t.Errorf("missing BearerAuth securityScheme in components")
	}

	// Verify Product and Order schemas
	if _, ok := spec.Components.Schemas["Product"]; !ok {
		t.Errorf("missing Product schema in components")
	}
	if _, ok := spec.Components.Schemas["Order"]; !ok {
		t.Errorf("missing Order schema in components")
	}
	if _, ok := spec.Components.Schemas["DeadLetterRecord"]; !ok {
		t.Errorf("missing DeadLetterRecord schema in components")
	}
}
