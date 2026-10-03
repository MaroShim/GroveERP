package registry_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"grove/internal/registry"
)

func TestBuildTraefikTags(t *testing.T) {
	tags := registry.BuildTraefikTags("grove-gateway", "/api", 8080)
	expected := []string{
		"traefik.enable=true",
		"traefik.http.routers.grove_gateway.rule=PathPrefix(`/api`) || PathPrefix(`/livez`) || PathPrefix(`/readyz`)",
		"traefik.http.routers.grove_gateway.entrypoints=web",
		"traefik.http.services.grove-gateway.loadbalancer.server.port=8080",
	}

	if len(tags) != len(expected) {
		t.Fatalf("expected %d tags, got %d", len(expected), len(tags))
	}
	for i, tag := range tags {
		if tag != expected[i] {
			t.Errorf("tag[%d]: expected %q, got %q", i, expected[i], tag)
		}
	}
}

func TestBuildTraefikTags_Root(t *testing.T) {
	tags := registry.BuildTraefikTags("grove-gateway", "/", 8080)
	expected := []string{
		"traefik.enable=true",
		"traefik.http.routers.grove_gateway.rule=PathPrefix(`/`)",
		"traefik.http.routers.grove_gateway.entrypoints=web",
		"traefik.http.services.grove-gateway.loadbalancer.server.port=8080",
	}

	if len(tags) != len(expected) {
		t.Fatalf("expected %d tags, got %d", len(expected), len(tags))
	}
	for i, tag := range tags {
		if tag != expected[i] {
			t.Errorf("tag[%d]: expected %q, got %q", i, expected[i], tag)
		}
	}
}

func TestConsulRegistry_Lifecycle(t *testing.T) {
	// Probe whether Consul is running
	client := http.Client{Timeout: 500 * time.Millisecond}
	resp, err := client.Get("http://localhost:8500/v1/status/leader")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Skip("Consul is not reachable on localhost:8500, skipping live test")
	}
	resp.Body.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	reg := registry.NewConsulRegistry("http://localhost:8500")

	serviceID := fmt.Sprintf("test-service-%d", time.Now().UnixNano())
	serviceName := "test-grove-service"
	tags := registry.BuildTraefikTags(serviceName, "/test", 9999)

	// 1. Register
	err = reg.Register(ctx, registry.ServiceRegistration{
		ID:      serviceID,
		Name:    serviceName,
		Tags:    tags,
		Address: "127.0.0.1",
		Port:    9999,
	})
	if err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	// 2. Query Catalog
	services, err := reg.GetService(ctx, serviceName)
	if err != nil {
		t.Fatalf("GetService failed: %v", err)
	}

	found := false
	for _, s := range services {
		if s.ID == serviceID && s.ServicePort == 9999 {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("registered service %s not found in Consul catalog: %+v", serviceID, services)
	}

	// 3. Deregister
	err = reg.Deregister(ctx, serviceID)
	if err != nil {
		t.Fatalf("Deregister failed: %v", err)
	}

	// 4. Query again to verify removal
	servicesAfter, err := reg.GetService(ctx, serviceName)
	if err != nil {
		t.Fatalf("GetService after deregister failed: %v", err)
	}
	for _, s := range servicesAfter {
		if s.ID == serviceID {
			t.Fatalf("service %s still present after deregister", serviceID)
		}
	}
}
