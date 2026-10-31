package module_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestArchitecture_NoCrossServiceImports enforces that domain packages under services/*
// do not import each other directly, ensuring strict modular decoupling.
func TestArchitecture_NoCrossServiceImports(t *testing.T) {
	servicesDir := filepath.Join("..", "..", "services")
	entries, err := os.ReadDir(servicesDir)
	if err != nil {
		t.Fatalf("failed to read services directory: %v", err)
	}

	knownServices := make(map[string]bool)
	for _, entry := range entries {
		if entry.IsDir() {
			knownServices[entry.Name()] = true
		}
	}

	fset := token.NewFileSet()

	for svcName := range knownServices {
		svcPath := filepath.Join(servicesDir, svcName)
		err := filepath.WalkDir(svcPath, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}

			node, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if parseErr != nil {
				t.Errorf("failed to parse file %s: %v", path, parseErr)
				return nil
			}

			for _, imp := range node.Imports {
				importPath := strings.Trim(imp.Path.Value, `"`)
				for otherSvc := range knownServices {
					if otherSvc == svcName {
						continue
					}
					// Exception: auth service provides utility authentication claims/roles,
					// but domain services (product, inventory, order, billing, customer) must not import each other.
					if svcName != "auth" && otherSvc == "auth" {
						continue
					}
					targetPrefix := "grove/services/" + otherSvc
					if strings.HasPrefix(importPath, targetPrefix) {
						t.Errorf("Architecture violation: %s imports %s directly (must decouple via bridge or events)", path, importPath)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("failed to walk service %s: %v", svcName, err)
		}
	}
}

// TestArchitecture_NoCrossDomainForeignKeys enforces that migration SQL files
// do not introduce direct foreign key references across domain service boundaries.
func TestArchitecture_NoCrossDomainForeignKeys(t *testing.T) {
	migrationDirs := []string{
		filepath.Join("..", "..", "internal", "db", "migrations", "postgres"),
		filepath.Join("..", "..", "internal", "db", "migrations", "mariadb"),
	}

	// 00005_decouple_cross_domain_fks.sql dropped the legacy foreign keys.
	// Any future migration (00006+) must not re-introduce cross-domain FKs referencing items(id) from order or inventory.
	for _, mDir := range migrationDirs {
		entries, err := os.ReadDir(mDir)
		if err != nil {
			t.Fatalf("failed to read migrations dir %s: %v", mDir, err)
		}

		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
				continue
			}
			// Only check migrations after the decoupling migration 00005
			if strings.HasPrefix(entry.Name(), "00001_") ||
				strings.HasPrefix(entry.Name(), "00002_") ||
				strings.HasPrefix(entry.Name(), "00003_") ||
				strings.HasPrefix(entry.Name(), "00004_") ||
				strings.HasPrefix(entry.Name(), "00005_") {
				continue
			}

			content, readErr := os.ReadFile(filepath.Join(mDir, entry.Name()))
			if readErr != nil {
				t.Fatalf("failed to read migration file %s: %v", entry.Name(), readErr)
			}
			sqlText := strings.ToLower(string(content))

			if strings.Contains(sqlText, "foreign key") && strings.Contains(sqlText, "references items") {
				t.Errorf("Architecture violation in %s: new migrations must not introduce foreign key references to items table", entry.Name())
			}
		}
	}
}
