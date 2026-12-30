package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/plan"
)

func testEnv(t *testing.T) (plan.Config, string) {
	t.Helper()
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	return plan.Config{RepoRoot: repo}, home
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func renderRec(cfg plan.Config, home, name string) plan.Record {
	return plan.Record{
		Kind:        "render",
		Owner:       "shared",
		Source:      filepath.Join(cfg.RepoRoot, "skills", name),
		Destination: filepath.Join(home, ".rt", "skills", name),
		Argument:    PolicyManaged,
		Renderer:    "identity",
	}
}

func backupsFor(t *testing.T, home, dest string) []string {
	t.Helper()
	dir := backupDir(home, dest)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, filepath.Join(dir, e.Name()))
	}
	sort.Strings(names)
	return names
}

func TestRenderInstallRoundTrip(t *testing.T) {
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "a.md")
	write(t, rec.Source, "v1")

	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "v1" {
		t.Fatalf("installed %q, want v1", got)
	}

	// reapplying an unchanged plan changes nothing and makes no backup
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "v1" {
		t.Fatalf("after reapply got %q", got)
	}
	if b := backupsFor(t, home, rec.Destination); len(b) != 0 {
		t.Fatalf("reapply made backups: %v", b)
	}

	// changed source: differing destination is backed up, then replaced
	write(t, rec.Source, "v2")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "v2" {
		t.Fatalf("after update got %q", got)
	}
	b := backupsFor(t, home, rec.Destination)
	if len(b) != 1 || read(t, b[0]) != "v1" {
		t.Fatalf("backup generations = %v", b)
	}

	// hand-edited destination is drift; reinstall backs up and restores
	write(t, rec.Destination, "hacked")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "v2" {
		t.Fatalf("after restore got %q", got)
	}
	b = backupsFor(t, home, rec.Destination)
	if len(b) != 2 || read(t, b[1]) != "hacked" {
		t.Fatalf("backup generations = %v", b)
	}
}

// Install names what it replaces and did not write itself, so an edit is
// never lost without a word. Its own unedited file changes in silence.
// matrix: proceed
func TestInstallReportsWhatItOverwrites(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		source, installed, link string // what each holds before the second install; empty leaves it
		placed                  bool
		want                    string // the report after the destination; empty when there is none
		backup                  string
	}{
		{name: "a file dotcrate never placed", installed: "mine", want: " (backed up)", backup: "mine"},
		{name: "a file edited since", placed: true, installed: "edited", want: " (backed up)", backup: "edited"},
		{name: "a file edited since, and a new source", placed: true, source: "v2", installed: "edited", want: " (backed up)", backup: "edited"},
		{name: "its own file, and a new source", placed: true, source: "v2", backup: "v1"},
		{name: "an equal file dotcrate never placed", installed: "v1"},
		{name: "a link", link: "theirs", want: " (a link to $TARGET, which is unchanged)", backup: "theirs"},
		{name: "a link to the bytes it wrote", placed: true, link: "v1", want: " (a link to $TARGET, which is unchanged)", backup: "v1"},
		{name: "a link to nothing", link: "nothing", want: " (a link to $TARGET, which does not exist)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, home := testEnv(t)
			rec := renderRec(cfg, home, "a.md")
			write(t, rec.Source, "v1")
			if tc.placed {
				if reports, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil || len(reports) != 0 {
					t.Fatalf("first install: %v, %v", reports, err)
				}
			}
			if tc.source != "" {
				write(t, rec.Source, tc.source)
			}
			if tc.installed != "" {
				write(t, rec.Destination, tc.installed)
			}
			target := filepath.Join(home, "elsewhere.md")
			if tc.link != "" {
				if tc.link != "nothing" {
					write(t, target, tc.link)
				}
				if err := os.MkdirAll(filepath.Dir(rec.Destination), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(rec.Destination); err != nil && !errors.Is(err, fs.ErrNotExist) {
					t.Fatal(err)
				}
				if os.Symlink(target, rec.Destination) != nil {
					return // this system makes no links, so none can be there
				}
			}

			changes, err := Forecast(cfg, home, []plan.Record{rec})
			if err != nil || len(changes) != 1 || changes[0].LocalEdit != (tc.want != "") || changes[0].Managed != tc.placed {
				t.Errorf("forecast = %+v, %v; want LocalEdit %v and Managed %v", changes, err, tc.want != "", tc.placed)
			}
			reports, err := ApplyInstall(cfg, home, []plan.Record{rec})
			if err != nil {
				t.Fatal(err)
			}
			var want []string
			if tc.want != "" {
				want = []string{"OVERWROTE " + rec.Destination + strings.ReplaceAll(tc.want, "$TARGET", target)}
			}
			if !slices.Equal(reports, want) {
				t.Errorf("reports = %q, want %q", reports, want)
			}
			var backups []string
			for _, b := range backupsFor(t, home, rec.Destination) {
				backups = append(backups, read(t, b))
			}
			if got := strings.Join(backups, ","); got != tc.backup {
				t.Errorf("backups hold %q, want %q", got, tc.backup)
			}
			if tc.link != "" && tc.link != "nothing" && read(t, target) != tc.link {
				t.Error("install changed what the link leads to")
			}
			if reports, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil || len(reports) != 0 {
				t.Errorf("a second install reports %q, %v", reports, err)
			}
		})
	}
}

