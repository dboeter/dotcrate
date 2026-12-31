package history

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/manifest"
)

// Recorder writes what one run really did to each source: it reads the
// pins and files before and after, so a run that failed halfway is
// recorded by its effects and not by its intent. Start it before the run
// changes anything and call Finish when the run ended, either way, with
// the repo lock held exclusively throughout.
type Recorder struct {
	// Proposed is the exact commits the run was asked to pin, by content
	// path, when it was asked for some.
	Proposed map[string]string
	// Step is the step the run is at, which a failure is recorded under.
	// Empty is StepFetch.
	Step Step
	// Approved names the components, by ID, whose approval the run wrote
	// to the ledger.
	Approved map[string]bool
	// Records is what Finish found the run did, also when it could not
	// write that down: one for each source it changed or failed for.
	Records []Record

	repo, path, note string
	kind             Kind
	sources          []string
	before           map[string]sourceState
	err              error
}

type sourceState struct {
	ref   string // each ref of its entries, once
	pins  map[string]string
	files map[string]string
	comps map[string]string // component ID → fingerprint of its files
}

// Start reads the config at repoRoot for a run of kind over sources
// (none: every declared one). A state it cannot read does not stop the
// run; Finish reports it.
func Start(repoRoot, path string, kind Kind, note string, sources ...string) *Recorder {
	r := &Recorder{repo: repoRoot, path: path, kind: kind, sources: sources, Approved: map[string]bool{}}
	defer guard(&r.err)
	if r.note, r.err = CleanNote(note); r.err == nil {
		r.before, r.err = read(repoRoot)
	}
	return r
}

// Finish records the run, which ended with runErr: one record for each
// source it changed and, when it failed, for each source it was for. It
// returns how many it wrote. A run that succeeded and changed nothing
// leaves no record.
func (r *Recorder) Finish(runErr error) (n int, err error) {
	defer guard(&err)
	if r.err != nil {
		return 0, r.err
	}
	after, err := read(r.repo)
	if err != nil {
		return 0, errors.Join(errors.New("the config cannot be read after the run"), err)
	}
	names := slices.Clone(r.sources)
	if len(names) == 0 {
		names = slices.Collect(maps.Keys(r.before))
		for n := range after {
			if _, ok := r.before[n]; !ok {
				names = append(names, n)
			}
		}
	}
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		old, was := r.before[name]
		cur, is := after[name]
		if !was && !is && r.kind != Add {
			continue // a name sources.yml never declared: nothing to record it on
		}
		changed := !maps.Equal(old.pins, cur.pins) || !maps.Equal(old.files, cur.files) || (was && is && old.ref != cur.ref)
		rec := Record{Kind: r.kind, Outcome: Applied, Source: name, Ref: cur.ref, From: old.pins, To: cur.pins, Proposed: r.Proposed, Note: r.note}
		if was && is && old.ref != cur.ref {
			rec.RefFrom = old.ref
		}
		switch {
		case runErr == nil && !changed:
			continue
		case runErr != nil && changed:
			rec.Outcome, rec.Error = Partial, cause(r.Step, runErr)
		case runErr != nil:
			rec.Outcome, rec.Error = Failed, cause(r.Step, runErr)
		}
		rec.Components = diff(old.comps, cur.comps, r.Approved)
		r.Records = append(r.Records, rec)
	}
	return len(r.Records), Append(r.path, r.Records...)
}

// guard turns a panic while recording into an error. The run goes on and
// reports its own outcome; the panic's value is not shown, since it could
// hold anything the run handled.
func guard(err *error) {
	if recover() != nil {
		*err = errors.New("recording failed unexpectedly")
	}
}

// commit is what a lock file may name as one. vendir writes that file, so
// anything else in it stays out of the history.
var commit = regexp.MustCompile(`^[0-9a-f]{4,64}$`)

func diff(old, cur map[string]string, approved map[string]bool) []Component {
	ids := maps.Clone(old)
	if ids == nil {
		ids = map[string]string{}
	}
	maps.Copy(ids, cur)
	var out []Component
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		was, had := old[id]
		is, has := cur[id]
		c := Component{ID: id, Change: fetch.ChangeChanged, Approved: approved[id]}
		switch {
		case !had:
			c.Change = fetch.ChangeAdded
		case !has:
			c.Change = fetch.ChangeRemoved
		case was == is && !c.Approved:
			continue
		}
		out = append(out, c)
	}
	return out
}

// read is the state of every declared source in the config at root.
func read(root string) (map[string]sourceState, error) {
	sources, err := manifest.LoadSources(root)
	if err != nil {
		return nil, err
	}
	pins, err := manifest.LoadLockPins(root)
	if err != nil {
		return nil, err
	}
	found, err := components.Discover(root)
	if err != nil {
		return nil, err
	}
	out := map[string]sourceState{}
	for _, src := range sources {
		st, ok := out[src.Name]
		if !ok {
			st = sourceState{pins: map[string]string{}, comps: map[string]string{}}
			if st.files, err = fetch.TreeHashes(root, src.Name); err != nil {
				return nil, err
			}
			dir := filepath.Join(root, "upstream", src.Name)
			for _, c := range found {
				if c.Origin != src.Name {
					continue
				}
				rel, err := filepath.Rel(dir, c.Path)
				if err != nil {
					return nil, err
				}
				st.comps[c.Type.Dir()+"/"+c.Origin+"/"+c.Name] = under(st.files, filepath.ToSlash(rel))
			}
		}
		if !slices.Contains(strings.Split(st.ref, ", "), src.Ref) {
			st.ref = strings.TrimPrefix(st.ref+", "+src.Ref, ", ")
		}
		out[src.Name] = st
		if sha := pins["upstream/"+src.ContentPath]; commit.MatchString(sha) {
			st.pins[src.ContentPath] = sha
		}
	}
	return out, nil
}

// under is the files at or below rel and their hashes, as one string.
func under(files map[string]string, rel string) string {
	var b strings.Builder
	for _, p := range slices.Sorted(maps.Keys(files)) {
		if p == rel || strings.HasPrefix(p, rel+"/") {
			fmt.Fprintf(&b, "%q %s\n", p, files[p])
		}
	}
	return b.String()
}
