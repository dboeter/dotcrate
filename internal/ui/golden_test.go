package ui

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/dboeter/dotcrate/internal/app"
)

var update = flag.Bool("update", false, "rewrite the golden files of the API shapes")

// The golden files fix the API's shapes (gui.md, API types). Each fixture is written
// twice: as JSON here, and as a TypeScript literal that is declared
// with its hand-written type, so tsc fails when the two sides differ.
const (
	jsonDir = "testdata"
	tsDir   = "../../web/src/api/golden"
)

// fixture is one golden value: a response, an event payload or a
// request body, or a list of them. Its Go type name is also its
// TypeScript type name.
type fixture struct {
	name  string // file name without extension, in kebab-case
	value any
}

func ptr[T any](v T) *T { return &v }

func fullState() fakeState {
	return fakeState{
		Dir:     "/home/u/.config/dotcrate",
		HomeDir: "/home/u",
		PlanErr: "runtime codex has no destination for agents\nremove the agents list",
		ComponentViews: []app.ComponentView{{
			ID:   "skills/own/hello",
			Type: app.Skills, Origin: "own", Name: "hello", Installed: "hi",
			Description: "Says hello. Use when someone arrives.",
			Preview:     "/home/u/.config/dotcrate/skills/hello/SKILL.md",
			Runtimes: map[string]app.RuntimeState{
				"antigravity": app.NotSelected, "claude": app.Included,
				"codex": app.Excluded, "other": app.Unsupported,
			},
			Approval: app.ApprovalOwn, Selected: true,
		}, {
			ID: "skills/src-a/x", Type: app.Skills, Origin: "src-a", Name: "x", Installed: "x",
			Preview:  "/home/u/.config/dotcrate/upstream/src-a/skills/x/SKILL.md",
			Runtimes: map[string]app.RuntimeState{"claude": app.Included},
			Vendored: true, Source: "src-a", Pins: []string{strings.Repeat("a", 40)}, Approval: app.ApprovalApproved,
			Digest: "sha256-v1:" + strings.Repeat("d", 64), Selected: true, Update: app.ComponentUpdateAvailable,
		}, {
			ID: "skills/src-a/y", Type: app.Skills, Origin: "src-a", Name: "y", Installed: "y",
			Preview:  "/home/u/.config/dotcrate/upstream/src-a/skills/y/SKILL.md",
			Runtimes: map[string]app.RuntimeState{"claude": app.Included},
			Vendored: true, Source: "src-a", Approval: app.ApprovalNeedsReview,
			Digest: "sha256-v1:" + strings.Repeat("e", 64), Selected: true, Update: app.UpdateReviewed,
		}, {
			ID: "agents/src-b/z", Type: app.Agents, Origin: "src-b", Name: "z", Installed: "z",
			Preview:  "/home/u/.config/dotcrate/upstream/src-b/agents/z.md",
			Runtimes: map[string]app.RuntimeState{"claude": app.NotSelected},
			Vendored: true, Source: "src-b", Approval: app.ApprovalRefused,
			Refused: "z.md is not a regular file\na vendored component must be plain files",
		}},
		RuntimeViews: []app.RuntimeView{{
			Name: "claude", Installed: true,
			Types: []app.ComponentType{app.Skills, app.Agents, app.Hooks},
			Lists: map[app.ComponentType]app.ListView{
				app.Skills: {Mode: "all", Exclude: []string{"draft"}},
				app.Agents: {Mode: "list", Names: []string{"reviewer", "scout"}},
				app.Hooks:  {Mode: "none"},
			},
		}, {
			Name: "codex", Types: []app.ComponentType{app.Skills},
			Lists: map[app.ComponentType]app.ListView{app.Skills: {Mode: "list", Names: []string{"hi"}, Preset: "lean"}},
		}},
		PresetViews: []app.PresetView{{
			Name: "lean", List: app.ListView{Mode: "list", Names: []string{"hi"}},
			Runtimes: []string{"codex"}, Selects: []string{"hi"},
		}, {
			Name: "old", List: app.ListView{Mode: "all", Exclude: []string{"ghost"}},
			Problem: "skills: exclude names unknown skill \"ghost\"\ncheck the name",
		}},
		RecordViews: []app.RecordView{
			{
				Line: "render|claude|/home/u/.config/dotcrate/skills/hello|/home/u/.claude/skills/hi|managed",
				Kind: "render", Owner: "claude",
				Source: "/home/u/.config/dotcrate/skills/hello", Destination: "/home/u/.claude/skills/hi",
				ComponentID: "skills/own/hello", Origin: "own", Component: "hello", Installed: "hi", Renderer: "skill",
			},
			{
				Line: "seed|shared|/home/u/.config/dotcrate/notes.md|/home/u/notes.md|",
				Kind: "seed", Owner: "shared",
				Source: "/home/u/.config/dotcrate/notes.md", Destination: "/home/u/notes.md",
			},
			{
				Line: "merge|claude|/home/u/.config/dotcrate/settings.json|/home/u/.claude/settings.json|json",
				Kind: "merge", Owner: "claude",
				Source: "/home/u/.config/dotcrate/settings.json", Destination: "/home/u/.claude/settings.json",
			},
		},
		FindingViews: []app.FindingView{
			{Gate: "frontmatter", Level: "error", Path: "skills/hello/SKILL.md", Message: "no description\nadd one"},
			{Gate: "plan", Level: "warning", Message: "nothing is selected"},
			{Gate: "junk", Level: "error", Path: "upstream/src-b/skills/x/node_modules", Message: "junk directory", Unselected: true},
			{Gate: "vetted", Level: "warning", Path: "upstream/src-a/skills/x", Message: "no approval"},
		},
		VerdictViews: []app.VerdictView{
			{Code: "OK", Owner: "claude", Runtime: "claude", Destination: "/home/u/.claude/skills/hi/SKILL.md", ComponentID: "skills/own/hello", Type: app.Skills, Origin: "own", Component: "hello", Installed: "hi"},
			{Code: "MISSING", Owner: "claude", Runtime: "claude", Destination: "/home/u/.claude/skills/hi/notes.md", ComponentID: "skills/own/hello", Type: app.Skills, Origin: "own", Component: "hello", Installed: "hi"},
			{Code: "DRIFTED", Owner: "claude", Runtime: "claude", Destination: "/home/u/.claude/agents/scout.md", ComponentID: "agents/own/scout", Type: app.Agents, Origin: "own", Component: "scout", Installed: "scout", Edited: true, Adoptable: true},
			{Code: "STALE", Runtime: "claude", Destination: "/home/u/.claude/skills/old/SKILL.md", Type: app.Skills, Installed: "old", Action: "release"},
			{Code: "STALE", Runtime: "claude", Destination: "/home/u/.claude/skills/unedited/SKILL.md", Type: app.Skills, Installed: "unedited", Action: "delete"},
			{Code: "STALE", Runtime: "claude", Destination: "/home/u/.claude/skills/gone/SKILL.md", Type: app.Skills, Installed: "gone", Action: "none"},
			{Code: "STALE", Runtime: "claude", Destination: "/home/u/.claude/skills/renamed/SKILL.md", Type: app.Skills, Installed: "renamed", Action: "retire"},
			{Code: "STALE", Runtime: "claude", Destination: "/home/u/.claude/hooks/linked/HOOK.md", Type: app.Hooks, Installed: "linked", Action: "release-other"},
			{Code: "STALE", Runtime: "claude", Destination: "/home/u/.claude/skills/locked/SKILL.md", Type: app.Skills, Installed: "locked", Action: "refuse"},
			{Code: "INVALID", Owner: "claude", Runtime: "claude", Destination: "/home/u/.claude/settings.json", Key: "/hooks", Reason: "not an object\nfix the file"},
		},
		OverrideViews: []app.OverrideView{{Key: "own/hello", Installed: "hi"}},
		SourceViews: []app.SourceView{{
			Name: "src-a", ContentPath: "src-a/skills", URL: "https://example.com/a.git",
			Ref: "main", StagedRef: "v2", Pin: "0123456789abcdef0123456789abcdef01234567",
			NewRootPath: "skills", IncludePaths: []string{"skills/x/**/*"},
		}, {Name: "src-b", ContentPath: "src-b", URL: "https://example.com/b.git", Ref: "main", Unpinned: true}},
		DirtyNames: []string{"install.yml", "sources.yml"},
		Digest:     "sha256:" + strings.Repeat("f", 64),
		UpdateViews: []app.UpdateView{fullUpdate(), {
			Source: "src-b", Result: app.UpdateUnchanged, CheckedAt: checkedAt,
		}, {
			Source: "src-c", Result: app.UpdateFailed, CheckedAt: checkedAt,
			Error: "git fetch: exit status 128\nrepository not found",
		}, {
			ID: "u2", Source: "src-d", Result: app.UpdateAvailable, CheckedAt: checkedAt, Ref: "v2",
			CurrentPins:  []app.PinView{{Path: "src-d", SHA: strings.Repeat("3", 40)}},
			ProposedPins: []app.PinView{{Path: "src-d", SHA: strings.Repeat("4", 40)}},
			Blockers:     []string{}, Postponed: true, Returning: true,
		}},
		TagsViews: app.TagsView{
			ByID:    map[string][]string{"skills/own/hello": {"writing"}},
			Stale:   []app.StaleTags{{ID: "skills/own/gone", Tags: []string{"old"}}},
			Problem: "tags.yml: line 2: did not find expected key",
		},
		PostponementViews: []app.PostponementView{{
			ID: "h2.proposed", Source: "src-d", At: checkedAt, Ref: "v2", Note: "waits for\nthe go upgrade",
			Pins: []app.PinView{{Path: "src-d", SHA: strings.Repeat("4", 40)}},
		}},
	}
}