// Owning keys of a settings file is not owning the file: when the plan then
// places it whole, install overwrites a file it did not place.
func TestInstallOverwritesAFileItOwnedOnlyKeysOf(t *testing.T) {
	cfg, home := testEnv(t)
	keys := mergeRec(cfg, home, "keys.json")
	write(t, keys.Source, `{"theirs": "from the config"}`)
	write(t, keys.Destination, `{"mine": "written by hand"}`)
	if _, err := ApplyInstall(cfg, home, []plan.Record{keys}); err != nil {
		t.Fatal(err)
	}
	whole := renderRec(cfg, home, "whole.json")
	whole.Destination = keys.Destination
	write(t, whole.Source, `{}`)
	changes, err := Forecast(cfg, home, []plan.Record{whole})
	if err != nil || len(changes) != 1 || !changes[0].LocalEdit || changes[0].Managed {
		t.Errorf("forecast = %+v, %v; want a local edit of a file that no install placed", changes, err)
	}
	reports, err := ApplyInstall(cfg, home, []plan.Record{whole})
	if want := "OVERWROTE " + whole.Destination + " (backed up)"; err != nil || !slices.Equal(reports, []string{want}) {
		t.Errorf("reports = %q, %v; want %q", reports, err, want)
	}
}

func TestBackupKeepsFiveGenerations(t *testing.T) {
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "g.md")
	for i := 1; i <= 7; i++ {
		write(t, rec.Source, fmt.Sprintf("v%d", i))
		if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
			t.Fatal(err)
		}
	}
	b := backupsFor(t, home, rec.Destination)
	if len(b) != 5 {
		t.Fatalf("got %d backups, want 5: %v", len(b), b)
	}
	if read(t, b[0]) != "v2" || read(t, b[4]) != "v6" {
		t.Fatalf("wrong generations kept: oldest=%q newest=%q", read(t, b[0]), read(t, b[4]))
	}
}

