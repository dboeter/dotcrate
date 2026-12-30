package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
	"github.com/dboeter/dotcrate/internal/tui"
)

// addArgs is dotcrate add's command line: add [<url>|<source>] [--ref R]
// [--name N] [--pick P,...]. An empty url lists the sources.
type addArgs struct {
	url, ref, name string
	picks          []string
}

// parseAdd reads the arguments after "add"; flags may come before or
// after the URL.
func parseAdd(args []string) (addArgs, error) {
	var a addArgs
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&a.ref, "ref", "", "")
	fs.StringVar(&a.name, "name", "", "")
	pick := fs.String("pick", "", "")
	var rest []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return a, err
		}
		if fs.NArg() == 0 {
			break
		}
		rest = append(rest, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if len(rest) > 1 {
		return a, errors.New("takes one repository URL or source name")
	}
	if len(rest) == 1 {
		a.url = rest[0]
	}
	if a.url == "" && (a.ref != "" || a.name != "" || *pick != "") {
		return a, errors.New("--ref, --name and --pick need a repository URL or source name")
	}
	for _, p := range strings.Split(*pick, ",") {
		if p = strings.TrimSpace(p); p != "" {
			a.picks = append(a.picks, p)
		}
	}
	return a, nil
}

// addCommand browses a repository and vendors the picked components
// through the facade, which takes the repo lock itself (so, like tui,
// it is not wrapped in one). With no argument it lists the sources; an
// argument naming a declared source browses that source again at its
// pin (a name wins over a URL or path that happens to match); with no
// picks it opens the TUI's add overlay on a terminal and lists the
// candidates otherwise.
func addCommand(a addArgs, interactive bool) command {
	return func(cfg plan.Config, home string) error {
		s, err := app.Load(cfg.RepoRoot, home)
		if err != nil {
			return err
		}
		if a.url == "" {
			printLines(sourceLines(s))
			return nil
		}
		source := ""
		if slices.ContainsFunc(s.Sources(), func(src app.SourceView) bool { return src.Name == a.url }) {
			if a.ref != "" {
				return fmt.Errorf("%s is a declared source, browsed at its pin; move its pin with dotcrate update %s --ref %s, then browse it again", a.url, a.url, a.ref)
			}
			source = a.url
		}
		if len(a.picks) == 0 && interactive {
			if source != "" {
				return tui.RunAddSource(s, tui.Options{Approval: interactive}, source, a.name)
			}
			return tui.RunAdd(s, tui.Options{Approval: interactive}, a.url, a.ref, a.name)
		}
		var b app.BrowseView
		if source != "" {
			b, err = s.BrowseSource(context.Background(), source)
		} else {
			b, err = s.Browse(context.Background(), a.url, a.ref)
		}
		if err != nil {
			return err
		}
		if len(a.picks) == 0 {
			printLines(candidateLines(b))
			return nil
		}
		paths, err := pickPaths(b, a.picks)
		if err != nil {
			return err
		}
		plan, err := s.PlanAdd(b, a.name, paths)
		if err != nil {
			return err
		}
		for _, l := range plan {
			how := "new source " + l.Source
			if l.Extends {
				how = "extends " + l.Source
			}
			fmt.Println(textfmt.EscapeLine(l.Path + ": " + how))
		}
		// the first Ctrl-C undoes the add and cleans up, a second one kills
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		context.AfterFunc(ctx, stop)
		rep, err := s.Add(ctx, b, a.name, paths)
		for _, c := range rep.Changes {
			fmt.Println(textfmt.EscapeLine(changeLine(c)))
		}
		if err != nil {
			return err
		}
		for _, f := range rep.Findings {
			fmt.Println(textfmt.EscapeLine(strings.Join([]string{f.Level, f.Gate, f.Path, f.Message}, "|")))
		}
		errs := rep.Errors()
		fmt.Printf("added %d component(s) from %s at %s\n", len(paths), textfmt.EscapeLine(b.URL), textfmt.Short(b.Commit))
		if errs > 0 {
			// the source is added; the operator fixes the gate (an
			// override, say) rather than redoing the add
			return fmt.Errorf("check reports %d error(s) above; fix them before dotcrate install", errs)
		}
		fmt.Println("review and approve each new component with dotcrate review, then run dotcrate install")
		return nil
	}
}