// fullHistory holds each kind and outcome of an entry.
func fullHistory() app.HistoryView {
	pin := func(c string) []app.PinView { return []app.PinView{{Path: "src-a", SHA: strings.Repeat(c, 40)}} }
	return app.HistoryView{
		Source: "src-a", Untracked: true, Unreadable: 2, Problem: "open x.jsonl\npermission denied",
		Revisions: []app.RevisionView{
			{ID: "h3.to", Pins: pin("2"), Since: checkedAt, Note: "needed for\ngo 1.27", Current: true},
			{ID: "h3.from", Pins: pin("1"), Since: checkedAt, Until: checkedAt},
		},
		Entries: []app.HistoryEntry{
			{ID: "h6", At: checkedAt, Kind: "return", Outcome: "applied", Ref: "main", RefFrom: "v1", From: pin("3"), To: pin("2"), Proposed: pin("2")},
			{ID: "h5", At: checkedAt, Kind: "postpone", Ref: "main", From: pin("2"), Proposed: pin("3"), Note: "later"},
			{ID: "h4", At: checkedAt, Kind: "fetch", Outcome: "failed", Ref: "main", From: pin("2"), To: pin("2"), Error: "vendir sync\nexit status 1"},
			{ID: "h3", At: checkedAt, Kind: "update", Outcome: "partial", Ref: "main", From: pin("1"), To: pin("2"), Proposed: pin("2"),
				Components: []app.HistoryComponent{
					{ID: "skills/src-a/x", Change: app.ChangeChanged, Approved: true},
					{ID: "skills/src-a/y", Change: app.ChangeAdded}, {ID: "hooks/src-a/z", Change: app.ChangeRemoved},
				}, Note: "needed for\ngo 1.27", Error: "disk full"},
			{ID: "h1", At: checkedAt, Kind: "add", Outcome: "applied", Ref: "main", To: pin("1")},
		},
	}
}

