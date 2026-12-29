package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/history"
	"github.com/dboeter/dotcrate/internal/manifest"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// ErrVendored: Add refuses a candidate already in upstream/.
var ErrVendored = errors.New("already vendored")

// CandidateView is one component found in a remote repository before
// it is vendored. Path is slash-separated and relative to the repository
// ("." when the repository is one skill). Problem says why it cannot be
// picked; Vendored names the source that already holds it. Either one
// makes it unpickable.
type CandidateView struct {
	Type                                      ComponentType
	Name, Path, Description, Preview, Problem string
	Vendored                                  string
}

// ComponentKinds names what a browse lists, for the CLI's and the TUI's
// message when a repository has none of them.
const ComponentKinds = "skills, agent definitions or hook components"

// BrowseView is a remote repository's candidates at one commit. Source
// is the declared source browsed again (BrowseSource), empty for a new
// URL. Name suggests an unused source name for picks no existing entry
// can take; Vendored names sources sources.yml already takes from the
// same URL.
type BrowseView struct {
	URL, Ref, Commit, Name, Source string
	Candidates                     []CandidateView
	Vendored                       []string
}

// AddLine is one pick in what Add would do: extend Source's entries, or
// create Source.
type AddLine struct {
	Path, Source string
	Extends      bool
}

// Browse shallow-clones ref of the repository at url (empty: its
// default branch) into a temp directory, lists its candidates with
// their previews, marks those already under upstream/, and removes the
// clone. It writes nothing and takes no lock.
func (s *Session) Browse(ctx context.Context, url, ref string) (BrowseView, error) {
	return s.browse(ctx, url, ref)
}

// BrowseSource browses a declared source again at the commit
// dotcrate.lock pins it to, so picks extend its entries without moving
// the pin; components added upstream since need dotcrate update first. Every entry
// of the source must be pinned, at one commit.
func (s *Session) BrowseSource(ctx context.Context, source string) (BrowseView, error) {
	var entries []manifest.Source
	for _, src := range s.sources {
		if src.Name == source {
			entries = append(entries, src)
		}
	}
	if len(entries) == 0 {
		return BrowseView{}, fmt.Errorf("sources.yml declares no source %q", source)
	}
	pin := ""
	for _, e := range entries {
		p, ok := s.pins["upstream/"+e.ContentPath]
		switch {
		case !ok || p == "":
			return BrowseView{}, fmt.Errorf("upstream/%s has no pin in %s; run dotcrate update first", e.ContentPath, manifest.LockName)
		case pin != "" && p != pin:
			return BrowseView{}, fmt.Errorf("the entries of %s are pinned at different commits; run dotcrate update first", source)
		}
		pin = p
	}
	if entries[0].URL == "" {
		return BrowseView{}, fmt.Errorf("source %s has no git URL", source)
	}
	b, err := s.browse(ctx, entries[0].URL, pin)
	if err != nil {
		return BrowseView{}, err
	}
	b.Ref, b.Source = entries[0].Ref, source
	return b, nil
}

func (s *Session) browse(ctx context.Context, url, ref string) (BrowseView, error) {
	tree, err := fetch.Preview(ctx, url, ref)
	if err != nil {
		return BrowseView{}, err
	}
	defer tree.Close()
	found, err := components.Scan(tree.Dir, path.Base(strings.TrimSuffix(strings.TrimRight(url, "/"), ".git")))
	if err != nil {
		return BrowseView{}, err
	}
	name, err := s.unusedName(components.SourceName(url))
	if err != nil {
		return BrowseView{}, err
	}
	b := BrowseView{URL: url, Ref: tree.Ref, Commit: tree.Commit, Name: name}
	for _, c := range found {
		b.Candidates = append(b.Candidates, CandidateView{
			Type: typeOf(c.Type), Name: c.Name, Path: c.Path,
			Description: c.Description, Preview: c.Preview, Problem: c.Problem,
			Vendored: s.vendoredAs(url, c),
		})
	}
	for _, src := range s.sources {
		if src.URL == url && !slices.Contains(b.Vendored, src.Name) {
			b.Vendored = append(b.Vendored, src.Name)
		}
	}
	return b, nil
}

