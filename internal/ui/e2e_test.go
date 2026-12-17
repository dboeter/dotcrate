package ui

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/app"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestEndToEndToggleSaveInstall drives a real facade session over a
// hermetic config through the API, as the TUI's end-to-end test drives
// it through keys: exclude one own skill, save (comments survive),
// install, and check the runtime directory.
func TestEndToEndToggleSaveInstall(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	t.Setenv("PATH", t.TempDir()) // no git, no vendir
	for _, name := range []string{"alpha", "beta"} {
		writeFile(t, filepath.Join(repo, "skills", name, "SKILL.md"),
			"---\nname: "+name+"\ndescription: "+name+" skill for tests\n---\n\n# "+name+"\n")
	}
	writeFile(t, filepath.Join(repo, "install.yml"), "# header kept\nruntimes:\n  claude:\n    skills: all # every skill\n")
	session, err := app.Load(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	h := start(t, session)

	// The page loads the state: two skills, both to install.
	state := wantOK[StateResponse](t, h.get("/api/state"))
	if state.Revision != 1 || len(state.State.Components) != 2 || len(state.State.Dirty) != 0 {
		t.Fatalf("first state: revision %d, %d components, dirty %v", state.Revision, len(state.State.Components), state.State.Dirty)
	}
	var alpha Component
	for _, c := range state.State.Components {
		if c.Name == "alpha" {
			alpha = c
		}
	}
	if alpha.Runtimes["claude"] != "included" {
		t.Fatalf("alpha on claude = %q, want included", alpha.Runtimes["claude"])
	}
	missing := 0
	for _, v := range state.State.Status {
		if v.Code == "MISSING" {
			missing++
		}
	}
	if missing == 0 {
		t.Fatal("nothing reads MISSING before the install")
	}

	// Toggle alpha off on claude, by the ref the server sent. Edits save
	// immediately so install is the only explicit apply step.
	state = wantOK[StateResponse](t, h.post("/api/edits/toggle", ToggleRequest{
		Revision: state.Revision, Runtime: "claude", Type: alpha.Type, Installed: alpha.Installed.Ref, On: false,
	}))
	if state.Revision != 2 || len(state.State.Dirty) != 0 {
		t.Fatalf("after the toggle: revision %d, dirty %v", state.Revision, state.State.Dirty)
	}
	for _, c := range state.State.Components {
		if c.Name == "alpha" && c.Runtimes["claude"] != "excluded" {
			t.Fatalf("alpha on claude = %q after the toggle, want excluded", c.Runtimes["claude"])
		}
	}
	// The file on disk already holds the change, and its comments survive.
	got, err := os.ReadFile(filepath.Join(repo, "install.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "# header kept") || !strings.Contains(string(got), "exclude: [alpha]") {
		t.Fatalf("install.yml after the toggle:\n%s", got)
	}

	// Install, as a job.
	fin := h.finished(h.startJob("/api/jobs/run", RunRequest{Revision: state.Revision, Verb: "install"}))
	if fin.Error != nil || fin.Report == nil || fin.Report.Failed {
		t.Fatalf("install finished with %+v, report %+v", fin.Error, fin.Report)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "beta", "SKILL.md")); err != nil {
		t.Fatal("beta not installed:", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "alpha")); err == nil {
		t.Fatal("excluded alpha was installed")
	}
	// The page reloads the state on "finished": every destination is OK.
	state = wantOK[StateResponse](t, h.get("/api/state"))
	if state.Revision != fin.Revision {
		t.Errorf("state at revision %d, finished said %d", state.Revision, fin.Revision)
	}
	for _, v := range state.State.Status {
		if v.Code != "OK" {
			t.Errorf("%s reads %s after the install", v.Destination.Label, v.Code)
		}
	}
	// A destination's diff and the component's preview read through the
	// refs the state carries.
	if len(state.State.Status) == 0 {
		t.Fatal("no status after the install")
	}
	diff := wantOK[DiffResponse](t, h.get("/api/diff?dest="+state.State.Status[0].Destination.Ref))
	if len(diff.Files) != 1 || diff.Files[0].Change != "unchanged" {
		t.Errorf("the diff of an installed destination = %+v", diff.Files)
	}
	file := wantOK[FileResponse](t, h.get("/api/file?path="+alpha.Preview.Ref))
	if !strings.Contains(file.Content, "# alpha") {
		t.Errorf("alpha's preview = %q", file.Content)
	}
}

// TestEndToEndVetApproveInstall drives the review through the API over
// a real session: a vendored component waits for approval, install
// refuses it, a vet job shows it, the approval takes its ID, the
// findings no longer report it, and install places it.
func TestEndToEndVetApproveInstall(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	t.Setenv("PATH", t.TempDir()) // no git, no vendir: upstream/ is filled
	writeFile(t, filepath.Join(repo, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: alpha skill for tests\n---\n")
	writeFile(t, filepath.Join(repo, "upstream", "src-a", "skills", "gamma", "SKILL.md"), "---\nname: gamma\ndescription: gamma skill for tests\n---\n\n# Gamma\n")
	writeFile(t, filepath.Join(repo, "sources.yml"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n      - path: src-a\n        git: {url: https://example.com/a, ref: v1}\n")
	writeFile(t, filepath.Join(repo, "dotcrate.lock"), "apiVersion: vendir.k14s.io/v1alpha1\nkind: LockConfig\ndirectories:\n  - path: upstream\n    contents:\n      - path: src-a\n        git: {sha: aaaa}\n")
	writeFile(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	session, err := app.Load(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	h := startWith(t, session, Options{Approval: true})
	vetted := func(st StateResponse) int {
		n := 0
		for _, f := range st.State.Findings {
			if f.Gate == "vetted" {
				n++
			}
		}
		return n
	}

	state := wantOK[StateResponse](t, h.get("/api/state"))
	if vetted(state) != 1 {
		t.Fatalf("vetted findings before the approval: %d, want 1 (%+v)", vetted(state), state.State.Findings)
	}
	// install refuses a vendored component nobody approved (ADR 0012)
	fin := h.finished(h.startJob("/api/jobs/run", RunRequest{Revision: state.Revision, Verb: "install"}))
	if fin.Error == nil {
		t.Fatal("install of an unapproved component succeeded")
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "gamma")); err == nil {
		t.Fatal("the refused install placed gamma")
	}

	// a vet job shows gamma whole, with an ID to approve
	state = wantOK[StateResponse](t, h.get("/api/state"))
	fin = h.finished(h.startJob("/api/jobs/vet", VetRequest{Revision: state.Revision}))
	if fin.Error != nil || fin.Vet == nil || len(fin.Vet.Reviews) != 1 {
		t.Fatalf("vet finished with %+v, %+v", fin.Error, fin.Vet)
	}
	r := fin.Vet.Reviews[0]
	if r.Key.Label != "src-a/gamma" || r.ID == "" || r.Approved || r.Base != "" || len(r.Files) != 1 || r.Files[0].Change != "added" {
		t.Fatalf("review %+v", r)
	}

	state = wantOK[StateResponse](t, h.post("/api/reviews/"+r.ID+"/approve", RevisionRequest{Revision: fin.Revision}))
	if vetted(state) != 0 {
		t.Fatalf("vetted findings after the approval: %+v", state.State.Findings)
	}
	// the ID works once
	wantError(t, h.post("/api/reviews/"+r.ID+"/approve", RevisionRequest{Revision: state.Revision}), http.StatusNotFound, CodeUnknownID)

	state = wantOK[StateResponse](t, h.get("/api/state"))
	fin = h.finished(h.startJob("/api/jobs/run", RunRequest{Revision: state.Revision, Verb: "install"}))
	if fin.Error != nil || fin.Report == nil || fin.Report.Failed {
		t.Fatalf("install after the approval finished with %+v, %+v", fin.Error, fin.Report)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "gamma", "SKILL.md")); err != nil {
		t.Fatal("gamma not installed after the approval:", err)
	}
}

// TestEndToEndFailedAutoSaveRevertsWithoutDiskRead checks that when an
// auto-saving edit fails because install.yml changed on disk (even to
// unparseable YAML), the server reverts the draft in memory so Dirty
// stays empty and the pre-edit state is preserved.
// matrix: block
func TestEndToEndFailedAutoSaveRevertsWithoutDiskRead(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	t.Setenv("PATH", t.TempDir())
	for _, name := range []string{"alpha", "beta"} {
		writeFile(t, filepath.Join(repo, "skills", name, "SKILL.md"),
			"---\nname: "+name+"\ndescription: "+name+" skill for tests\n---\n")
	}
	writeFile(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	session, err := app.Load(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	h := start(t, session)
	state := wantOK[StateResponse](t, h.get("/api/state"))
	var alpha Component
	for _, c := range state.State.Components {
		if c.Name == "alpha" {
			alpha = c
		}
	}

	// Corrupt install.yml on disk so Save hits ErrChangedOnDisk and a disk-based Discard would fail too.
	writeFile(t, filepath.Join(repo, "install.yml"), ":\tinvalid: [yaml\n")

	wantError(t, h.post("/api/edits/toggle", ToggleRequest{
		Revision: state.Revision, Runtime: "claude", Type: alpha.Type, Installed: alpha.Installed.Ref, On: false,
	}), http.StatusConflict, CodeChangedOnDisk)

	after := wantOK[StateResponse](t, h.get("/api/state"))
	if len(after.State.Dirty) != 0 {
		t.Fatalf("dirty after failed auto-save: %v, want empty", after.State.Dirty)
	}
	for _, c := range after.State.Components {
		if c.Name == "alpha" && c.Runtimes["claude"] != "included" {
			t.Fatalf("alpha on claude = %q after failed auto-save, want included (reverted)", c.Runtimes["claude"])
		}
	}
}

// TestEndToEndSetRefFailedAutoSaveReverts checks that a failed auto-save on
// the sources.yml path reverts the draft in memory so Dirty stays empty and
// the previous ref is preserved.
func TestEndToEndSetRefFailedAutoSaveReverts(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	t.Setenv("PATH", t.TempDir())
	writeFile(t, filepath.Join(repo, "sources.yml"),
		"apiVersion: vendir.k14s.io/v1alpha1\nkind: Config\ndirectories:\n  - path: upstream\n    contents:\n      - path: src-a\n        git: {url: https://example.com/a, ref: v1}\n")
	writeFile(t, filepath.Join(repo, "install.yml"), "runtimes:\n  claude:\n    skills: all\n")
	session, err := app.Load(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	h := start(t, session)
	state := wantOK[StateResponse](t, h.get("/api/state"))
	srcRef := state.State.Sources[0].Name.Ref

	// Corrupt sources.yml on disk so Save fails with ErrChangedOnDisk.
	writeFile(t, filepath.Join(repo, "sources.yml"), ":\tinvalid: [yaml\n")

	wantError(t, h.post("/api/edits/ref", RefRequest{
		Revision: state.Revision, Source: srcRef, GitRef: "v2",
	}), http.StatusConflict, CodeChangedOnDisk)

	after := wantOK[StateResponse](t, h.get("/api/state"))
	if len(after.State.Dirty) != 0 {
		t.Fatalf("dirty after failed SetRef auto-save: %v, want empty", after.State.Dirty)
	}
	if after.State.Sources[0].GitRef != "v1" || after.State.Sources[0].StagedGitRef != "" {
		t.Fatalf("source ref after revert = %q (staged %q), want v1 (staged empty)",
			after.State.Sources[0].GitRef, after.State.Sources[0].StagedGitRef)
	}
}

// TestEndToEndEditThatBreaksPlanIsRefusedAndReverted checks that an edit which
// would turn a valid config into one that fails to compose (for example,
// renaming a component onto an existing installed name) is refused without
// writing install.yml or leaving the session dirty.
// matrix: block
func TestEndToEndEditThatBreaksPlanIsRefusedAndReverted(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	t.Setenv("PATH", t.TempDir())
	for _, name := range []string{"alpha", "beta"} {
		writeFile(t, filepath.Join(repo, "skills", name, "SKILL.md"),
			"---\nname: "+name+"\ndescription: "+name+" skill for tests\n---\n")
	}
	orig := "runtimes:\n  claude:\n    skills: all\n"
	writeFile(t, filepath.Join(repo, "install.yml"), orig)
	session, err := app.Load(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	h := start(t, session)
	state := wantOK[StateResponse](t, h.get("/api/state"))
	var alpha Component
	for _, c := range state.State.Components {
		if c.Name == "alpha" {
			alpha = c
		}
	}

	// Renaming alpha to beta collides with beta and produces a PlanErr.
	wantError(t, h.post("/api/edits/override", OverrideRequest{
		Revision: state.Revision, Key: alpha.Key.Ref, Installed: "beta",
	}), http.StatusUnprocessableEntity, CodeRefused)

	got, err := os.ReadFile(filepath.Join(repo, "install.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != orig {
		t.Fatalf("install.yml was modified by a plan-breaking edit:\n%s", got)
	}
	after := wantOK[StateResponse](t, h.get("/api/state"))
	if len(after.State.Dirty) != 0 || after.State.PlanError != "" {
		t.Fatalf("after refused edit: dirty=%v planError=%q, want both empty", after.State.Dirty, after.State.PlanError)
	}
}

// TestEndToEndPresets drives presets through the API over a real session:
// a list edit never expands one, a preset's change reaches both runtimes
// and shows both removals, and a bad preset is refused without a write.
func TestEndToEndPresets(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	t.Setenv("PATH", t.TempDir())
	for _, name := range []string{"alpha", "beta"} {
		writeFile(t, filepath.Join(repo, "skills", name, "SKILL.md"), "---\nname: "+name+"\ndescription: "+name+" skill for tests\n---\n")
	}
	orig := "presets:\n  shared: [alpha, beta] # both\n  broken: [ghost]\nruntimes:\n  claude:\n    skills: preset:shared\n  codex:\n    skills: preset:shared\n"
	manifest := filepath.Join(repo, "install.yml")
	writeFile(t, manifest, orig)
	session, err := app.Load(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Run("install"); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"skills", "upstream/src/skills"} { // one name twice: selecting it fails the plan
		writeFile(t, filepath.Join(repo, dir, "twin", "SKILL.md"), "---\nname: twin\ndescription: twin skill for tests\n---\n")
	}
	if err := session.Refresh(); err != nil {
		t.Fatal(err)
	}
	h := start(t, session)
	onDisk := func(want string) {
		t.Helper()
		got, err := os.ReadFile(manifest)
		if err != nil || string(got) != want {
			t.Fatalf("install.yml (%v):\n%s\nwant:\n%s", err, got, want)
		}
	}

	// a refused edit can still raise the revision, so each reads its own
	for path, body := range map[string]func(r int64) any{
		"/api/edits/toggle": func(r int64) any {
			return ToggleRequest{Revision: r, Runtime: "claude", Type: "skills", Installed: refOf("beta")}
		},
		"/api/edits/list": func(r int64) any {
			return ListRequest{Revision: r, Runtime: "claude", Type: "skills", Names: []NameItem{}}
		},
		"/api/edits/exclude": func(r int64) any {
			return ListRequest{Revision: r, Runtime: "claude", Type: "skills", Names: []NameItem{}}
		},
		"/api/edits/preset": func(r int64) any { return PresetRequest{Revision: r, Runtime: "claude", Preset: "broken"} },
	} {
		wantError(t, h.post(path, body(h.rev())), http.StatusUnprocessableEntity, CodeRefused)
		onDisk(orig)
	}

	// own list and toggle are one request: a refusal leaves the preset
	wantError(t, h.post("/api/edits/toggle", ToggleRequest{Revision: h.rev(), Runtime: "claude", Type: "skills", Installed: refOf("twin"), On: true, OwnList: true}), http.StatusUnprocessableEntity, CodeRefused)
	onDisk(orig)
	if d := session.Dirty(); len(d) != 0 {
		t.Fatalf("the refusal stays staged: %v", d)
	}

	st := wantOK[StateResponse](t, h.post("/api/edits/preset-toggle", PresetToggleRequest{Revision: h.rev(), Preset: "shared", Installed: refOf("beta")}))
	onDisk(strings.Replace(orig, "[alpha, beta]", "[alpha]", 1))
	stale := 0
	for _, v := range st.State.Status {
		if v.Code == "STALE" && strings.HasSuffix(filepath.ToSlash(v.Destination.Label), "/skills/beta/SKILL.md") {
			stale++
		}
	}
	if stale != 2 || len(st.State.Dirty) != 0 {
		t.Fatalf("%d removals shown, want claude's and codex's; dirty %v", stale, st.State.Dirty)
	}
}