var checkedAt = time.Date(2026, 12, 12, 9, 30, 0, 0, time.UTC)

// fullUpdate is a staged update of src-a that changes, adds and removes
// a component, with every approval state.
func fullUpdate() app.UpdateView {
	sha := func(c string) string { return strings.Repeat(c, 40) }
	dig := func(c string) string { return "sha256-v1:" + strings.Repeat(c, 64) }
	return app.UpdateView{
		ID: "u1", Source: "src-a", Result: app.UpdateAvailable, CheckedAt: checkedAt,
		Stale: true, Ref: "main", PinOnly: true,
		CurrentPins:  []app.PinView{{Path: "src-a/skills", SHA: sha("1")}},
		ProposedPins: []app.PinView{{Path: "src-a/skills", SHA: sha("2")}},
		Components: []app.UpdateComponentView{
			{ID: "skills/src-a/x", Key: "src-a/x", Type: app.Skills, Name: "x", Change: app.ChangeChanged,
				Selected: true, Destinations: []string{"claude", "codex"}, CurrentDigest: dig("d"), ProposedDigest: dig("a"),
				Approval: app.UpdateNeedsReview, Findings: []app.FindingView{
					{Gate: "structural", Level: "error", Path: "skills/x/SKILL.md", Message: "no description"},
				}},
			{ID: "skills/src-a/y", Key: "src-a/y", Type: app.Skills, Name: "y", Change: app.ChangeChanged,
				Selected: true, Destinations: []string{"claude"}, CurrentDigest: dig("e"), ProposedDigest: dig("b"),
				Approval: app.UpdateConsented},
			{ID: "skills/src-a/n", Key: "src-a/n", Type: app.Skills, Name: "n", Change: app.ChangeAdded,
				Destinations: []string{}, ProposedDigest: dig("c"), Approval: app.UpdateApproved},
			{ID: "skills/src-a/o", Key: "src-a/o", Type: app.Skills, Name: "o", Change: app.ChangeRemoved,
				Destinations: []string{}, CurrentDigest: dig("9"), Approval: app.UpdateNotNeeded},
			{ID: "hooks/src-a/h", Key: "src-a/h", Type: app.Hooks, Name: "h", Change: app.ChangeAdded,
				Destinations: []string{"claude"}, Selected: true, Approval: app.UpdateRefused,
				Refused: "run.sh is not a regular file\na vendored component must be plain files"},
		},
		Blockers: []string{"src-a/x (skills) needs review", "src-a/x (skills) fails a check"},
	}
}