// vendoredAs names the source whose files already hold c: where c would
// land through each entry taking the same URL exists on disk. It goes by
// location, not name, so a wildcard include counts and two candidates
// of one name in different directories stay apart.
func (s *Session) vendoredAs(url string, c components.Candidate) string {
	for _, e := range s.sources {
		if e.URL != url {
			continue
		}
		var land string
		switch {
		case c.Path == ".":
			if e.NewRootPath != "" || len(e.IncludePaths) > 0 || strings.Count(e.ContentPath, "/") != 2 {
				continue
			}
			land = e.ContentPath
		case e.NewRootPath != "":
			rest, ok := strings.CutPrefix(c.Path, e.NewRootPath+"/")
			if !ok {
				continue
			}
			land = e.ContentPath + "/" + rest
		default:
			land = e.ContentPath + "/" + c.Path
		}
		p := filepath.Join(s.repo, "upstream", filepath.FromSlash(land))
		if c.Type == components.Skill {
			p = filepath.Join(p, "SKILL.md")
		}
		if _, err := os.Lstat(p); err == nil {
			return e.Name
		}
	}
	return ""
}

// undoTimeout bounds the fetch that undoes a failed add.
const undoTimeout = 2 * time.Minute

// unusedName is base, or base-2, base-3, … : the first name neither
// sources.yml nor upstream/ uses.
func (s *Session) unusedName(base string) (string, error) {
	for i := 1; ; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		if slices.ContainsFunc(s.sources, func(src manifest.Source) bool { return src.Name == name }) {
			continue
		}
		// only "absent" frees a name: any other error (an unreadable
		// upstream/) would repeat for every suffix
		_, err := os.Lstat(filepath.Join(s.repo, "upstream", name))
		if errors.Is(err, fs.ErrNotExist) {
			return name, nil
		}
		if err != nil {
			return "", err
		}
	}
}

// addPlan is what Add writes: globs appended to existing entries, new
// content entries, and the picks behind them.
type addPlan struct {
	hosted   map[string][]string // content path → globs
	contents []manifest.Content
	picks    []components.Candidate
	lines    []AddLine
}

// PlanAdd says, per pick, whether Add extends an existing source (an
// entry at the browsed commit whose layout fits) or creates source name
// (empty: b's suggestion). It writes nothing; Add refuses what it
// refuses.
func (s *Session) PlanAdd(b BrowseView, name string, paths []string) ([]AddLine, error) {
	p, err := s.planAdd(b, name, paths)
	return p.lines, err
}

func (s *Session) planAdd(b BrowseView, name string, paths []string) (addPlan, error) {
	var p addPlan
	if name == "" {
		name = b.Name
	}
	if len(paths) == 0 {
		return p, errors.New("pick at least one component")
	}
	for _, path := range paths {
		i := slices.IndexFunc(b.Candidates, func(c CandidateView) bool { return c.Path == path })
		if i < 0 {
			return p, fmt.Errorf("%s is not a candidate of %s", textfmt.EscapeLine(path), b.URL)
		}
		c := b.Candidates[i]
		if c.Vendored != "" {
			return p, fmt.Errorf("%s is in upstream/%s: %w", textfmt.EscapeLine(path), c.Vendored, ErrVendored)
		}
		t, _ := c.Type.internal()
		p.picks = append(p.picks, components.Candidate{Type: t, Name: c.Name, Path: c.Path, Problem: c.Problem})
	}
	// only entries at the browsed commit can take more: the new files
	// must come from the commit their siblings are pinned at
	var hosts []manifest.Source
	for _, e := range s.sources {
		if e.URL == b.URL && s.pins["upstream/"+e.ContentPath] == b.Commit {
			hosts = append(hosts, e)
		}
	}
	hosted, hostOf, rest, err := components.Hosts(p.picks, hosts)
	if err != nil {
		return p, err
	}
	p.hosted = hosted
	var sourceOf map[string]string
	if len(rest) > 0 {
		if p.contents, sourceOf, err = components.Contents(name, b.URL, b.Ref, rest); err != nil {
			return p, err
		}
	}
	// A taken name is refused here, before an add job starts, so it does
	// not cost a browse (the job drops the browse result). Add checks
	// again under the repo lock: this check takes no lock.
	for _, c := range p.contents {
		origin, _, _ := strings.Cut(c.Path, "/")
		if slices.ContainsFunc(s.sources, func(e manifest.Source) bool { return e.Name == origin }) {
			return p, fmt.Errorf("sources.yml already declares source %q; pick another name", origin)
		}
		if _, err := os.Lstat(filepath.Join(s.repo, "upstream", origin)); err == nil {
			return p, fmt.Errorf("upstream/%s already exists; pick another name", origin)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return p, err
		}
	}
	for _, c := range p.picks {
		if host, ok := hostOf[c.Path]; ok {
			origin, _, _ := strings.Cut(host, "/")
			p.lines = append(p.lines, AddLine{Path: c.Path, Source: origin, Extends: true})
		} else {
			p.lines = append(p.lines, AddLine{Path: c.Path, Source: sourceOf[c.Path]})
		}
	}
	return p, nil
}

