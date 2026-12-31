package main

import (
	"cmp"
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/configdir"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
)

//go:embed scaffold/sources.yml
var sourcesYML string

// configPaths mark a directory that already holds a config or a part of one;
// init refuses to write into it.
var configPaths = []string{"skills", "agents", "hooks", "upstream", "sources.yml", "install.yml", manifest.LockName, manifest.LedgerName}

func parseInit(args []string, _ bool) (invocation, error) {
	f := newFlags("init")
	dir, err := f.parse(args, "one directory")
	return invocation{arg: dir, run: initCommand(dir, f.verbose)}, err
}

func initCommand(dir string, verbose bool) command {
	return withRepoLock(func(cfg plan.Config, home string) (screen, error) {
		at := tilde(home, cfg.RepoRoot)
		if err := initRepo(cfg.RepoRoot, home); err != nil {
			there := inUse{}
			if !errors.As(err, &there) {
				return screen{}, err
			}
			s := screen{next: []hint{{"dotcrate init <directory>", "start one elsewhere"}}}
			if verbose {
				s.add("  " + plain(err.Error()))
			}
			if configdir.HasManifest(cfg.RepoRoot) {
				s.head = answer(stopped, "Nothing created, "+at+" has a config already")
				s.next = slices.Insert(s.next, 0, hint{"dotcrate status", "what it installs"})
				s.unlessFound(dir, cfg.RepoRoot, home)
			} else { // the other commands would not use it
				s.head = answer(stopped, "Nothing created, "+at+" has "+list(there.has)+" already, but no install.yml")
			}
			return screen{}, failure{s, err}
		}
		var found []string
		for _, rt := range adapters.Runtimes() {
			if rt.Installed(home) {
				found = append(found, rt.Name)
			}
		}
		s := screen{next: []hint{
			{"dotcrate import", "copy in what they already have"},
			borrowHint,
		}}
		if len(found) > 0 {
			s.head = answer(fine, "Created "+at+" for "+list(found))
		} else {
			s.head = answer(fine, "Created "+at)
			s.add("  " + mark(attention) + " " + plain("No runtime found on this computer, name yours in install.yml"))
			s.next = s.next[1:]
		}
		s.unlessFound(dir, cfg.RepoRoot, home)
		if verbose {
			var files []text
			for _, name := range slices.Sorted(maps.Keys(scaffold(home))) {
				files = append(files, "  "+mark(added)+" "+plain(filepath.Join(at, filepath.FromSlash(name))))
			}
			s.add(files...)
		}
		return s, nil
	})
}

// unlessFound changes the next steps when the other commands would not take
// the config at repo here. dir is how the user named it.
func (s *screen) unlessFound(dir, repo, home string) {
	cwd, err := os.Getwd()
	if err != nil {
		return
	}
	userConfig, err := configdir.UserDir(home)
	if err != nil {
		return
	}
	switch found, _ := configdir.Resolve(os.Getenv, cwd, userConfig); {
	case found == repo:
	case os.Getenv(configdir.Env) != "": // it comes before the current directory
		s.add("  " + mark(attention) + " " + plain("The other commands use "+tilde(home, os.Getenv(configdir.Env))+", as "+configdir.Env+" says"))
		s.next = []hint{}
	default:
		s.next = slices.Insert(s.next, 0, hint{"cd " + word(filepath.ToSlash(cmp.Or(dir, repo)), "<directory>"), "the other commands then use it"})
	}
}

// inUse: init writes only into a folder that has none of configPaths.
type inUse struct{ has []string }

func (e inUse) Error() string {
	return strings.Join(e.has, ", ") + " already exists; refusing to overwrite"
}

// initRepo scaffolds the smallest config `dotcrate install` accepts in dir: it
// installs nothing until the user adds a component or a source.
func initRepo(dir, home string) error {
	var present []string
	for _, p := range configPaths {
		if _, err := os.Lstat(filepath.Join(dir, p)); err == nil {
			present = append(present, p)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if len(present) > 0 {
		return inUse{present}
	}
	for _, t := range components.Types {
		if err := os.MkdirAll(filepath.Join(dir, t.Dir()), 0o755); err != nil {
			return err
		}
	}
	for name, content := range scaffold(home) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// scaffold is the content of each file of a new config.
func scaffold(home string) map[string]string {
	return map[string]string{
		"skills/.gitkeep": "",
		"agents/.gitkeep": "",
		"hooks/.gitkeep":  "",
		"sources.yml":     sourcesYML,
		"install.yml":     installYML(home),
	}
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