// fullDiff holds one file of each change, every op and every line
// ending, a binary file, and a file that turned from text to binary.
func fullDiff() app.DiffView {
	return app.DiffView{
		Old: "installed", New: "rendered",
		Files: []app.FileDiff{
			{Path: "a.md", Change: "changed", Lines: []app.DiffLine{
				{Op: ' ', Text: "same", EOL: "\n", OldLine: 1, NewLine: 1},
				{Op: '-', Text: "old", EOL: "\r\n", OldLine: 2},
				{Op: '+', Text: "new", EOL: "", NewLine: 2},
			}},
			{Path: "b.md", Change: "added", Lines: []app.DiffLine{{Op: '+', Text: "b", EOL: "\n", NewLine: 1}}},
			{Path: "c.md", Change: "removed", Lines: []app.DiffLine{{Op: '-', Text: "c", EOL: "\n", OldLine: 1}}},
			{Path: "d.md", Lines: []app.DiffLine{{Op: ' ', Text: "d", EOL: "\n", OldLine: 1, NewLine: 1}}},
			{
				Path: "e.png", Change: "changed", Binary: true,
				OldSize: 10, OldSHA256: strings.Repeat("a", 64), NewSize: 12, NewSHA256: strings.Repeat("b", 64),
			},
			{
				Path: "f.bin", Change: "changed", NewSize: 4, NewSHA256: strings.Repeat("c", 64),
				Lines: []app.DiffLine{{Op: '-', Text: "was text", EOL: "\n", OldLine: 1}},
			},
		},
	}
}

func fullReport(failed bool) app.Report {
	return app.Report{
		Verb: "install", Failed: failed, Unrecorded: "open x.jsonl\npermission denied",
		Changes: []app.ChangeView{
			{Kind: "pin", Path: "upstream/src-a/skills", Old: "0123456789ab", New: "ba9876543210"},
			{Kind: "added", Path: "upstream/src-a/skills/x/SKILL.md", New: "h2"},
			{Kind: "changed", Path: "upstream/src-a/skills/y/SKILL.md", Old: "h1", New: "h2"},
			{Kind: "removed", Path: "upstream/src-a/skills/z/SKILL.md", Old: "h1"},
			{Kind: "no-snapshot", Path: "upstream/src-b"},
		},
		Findings: fullState().FindingViews,
		Lines:    []string{"DRIFTED /home/u/.claude/agents/scout.md left in place (backed up)"},
	}
}

func fullBrowse() app.BrowseView {
	return app.BrowseView{
		URL: "https://example.com/a.git", Ref: "main", Commit: "0123456789abcdef0123456789abcdef01234567",
		Name: "a-2", Source: "src-a",
		Candidates: []app.CandidateView{{
			Type: app.Skills, Name: "x", Path: "skills/x", Description: "Does x.\nAnd more.",
			Preview: "---\nname: x\n---\nDo x.\n", Problem: "no SKILL.md", Vendored: "src-a",
		}},
		Vendored: []string{"src-a"},
	}
}

func fullReview() app.VetView {
	return app.VetView{
		ID: "r1", Key: "src-a/x", Type: app.Skills, Source: "src-a",
		Digest: strings.Repeat("d", 64), Base: "20261101T120000Z_0123456789ab",
		BaseLabel: "approved snapshot 20261101T120000Z_0123456789ab",
		Files:     fullDiff().Files, Findings: fullState().FindingViews,
		Approved: true, Refused: "a file is a symlink\nit can never be approved",
		Destinations: []string{"claude", "codex"},
	}
}

// fullUpdateReview is a review of a staged update's component whose
// approved base is a snapshot, so it also diffs the current files.
func fullUpdateReview() app.VetView {
	v := fullReview()
	v.ID, v.Update, v.Approved, v.Refused = "r2", "u1", false, ""
	v.Current = fullDiff().Files[:1]
	v.CurrentPin, v.ProposedPin = strings.Repeat("1", 40), strings.Repeat("2", 40)
	return v
}