// Backups made within one step of the clock are all kept, in order.
func TestBackupsWithinOneClockStep(t *testing.T) {
	stopped := time.Now()
	now = func() time.Time { return stopped }
	defer func() { now = time.Now }()
	home := t.TempDir()
	dest := filepath.Join(home, ".rt", "a.md")
	for _, v := range []string{"v1", "v2", "v3"} {
		if err := backup(home, dest, []byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	b := backupsFor(t, home, dest)
	if len(b) != 3 || read(t, b[0]) != "v1" || read(t, b[2]) != "v3" {
		t.Fatalf("backups = %v", b)
	}
}

func TestUninstallRemovesOwned(t *testing.T) {
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "u.md")
	write(t, rec.Source, "v1")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	reports, err := ApplyUninstall(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 0 {
		t.Fatalf("unexpected reports: %v", reports)
	}
	if _, err := os.Stat(rec.Destination); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("destination survived uninstall")
	}
	if inState(t, home, rec.Destination) {
		t.Fatal("state still holds the destination")
	}
	// second uninstall is safe
	if _, err := ApplyUninstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
}

// matrix: leave
func TestUninstallDriftedIsBackedUpNotDestroyed(t *testing.T) {
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "d.md")
	write(t, rec.Source, "v1")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	write(t, rec.Destination, "hacked")
	reports, err := ApplyUninstall(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 1 || !strings.Contains(reports[0], "DRIFTED") {
		t.Fatalf("reports = %v, want one DRIFTED report", reports)
	}
	if read(t, rec.Destination) != "hacked" {
		t.Fatal("drifted file was destroyed")
	}
	b := backupsFor(t, home, rec.Destination)
	if len(b) != 1 || read(t, b[0]) != "hacked" {
		t.Fatalf("drifted file not backed up: %v", b)
	}
}

// matrix: leave
func TestSeedIsUserOwned(t *testing.T) {
	cfg, home := testEnv(t)
	rec := plan.Record{
		Kind:        "seed",
		Owner:       "shared",
		Source:      filepath.Join(cfg.RepoRoot, "seeds", "s.toml"),
		Destination: filepath.Join(home, ".rt", "s.toml"),
	}
	write(t, rec.Source, "s1")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "s1" {
		t.Fatalf("seeded %q, want s1", got)
	}
	if !strings.Contains(read(t, statePath(home)), `"seeded": true`) {
		t.Fatal("state entry not flagged seeded")
	}

	// user edit is never compared, overwritten, or restored
	write(t, rec.Destination, "user edit")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "user edit" {
		t.Fatalf("reinstall touched seeded file: %q", got)
	}
	verdicts, err := Status(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	if len(verdicts) != 0 {
		t.Fatalf("status compared a seeded file: %v", verdicts)
	}

	// prune (empty follow-up plan) never touches seeded destinations
	if _, err := ApplyInstall(cfg, home, nil); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "user edit" {
		t.Fatalf("prune touched seeded file: %q", got)
	}

	// seeded files survive uninstall
	if _, err := ApplyUninstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, rec.Destination); got != "user edit" {
		t.Fatalf("uninstall removed seeded file: %q", got)
	}
}

func TestPruneRemovesUnplannedStated(t *testing.T) {
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "p.md")
	write(t, rec.Source, "v1")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyInstall(cfg, home, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(rec.Destination); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("prune left an unplanned owned file")
	}

	// drifted stated file: left in place, backed up, reported
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	write(t, rec.Destination, "hacked")
	reports, err := ApplyInstall(cfg, home, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 1 || !strings.Contains(reports[0], "DRIFTED") {
		t.Fatalf("reports = %v, want one DRIFTED report", reports)
	}
	if read(t, rec.Destination) != "hacked" {
		t.Fatal("prune destroyed a drifted file")
	}
}

// matrix: warn
func TestStatusVerdicts(t *testing.T) {
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "st.md")
	write(t, rec.Source, "v1")

	v, err := Status(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 1 || v[0].Code != StatusMissing || v[0].Owner != "shared" {
		t.Fatalf("verdicts = %+v, want MISSING", v)
	}

	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	v, err = Status(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 1 || v[0].Code != StatusOK {
		t.Fatalf("verdicts = %+v, want OK", v)
	}

	write(t, rec.Destination, "hacked")
	v, err = Status(cfg, home, []plan.Record{rec})
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 1 || v[0].Code != StatusDrifted {
		t.Fatalf("verdicts = %+v, want DRIFTED", v)
	}

	// stated but no longer planned
	v, err = Status(cfg, home, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 1 || v[0].Code != StatusStale || v[0].Destination != rec.Destination {
		t.Fatalf("verdicts = %+v, want STALE for %s", v, rec.Destination)
	}
}

// A DRIFTED verdict alone does not say who made the difference, and that
// decides whether an install replaces somebody's edit.
func TestStatusTellsARuntimeEditFromAChangedSource(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		source, installed, link string // what each holds after the install; empty leaves it
		placed                  bool
		edited, moved           bool
	}{
		{name: "installed copy edited", installed: "edited", placed: true, edited: true},
		{name: "source changed", source: "v2", placed: true, moved: true},
		{name: "both changed", source: "v2", installed: "edited", placed: true, edited: true, moved: true},
		{name: "there before the first install", installed: "someone else's"},
		{name: "a link with the planned bytes", link: "v1", placed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, home := testEnv(t)
			rec := renderRec(cfg, home, "a.md")
			write(t, rec.Source, "v1")
			if tc.placed {
				if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.source != "" {
				write(t, rec.Source, tc.source)
			}
			if tc.installed != "" {
				write(t, rec.Destination, tc.installed)
			}
			if tc.link != "" {
				target := filepath.Join(home, "elsewhere.md")
				write(t, target, tc.link)
				if err := os.Remove(rec.Destination); err != nil {
					t.Fatal(err)
				}
				if os.Symlink(target, rec.Destination) != nil {
					return // this system makes no links, so none can be there
				}
			}
			v, err := Status(cfg, home, []plan.Record{rec})
			if err != nil {
				t.Fatal(err)
			}
			if len(v) != 1 || v[0].Code != StatusDrifted || v[0].Edited != tc.edited || v[0].Moved != tc.moved {
				t.Fatalf("verdicts = %+v, want one DRIFTED with Edited %v and Moved %v", v, tc.edited, tc.moved)
			}
		})
	}
}

// matrix: block
func TestValidationFailsClosedBeforeMutation(t *testing.T) {
	cfg, home := testEnv(t)
	good := renderRec(cfg, home, "ok.md")
	write(t, good.Source, "v1")

	bad := func(mut func(*plan.Record)) plan.Record {
		r := renderRec(cfg, home, "bad.md")
		mut(&r)
		return r
	}
	seedBad := plan.Record{
		Kind:        "seed",
		Owner:       "shared",
		Source:      good.Source,
		Destination: filepath.Join(home, ".rt", "seed.toml"),
		Argument:    PolicyManaged,
	}
	cases := []struct {
		name string
		rec  plan.Record
		want string
	}{
		{"unknown kind", bad(func(r *plan.Record) { r.Kind = "link" }), "unknown kind"},
		{"unregistered owner", bad(func(r *plan.Record) { r.Owner = "ghost" }), "unregistered owner"},
		{"source outside repo", bad(func(r *plan.Record) { r.Source = filepath.Join(home, "x.md") }), "outside the repository"},
		{"unknown renderer", bad(func(r *plan.Record) { r.Renderer = "mystery" }), "unknown renderer"},
		{"unknown policy", bad(func(r *plan.Record) { r.Argument = "frozen" }), "policy"},
		{"relative destination", bad(func(r *plan.Record) { r.Destination = "rel/path.md" }), "not absolute"},
		{"destination is home", bad(func(r *plan.Record) { r.Destination = home }), "$HOME"},
		{"destination escapes home", bad(func(r *plan.Record) { r.Destination = filepath.Join(filepath.Dir(home), "else.md") }), "escapes"},
		{"destination inside repo", bad(func(r *plan.Record) { r.Destination = filepath.Join(cfg.RepoRoot, "out.md") }), "inside the repository"},
		{"unresolved dotdot", bad(func(r *plan.Record) { r.Destination = home + "/../x.md" }), ".."},
		{"forbidden character", bad(func(r *plan.Record) { r.Destination = home + "/a\nb.md" }), "forbidden"},
		{"seed with argument", seedBad, "seed takes no argument"},
		{"merge with unknown renderer", bad(func(r *plan.Record) { r.Kind, r.Argument, r.Renderer = "merge", "json", "mystery" }), "unknown renderer"},
	}
	for _, tc := range cases {
		_, err := ApplyInstall(cfg, home, []plan.Record{good, tc.rec})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err = %v, want substring %q", tc.name, err, tc.want)
		}
		if !strings.Contains(err.Error(), "owner ") {
			t.Fatalf("%s: error lacks owner context: %v", tc.name, err)
		}
		if _, serr := os.Stat(good.Destination); !errors.Is(serr, os.ErrNotExist) {
			t.Fatalf("%s: mutated before validation finished", tc.name)
		}
		if _, serr := os.Stat(statePath(home)); !errors.Is(serr, os.ErrNotExist) {
			t.Fatalf("%s: state written despite invalid plan", tc.name)
		}
	}

	// duplicate destination names both owners
	dup := renderRec(cfg, home, "ok.md")
	_, err := ApplyInstall(cfg, home, []plan.Record{good, dup})
	if err == nil || !strings.Contains(err.Error(), "already claimed") {
		t.Fatalf("duplicate destination: err = %v", err)
	}
	if _, serr := os.Stat(good.Destination); !errors.Is(serr, os.ErrNotExist) {
		t.Fatal("duplicate destination: mutated before validation finished")
	}
}

// State written before the skill index left the repo still names
// <repo>/local-generated/skill-index.txt; the next install must prune it.
func TestPruneRemovesStaleEntryInsideRepo(t *testing.T) {
	cfg, home := testEnv(t)
	old := filepath.Join(cfg.RepoRoot, "local-generated", "skill-index.txt")
	write(t, old, "index\n")
	if err := saveState(home, state{Entries: map[string]stateEntry{old: {Hash: hashOf([]byte("index\n"))}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyInstall(cfg, home, nil); err != nil {
		t.Fatalf("install with a stale in-repo entry: %v", err)
	}
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stale in-repo destination survived prune")
	}
	vs, err := Status(cfg, home, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(Discrepancies(vs)) != 0 {
		t.Fatalf("status after prune: %v", vs)
	}
}

func TestRenderInsideRepoFailsValidation(t *testing.T) {
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "one.md")
	rec.Destination = filepath.Join(cfg.RepoRoot, "generated", "one.md")
	if err := Validate(cfg, home, []plan.Record{rec}); err == nil || !strings.Contains(err.Error(), "inside the repository") {
		t.Fatalf("want inside-repository error, got %v", err)
	}
	rec.Argument = "local-generated"
	if err := Validate(cfg, home, []plan.Record{rec}); err == nil || !strings.Contains(err.Error(), "unknown renderer policy") {
		t.Fatalf("local-generated policy still accepted: %v", err)
	}
}

// matrix: block
func TestFailedRendererLeavesDestinationAndRecordsPriorState(t *testing.T) {
	RegisterRenderer("boom", func(plan.Config, string, string) ([]byte, error) { return nil, errors.New("boom") })
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "one.md")
	write(t, rec.Source, "v1")
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}

	// a failing renderer cannot truncate the previous destination
	broken := rec
	broken.Renderer = "boom"
	if _, err := ApplyInstall(cfg, home, []plan.Record{broken}); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("want renderer error, got %v", err)
	}
	if got := read(t, rec.Destination); got != "v1" {
		t.Fatalf("failed renderer changed destination: %q", got)
	}

	// records applied before the failure are still written to state
	fresh := renderRec(cfg, home, "two.md")
	write(t, fresh.Source, "v2")
	brokenOther := renderRec(cfg, home, "three.md")
	write(t, brokenOther.Source, "v3")
	brokenOther.Renderer = "boom"
	if _, err := ApplyInstall(cfg, home, []plan.Record{fresh, brokenOther}); err == nil {
		t.Fatal("want error from failing renderer")
	}
	if !inState(t, home, fresh.Destination) {
		t.Fatal("state missing record applied before the failure")
	}
}

