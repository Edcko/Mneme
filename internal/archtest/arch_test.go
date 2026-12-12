// Package archtest guards the dependency rule: the core performs no I/O and
// knows nothing about adapters.
package archtest

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/Edcko/Mneme"

// corePackages may import only the standard library and each other.
var corePackages = []string{"graph", "extract", "ingest", "query"}

func TestCoreImportsOnlyTheStandardLibraryAndItself(t *testing.T) {
	allowed := map[string]bool{}
	for _, p := range corePackages {
		allowed[module+"/internal/"+p] = true
	}

	checked := 0
	for _, p := range corePackages {
		dir := filepath.Join("..", p)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", path, err)
			}
			checked++
			for _, spec := range file.Imports {
				imported, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					t.Fatalf("import path in %s: %v", path, err)
				}
				// A standard library path has no dot in its first element.
				first, _, _ := strings.Cut(imported, "/")
				if !strings.Contains(first, ".") || allowed[imported] {
					continue
				}
				t.Errorf("%s imports %s; the core may import only the standard library and %v", path, imported, corePackages)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no core source files were checked")
	}
}
