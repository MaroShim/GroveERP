package scaffold

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// ServiceConfig holds metadata for generating a new service.
type ServiceConfig struct {
	Name         string // e.g. "customer" or "warehouse_item"
	PackageName  string // e.g. "customer"
	PascalName   string // e.g. "Customer"
	CamelName    string // e.g. "customer"
	BaseDir      string // project root directory
	Force        bool   // overwrite existing files
}

// NewServiceConfig prepares normalized naming and paths.
func NewServiceConfig(baseDir, name string, force bool) (*ServiceConfig, error) {
	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" {
		return nil, fmt.Errorf("service name cannot be empty")
	}

	// Validate name: letters, digits, underscores, hyphens
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' {
			return nil, fmt.Errorf("invalid service name %q: only letters, digits, underscores, and hyphens allowed", name)
		}
	}

	pkgName := strings.ReplaceAll(name, "-", "_")
	pascal := toPascalCase(pkgName)
	camel := strings.ToLower(pascal[:1]) + pascal[1:]

	if baseDir == "" {
		baseDir = "."
	}

	return &ServiceConfig{
		Name:        name,
		PackageName: pkgName,
		PascalName:  pascal,
		CamelName:   camel,
		BaseDir:     baseDir,
		Force:       force,
	}, nil
}

// Generate creates the Protobuf definition, domain service skeleton, and unit test.
func (cfg *ServiceConfig) Generate() ([]string, error) {
	var createdFiles []string

	// 1. Target Paths
	protoDir := filepath.Join(cfg.BaseDir, "idl", "proto", cfg.PackageName, "v1")
	protoFile := filepath.Join(protoDir, cfg.PackageName+".proto")

	svcDir := filepath.Join(cfg.BaseDir, "services", cfg.PackageName)
	svcFile := filepath.Join(svcDir, "service.go")
	testFile := filepath.Join(svcDir, "service_test.go")
	moduleFile := filepath.Join(svcDir, "module.go")

	// 2. Check for existing files if not force
	if !cfg.Force {
		for _, path := range []string{protoFile, svcFile, testFile, moduleFile} {
			if _, err := os.Stat(path); err == nil {
				return nil, fmt.Errorf("file %s already exists; use --force to overwrite", path)
			}
		}
	}

	// 3. Create Directories
	for _, dir := range []string{protoDir, svcDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, fmt.Errorf("create directory %s: %w", dir, err)
		}
	}

	// 4. Write Proto File
	protoContent := cfg.renderProto()
	if err := os.WriteFile(protoFile, []byte(protoContent), 0644); err != nil {
		return nil, fmt.Errorf("write %s: %w", protoFile, err)
	}
	createdFiles = append(createdFiles, protoFile)

	// 5. Write Service File
	svcContent := cfg.renderService()
	if err := os.WriteFile(svcFile, []byte(svcContent), 0644); err != nil {
		return nil, fmt.Errorf("write %s: %w", svcFile, err)
	}
	createdFiles = append(createdFiles, svcFile)

	// 6. Write Test File
	testContent := cfg.renderTest()
	if err := os.WriteFile(testFile, []byte(testContent), 0644); err != nil {
		return nil, fmt.Errorf("write %s: %w", testFile, err)
	}
	createdFiles = append(createdFiles, testFile)

	// 7. Write Module Integration File
	moduleContent := cfg.renderModule()
	if err := os.WriteFile(moduleFile, []byte(moduleContent), 0644); err != nil {
		return nil, fmt.Errorf("write %s: %w", moduleFile, err)
	}
	createdFiles = append(createdFiles, moduleFile)

	return createdFiles, nil
}