// A grep assertion: core contains no
// runtime-specific path decisions. Non-test sources only — this file
// necessarily names the banned terms.
func TestCoreHasNoRuntimePathDecisions(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		src := strings.ToLower(read(t, name))
		for _, banned := range []string{"claude", "codex", "antigravity", "opencode", "freehand", ".claude", ".codex", ".gemini", `".pi"`, `".pi/`, "/.pi/"} {
			if strings.Contains(src, banned) {
				t.Errorf("%s contains runtime-specific term %q", name, banned)
			}
		}
	}
}

// matrix: block
func TestApplyFailsWhileAnotherProcessHoldsTheMachineLock(t *testing.T) {
	cfg, home := testEnv(t)
	write(t, filepath.Join(cfg.RepoRoot, "skills", "a"), "a\n")
	records := []plan.Record{renderRec(cfg, home, "a")}
	release, err := flock.Acquire(machineLockPath(home))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for name, apply := range applies {
		if _, err := apply(cfg, home, records); !errors.Is(err, flock.ErrHeld) {
			t.Fatalf("%s: err = %v, want flock.ErrHeld", name, err)
		}
	}
	if _, err := os.Stat(statePath(home)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("state written while locked: %v", err)
	}
	if _, err := os.Stat(records[0].Destination); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("destination placed while locked")
	}
}