// fullSearch holds a match in each field and a cut result.
func fullSearch() app.SearchView {
	return app.SearchView{
		Query: "hello", Truncated: true,
		Hits: []app.SearchHit{{
			ID: "skills/own/hello", Type: app.Skills, Origin: "own", Name: "hello", Installed: "hi", More: true,
			Matches: []app.SearchMatch{
				{Field: app.SearchName, Excerpt: "hello"},
				{Field: app.SearchDescription, File: "SKILL.md", Path: "/home/u/.config/dotcrate/skills/hello/SKILL.md", Line: 3, Excerpt: "Say hello."},
				{Field: app.SearchText, File: "docs/a.md", Path: "/home/u/.config/dotcrate/skills/hello/docs/a.md", Line: 12, Excerpt: "Hello again"},
			},
		}},
		Skipped: app.SearchSkipped{Binary: 1, Large: 2, NonRegular: 3, Unreadable: 4, Outside: 5},
	}
}

func fixtures() []fixture {
	running := func(kind, verb string, cancellable bool) JobInfo {
		return JobInfo{JobID: "j7", Kind: kind, Verb: verb, Cancellable: cancellable}
	}
	jobs := []JobInfo{
		running(KindRun, "update", true), running(KindRun, "check", false),
		running(KindRun, "install", true), running(KindRun, "uninstall", false),
		running(KindAdd, "", true), running(KindBrowse, "", true), running(KindVet, "", false),
		running(KindRun, VerbApplyUpdate, true), running(KindUpdates, "", true),
	}
	report, failed := reportOf(fullReport(false)), reportOf(fullReport(true))
	browse := browseOf("b3", fullBrowse())
	var errs []ErrorResponse
	for _, code := range Codes {
		errs = append(errs, errorResponse(7, code, "why\nand what to do", ""))
	}
	errs = append(errs, errorResponse(7, CodeBusy, "a job is running", "j7"))
	var runs []RunRequest
	for _, verb := range []string{"update", "check", "install", "uninstall"} {
		runs = append(runs, RunRequest{Revision: 7, Verb: verb})
	}
	ref := func(raw string) string { return newRef(raw).Ref }
	runs = append(runs, RunRequest{Revision: 7, Verb: "update", Source: ref("src-a")},
		RunRequest{Revision: 7, Verb: "install", PlanDigest: "sha256:" + strings.Repeat("f", 64)})

	return []fixture{
		// responses
		{"state", stateResponse(7, fullState())},
		{"state-empty", stateResponse(1, fakeState{})},
		{"adopt", adoptResponse(8, fakeState{}, "skills/hello/SKILL.md")},
		{"restore", restoreResponse(8, fakeState{}, true)},
		{"pending", pendingResponse(7, fullDiff().Files[:1])},
		{"file", fileResponse(7, []byte("---\nname: hello\n---\nSay hello.\n"))},
		{"search", searchResponse(7, fullSearch())},
		{"diff", diffOf(7, fullDiff())},
		{"backups", backupsResponse(7, []string{"20261101T120000.000000000Z"})},
		{"plan-add", planAddResponse(7, []app.AddLine{
			{Path: "skills/x", Source: "src-a", Extends: true}, {Path: "skills/y", Source: "a-2"},
		})},
		{"history", []HistoryResponse{historyResponse(7, fullHistory()), historyResponse(7, app.HistoryView{Source: "src-b"})}},
		{"update-review", UpdateReviewResponse{Revision: 7, Review: reviewOf(fullUpdateReview())}},
		{"job-started", JobStarted{Revision: 7, JobID: "j7"}},
		{"ack", Ack{Revision: 7}},
		{"jobs", []JobsResponse{
			{Revision: 7, Current: nil, Last: map[string]string{}},
			{Revision: 7, Current: &CurrentJob{State: "reserved"}, Last: map[string]string{KindRun: "j6"}},
			{Revision: 7, Current: &CurrentJob{State: "running", JobInfo: &jobs[0]}, Last: map[string]string{
				KindRun: "j6", KindAdd: "j5", KindBrowse: "j4", KindVet: "j3",
			}},
		}},
		{"errors", errs},
		// event payloads
		{"started", jobs},
		{"progress", []Progress{{Line: "fetch"}, {Line: "install"}}},
		{"finished", []Finished{
			{Kind: KindRun, Revision: 8, Report: &report},
			{Kind: KindRun, Revision: 8, Report: &failed, Error: jobError(CodeRefused, "vendir failed\nexit status 1")},
			{Kind: KindAdd, Revision: 8, Report: &report},
			{Kind: KindBrowse, Revision: 7, Browse: &browse},
			{Kind: KindBrowse, Revision: 7, Error: jobError(CodeCanceled, "context canceled")},
			{Kind: KindVet, Revision: 7, Vet: ptr(vetResult([]app.VetView{fullReview()}))},
			{Kind: KindVet, Revision: 7, Vet: ptr(vetResult(nil))},
			{Kind: KindUpdates, Revision: 8, Updates: &UpdatesResult{Updates: each(fullState().UpdateViews, updateOf)}},
			{Kind: KindUpdates, Revision: 8, Updates: &UpdatesResult{Updates: []Update{}}, Error: jobError(CodeCanceled, "context canceled")},
		}},
		// request bodies
		{"req-revision", RevisionRequest{Revision: 7}},
		{"req-cancel", CancelRequest{}},
		{"req-toggle", []ToggleRequest{
			{Revision: 7, Runtime: "claude", Type: "skills", Installed: ref("hi"), On: true},
			{Revision: 7, Runtime: "codex", Type: "skills", Installed: ref("hi"), OwnList: true},
		}},
		{"req-list", []ListRequest{
			{Revision: 7, Runtime: "claude", Type: "skills", Names: nil},
			{Revision: 7, Runtime: "claude", Type: "skills", Names: []NameItem{}},
			{Revision: 7, Runtime: "claude", Type: "skills", Names: []NameItem{{Ref: ptr(ref("hi"))}, {Text: ptr("later")}}},
		}},
		{"req-preset", []PresetRequest{{Revision: 7, Runtime: "claude", Preset: "lean"}, {Revision: 7, Runtime: "codex"}}},
		{"req-preset-toggle", PresetToggleRequest{Revision: 7, Preset: "lean", Installed: ref("hi"), On: true}},
		{"req-override", OverrideRequest{Revision: 7, Key: ref("own/hello"), Installed: "hi"}},
		{"req-tags", TagsRequest{Revision: 7, ID: ref("skills/own/hello"), Tags: []string{"writing"}}},
		{"req-ref", RefRequest{Revision: 7, Source: ref("src-a"), GitRef: "v2"}},
		{"req-adopt", AdoptRequest{Revision: 7, Dest: ref("/home/u/.claude/agents/scout.md")}},
		{"req-restore", RestoreRequest{
			Revision: 7, Dest: ref("/home/u/.claude/agents/scout.md"), Generation: ref("20261101T120000.000000000Z"),
		}},
		{"req-run", runs},
		{"req-browse", []BrowseRequest{
			{Revision: 7, URL: "https://example.com/a.git", GitRef: "main"},
			{Revision: 7, Source: ref("src-a")},
		}},
		{"req-plan-add", PlanAddRequest{Revision: 7, Name: "a-2", Paths: []string{ref("skills/x")}}},
		{"req-add", AddRequest{Revision: 7, Browse: "b3", Name: "a-2", Paths: []string{ref("skills/x")}}},
		{"req-vet", []VetRequest{{Revision: 7, Key: ref("src-a/x")}, {Revision: 7}}},
		{"req-check-updates", []CheckUpdatesRequest{
			{Revision: 7, Sources: []string{ref("src-a")}}, {Revision: 7}, {Revision: 7, Sources: []string{ref("src-a")}, Resume: true},
		}},
		{"req-stage-revision", StageRevisionRequest{Revision: 7, Source: ref("src-a"), ID: "h3.from"}},
		{"req-postpone", PostponeRequest{Revision: 7, Note: "later"}},
		{"req-update-review", UpdateReviewRequest{Revision: 7, Key: ref("src-a/x"), Type: "skills"}},
		{"req-apply-update", ApplyUpdateRequest{Revision: 7, Update: "u1", Note: "needed for go 1.27"}},
	}
}

