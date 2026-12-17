package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestFailureMatrixCellsHaveFixtures keeps the failure matrix in
// docs/architecture/README.md honest. Every row names a fixture whose "// matrix: <outcome>" line,
// written directly above its func next to the assertions, matches the
// row's outcome; every marked fixture appears in the table.
func TestFailureMatrixCellsHaveFixtures(t *testing.T) {
	root := filepath.Join("..", "..")
	doc, err := os.ReadFile(filepath.Join(root, "docs", "architecture", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(doc), "<!-- failure-matrix:start -->")
	table, _, ok2 := strings.Cut(rest, "<!-- failure-matrix:end -->")
	if !ok || !ok2 {
		t.Fatal("architecture README has no failure-matrix markers")
	}

	tests := map[string]bool{}
	marked := map[string]string{} // fixture -> declared outcome
	decl := regexp.MustCompile(`(?m)^func (Test\w+)\(`)
	marker := regexp.MustCompile(`(?m)^// matrix: (\w+)\nfunc (Test\w+)\(`)
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// node_modules: npm packages can ship Go test files of their own
		if d.IsDir() && (d.Name() == "upstream" || d.Name() == ".git" || d.Name() == "node_modules") {
			return fs.SkipDir
		}
		if strings.HasSuffix(path, "_test.go") {
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, m := range decl.FindAllStringSubmatch(string(src), -1) {
				tests[m[1]] = true
			}
			for _, m := range marker.FindAllStringSubmatch(string(src), -1) {
				marked[m[2]] = m[1]
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	outcome := regexp.MustCompile(`^(block|warn|leave|proceed)\b`)
	rows := 0
	inTable := map[string]bool{}
	for _, line := range strings.Split(table, "\n") {
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		if len(cells) != 4 || strings.HasPrefix(strings.TrimSpace(cells[0]), "---") ||
			strings.TrimSpace(cells[0]) == "Command" {
			continue
		}
		rows++
		o := outcome.FindString(strings.TrimSpace(cells[2]))
		if o == "" {
			t.Errorf("row %q: outcome is not block, warn, leave, or proceed", line)
		}
		name := strings.Trim(strings.TrimSpace(cells[3]), "`")
		inTable[name] = true
		switch {
		case !tests[name]:
			t.Errorf("row %q: fixture %q is not a test function in this repo", line, name)
		case marked[name] != o:
			t.Errorf("row %q: fixture %s declares \"// matrix: %s\", table says %q", line, name, marked[name], o)
		}
	}
	for name := range marked {
		if !inTable[name] {
			t.Errorf("fixture %s carries a matrix marker but no table row names it", name)
		}
	}
	if rows == 0 {
		t.Fatal("failure matrix has no rows")
	}
}
