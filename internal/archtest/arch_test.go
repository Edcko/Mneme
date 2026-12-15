// Package archtest guards the dependency rule: the core performs no I/O and
// knows nothing about adapters, and adapters know the core but not each other.
// Only the composition root in cmd/ sees everything.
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

const module = "github.com/Edcko/Mneme/v2"

// corePackages may import only the standard library and each other.
var corePackages = []string{"graph", "extract", "ingest", "query", "recall"}

func corePaths() map[string]bool {
	paths := map[string]bool{}
	for _, p := range corePackages {
		paths[module+"/internal/"+p] = true
	}
	return paths
}

// imports returns what every Go file in dir imports, keyed by file path. Test
// files count: a test that reaches into another adapter couples them too.
func imports(t *testing.T, dir string) map[string][]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	found := map[string][]string{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		found[path] = []string{}
		for _, spec := range file.Imports {
			imported, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatalf("import path in %s: %v", path, err)
			}
			found[path] = append(found[path], imported)
		}
	}
	return found
}

func TestCoreImportsOnlyTheStandardLibraryAndItself(t *testing.T) {
	core := corePaths()

	checked := 0
	for _, p := range corePackages {
		for path, imported := range imports(t, filepath.Join("..", p)) {
			checked++
			for _, imp := range imported {
				// A standard library path has no dot in its first element.
				first, _, _ := strings.Cut(imp, "/")
				if !strings.Contains(first, ".") || core[imp] {
					continue
				}
				t.Errorf("%s imports %s; the core may import only the standard library and %v", path, imp, corePackages)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no core source files were checked")
	}
}

func TestAdaptersKnowTheCoreButNotEachOther(t *testing.T) {
	core := corePaths()

	// The rule extractor implements a core port, so it is an adapter as well.
	adapters := map[string]string{
		filepath.Join("..", "extract", "rules"): module + "/internal/extract/rules",
	}
	entries, err := os.ReadDir(filepath.Join("..", "adapter"))
	if err != nil {
		t.Fatalf("read the adapters: %v", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			adapters[filepath.Join("..", "adapter", entry.Name())] = module + "/internal/adapter/" + entry.Name()
		}
	}
	if len(adapters) < 2 {
		t.Fatalf("found only %d adapters; the test is looking in the wrong place", len(adapters))
	}

	for dir, own := range adapters {
		files := imports(t, dir)
		if len(files) == 0 {
			t.Errorf("%s holds no Go files", dir)
		}
		for path, imported := range files {
			for _, imp := range imported {
				if !strings.HasPrefix(imp, module+"/") || core[imp] || imp == own {
					continue
				}
				t.Errorf("%s imports %s; an adapter may import the core %v and third parties, never another adapter", path, imp, corePackages)
			}
		}
	}
}