// tsType is the TypeScript type a fixture is declared with: its Go type
// name, or that name and [] for a list.
func tsType(t reflect.Type) string {
	if t.Kind() == reflect.Slice {
		return t.Elem().Name() + "[]"
	}
	return t.Name()
}

// camel turns a fixture's kebab-case name into its TypeScript constant.
func camel(name string) string {
	parts := strings.Split(name, "-")
	for i := 1; i < len(parts); i++ {
		parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
	}
	return strings.Join(parts, "")
}

// goldenFiles renders every fixture's two files, by path.
func goldenFiles(t *testing.T, fs []fixture) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	for _, f := range fs {
		data, err := json.MarshalIndent(f.value, "", "  ")
		if err != nil {
			t.Fatalf("%s: %v", f.name, err)
		}
		out[filepath.Join(jsonDir, f.name+".json")] = append(slices.Clone(data), '\n')
		typ := tsType(reflect.TypeOf(f.value))
		var ts bytes.Buffer
		fmt.Fprintf(&ts, "// Written by the golden test of internal/ui (go test ./internal/ui -update).\n")
		fmt.Fprintf(&ts, "// Do not edit. tsc checks this literal against the hand-written type.\n")
		fmt.Fprintf(&ts, "import type { %s } from \"../types\";\n\n", strings.TrimSuffix(typ, "[]"))
		fmt.Fprintf(&ts, "export const %s: %s = %s;\n", camel(f.name), typ, data)
		out[filepath.Join(tsDir, f.name+".ts")] = ts.Bytes()
	}
	return out
}

