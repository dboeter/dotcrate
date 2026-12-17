package main

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/manifest"
)

//go:embed scaffold/sources.yml
var sourcesYML string

// configPaths and manifest.MachineFiles mark a directory that already holds a config; init
// refuses to write into one.
var configPaths = []string{"skills", "agents", "hooks", "upstream", "sources.yml", "install.yml"}

// initRepo scaffolds the smallest config `dotcrate install` accepts in dir: it
// installs nothing until the user adds a component or a source.
func initRepo(dir, home string) error {
	var present []string
	for _, p := range slices.Concat(configPaths, manifest.MachineFiles) {
		if _, err := os.Lstat(filepath.Join(dir, p)); err == nil {
			present = append(present, p)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if len(present) > 0 {
		return fmt.Errorf("init: %s already exists; refusing to overwrite", strings.Join(present, ", "))
	}
	for _, t := range components.Types {
		if err := os.MkdirAll(filepath.Join(dir, t.Dir()), 0o755); err != nil {
			return err
		}
	}
	for name, content := range map[string]string{
		"skills/.gitkeep": "",
		"agents/.gitkeep": "",
		"hooks/.gitkeep":  "",
		"sources.yml":     sourcesYML,
		"install.yml":     installYML(home),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// installYML targets the runtimes installed under home, selecting all
// of each component type the runtime supports and no other (selecting
// an unsupported type fails the plan). The others stay as comments, so
// enabling one later is uncommenting its lines.
func installYML(home string) string {
	var b strings.Builder
	b.WriteString("# install.yml — what goes into which runtime, under what name.\nruntimes:\n")
	for _, rt := range adapters.Runtimes() {
		indent := "    "
		if rt.Installed(home) {
			fmt.Fprintf(&b, "  %s:\n", rt.Name)
		} else {
			indent = "  #   "
			fmt.Fprintf(&b, "  # %s: (not found at ~/%s)\n", rt.Name, filepath.ToSlash(rt.Marker))
		}
		for _, t := range rt.Types {
			if t == components.Hook {
				// a hook runs code on every matching event: selecting
				// hooks is a choice the user makes, not a default
				fmt.Fprintf(&b, "%s# %s: all\n", indent, t.Dir())
				continue
			}
			fmt.Fprintf(&b, "%s%s: all\n", indent, t.Dir())
		}
	}
	return b.String()
}