func (cfg *ServiceConfig) renderProto() string {
	tmpl := `syntax = "proto3";

package {{PKG}}.v1;

option go_package = "grove/kitex_gen/{{PKG}}/v1;v1";

message {{PASCAL}} {
  string id = 1;
  string name = 2;
  string status = 3;
  string created_at = 4;
  string updated_at = 5;
}

message Get{{PASCAL}}Request {
  string id = 1;
}

message Get{{PASCAL}}Response {
  {{PASCAL}} item = 1;
}

message Create{{PASCAL}}Request {
  string name = 1;
  string operator = 2;
}

message Create{{PASCAL}}Response {
  {{PASCAL}} item = 1;
}

message List{{PASCAL}}sRequest {
  int32 limit = 1;
  int32 offset = 2;
}

message List{{PASCAL}}sResponse {
  repeated {{PASCAL}} items = 1;
  int64 total = 2;
}

service {{PASCAL}}Service {
  rpc Get{{PASCAL}}(Get{{PASCAL}}Request) returns (Get{{PASCAL}}Response);
  rpc Create{{PASCAL}}(Create{{PASCAL}}Request) returns (Create{{PASCAL}}Response);
  rpc List{{PASCAL}}s(List{{PASCAL}}sRequest) returns (List{{PASCAL}}sResponse);
}
`
	return cfg.replaceTokens(tmpl)
}

func (cfg *ServiceConfig) renderService() string {
	tmpl := `package {{PKG}}

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	{{PKG}}v1 "grove/kitex_gen/{{PKG}}/v1"
)

// Service implements {{PASCAL}}Service for Kitex and standard gRPC.
type Service struct {
	{{PKG}}v1.Unimplemented{{PASCAL}}ServiceServer
	mu    sync.RWMutex
	items map[string]*{{PKG}}v1.{{PASCAL}}
}

// NewService creates a new {{PASCAL}} domain service instance.
func NewService() *Service {
	return &Service{
		items: make(map[string]*{{PKG}}v1.{{PASCAL}}),
	}
}

func (s *Service) Get{{PASCAL}}(ctx context.Context, req *{{PKG}}v1.Get{{PASCAL}}Request) (*{{PKG}}v1.Get{{PASCAL}}Response, error) {
	if req == nil || req.Id == "" {
		return nil, errors.New("id is required")
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	item, exists := s.items[req.Id]
	if !exists {
		return nil, fmt.Errorf("{{PKG}} with id %s not found", req.Id)
	}

	return &{{PKG}}v1.Get{{PASCAL}}Response{
		Item: item,
	}, nil
}

func (s *Service) Create{{PASCAL}}(ctx context.Context, req *{{PKG}}v1.Create{{PASCAL}}Request) (*{{PKG}}v1.Create{{PASCAL}}Response, error) {
	if req == nil || req.Name == "" {
		return nil, errors.New("name is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC().Format(time.RFC3339)
	id := fmt.Sprintf("{{PKG}}_%d", time.Now().UnixNano())

	item := &{{PKG}}v1.{{PASCAL}}{
		Id:        id,
		Name:      req.Name,
		Status:    "ACTIVE",
		CreatedAt: now,
		UpdatedAt: now,
	}

	s.items[id] = item

	return &{{PKG}}v1.Create{{PASCAL}}Response{
		Item: item,
	}, nil
}

func (s *Service) List{{PASCAL}}s(ctx context.Context, req *{{PKG}}v1.List{{PASCAL}}sRequest) (*{{PKG}}v1.List{{PASCAL}}sResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	items := make([]*{{PKG}}v1.{{PASCAL}}, 0, len(s.items))
	for _, it := range s.items {
		items = append(items, it)
	}

	return &{{PKG}}v1.List{{PASCAL}}sResponse{
		Items: items,
		Total: int64(len(items)),
	}, nil
}
`
	return cfg.replaceTokens(tmpl)
}