func TestApplyReleasesTheMachineLock(t *testing.T) {
	cfg, home := testEnv(t)
	write(t, filepath.Join(cfg.RepoRoot, "skills", "a"), "a\n")
	records := []plan.Record{renderRec(cfg, home, "a")}
	if _, err := ApplyInstall(cfg, home, records); err != nil {
		t.Fatal(err)
	}
	// a failing apply must release too: a missing source fails mid-apply
	bad := renderRec(cfg, home, "gone")
	if _, err := ApplyInstall(cfg, home, []plan.Record{bad}); err == nil {
		t.Fatal("want apply failure")
	}
	release, err := flock.Acquire(machineLockPath(home))
	if err != nil {
		t.Fatalf("lock not released: %v", err)
	}
	release()
}

// matrix: block
func TestCorruptStateFailsClosed(t *testing.T) {
	theirs := filepath.Join(t.TempDir(), "theirs")
	write(t, theirs, "theirs\n")
	entries := map[string]stateEntry{theirs: {Hash: hashOf([]byte("theirs\n"))}}
	for name, st := range map[string]any{
		"not a state":           "not a state",
		"a file outside":        state{Entries: entries},
		"a file outside a copy": state{Home: filepath.Join(filepath.Dir(theirs), "home"), Entries: entries},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, home := testEnv(t)
			rec := renderRec(cfg, home, "a")
			write(t, rec.Source, "a\n")
			data, err := json.Marshal(st)
			if err != nil {
				t.Fatal(err)
			}
			write(t, statePath(home), string(data))
			for verb, apply := range applies {
				if _, err := apply(cfg, home, []plan.Record{rec}); err == nil {
					t.Fatalf("%s accepted the state file", verb)
				}
			}
			if _, err := Status(cfg, home, []plan.Record{rec}); err == nil {
				t.Fatal("status accepted the state file")
			}
			if _, err := os.Stat(rec.Destination); !errors.Is(err, fs.ErrNotExist) {
				t.Fatal("destination placed despite the state file")
			}
			if got := read(t, statePath(home)); got != string(data) {
				t.Fatalf("state file rewritten: %q", got)
			}
			if read(t, theirs) != "theirs\n" {
				t.Fatal("the file outside the home changed")
			}
		})
	}
}

