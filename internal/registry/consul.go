package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ServiceCheck defines the health check config for Consul.
type ServiceCheck struct {
	HTTP                           string `json:"HTTP,omitempty"`
	Interval                       string `json:"Interval,omitempty"`
	Timeout                        string `json:"Timeout,omitempty"`
	DeregisterCriticalServiceAfter string `json:"DeregisterCriticalServiceAfter,omitempty"`
}

// ServiceRegistration defines the service payload sent to Consul.
type ServiceRegistration struct {
	ID      string        `json:"ID"`
	Name    string        `json:"Name"`
	Tags    []string      `json:"Tags,omitempty"`
	Address string        `json:"Address,omitempty"`
	Port    int           `json:"Port,omitempty"`
	Check   *ServiceCheck `json:"Check,omitempty"`
}

// CatalogService represents an entry returned by Consul's catalog service endpoint.
type CatalogService struct {
	ID             string   `json:"ServiceID"`
	ServiceName    string   `json:"ServiceName"`
	ServiceAddress string   `json:"ServiceAddress"`
	ServicePort    int      `json:"ServicePort"`
	ServiceTags    []string `json:"ServiceTags"`
}

// Registry defines service discovery registration and deregistration contract.
type Registry interface {
	Register(ctx context.Context, reg ServiceRegistration) error
	Deregister(ctx context.Context, serviceID string) error
	GetService(ctx context.Context, serviceName string) ([]CatalogService, error)
}

// ConsulRegistry implements Registry using Consul's HTTP agent API.
type ConsulRegistry struct {
	baseURL    string
	httpClient *http.Client
	registered map[string]struct{}
	mu         sync.Mutex
}

// NewConsulRegistry creates a new Consul service registry client.
func NewConsulRegistry(consulURL string) *ConsulRegistry {
	consulURL = strings.TrimRight(consulURL, "/")
	if consulURL == "" {
		consulURL = "http://localhost:8500"
	}
	return &ConsulRegistry{
		baseURL: consulURL,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
		registered: make(map[string]struct{}),
	}
}

// Register registers a service with Consul.
func (c *ConsulRegistry) Register(ctx context.Context, reg ServiceRegistration) error {
	if reg.ID == "" {
		reg.ID = reg.Name
	}

	payload, err := json.Marshal(reg)
	if err != nil {
		return fmt.Errorf("marshal registration: %w", err)
	}

	reqURL := fmt.Sprintf("%s/v1/agent/service/register", c.baseURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, reqURL, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("create register request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("consul register request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("consul register returned status %d: %s", resp.StatusCode, string(body))
	}

	c.mu.Lock()
	c.registered[reg.ID] = struct{}{}
	c.mu.Unlock()

	return nil
}

// Deregister removes a service from Consul.
func (c *ConsulRegistry) Deregister(ctx context.Context, serviceID string) error {
	reqURL := fmt.Sprintf("%s/v1/agent/service/deregister/%s", c.baseURL, serviceID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, reqURL, nil)
	if err != nil {
		return fmt.Errorf("create deregister request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("consul deregister request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("consul deregister returned status %d: %s", resp.StatusCode, string(body))
	}

	c.mu.Lock()
	delete(c.registered, serviceID)
	c.mu.Unlock()

	return nil
}

// DeregisterAll deregisters all services registered by this instance.
func (c *ConsulRegistry) DeregisterAll(ctx context.Context) error {
	c.mu.Lock()
	ids := make([]string, 0, len(c.registered))
	for id := range c.registered {
		ids = append(ids, id)
	}
	c.mu.Unlock()

	var errs []string
	for _, id := range ids {
		if err := c.Deregister(ctx, id); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("deregister errors: %s", strings.Join(errs, "; "))
	}
	return nil
}

// GetService queries the Consul catalog for healthy/registered instances of a service.
func (c *ConsulRegistry) GetService(ctx context.Context, serviceName string) ([]CatalogService, error) {
	reqURL := fmt.Sprintf("%s/v1/catalog/service/%s", c.baseURL, serviceName)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create catalog request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("catalog request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("catalog request status %d: %s", resp.StatusCode, string(body))
	}

	var services []CatalogService
	if err := json.NewDecoder(resp.Body).Decode(&services); err != nil {
		return nil, fmt.Errorf("decode catalog response: %w", err)
	}

	return services, nil
}

// BuildTraefikTags constructs standard Traefik v3 Consul Catalog routing tags for a service.
func BuildTraefikTags(serviceName, pathPrefix string, port int) []string {
	routerName := strings.ReplaceAll(serviceName, "-", "_")
	rule := fmt.Sprintf("PathPrefix(`%s`)", pathPrefix)
	if pathPrefix == "/api" {
		rule = "PathPrefix(`/api`) || PathPrefix(`/livez`) || PathPrefix(`/readyz`)"
	}

	return []string{
		"traefik.enable=true",
		fmt.Sprintf("traefik.http.routers.%s.rule=%s", routerName, rule),
		fmt.Sprintf("traefik.http.routers.%s.entrypoints=web", routerName),
		fmt.Sprintf("traefik.http.services.%s.loadbalancer.server.port=%d", serviceName, port),
	}
}