// compareGolden returns what differs between the files on disk and
// want: a file that is missing, one whose bytes differ, and one in a
// golden directory that no fixture writes any more.
func compareGolden(want map[string][]byte, dirs ...string) []string {
	var problems []string
	for _, path := range slices.Sorted(mapKeysOf(want)) {
		got, err := os.ReadFile(path)
		switch {
		case err != nil:
			problems = append(problems, fmt.Sprintf("%s: %v", path, err))
		case !bytes.Equal(got, want[path]):
			problems = append(problems, fmt.Sprintf("%s differs from what the fixtures give", path))
		}
	}
	for _, dir := range dirs {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if _, ok := want[filepath.Join(dir, e.Name())]; !ok {
				problems = append(problems, fmt.Sprintf("%s: no fixture writes this file", filepath.Join(dir, e.Name())))
			}
		}
	}
	return problems
}

func mapKeysOf(m map[string][]byte) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// The committed golden files are what the fixtures serialise to. A
// renamed Go field, a changed tag or a changed mapping fails here; run
// the test with -update to accept a change, and commit both
// directories.
func TestGoldenShapes(t *testing.T) {
	want := goldenFiles(t, fixtures())
	if *update {
		for _, dir := range []string{jsonDir, tsDir} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if _, ok := want[filepath.Join(dir, e.Name())]; !ok {
					if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		for path, data := range want {
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, p := range compareGolden(want, jsonDir, tsDir) {
		t.Error(p)
	}
	if t.Failed() {
		t.Log("run `go test ./internal/ui -update` to rewrite the golden files, then review the diff")
	}
}

// compareGolden reports a changed, a missing and a leftover file.
func TestCompareGoldenReportsEachDifference(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("same.json", "1\n")
	write("changed.json", "old\n")
	write("leftover.json", "x\n")
	got := compareGolden(map[string][]byte{
		filepath.Join(dir, "same.json"):    []byte("1\n"),
		filepath.Join(dir, "changed.json"): []byte("new\n"),
		filepath.Join(dir, "missing.json"): []byte("m\n"),
	}, dir)
	sort.Strings(got)
	if len(got) != 3 ||
		!strings.Contains(got[0], "changed.json differs") ||
		!strings.Contains(got[1], "leftover.json: no fixture") ||
		!strings.Contains(got[2], "missing.json") {
		t.Errorf("compareGolden = %q", got)
	}
}

// declaredStructs lists the struct types that types.go declares.
func declaredStructs(t *testing.T) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "types.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gen.Specs {
			if ts, ok := spec.(*ast.TypeSpec); ok {
				if _, ok := ts.Type.(*ast.StructType); ok {
					out = append(out, ts.Name.Name)
				}
			}
		}
	}
	return out
}

// isEmpty reports a field that a fixture leaves out: a zero value, or a
// list or map with nothing in it.
func isEmpty(v reflect.Value) bool {
	if v.Kind() == reflect.Slice || v.Kind() == reflect.Map {
		return v.Len() == 0
	}
	return v.IsZero()
}

// optional reports a field that can be absent on the wire: null (a
// pointer) or left out (omitempty).
func optional(f reflect.StructField) bool {
	return f.Type.Kind() == reflect.Pointer || strings.Contains(f.Tag.Get("json"), ",omitempty")
}