// Add vendors the candidates of b at paths. A pick an existing entry at
// b.Commit can take (same URL, same pin, a layout that fits) becomes one
// more includePaths glob on that entry, so no origin, override, or pin
// changes; the rest become source name (empty: b's suggestion), pinned
// at b.Commit in dotcrate.lock. Then it runs fetch, so what was browsed
// is what lands in upstream/ and no other pin moves (lock would
// re-resolve every ref; ADR 0007). It refuses with ErrUnsaved while
// edits are staged and with ErrVendored for a candidate already in
// upstream/, holds the repo lock exclusively, and refuses a new name
// sources.yml or upstream/ already uses. If the fetch fails, both
// manifests get their previous bytes back. Afterwards it checks that
// discovery finds every pick and runs check, whose findings the report
// carries (an add can succeed and still fail a gate), then re-reads the
// config.
func (s *Session) Add(ctx context.Context, b BrowseView, name string, paths []string) (Report, error) {
	rep := Report{Verb: "add"}
	if len(s.Dirty()) > 0 {
		return rep, ErrUnsaved
	}
	p, err := s.planAdd(b, name, paths)
	if err != nil {
		return rep, err
	}
	var runErr error
	err = s.withLock(flock.Acquire, func() error {
		runErr = s.add(ctx, b.Commit, p, &rep)
		return s.reload()
	})
	if runErr != nil {
		rep.Failed = true
		return rep, runErr
	}
	return rep, err
}

