package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The released archives hold THIRD_PARTY_NOTICES, so it has to match what
// the programs contain now: a new module, or a new build of the page.
func TestNoticesAreCurrent(t *testing.T) {
	root, err := repoRoot()
	if err != nil {
		t.Fatal(err)
	}
	goroot, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(strings.TrimSpace(string(goroot)), "LICENSE")); errors.Is(err, fs.ErrNotExist) {
		t.Skip("this Go installation has no LICENSE file; Go from go.dev has one")
	}
	want, err := generate(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, output))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s is out of date; run: go run ./release/notices", output)
	}
	for _, part := range []string{
		"Go module gopkg.in/yaml.v3 ",
		"Used by dotcrate on linux, dotcrate on macos.\n", // a module that Windows does not need
		"Copyright 2009 The Go Authors.",
		"Lucent Technologies",
		"svelte - ",
		"SIL OPEN FONT LICENSE Version 1.1",
	} {
		if !bytes.Contains(want, []byte(part)) {
			t.Errorf("the notices do not hold %q", part)
		}
	}
}

func TestForeignNotices(t *testing.T) {
	const goAuthors = "// Copyright 2009 The Go Authors. All rights reserved.\n// Use of this source code is governed by a BSD-style\n// license that can be found in the LICENSE file.\n"
	for name, tc := range map[string]struct {
		src  string
		want []string
	}{
		"only the Go authors": {goAuthors + "\npackage a\n", nil},
		"a notice of others, without the text around it": {
			goAuthors + "\npackage a\n\n// The original code came with this notice.\n//\n// =====\n// Copyright 1993 Sun\n//\n// Permission to use is granted.\n// =====\n//\n// Method: a series.\n",
			[]string{"Copyright 1993 Sun\n\nPermission to use is granted."},
		},
		"others and the Go authors in one paragraph": {
			"// Copyright 1994 Lucent\n// Portions Copyright 2009 The Go Authors.\n//\n// Permission is granted.\n",
			[]string{"Copyright 1994 Lucent\nPortions Copyright 2009 The Go Authors.\n\nPermission is granted."},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := foreignNotices(tc.src); !slices.Equal(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