// Verification runs inside ApplyInstall, so it shares the machine lock
// with the writes it checks.
func TestApplyInstallVerifiesInstalledState(t *testing.T) {
	calls := 0
	RegisterRenderer("unstable", func(plan.Config, string, string) ([]byte, error) {
		calls++
		return fmt.Appendf(nil, "call %d\n", calls), nil
	})
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "u")
	write(t, rec.Source, "u\n")
	rec.Renderer = "unstable"
	_, err := ApplyInstall(cfg, home, []plan.Record{rec})
	want := Verdict{Code: StatusDrifted, Owner: rec.Owner, Destination: rec.Destination}.String()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want it to name %q", err, want)
	}
	if !inState(t, home, rec.Destination) {
		t.Fatal("state not saved after a failed verification")
	}
}

// A colon is not allowed inside a Windows path, so the drive letter
// becomes a plain directory under the backup root.
func TestBackupDirDropsTheDriveColon(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("drive letters exist only on windows")
	}
	got := backupDir(`C:\home`, `D:\Users\x\SKILL.md`)
	if want := `C:\home\.dotcrate\backups\D\Users\x\SKILL.md`; got != want {
		t.Fatalf("backupDir = %q, want %q", got, want)
	}
}

// inState reports whether the install state on disk has an entry for
// dest. It parses the file: JSON escapes Windows backslashes, so a
// substring search would miss.
func inState(t *testing.T, home, dest string) bool {
	t.Helper()
	st, err := loadState(home)
	if err != nil {
		t.Fatal(err)
	}
	_, ok := st.Entries[filepath.Clean(dest)]
	return ok
}