func (s *Session) add(ctx context.Context, commit string, p addPlan, rep *Report) (err error) {
	srcPath, lockPath := filepath.Join(s.repo, "sources.yml"), manifest.LockPath(s.repo)
	origSrc, err := readOptional(srcPath)
	if err != nil {
		return err
	}
	if !bytes.Equal(origSrc, s.origSources) || (origSrc == nil) != (s.origSources == nil) {
		return fmt.Errorf("sources.yml: %w", ErrChangedOnDisk)
	}
	origLock, err := readOptional(lockPath)
	if err != nil {
		return err
	}
	// the plan chose hosts by the pins as loaded; a lock run since may
	// have moved them, and vendir would fetch the picks at the new pin
	if disk, err := manifest.LoadLockPins(s.repo); err != nil {
		return err
	} else if !maps.Equal(disk, s.pins) {
		return fmt.Errorf("%s: %w", manifest.LockName, ErrChangedOnDisk)
	}
	origins := map[string]bool{}
	for cp := range p.hosted {
		origin, _, _ := strings.Cut(cp, "/")
		origins[origin] = true
	}
	for _, c := range p.contents {
		origin, _, _ := strings.Cut(c.Path, "/")
		origins[origin] = true
		if _, err := os.Lstat(filepath.Join(s.repo, "upstream", origin)); err == nil {
			return fmt.Errorf("upstream/%s already exists; pick another name", origin)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	// fetch is vendir --locked: every source already declared needs a pin
	for _, src := range s.sources {
		if _, ok := s.pins["upstream/"+src.ContentPath]; !ok {
			return fmt.Errorf("source %s has no pin in %s; run dotcrate update first", src.Name, manifest.LockName)
		}
	}
	nextSrc, nextLock := origSrc, origLock
	if len(p.hosted) > 0 {
		if nextSrc, err = manifest.AddIncludePaths(nextSrc, p.hosted); err != nil {
			return err
		}
	}
	// fetch keeps the lock's bytes when no pin moved; a new source's pins
	// are dotcrate's sha-only entries, which vendir's own lock must replace
	sync := fetch.FetchContext
	if len(p.contents) > 0 {
		if nextSrc, err = manifest.AddContents(nextSrc, p.contents); err != nil {
			return err
		}
		add := map[string]string{}
		for _, c := range p.contents {
			add[c.Path] = commit
		}
		if nextLock, err = manifest.AddLockPins(origLock, add); err != nil {
			return err
		}
		sync = fetch.FetchAddedContext
	}
	restore := func() error {
		return errors.Join(restoreFile(srcPath, origSrc), restoreFile(lockPath, origLock))
	}
	// from here on the add changes files, so its outcome is recorded
	rec := s.record(history.Add, "", slices.Sorted(maps.Keys(origins))...)
	rec.Proposed = map[string]string{}
	for _, c := range p.contents {
		rec.Proposed[c.Path] = commit
	}
	for cp := range p.hosted {
		rec.Proposed[cp] = commit
	}
	defer func() { err = finish(rec, rep, err) }()
	if err := writeAtomic(srcPath, nextSrc); err != nil {
		return errors.Join(err, restore())
	}
	if !bytes.Equal(nextLock, origLock) {
		if err := writeAtomic(lockPath, nextLock); err != nil {
			return errors.Join(err, restore())
		}
	}
	// undo puts back the manifests, removes each new source's directory
	// (absent before, checked above) and fetches upstream/ back to what
	// the manifests pin. The sync can fail after vendir wrote upstream/
	// (keeping a snapshot, hashing the tree), so a fetch error undoes too.
	undo := func(err error) error {
		rep.Changes = nil // undone; reporting them would claim files that are gone
		if rerr := restore(); rerr != nil {
			return fmt.Errorf("%w; restoring sources.yml and the lock file also failed: %w", err, rerr)
		}
		for _, c := range p.contents {
			origin, _, _ := strings.Cut(c.Path, "/")
			if rerr := os.RemoveAll(filepath.Join(s.repo, "upstream", origin)); rerr != nil {
				return fmt.Errorf("%w; removing upstream/%s failed: %w", err, origin, rerr)
			}
		}
		// the undo outlives a cancel of the add (often its cause), bounded
		// so an unreachable remote cannot hang it
		uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), undoTimeout)
		defer cancel()
		if _, ferr := fetch.FetchContext(uctx, s.repo, core.SnapshotDir(s.home, s.repo)); ferr != nil {
			return fmt.Errorf("%w; sources.yml and the lock file are as they were, but fetching upstream/ back failed (delete the half-written upstream/<source> directories, then run dotcrate install, which fetches them): %w", err, ferr)
		}
		return fmt.Errorf("%w; nothing was added", err)
	}
	if err := s.sync(ctx, sync, rep); err != nil {
		return undo(err)
	}
	rec.Step = history.StepVerify
	found, err := components.Discover(s.repo)
	if err != nil {
		return err
	}
	var missing []string
	for _, c := range p.picks {
		if !slices.ContainsFunc(found, func(d components.Component) bool {
			return d.Type == c.Type && d.Name == c.Name && origins[d.Origin]
		}) {
			missing = append(missing, c.Path)
		}
	}
	if len(missing) > 0 {
		return undo(fmt.Errorf("the fetch vendored nothing for %s", strings.Join(missing, ", ")))
	}
	// a pick can vendor cleanly and still fail a gate (an installed name
	// another component has): report every finding now, not at install.
	// The add itself is done, so a check that cannot run is reported.
	findings, err := check.Run(plan.Config{RepoRoot: s.repo}, s.home)
	if err != nil {
		rep.Lines = append(rep.Lines, "check could not run: "+err.Error())
		return nil
	}
	rep.Findings = findingViews(findings)
	return nil
}

// restoreFile puts back data as path's content, or removes path when
// data is nil (the file did not exist).
func restoreFile(path string, data []byte) error {
	if data == nil {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return writeAtomic(path, data)
}
