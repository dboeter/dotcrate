package ui

import (
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// This file maps the facade's views to the API types, one function per
// view. Every string of a view passes through line or text on the way,
// also one that dotcrate itself made (a runtime name, a kind): for those the
// escape changes nothing, and no field needs an argument for why it is
// safe. Only an error code passes unchanged: it is one of the constants
// of codes.go.

// line escapes a one-line field, so a newline in a name cannot look
// like another name (gui.md, API types).
func line(s string) string { return textfmt.EscapeLine(s) }

// text escapes multi-line text and keeps its line breaks.
func text(s string) string { return textfmt.Escape(s) }

// errorText is text for an error: a path in it stays on one line.
func errorText(err error) string { return textfmt.EscapeError(err) }

// newRef pairs raw's label with the reference the page sends back.
func newRef(raw string) Ref {
	return Ref{Label: line(raw), Ref: base64.RawURLEncoding.EncodeToString([]byte(raw))}
}

// decodeRef returns the raw value of a reference the page sent back.
// The value is whatever a client chose to send, so the facade validates
// it as it validates any caller's input.
func decodeRef(ref string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(ref)
	if err != nil {
		return "", fmt.Errorf("malformed ref: %w", err)
	}
	return string(raw), nil
}

// each maps a list and never returns nil, so an empty list serialises
// as [] (gui.md, API types).
func each[T, U any](in []T, f func(T) U) []U {
	out := make([]U, 0, len(in))
	for _, v := range in {
		out = append(out, f(v))
	}
	return out
}

// stateReader is the part of the facade that stateOf reads.
type stateReader interface {
	ConfigDir() string
	Home() string
	Components() []app.ComponentView
	Runtimes() []app.RuntimeView
	Records() []app.RecordView
	Findings() []app.FindingView
	PlanError() string
	Status() []app.VerdictView
	Overrides() []app.OverrideView
	Presets() []app.PresetView
	Sources() []app.SourceView
	Dirty() []string
	Needs() []app.Need
	PlanDigest() string
	Updates() []app.UpdateView
	Postponements() []app.PostponementView
	Tags() app.TagsView
}

func stateOf(f stateReader) State {
	tags := f.Tags()
	return State{
		ConfigDir:  line(f.ConfigDir()),
		Home:       line(f.Home()),
		Components: each(f.Components(), func(c app.ComponentView) Component { return componentOf(c, tags.ByID[c.ID]) }),
		Runtimes:   each(f.Runtimes(), runtimeOf),
		Records:    each(f.Records(), recordOf),
		Findings:   each(f.Findings(), findingOf),
		PlanError:  line(f.PlanError()),
		Status:     each(f.Status(), verdictOf),
		Overrides:  each(f.Overrides(), overrideOf),
		Presets:    each(f.Presets(), presetOf),
		Sources:    each(f.Sources(), sourceOf),
		Dirty:      each(f.Dirty(), line),
		Needs:      each(f.Needs(), needOf),
		PlanDigest: line(f.PlanDigest()),
		Updates:    each(f.Updates(), updateOf),
		Postponed:  each(f.Postponements(), postponementOf),
		Tags:       tagsOf(tags),
	}
}

func componentOf(c app.ComponentView, tags []string) Component {
	out := Component{
		ID:          line(c.ID),
		Type:        line(string(c.Type)),
		Origin:      line(c.Origin),
		Name:        line(c.Name),
		Description: line(c.Description),
		// The facade's view has no key; Vet and SetOverride take
		// origin/name.
		Key:       newRef(c.Origin + "/" + c.Name),
		Installed: newRef(c.Installed),
		Preview:   newRef(c.Preview),
		Runtimes:  map[string]string{},
		Vendored:  c.Vendored,
		Source:    line(c.Source),
		Pins:      each(c.Pins, line),
		Approval:  line(string(c.Approval)),
		Refused:   line(c.Refused),
		Digest:    line(c.Digest),
		Selected:  c.Selected,
		Update:    line(string(c.Update)),
		Tags:      each(tags, line),
		TagID:     newRef(c.ID),
	}
	for rt, state := range c.Runtimes {
		out.Runtimes[line(rt)] = line(string(state))
	}
	return out
}

func tagsOf(v app.TagsView) Tags {
	return Tags{
		Stale: each(v.Stale, func(t app.StaleTags) StaleTags {
			return StaleTags{ID: newRef(t.ID), Tags: each(t.Tags, line)}
		}),
		Problem: text(v.Problem),
	}
}

func runtimeOf(r app.RuntimeView) Runtime {
	out := Runtime{
		Name:      line(r.Name),
		Installed: r.Installed,
		Types:     each(r.Types, func(t app.ComponentType) string { return line(string(t)) }),
		Lists:     map[string]List{},
	}
	for t, l := range r.Lists {
		out.Lists[line(string(t))] = listOf(l)
	}
	return out
}

func listOf(l app.ListView) List {
	return List{
		Mode:    line(l.Mode),
		Names:   each(l.Names, newRef),
		Exclude: each(l.Exclude, newRef),
		Preset:  line(l.Preset),
	}
}

func presetOf(p app.PresetView) Preset {
	return Preset{
		Name:     line(p.Name),
		List:     listOf(p.List),
		Runtimes: each(p.Runtimes, line),
		Selects:  each(p.Selects, newRef),
		Problem:  text(p.Problem),
	}
}

func recordOf(r app.RecordView) PlanRecord {
	return PlanRecord{
		Line:        line(r.Line),
		Kind:        line(r.Kind),
		Owner:       line(r.Owner),
		Source:      newRef(r.Source),
		Destination: newRef(r.Destination),
		ComponentID: line(r.ComponentID),
		Origin:      line(r.Origin),
		Component:   line(r.Component),
		Installed:   line(r.Installed),
		Renderer:    line(r.Renderer),
	}
}

func findingOf(f app.FindingView) Finding {
	out := Finding{Gate: line(f.Gate), Level: line(f.Level), Message: line(f.Message), Unselected: f.Unselected}
	if f.Path != "" {
		ref := newRef(f.Path)
		out.Path = &ref
	}
	return out
}

func needOf(n app.Need) Need {
	return Need{Kind: line(n.Kind), Count: n.Count, Text: line(n.Text)}
}

func verdictOf(v app.VerdictView) Verdict {
	return Verdict{
		Code:        line(v.Code),
		Owner:       line(v.Owner),
		Runtime:     line(v.Runtime),
		Destination: newRef(v.Destination),
		Key:         line(v.Key),
		Reason:      line(v.Reason),
		Action:      line(string(v.Action)),
		ComponentID: line(v.ComponentID),
		Type:        line(string(v.Type)),
		Origin:      line(v.Origin),
		Component:   line(v.Component),
		Installed:   line(v.Installed),
		Edited:      v.Edited && v.Key == "", // the page counts files with it
		Adoptable:   v.Adoptable,
	}
}

func overrideOf(o app.OverrideView) Override {
	return Override{Key: newRef(o.Key), Installed: line(o.Installed)}
}

func sourceOf(s app.SourceView) Source {
	return Source{
		Name:         newRef(s.Name),
		ContentPath:  line(s.ContentPath),
		URL:          line(s.URL),
		GitRef:       line(s.Ref),
		StagedGitRef: line(s.StagedRef),
		Pin:          line(s.Pin),
		NewRootPath:  line(s.NewRootPath),
		IncludePaths: each(s.IncludePaths, line),
	}
}

func fileDiffOf(f app.FileDiff) FileDiff {
	change := line(f.Change)
	if change == "" {
		change = "unchanged"
	}
	return FileDiff{
		Path:      line(f.Path),
		Change:    change,
		Binary:    f.Binary,
		Lines:     each(f.Lines, diffLineOf),
		OldSize:   f.OldSize,
		NewSize:   f.NewSize,
		OldSHA256: line(f.OldSHA256),
		NewSHA256: line(f.NewSHA256),
	}
}

func diffLineOf(l app.DiffLine) DiffLine {
	out := DiffLine{
		Op:      line(string(rune(l.Op))),
		Text:    text(l.Text),
		OldLine: l.OldLine,
		NewLine: l.NewLine,
	}
	switch l.EOL {
	case "\n":
		out.EOL = "lf"
	case "\r\n":
		out.EOL = "crlf"
	case "":
		out.EOL = "none"
	default:
		// The facade knows no other ending. If one arrives, show it
		// rather than call it one of the three.
		out.EOL = line(l.EOL)
	}
	return out
}

func diffOf(revision int64, d app.DiffView) DiffResponse {
	return DiffResponse{Revision: revision, Old: line(d.Old), New: line(d.New), Files: each(d.Files, fileDiffOf)}
}

// changeOf splits a report line's path into its source and, for a file
// line, the file inside that source: a source's directory is always one
// segment under upstream/, and the rest is relative to it, as
// UpstreamDiff's paths are (gui.md, API types).
func changeOf(c app.ChangeView) Change {
	out := Change{Kind: line(c.Kind), Path: line(c.Path), Old: line(c.Old), New: line(c.New)}
	source, file, _ := strings.Cut(strings.TrimPrefix(c.Path, "upstream/"), "/")
	out.Source = newRef(source)
	switch c.Kind {
	case "added", "changed", "removed":
		ref := newRef(file)
		out.File = &ref
	}
	return out
}

func reportOf(r app.Report) Report {
	return Report{
		Verb:       line(r.Verb),
		Changes:    each(r.Changes, changeOf),
		Findings:   each(r.Findings, findingOf),
		Lines:      each(r.Lines, line),
		Failed:     r.Failed,
		Unrecorded: text(r.Unrecorded),
	}
}

func candidateOf(c app.CandidateView) Candidate {
	return Candidate{
		Type:        line(string(c.Type)),
		Name:        line(c.Name),
		Path:        newRef(c.Path),
		Description: text(c.Description),
		Preview:     text(c.Preview),
		Problem:     line(c.Problem),
		Vendored:    line(c.Vendored),
	}
}

// browseOf maps a browse result that the server keeps under id (gui.md, One session).
func browseOf(id string, b app.BrowseView) Browse {
	return Browse{
		ID:         line(id),
		URL:        line(b.URL),
		GitRef:     line(b.Ref),
		Commit:     line(b.Commit),
		Name:       line(b.Name),
		Source:     line(b.Source),
		Candidates: each(b.Candidates, candidateOf),
		Vendored:   each(b.Vendored, line),
	}
}

func addLineOf(l app.AddLine) AddLine {
	return AddLine{Path: line(l.Path), Source: line(l.Source), Extends: l.Extends}
}

func reviewOf(v app.VetView) Review {
	return Review{
		ID:           line(v.ID),
		Key:          newRef(v.Key),
		Type:         line(string(v.Type)),
		Source:       line(v.Source),
		Digest:       line(v.Digest),
		Base:         line(v.Base),
		Files:        each(v.Files, fileDiffOf),
		Findings:     each(v.Findings, findingOf),
		Approved:     v.Approved,
		Refused:      line(v.Refused),
		BaseLabel:    line(v.BaseLabel),
		Destinations: each(v.Destinations, line),
		Update:       line(v.Update),
		Current:      each(v.Current, fileDiffOf),
		CurrentPin:   line(v.CurrentPin),
		ProposedPin:  line(v.ProposedPin),
	}
}

func updateOf(u app.UpdateView) Update {
	checked := ""
	if !u.CheckedAt.IsZero() {
		checked = u.CheckedAt.UTC().Format(time.RFC3339)
	}
	return Update{
		ID:           line(u.ID),
		Source:       newRef(u.Source),
		Result:       line(string(u.Result)),
		CheckedAt:    line(checked),
		Error:        text(u.Error),
		Stale:        u.Stale,
		GitRef:       line(u.Ref),
		CurrentPins:  each(u.CurrentPins, pinOf),
		ProposedPins: each(u.ProposedPins, pinOf),
		PinOnly:      u.PinOnly,
		Postponed:    u.Postponed,
		Returning:    u.Returning,
		Components:   each(u.Components, updateComponentOf),
		Blockers:     each(u.Blockers, line),
		Ready:        u.Result == app.UpdateAvailable && !u.Stale && len(u.Blockers) == 0,
	}
}

func pinOf(p app.PinView) Pin { return Pin{Path: line(p.Path), SHA: line(p.SHA)} }

func updateComponentOf(c app.UpdateComponentView) UpdateComponent {
	return UpdateComponent{
		ID:             line(c.ID),
		Key:            newRef(c.Key),
		Type:           line(string(c.Type)),
		Name:           line(c.Name),
		Change:         line(string(c.Change)),
		Selected:       c.Selected,
		Destinations:   each(c.Destinations, line),
		CurrentDigest:  line(c.CurrentDigest),
		ProposedDigest: line(c.ProposedDigest),
		Approval:       line(string(c.Approval)),
		Refused:        line(c.Refused),
		Findings:       each(c.Findings, findingOf),
	}
}

// The functions below build the responses that hold a string or a list
// from outside a view: a facade call's plain result, or an error. They
// are the only way this package makes those responses, so such a string
// is escaped as a view's strings are.

func stateResponse(revision int64, f stateReader) StateResponse {
	return StateResponse{Revision: revision, State: stateOf(f)}
}

// adoptResponse answers Adopt, whose result is the written path.
func adoptResponse(revision int64, f stateReader, written string) AdoptResponse {
	return AdoptResponse{Revision: revision, State: stateOf(f), Written: line(written)}
}

func restoreResponse(revision int64, f stateReader, changed bool) RestoreResponse {
	return RestoreResponse{Revision: revision, State: stateOf(f), Changed: changed}
}

func pendingResponse(revision int64, files []app.FileDiff) PendingResponse {
	return PendingResponse{Revision: revision, Files: each(files, fileDiffOf)}
}

// fileResponse answers File. A file that is not text shows its bytes
// escaped, as dotcrate review shows them.
func fileResponse(revision int64, content []byte) FileResponse {
	return FileResponse{Revision: revision, Content: text(string(content))}
}

func backupsResponse(revision int64, generations []string) BackupsResponse {
	return BackupsResponse{Revision: revision, Generations: each(generations, newRef)}
}

func planAddResponse(revision int64, lines []app.AddLine) PlanAddResponse {
	return PlanAddResponse{Revision: revision, Lines: each(lines, addLineOf)}
}

func vetResult(views []app.VetView) VetResult {
	return VetResult{Reviews: each(views, reviewOf)}
}

// errorResponse is an error answer. The message can quote a path, a
// name or a child process's output, so it is escaped. jobID is set only
// on "busy" while a job runs.
func errorResponse(revision int64, code, message, jobID string) ErrorResponse {
	return ErrorResponse{Code: code, Message: text(message), Revision: revision, JobID: line(jobID)}
}

// jobError is why a job failed, escaped as errorResponse escapes.
func jobError(code, message string) *JobError {
	return &JobError{Code: code, Message: text(message)}
}
