package module

import (
	"context"
	"testing"

	"grove/internal/bridge"
	"grove/internal/hermetic"
)

func TestRegistry_DefaultAndSelect(t *testing.T) {
	reg := DefaultRegistry()

	all := reg.List()
	if len(all) != 8 {
		t.Fatalf("expected 8 built-in modules, got %d", len(all))
	}

	selected, err := reg.Select("product,order, inventory ,product")
	if err != nil {
		t.Fatalf("unexpected error selecting modules: %v", err)
	}
	if len(selected) != 3 {
		t.Fatalf("expected 3 deduplicated modules, got %d", len(selected))
	}
	if selected[0].Name() != "product" || selected[1].Name() != "order" || selected[2].Name() != "inventory" {
		t.Errorf("unexpected module order: %v, %v, %v", selected[0].Name(), selected[1].Name(), selected[2].Name())
	}

	_, err = reg.Select("product,nonexistent")
	if err == nil {
		t.Fatal("expected error for unknown module, got nil")
	}
}

func TestModules_InitLocalAndBridgeWiring(t *testing.T) {
	mem := hermetic.NewMemoryRegistry()
	defer mem.Close()

	reg := DefaultRegistry()
	mods, err := reg.Select("product,inventory,order,billing,customer,hrm,procurement,payroll")
	if err != nil {
		t.Fatalf("select failed: %v", err)
	}

	deps := Dependencies{
		Repo: mem,
	}
	cfg := bridge.Config{
		Mode: bridge.ModeMonolith,
	}

	for _, m := range mods {
		if err := m.InitLocal(deps, &cfg); err != nil {
			t.Fatalf("InitLocal(%s) failed: %v", m.Name(), err)
		}
	}

	b, err := bridge.NewBridge(cfg)
	if err != nil {
		t.Fatalf("NewBridge failed: %v", err)
	}
	deps.Bridge = b

	if b.Product() == nil || b.Inventory() == nil || b.Order() == nil || b.Billing() == nil || b.Customer() == nil || b.HRM() == nil || b.Procurement() == nil || b.Payroll() == nil {
		t.Fatal("expected all core domain bridges to be bound after module initialization")
	}

	ctx := context.Background()
	for _, m := range mods {
		stop, err := m.StartWorkers(ctx, deps)
		if err != nil {
			t.Fatalf("StartWorkers(%s) failed without NATS: %v", m.Name(), err)
		}
		if stop != nil {
			stop()
		}

		// Verify Permissions and Locales declarations (Phase 5)
		perms := m.Permissions()
		if len(perms) == 0 {
			t.Errorf("module %s must declare at least one permission", m.Name())
		}
		if m.Locales() == nil {
			t.Errorf("module %s must provide non-nil Locales FS", m.Name())
		}
	}
}

