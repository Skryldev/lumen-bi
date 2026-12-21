// Package arch enforces the monorepo's dependency rule at test time:
//
//	domain   imports nothing (stdlib only)
//	ports    imports nothing but stdlib (+ domain types)
//	app      imports domain + ports only (stdlib, too)
//	adapters may import app/domain/ports and third parties
//
// It is deliberately implemented with plain file walking and import-block
// parsing so it stays fast and has zero dependencies.
package arch

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const modulePrefix = "github.com/lumenbi/backend/internal/"

// layerRules maps an internal package prefix to the internal packages it may
// import. Anything under internal/ not listed as allowed is a violation.
var layerRules = []struct {
	prefix string
	allow  []string
}{
	// allow entries are relative to modulePrefix (…/internal/). Domain
	// packages may import each other (all pure); they may not import ports,
	// app or adapters.
	{prefix: "internal/domain", allow: []string{"domain"}},
	{prefix: "internal/ports", allow: []string{"domain"}},
	{prefix: "internal/app", allow: []string{"domain", "ports"}},
}

func TestImportLint(t *testing.T) {
	root := filepath.Join("..", "..")
	var violations []string

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "dist", "testdata", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		pkg := relInternal(path)
		if pkg == "" {
			return nil // not under internal/
		}
		allow, governed := ruleFor(pkg)
		if !governed {
			return nil // adapters and cmd may import freely
		}
		for _, imp := range parseImports(t, path) {
			if !strings.HasPrefix(imp, modulePrefix) {
				continue // stdlib and third-party imports are not governed here
			}
			if sliceContainsPrefix(allow, modulePrefix, imp) {
				continue
			}
			violations = append(violations, path+": imports "+imp)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}

	sort.Strings(violations)
	for _, v := range violations {
		t.Error(v)
	}
}

// TestInternalNeverImportsCmd keeps the dependency direction one-way: nothing
// under internal/ may import a cmd package.
func TestInternalNeverImportsCmd(t *testing.T) {
	err := filepath.WalkDir(filepath.Join("..", "..", "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" || d.Name() == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		for _, imp := range parseImports(t, path) {
			if strings.HasPrefix(imp, modulePrefix+"cmd") || strings.Contains(imp, "/cmd/") {
				t.Errorf("%s: internal package imports %s", path, imp)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
}

func ruleFor(pkg string) (allow []string, governed bool) {
	for _, r := range layerRules {
		if pkg == r.prefix || strings.HasPrefix(pkg, r.prefix+"/") {
			return r.allow, true
		}
	}
	return nil, false
}

func sliceContainsPrefix(allow []string, modulePrefix, imp string) bool {
	for _, a := range allow {
		if imp == modulePrefix+a || strings.HasPrefix(imp, modulePrefix+a+"/") {
			return true
		}
	}
	return false
}

// relInternal converts an absolute file path to its internal-relative package
// directory ("internal/adapters/http"). Empty if outside internal/.
func relInternal(path string) string {
	i := strings.Index(path, "internal")
	if i < 0 {
		return ""
	}
	rel := path[i:]
	rel = strings.TrimSuffix(rel, filepath.Base(rel)) // drop filename
	return strings.TrimSuffix(rel, "/")
}

// parseImports extracts quoted import paths from a Go file's import blocks.
// Good enough for lint purposes and immune to go/ast version quirks.
func parseImports(t *testing.T, path string) []string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = file.Close() }() // read-only handle; close error is meaningless

	var out []string
	sc := bufio.NewScanner(file)
	inBlock := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "import ("):
			inBlock = true
		case inBlock && line == ")":
			inBlock = false
		case inBlock || strings.HasPrefix(line, "import "):
			out = append(out, extractImport(line)...)
		}
	}
	return out
}

func extractImport(line string) []string {
	line = strings.TrimSuffix(strings.TrimSpace(line), ";")
	// Drop possible package alias: `alias "path"` -> "path".
	if i := strings.LastIndex(line, " "); i >= 0 {
		line = line[i+1:]
	}
	line = strings.Trim(line, `"`)
	if line == "" || strings.ContainsAny(line, " \t") {
		return nil
	}
	return []string{line}
}