func (cfg *ServiceConfig) renderTest() string {
	tmpl := `package {{PKG}}

import (
	"context"
	"testing"
	"time"

	{{PKG}}v1 "grove/kitex_gen/{{PKG}}/v1"
)

func Test{{PASCAL}}Service_Lifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	svc := NewService()

	// 1. Create
	createResp, err := svc.Create{{PASCAL}}(ctx, &{{PKG}}v1.Create{{PASCAL}}Request{
		Name: "Test {{PASCAL}} Item",
	})
	if err != nil {
		t.Fatalf("Create{{PASCAL}} failed: %v", err)
	}
	if createResp.Item.Id == "" || createResp.Item.Name != "Test {{PASCAL}} Item" {
		t.Fatalf("unexpected created item: %+v", createResp.Item)
	}

	// 2. Get
	getResp, err := svc.Get{{PASCAL}}(ctx, &{{PKG}}v1.Get{{PASCAL}}Request{
		Id: createResp.Item.Id,
	})
	if err != nil {
		t.Fatalf("Get{{PASCAL}} failed: %v", err)
	}
	if getResp.Item.Name != "Test {{PASCAL}} Item" {
		t.Errorf("expected name 'Test {{PASCAL}} Item', got %q", getResp.Item.Name)
	}

	// 3. List
	listResp, err := svc.List{{PASCAL}}s(ctx, &{{PKG}}v1.List{{PASCAL}}sRequest{})
	if err != nil {
		t.Fatalf("List{{PASCAL}}s failed: %v", err)
	}
	if listResp.Total < 1 {
		t.Errorf("expected at least 1 item in list, got %d", listResp.Total)
	}
}
`
	return cfg.replaceTokens(tmpl)
}

func (cfg *ServiceConfig) renderModule() string {
	tmpl := `package {{PKG}}

import (
	"context"
	"fmt"
	"io/fs"

	"github.com/cloudwego/hertz/pkg/app/server"
	"grove/internal/bridge"
	"grove/internal/ipc"
	"grove/internal/module"
	{{PKG}}v1 "grove/kitex_gen/{{PKG}}/v1/{{PKG}}service"
)

// Module implements the self-contained module.Module interface for {{PASCAL}}.
type Module struct {
	svc *Service
}

// NewModule creates a new self-contained {{PASCAL}} module descriptor.
func NewModule() module.Module {
	return &Module{}
}

func (m *Module) Name() string {
	return "{{PKG}}"
}

func (m *Module) DefaultPort() string {
	return "8886"
}

func (m *Module) InitLocal(_ module.Dependencies, _ *bridge.Config) error {
	m.svc = NewService()
	return nil
}

func (m *Module) StartWorkers(_ context.Context, _ module.Dependencies) (module.WorkerStopper, error) {
	return func() {}, nil
}

func (m *Module) RunRPCServer(_ context.Context, _ module.Dependencies, srvCfg *ipc.ServerTransportResult) error {
	svc := NewService()
	svr := {{PKG}}v1.NewServer(svc, srvCfg.Options...)
	fmt.Printf("[Kitex {{PASCAL}}Service] Listening on %s (transport=%s)\n", srvCfg.Endpoint, srvCfg.Transport)
	return svr.Run()
}

func (m *Module) RegisterRoutes(_ *server.Hertz, _ bridge.BridgeRegistry) {
	// Register module-specific REST or dashboard routes here
}

func (m *Module) Permissions() []string {
	return []string{"{{PKG}}.read", "{{PKG}}.write"}
}

func (m *Module) Locales() fs.FS {
	return nil
}
`
	return cfg.replaceTokens(tmpl)
}

func (cfg *ServiceConfig) replaceTokens(tmpl string) string {
	r := strings.NewReplacer(
		"{{PKG}}", cfg.PackageName,
		"{{PASCAL}}", cfg.PascalName,
		"{{CAMEL}}", cfg.CamelName,
	)
	return r.Replace(tmpl)
}

func toPascalCase(s string) string {
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == '_' || r == '-'
	})
	var b strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		b.WriteString(strings.ToUpper(p[:1]) + strings.ToLower(p[1:]))
	}
	return b.String()
}