// pickPaths maps each pick, a candidate path or a candidate name that
// only one candidate has, to its path.
func pickPaths(b app.BrowseView, picks []string) ([]string, error) {
	var out, missing []string
	for _, p := range picks {
		var match []string
		for _, c := range b.Candidates {
			if c.Path == p {
				match = []string{c.Path}
				break
			}
			if c.Name == p {
				match = append(match, c.Path)
			}
		}
		switch len(match) {
		case 0:
			missing = append(missing, strconv.Quote(p))
		case 1:
			i := slices.IndexFunc(b.Candidates, func(c app.CandidateView) bool { return c.Path == match[0] })
			if v := b.Candidates[i].Vendored; v != "" {
				return nil, fmt.Errorf("%s is already vendored in %s", textfmt.EscapeLine(match[0]), v)
			}
			if !slices.Contains(out, match[0]) {
				out = append(out, match[0])
			}
		default:
			return nil, fmt.Errorf("%q names %s; pick by path", p, textfmt.EscapeLine(strings.Join(match, " and ")))
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("%s has no candidate %s; dotcrate add %s lists them", b.URL, strings.Join(missing, ", "), b.URL)
	}
	return out, nil
}

// candidateLines is the listing dotcrate add prints when nothing is picked.
func candidateLines(b app.BrowseView) []string {
	out := []string{fmt.Sprintf("%s at %s (%s); picks that fit no existing source become source %s", b.URL, b.Ref, textfmt.Short(b.Commit), b.Name)}
	if b.Source != "" {
		out[0] = fmt.Sprintf("%s (%s) at its pin %s; run dotcrate update first to see newer upstream components; picks that fit no existing entry become source %s",
			b.Source, b.URL, textfmt.Short(b.Commit), b.Name)
	} else if len(b.Vendored) > 0 {
		out = append(out, "already vendored from this URL as: "+strings.Join(b.Vendored, ", ")+"; picks that fit them extend them")
	}
	if len(b.Candidates) == 0 {
		return append(out, "no "+app.ComponentKinds+" found")
	}
	for _, c := range b.Candidates {
		line := fmt.Sprintf("%-7s %s", c.Type, c.Path)
		if c.Path != c.Name && !strings.HasSuffix(c.Path, "/"+c.Name) && !strings.HasSuffix(c.Path, "/"+c.Name+".md") {
			line += " (" + c.Name + ")"
		}
		if c.Problem != "" {
			line += "  ✗ " + c.Problem
		} else if c.Vendored != "" {
			line += "  (vendored in " + c.Vendored + ")"
		} else if c.Description != "" {
			line += "  " + textfmt.FirstLine(c.Description, 80)
		}
		out = append(out, line)
	}
	arg := b.URL
	if b.Source != "" {
		arg = b.Source
	}
	return append(out, fmt.Sprintf("vendor some with: dotcrate add %s --pick <path>[,<path>...]", arg))
}

// sourceLines lists the declared sources: what bare dotcrate add prints.
func sourceLines(s *app.Session) []string {
	count := map[string]int{}
	for _, c := range s.Components() {
		count[c.Origin]++
	}
	var out []string
	seen := map[string]bool{}
	for _, src := range s.Sources() {
		if seen[src.Name] {
			continue
		}
		seen[src.Name] = true
		out = append(out, fmt.Sprintf("%-32s %s  %s @ %s  %s", src.Name, src.URL, src.Ref, textfmt.Short(src.Pin), textfmt.Plural(count[src.Name], "component")))
	}
	if len(out) == 0 {
		return []string{"no sources yet: dotcrate add <git-url> lists a repository's components"}
	}
	return append(out, "browse one again to vendor more: dotcrate add <source>")
}

// changeLine prints a change report line as fetch and lock do.
func changeLine(c app.ChangeView) string {
	if c.Kind == "pin" {
		return strings.Join([]string{c.Kind, c.Path, c.Old, c.New}, "|")
	}
	return c.Kind + "|" + c.Path
}
