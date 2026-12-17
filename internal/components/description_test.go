package components

import "testing"

func TestDescriptionOf(t *testing.T) {
	for name, tc := range map[string]struct {
		in   string
		want Description
		ok   bool
	}{
		"one line":        {"---\nname: a\ndescription: does x\n---\nbody\n", Description{"does x", 3, 3}, true},
		"CRLF":            {"---\r\nname: a\r\ndescription: does x\r\nmodel: b\r\n---\r\n", Description{"does x", 3, 3}, true},
		"folded":          {"---\ndescription: >\n  one\n  two\nname: a\n---\n", Description{"one two\n", 2, 4}, true},
		"flow mapping":    {"---\n{description: x, name: a}\n---\n", Description{"x", 2, 2}, true},
		"no frontmatter":  {"description: x\n", Description{}, false},
		"not a string":    {"---\ndescription: 3\n---\n", Description{}, false},
		"no description":  {"---\nname: a\n---\n", Description{}, false},
		"never closed":    {"---\ndescription: x\n", Description{}, false},
		"not a mapping":   {"---\n- a\n---\n", Description{}, false},
		"empty":           {"", Description{}, false},
		"in the body too": {"---\ndescription: x\n---\ndescription: y\n", Description{"x", 2, 2}, true},
	} {
		got, ok := DescriptionOf([]byte(tc.in))
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: %+v, %v; want %+v, %v", name, got, ok, tc.want, tc.ok)
		}
	}
}
