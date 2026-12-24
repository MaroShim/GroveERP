package test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(abs, "go.mod")); err != nil {
		t.Fatalf("could not locate go.mod at %s: %v", abs, err)
	}
	return abs
}

func walkNonTestGoFiles(t *testing.T, rootDir string, fn func(path string, fset *token.FileSet, f *ast.File)) {
	t.Helper()
	if _, err := os.Stat(rootDir); os.IsNotExist(err) {
		return
	}
	fset := token.NewFileSet()
	err := filepath.WalkDir(rootDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, parseErr := parser.ParseFile(fset, path, nil, 0)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", path, parseErr)
		}
		fn(path, fset, f)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", rootDir, err)
	}
}

// TestArch_LayerDependencies enforces the package dependency DAG across GroveERP
// so lower-level foundation packages never import higher-level domain, bridge, or gateway packages.
func TestArch_LayerDependencies(t *testing.T) {
	root := repoRoot(t)

	rules := []struct {
		dir       string
		forbidden []string
	}{
		{
			dir: "internal/apperror",
			forbidden: []string{
				"grove/internal/db", "grove/internal/cache", "grove/internal/event",
				"grove/internal/bridge", "grove/services/", "grove/gateway/",
			},
		},
		{
			dir: "internal/id",
			forbidden: []string{
				"grove/internal/db", "grove/internal/cache", "grove/internal/event",
				"grove/internal/bridge", "grove/services/", "grove/gateway/",
			},
		},
		{
			dir: "internal/money",
			forbidden: []string{
				"grove/internal/db", "grove/internal/cache", "grove/internal/event",
				"grove/internal/bridge", "grove/services/", "grove/gateway/",
			},
		},
		{
			dir: "internal/db",
			forbidden: []string{
				"grove/internal/bridge", "grove/services/", "grove/gateway/",
			},
		},
		{
			dir: "internal/cache",
			forbidden: []string{
				"grove/internal/bridge", "grove/services/", "grove/gateway/",
			},
		},
		{
			dir: "internal/event",
			forbidden: []string{
				"grove/services/", "grove/gateway/",
			},
		},
		{
			dir: "internal/l10n",
			forbidden: []string{
				"grove/internal/bridge", "grove/services/", "grove/gateway/",
			},
		},
		{
			dir: "services",
			forbidden: []string{
				"grove/internal/bridge", "grove/gateway/",
			},
		},
		{
			dir: "internal/bridge",
			forbidden: []string{
				"grove/gateway/",
			},
		},
	}

	for _, rule := range rules {
		base := filepath.Join(root, rule.dir)
		walkNonTestGoFiles(t, base, func(path string, _ *token.FileSet, f *ast.File) {
			rel, _ := filepath.Rel(root, path)
			for _, imp := range f.Imports {
				impPath, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					continue
				}
				for _, bad := range rule.forbidden {
					if impPath == bad || strings.HasPrefix(impPath, bad) {
						t.Errorf("[ArchDAG] %s imports forbidden higher-layer package %q", rel, impPath)
					}
				}
			}
		})
	}
}

// TestArch_NoFailOpenOrShellInjection scans production Go code for:
//  1. Discarded crypto/rand.Read errors (`_, _ = rand.Read`).
//  2. Raw shell command invocations (`exec.Command("sh", "-c", ...)` or `"bash", "-c"`).
func TestArch_NoFailOpenOrShellInjection(t *testing.T) {
	root := repoRoot(t)

	for _, dir := range []string{"internal", "services", "gateway", "cmd"} {
		walkNonTestGoFiles(t, filepath.Join(root, dir), func(path string, fset *token.FileSet, f *ast.File) {
			rel, _ := filepath.Rel(root, path)
			ast.Inspect(f, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.AssignStmt:
					if len(node.Rhs) != 1 || len(node.Lhs) != 2 {
						return true
					}
					call, ok := node.Rhs[0].(*ast.CallExpr)
					if !ok {
						return true
					}
					sel, ok := call.Fun.(*ast.SelectorExpr)
					if !ok || sel.Sel.Name != "Read" {
						return true
					}
					id, ok := sel.X.(*ast.Ident)
					if !ok || id.Name != "rand" {
						return true
					}
					if blank, ok := node.Lhs[1].(*ast.Ident); ok && blank.Name == "_" {
						pos := fset.Position(node.Pos())
						t.Errorf("[FailClosed/ExplicitError] %s:%d discards rand.Read error", rel, pos.Line)
					}
				case *ast.CallExpr:
					sel, ok := node.Fun.(*ast.SelectorExpr)
					if !ok || sel.Sel.Name != "Command" {
						return true
					}
					id, ok := sel.X.(*ast.Ident)
					if !ok || id.Name != "exec" || len(node.Args) < 2 {
						return true
					}
					if lit0, ok := node.Args[0].(*ast.BasicLit); ok {
						cmdName, _ := strconv.Unquote(lit0.Value)
						if cmdName == "sh" || cmdName == "bash" || cmdName == "zsh" {
							if lit1, ok := node.Args[1].(*ast.BasicLit); ok {
								arg1, _ := strconv.Unquote(lit1.Value)
								if arg1 == "-c" {
									pos := fset.Position(node.Pos())
									t.Errorf("[ExecveSafety] %s:%d invokes raw shell %q -c", rel, pos.Line, cmdName)
								}
							}
						}
					}
				}
				return true
			})
		})
	}
}
