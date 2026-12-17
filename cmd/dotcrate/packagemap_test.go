package main

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestPackageMapMatchesImports keeps the package map in
// docs/architecture/README.md honest: its edges are exactly the
// module-internal imports of non-test code. Files are parsed rather
// than listed with go list, so an import behind a build tag for
// another platform counts too.
func TestPackageMapMatchesImports(t *testing.T) {
	root := filepath.Join("..", "..")
	doc, err := os.ReadFile(filepath.Join(root, "docs", "architecture", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	documented, err := packageMapEdges(string(doc))
	if err != nil {
		t.Fatal(err)
	}
	actual := moduleImportEdges(t, root)

	for _, e := range sortedKeys(actual) {
		if !documented[e] {
			t.Errorf("package map misses %s", e)
		}
	}
	for _, e := range sortedKeys(documented) {
		if !actual[e] {
			t.Errorf("package map shows %s, which no non-test code imports", e)
		}
	}
}

// packageMapEdges reads the mermaid block under "### Package map". A
// node is "id[path]", or a bare id that names internal/<id>. Each edge
// is returned as "from --> to" in package paths. Every line besides the
// flowchart line must be such an edge.
func packageMapEdges(doc string) (map[string]bool, error) {
	_, rest, ok := strings.Cut(doc, "### Package map")
	if !ok {
		return nil, errNoMap
	}
	_, rest, ok = strings.Cut(rest, "```mermaid\n")
	block, _, ok2 := strings.Cut(rest, "```")
	if !ok || !ok2 {
		return nil, errNoMap
	}
	node := `(\w+)(?:\[([^\]]+)\])?`
	edge := regexp.MustCompile(`^\s*` + node + `\s*-->\s*` + node + `\s*$`)
	labels := map[string]string{}
	var pairs [][2]string
	for _, line := range strings.Split(block, "\n") {
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "flowchart ") {
			continue
		}
		// Any other line must be a plain edge: a labelled, dotted, thick
		// or chained arrow would otherwise go unchecked.
		m := edge.FindStringSubmatch(line)
		if m == nil {
			return nil, mapError("package map line is not a plain \"a --> b\" edge: " + strings.TrimSpace(line))
		}
		for _, l := range [][2]string{{m[1], m[2]}, {m[3], m[4]}} {
			if l[1] != "" {
				labels[l[0]] = l[1]
			}
		}
		pairs = append(pairs, [2]string{m[1], m[3]})
	}
	path := func(id string) string {
		if l, ok := labels[id]; ok {
			return l
		}
		return "internal/" + id
	}
	edges := map[string]bool{}
	for _, p := range pairs {
		edges[path(p[0])+" --> "+path(p[1])] = true
	}
	if len(edges) == 0 {
		return nil, errNoMap
	}
	return edges, nil
}

type mapError string

func (e mapError) Error() string { return string(e) }

const errNoMap = mapError("architecture README has no package map mermaid block with edges")

// moduleImportEdges walks cmd/ and internal/ and returns each
// non-test import of another package of this module as "from --> to".
// internal/vet/vettest is left out, as the map says: only tests use it.
func moduleImportEdges(t *testing.T, root string) map[string]bool {
	t.Helper()
	mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^module\s+(\S+)`).FindSubmatch(mod)
	if m == nil {
		t.Fatal("go.mod has no module line")
	}
	prefix := string(m[1]) + "/"
	skip := func(pkg string) bool { return pkg == "internal/vet/vettest" }

	edges := map[string]bool{}
	fset := token.NewFileSet()
	for _, top := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (d.Name() == "testdata" || d.Name() == "node_modules") {
				return fs.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(root, filepath.Dir(path))
			if err != nil {
				return err
			}
			from := filepath.ToSlash(rel)
			if skip(from) {
				return nil
			}
			f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range f.Imports {
				p, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					return err
				}
				if to, ok := strings.CutPrefix(p, prefix); ok && !skip(to) {
					edges[from+" --> "+to] = true
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return edges
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
