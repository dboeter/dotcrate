package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"
)

// Errors lists every exported Err variable this package declares, and
// nothing twice: the GUI's error table is tested against the list, so a
// sentinel missing here would reach the page without a code.
func TestErrorsListsEverySentinel(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var declared []string
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), e.Name(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.VAR {
				continue
			}
			for _, spec := range gen.Specs {
				for _, name := range spec.(*ast.ValueSpec).Names {
					if strings.HasPrefix(name.Name, "Err") && name.Name != "Errors" {
						declared = append(declared, name.Name)
					}
				}
			}
		}
	}
	slices.Sort(declared)
	byName := map[string]error{
		"ErrLocked": ErrLocked, "ErrUnsaved": ErrUnsaved, "ErrChangedOnDisk": ErrChangedOnDisk,
		"ErrTagsChanged":  ErrTagsChanged,
		"ErrNotAdoptable": ErrNotAdoptable, "ErrNotRestorable": ErrNotRestorable, "ErrVendored": ErrVendored,
		"ErrDigestChanged": ErrDigestChanged, "ErrUnknownReview": ErrUnknownReview,
		"ErrUnknownUpdate": ErrUnknownUpdate, "ErrStaleUpdate": ErrStaleUpdate,
		"ErrUnknownRevision": ErrUnknownRevision,
		"ErrUpdateBlocked":   ErrUpdateBlocked, "ErrPlanChanged": ErrPlanChanged,
		"ErrNotImportable": ErrNotImportable, "ErrStaleImport": ErrStaleImport,
	}
	for _, name := range declared {
		e, ok := byName[name]
		if !ok {
			t.Errorf("%s is declared but this test does not know it: add it here and to Errors", name)
			continue
		}
		if !slices.Contains(Errors, e) {
			t.Errorf("Errors does not list %s", name)
		}
	}
	if len(Errors) != len(declared) {
		t.Errorf("Errors has %d entries, the package declares %d sentinels: %v", len(Errors), len(declared), declared)
	}
}