// applies names both state-writing entry points, for tests that hold
// for each.
var applies = map[string]func(plan.Config, string, []plan.Record) ([]string, error){
	"install": ApplyInstall, "uninstall": ApplyUninstall,
}

// nestedSkillRecs places skill "a" with a nested file and skill "b" beside
// it, under the same skills directory.
func nestedSkillRecs(t *testing.T, cfg plan.Config, home string) (a, b plan.Record) {
	t.Helper()
	a = renderRec(cfg, home, filepath.Join("a", "scripts", "run.sh"))
	b = renderRec(cfg, home, filepath.Join("b", "SKILL.md"))
	write(t, a.Source, "a")
	write(t, b.Source, "b")
	if _, err := ApplyInstall(cfg, home, []plan.Record{a, b}); err != nil {
		t.Fatal(err)
	}
	return a, b
}

func assertGone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s survived (err=%v)", path, err)
	}
}

func TestUninstallRemovesEmptiedSkillDirectory(t *testing.T) {
	cfg, home := testEnv(t)
	a, b := nestedSkillRecs(t, cfg, home)
	skillA := filepath.Join(home, ".rt", "skills", "a")
	// b is no longer planned: uninstall removes it too
	if _, err := ApplyUninstall(cfg, home, []plan.Record{a}); err != nil {
		t.Fatal(err)
	}
	assertGone(t, skillA)
	assertGone(t, b.Destination)
	assertGone(t, filepath.Join(home, ".rt"))
	if _, err := os.Stat(home); err != nil {
		t.Fatalf("home removed: %v", err)
	}
}

func TestPruneRemovesEmptiedSkillDirectory(t *testing.T) {
	cfg, home := testEnv(t)
	_, b := nestedSkillRecs(t, cfg, home)
	if _, err := ApplyInstall(cfg, home, []plan.Record{b}); err != nil {
		t.Fatal(err)
	}
	assertGone(t, filepath.Join(home, ".rt", "skills", "a"))
	if read(t, b.Destination) != "b" {
		t.Fatal("planned skill damaged")
	}
}

func TestRemovalKeepsDirectoryHoldingForeignFiles(t *testing.T) {
	cfg, home := testEnv(t)
	a, _ := nestedSkillRecs(t, cfg, home)
	foreign := filepath.Join(home, ".rt", "skills", "a", "notes.txt")
	write(t, foreign, "mine")
	if _, err := ApplyUninstall(cfg, home, []plan.Record{a}); err != nil {
		t.Fatal(err)
	}
	assertGone(t, filepath.Dir(a.Destination))
	if read(t, foreign) != "mine" {
		t.Fatal("foreign file damaged")
	}
}

// Install writes every placed file without an executable bit, whatever
// the source's mode: a hook names its interpreter (ADR 0017).
func TestRenderWritesNoExecutableBit(t *testing.T) {
	cfg, home := testEnv(t)
	rec := renderRec(cfg, home, "guard.sh")
	write(t, rec.Source, "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(rec.Source, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyInstall(cfg, home, []plan.Record{rec}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(rec.Destination)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm()&0o111 != 0 {
		t.Fatalf("installed mode %v carries an executable bit", fi.Mode().Perm())
	}
}