// coverage returns what the fixtures leave unchecked: a struct of
// declared that no fixture holds, a field that is empty in every
// fixture, an optional field that is never absent, and a value of a
// closed set that no fixture shows or that is outside the set. A shape
// the fixtures do not show is a shape neither golden file fixes.
func coverage(fs []fixture, declared []string) []string {
	type key struct{ typ, field string }
	types := map[string]reflect.Type{}
	set, unset := map[key]bool{}, map[key]bool{}
	seen := map[key]map[string]bool{}
	var problems []string
	for _, f := range fs {
		walk(reflect.ValueOf(f.value), func(owner reflect.Type, sf reflect.StructField, v reflect.Value) {
			k := key{owner.Name(), sf.Name}
			types[owner.Name()] = owner
			if isEmpty(v) {
				unset[k] = true
			} else {
				set[k] = true
			}
			if values, ok := enumOf(sf); ok {
				if seen[k] == nil {
					seen[k] = map[string]bool{}
				}
				for _, s := range leafStrings(v) {
					seen[k][s] = true
					if !slices.Contains(values, s) {
						problems = append(problems, fmt.Sprintf("%s: %s.%s holds %q, which its enum tag does not list", f.name, k.typ, k.field, s))
					}
				}
			}
		})
		// a fixture that is an empty struct has no field to walk
		t := reflect.TypeOf(f.value)
		if t.Kind() == reflect.Struct {
			types[t.Name()] = t
		}
	}
	for _, name := range declared {
		t, ok := types[name]
		if !ok {
			problems = append(problems, fmt.Sprintf("%s: no fixture holds this type", name))
			continue
		}
		for i := range t.NumField() {
			sf := t.Field(i)
			k := key{name, sf.Name}
			if !set[k] {
				problems = append(problems, fmt.Sprintf("%s.%s is empty in every fixture", name, sf.Name))
			}
			if optional(sf) && !unset[k] {
				problems = append(problems, fmt.Sprintf("%s.%s is optional but set in every fixture", name, sf.Name))
			}
			values, _ := enumOf(sf)
			for _, v := range values {
				if !seen[k][v] {
					problems = append(problems, fmt.Sprintf("%s.%s: no fixture shows the value %q", name, sf.Name, v))
				}
			}
		}
	}
	return problems
}

// The fixtures show every type of types.go, every field with a value,
// every optional field also absent, and every value of every closed
// set.
func TestFixturesCoverEveryShape(t *testing.T) {
	for _, p := range coverage(fixtures(), declaredStructs(t)) {
		t.Error(p)
	}
}

// coverage reports what a set of fixtures leaves out.
func TestCoverageReportsWhatFixturesLeaveOut(t *testing.T) {
	// Finding: Path stays set, so "optional but set"; Message and
	// Unselected stay empty; Level shows one of its two values, and one
	// outside them.
	got := coverage([]fixture{
		{"a", Finding{Gate: "g", Level: "error", Path: &Ref{Label: "l", Ref: "r"}}},
		{"b", Finding{Gate: "g", Level: "fatal", Path: &Ref{Label: "l", Ref: "r"}}},
	}, []string{"Finding", "Ref", "State"})
	for _, want := range []string{
		"Finding.Message is empty in every fixture",
		"Finding.Unselected is empty in every fixture",
		"Finding.Path is optional but set in every fixture",
		`Finding.Level: no fixture shows the value "warning"`,
		`b: Finding.Level holds "fatal", which its enum tag does not list`,
		"State: no fixture holds this type",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("coverage does not report %q; it reports %q", want, got)
		}
	}
	if len(got) != 6 {
		t.Errorf("coverage reports %d problems, want 6: %q", len(got), got)
	}
}

// The enum tag of an error's code lists exactly Codes, and a job's
// kinds are the four kinds.
func TestEnumTagsMatchTheConstants(t *testing.T) {
	code, _ := reflect.TypeFor[ErrorResponse]().FieldByName("Code")
	if got, _ := enumOf(code); !slices.Equal(got, Codes) {
		t.Errorf("ErrorResponse.Code enum = %q, want Codes %q", got, Codes)
	}
	kinds := []string{KindRun, KindAdd, KindBrowse, KindVet, KindUpdates}
	for _, typ := range []reflect.Type{reflect.TypeFor[JobInfo](), reflect.TypeFor[Finished]()} {
		kind, _ := typ.FieldByName("Kind")
		if got, _ := enumOf(kind); !slices.Equal(got, kinds) {
			t.Errorf("%s.Kind enum = %q, want %q", typ.Name(), got, kinds)
		}
	}
}

// The fixtures themselves are escaped and hold no null list.
func TestFixturesAreEscapedAndHoldNoNullList(t *testing.T) {
	for _, f := range fixtures() {
		if strings.HasPrefix(f.name, "req-") {
			continue // a request is not shown, and null names mean "drop the key"
		}
		checkEscaped(t, f.value)
		checkNoNil(t, f.value)
	}
}
