// Package ui is the GUI's server side (docs/architecture/gui.md): the
// JSON API that dotcrate-ui serves over one facade session.
//
// This file holds every type that travels over the API, and nothing
// else: the golden test reads it to check that each struct has a
// fixture. The shapes differ from the facade's views (gui.md, API types). Every string
// shown to the user is escaped, a value the page sends back is a Ref
// pair (gui.md, API types), and a list is never null. web/src/api/types.ts declares
// the same shapes by hand; the golden test keeps the two in step.
//
// Struct tags the golden test reads:
//
//   - enum:"a|b": the closed set of values a string field takes. An
//     empty item, as in enum:"|a", is the empty string.
//   - text:"multi": the field holds multi-line text (textfmt.Escape).
//     Every other string holds one line (textfmt.EscapeLine).
//   - text:"raw": the field is not text for display: a Ref's ref, or a
//     request field (a ref, or text the user typed).
package ui

// Ref is a value the server names and the page sends back: the page
// shows Label and returns Ref unchanged. Ref is the base64url of the raw
// bytes, because the escape that makes Label cannot be undone.
type Ref struct {
	Label string `json:"label"`
	Ref   string `json:"ref" text:"raw"`
}

// State is everything the page shows of the session without a further
// read.
type State struct {
	ConfigDir  string       `json:"configDir"`
	Home       string       `json:"home"`
	Components []Component  `json:"components"`
	Runtimes   []Runtime    `json:"runtimes"`
	Records    []PlanRecord `json:"records"`
	Findings   []Finding    `json:"findings"`
	PlanError  string       `json:"planError" text:"multi"`
	Status     []Verdict    `json:"status"`
	Overrides  []Override   `json:"overrides"`
	Presets    []Preset     `json:"presets"`
	Sources    []Source     `json:"sources"`
	Dirty      []string     `json:"dirty"` // the manifests with staged edits
	Needs      []Need       `json:"needs"` // what the person does next, most urgent first
	// PlanDigest fingerprints the complete install plan the state shows;
	// /jobs/run with verb install and this digest refuses a plan that
	// changed since. Empty when the plan does not compose.
	PlanDigest string   `json:"planDigest"`
	Updates    []Update `json:"updates"` // the last check of each source checked in this session
	// Postponed is the revision each source waits on, put off by the
	// person; it outlives dotcrate-ui, unlike Updates.
	Postponed []Postponement `json:"postponed"`
	Tags      Tags           `json:"tags"`
}

// Tags is what the components do not say about tags.yml: the entries
// whose component is gone or renamed, and why the file cannot be read.
type Tags struct {
	Stale   []StaleTags `json:"stale"`
	Problem string      `json:"problem" text:"multi"`
}

// StaleTags is an entry that names no component. /tags takes ID.Ref
// with no tags to remove it.
type StaleTags struct {
	ID   Ref      `json:"id"`
	Tags []string `json:"tags"`
}

// Need is one thing the person has to do next (app.Needs, the list the
// CLI and TUI show too). Text is one sentence without a final period
// that names no command; the page maps Kind to the screen that does it.
type Need struct {
	Kind  string `json:"kind" enum:"unsaved|plan|check|review|drift|unpinned"`
	Count int    `json:"count"`
	Text  string `json:"text"`
}

// Component is one discovered component. ID is its identity,
// <type>/<origin>/<name>, for the page to key on, never to parse. Key is
// origin/name, which /edits/override and /jobs/vet take; Installed is the
// name the list edits take; Preview is the file /file shows for it.
// Description is what that file says the component is for, on one line.
// Runtimes maps a runtime name to the component's state there. Approval
// is about the files in the config now: a vendored component needs an
// approval of its Digest; Refused says why it can never have one.
// Update is "available" or "reviewed" while a staged update changes it.
type Component struct {
	ID          string            `json:"id"`
	Type        string            `json:"type"`
	Origin      string            `json:"origin"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Key         Ref               `json:"key"`
	Installed   Ref               `json:"installed"`
	Preview     Ref               `json:"preview"`
	Runtimes    map[string]string `json:"runtimes" enum:"included|excluded|not-selected|unsupported"`
	Vendored    bool              `json:"vendored"`
	Source      string            `json:"source"`
	Pins        []string          `json:"pins"`
	Approval    string            `json:"approval" enum:"own|approved|needs-review|refused"`
	Refused     string            `json:"refused" text:"multi"`
	Digest      string            `json:"digest"`
	Selected    bool              `json:"selected"`
	Update      string            `json:"update" enum:"|available|reviewed"`
	Tags        []string          `json:"tags"`  // the person's own, for finding only
	TagID       Ref               `json:"tagId"` // the component, as /tags takes it
}

// Runtime is one runtime dotcrate can target and its staged include lists,
// by component type.
type Runtime struct {
	Name      string          `json:"name"`
	Installed bool            `json:"installed"`
	Types     []string        `json:"types"`
	Lists     map[string]List `json:"lists"`
}

// List is one include list: mode "all" (minus Exclude), "list" (Names,
// in plan order), or "none" (no key). Preset names the preset a
// runtime's list comes from, and is empty for its own list.
type List struct {
	Mode    string `json:"mode" enum:"all|list|none"`
	Names   []Ref  `json:"names"`
	Exclude []Ref  `json:"exclude"`
	Preset  string `json:"preset"`
}

// Preset is one named skill list of install.yml. Runtimes use it, and
// Selects holds the installed names it picks; Problem says why its list
// is not valid. Its name is a plain one, so the page sends it back as is.
type Preset struct {
	Name     string   `json:"name"`
	List     List     `json:"list"`
	Runtimes []string `json:"runtimes"`
	Selects  []Ref    `json:"selects"`
	Problem  string   `json:"problem" text:"multi"`
}

// PlanRecord is one plan record. Origin, Component and Installed are empty
// for a record no component decided; Renderer is empty when the record
// names none.
type PlanRecord struct {
	Line        string `json:"line"`
	Kind        string `json:"kind" enum:"render|seed|merge"`
	Owner       string `json:"owner"`
	Source      Ref    `json:"source"`
	Destination Ref    `json:"destination"`
	ComponentID string `json:"componentId"`
	Origin      string `json:"origin"`
	Component   string `json:"component"`
	Installed   string `json:"installed"`
	Renderer    string `json:"renderer"`
}

// Finding is one gate result. Path is null when the finding names no
// file. Unselected is set when it lies in a component no runtime
// selects: install never reads that component, so it blocks nothing.
type Finding struct {
	Gate       string `json:"gate"`
	Level      string `json:"level" enum:"error|warning"`
	Path       *Ref   `json:"path"`
	Message    string `json:"message" text:"multi"`
	Unselected bool   `json:"unselected"`
}

// Verdict is one status verdict. Key is the owned path inside a
// settings file and Reason says why the verdict is INVALID; both are
// empty otherwise. Action is what install does with a STALE file or key
// (core.Action) and empty for any other code. No record plans a STALE
// destination, so it has no Owner, Origin or Component; Runtime, Type and
// Installed then come from its path, and ComponentID is the one component
// that has that name now, if there is one (app.VerdictView). Edited says
// that somebody edited a DRIFTED file in its runtime, and Adoptable that
// POST /adopt can take the edit back.
type Verdict struct {
	Code        string `json:"code" enum:"OK|MISSING|DRIFTED|STALE|INVALID"`
	Owner       string `json:"owner"`
	Runtime     string `json:"runtime"`
	Destination Ref    `json:"destination"`
	Key         string `json:"key"`
	Reason      string `json:"reason" text:"multi"`
	Action      string `json:"action" enum:"|none|delete|release|retire|release-other|refuse"`
	ComponentID string `json:"componentId"`
	Type        string `json:"type" enum:"|skills|agents|hooks"`
	Origin      string `json:"origin"`
	Component   string `json:"component"`
	Installed   string `json:"installed"`
	Edited      bool   `json:"edited"`
	Adoptable   bool   `json:"adoptable"`
}

// Override is one install.yml override: a component key and the name it
// installs under.
type Override struct {
	Key       Ref    `json:"key"`
	Installed string `json:"installed"`
}

// Source is one sources.yml content entry. StagedGitRef is the unsaved
// ref, empty when none is staged; Pin is the commit dotcrate.lock pins.
type Source struct {
	Name         Ref      `json:"name"`
	ContentPath  string   `json:"contentPath"`
	URL          string   `json:"url"`
	GitRef       string   `json:"gitRef"`
	StagedGitRef string   `json:"stagedGitRef"`
	Pin          string   `json:"pin"`
	NewRootPath  string   `json:"newRootPath"`
	IncludePaths []string `json:"includePaths"`
}

// FileDiff is one file's line diff. A side that is binary has no lines;
// it has its size in bytes and its SHA-256 instead, and the page shows
// both whatever Binary says (gui.md, API types).
type FileDiff struct {
	Path      string     `json:"path"`
	Change    string     `json:"change" enum:"added|changed|removed|unchanged"`
	Binary    bool       `json:"binary"`
	Lines     []DiffLine `json:"lines"`
	OldSize   int        `json:"oldSize"`
	NewSize   int        `json:"newSize"`
	OldSHA256 string     `json:"oldSha256"`
	NewSHA256 string     `json:"newSha256"`
}

// DiffLine is one line of a diff. Op is " " (both sides), "-" (old
// only) or "+" (new only). A line number is 1-based, and zero on the
// side the line is absent from. Text excludes the line ending, which
// EOL names, so a change of line ending alone is visible.
type DiffLine struct {
	Op      string `json:"op" enum:" |-|+"`
	Text    string `json:"text" text:"multi"`
	EOL     string `json:"eol" enum:"lf|crlf|none"`
	OldLine int    `json:"oldLine"`
	NewLine int    `json:"newLine"`
}

// Change is one change-report line of update or of install's fetch. Source is the
// source the line is under. File is the changed file inside that
// source, which /upstream-diff takes; it is null for a pin or
// no-snapshot line.
type Change struct {
	Kind   string `json:"kind" enum:"pin|added|changed|removed|no-snapshot"`
	Path   string `json:"path"`
	Old    string `json:"old"`
	New    string `json:"new"`
	Source Ref    `json:"source"`
	File   *Ref   `json:"file"`
}

// Report is what a run or add job did. A failed job still carries the
// changes, findings and lines it produced before it failed.
type Report struct {
	Verb     string    `json:"verb"`
	Changes  []Change  `json:"changes"`
	Findings []Finding `json:"findings"`
	Lines    []string  `json:"lines" text:"multi"`
	Failed   bool      `json:"failed"`
	// Unrecorded says why the source history does not hold this run and
	// its note; empty when nothing is missing there.
	Unrecorded string `json:"unrecorded" text:"multi"`
}

// Candidate is one component found in a remote repository. Path is what
// /browse/{id}/plan and /jobs/add take. Problem says why it cannot be
// picked; Vendored names the source that already holds it. Either one
// makes it unpickable.
type Candidate struct {
	Type        string `json:"type"`
	Name        string `json:"name"`
	Path        Ref    `json:"path"`
	Description string `json:"description" text:"multi"`
	Preview     string `json:"preview" text:"multi"`
	Problem     string `json:"problem" text:"multi"`
	Vendored    string `json:"vendored"`
}

// Browse is a remote repository's candidates at one commit, kept in the
// server under ID (gui.md, One session). Source is the declared source browsed again,
// empty for a new URL. Name suggests an unused source name; Vendored
// names the sources that already take from the same URL.
type Browse struct {
	ID         string      `json:"id"`
	URL        string      `json:"url"`
	GitRef     string      `json:"gitRef"`
	Commit     string      `json:"commit"`
	Name       string      `json:"name"`
	Source     string      `json:"source"`
	Candidates []Candidate `json:"candidates"`
	Vendored   []string    `json:"vendored"`
}

// AddLine is one pick in what an add would do: extend Source's entries,
// or create Source.
type AddLine struct {
	Path    string `json:"path"`
	Source  string `json:"source"`
	Extends bool   `json:"extends"`
}

// Review is one vendored component as dotcrate review shows it. ID is what
// /reviews/{id}/approve takes, or for a review of a staged update
// (Update set) what /reviews/{id}/mark-reviewed takes; it is empty for a
// review that Refused says can never be approved. Base names the
// approved snapshot the diff starts from ("current" for the config's
// approved files); when it is empty, Files holds the whole component.
// BaseLabel says the same in words. Current, for an update, is the diff
// from the config's files to the proposed ones when those are not the
// base. Destinations names the runtimes that select the component.
type Review struct {
	ID           string     `json:"id"`
	Key          Ref        `json:"key"`
	Type         string     `json:"type"`
	Source       string     `json:"source"`
	Digest       string     `json:"digest"`
	Base         string     `json:"base"`
	BaseLabel    string     `json:"baseLabel"`
	Files        []FileDiff `json:"files"`
	Findings     []Finding  `json:"findings"`
	Approved     bool       `json:"approved"`
	Refused      string     `json:"refused" text:"multi"`
	Destinations []string   `json:"destinations"`
	Update       string     `json:"update"`
	Current      []FileDiff `json:"current"`
	CurrentPin   string     `json:"currentPin"`
	ProposedPin  string     `json:"proposedPin"`
}

// Update is one source's last check for updates in this session. ID
// names a staged update (Result "available") to the update routes; it is
// empty otherwise. Stale says the source's entries, pins or files
// changed since the check, so apply refuses until a new check. PinOnly
// says the commit moves and no file changes. Blockers say why apply
// refuses now; Ready is true when it would not.
type Update struct {
	ID           string            `json:"id"`
	Source       Ref               `json:"source"`
	Result       string            `json:"result" enum:"available|unchanged|failed"`
	CheckedAt    string            `json:"checkedAt"` // RFC 3339, UTC
	Error        string            `json:"error" text:"multi"`
	Stale        bool              `json:"stale"`
	GitRef       string            `json:"gitRef"`
	CurrentPins  []Pin             `json:"currentPins"`
	ProposedPins []Pin             `json:"proposedPins"`
	PinOnly      bool              `json:"pinOnly"`
	Postponed    bool              `json:"postponed"` // this very revision was put off, and not resumed since
	Returning    bool              `json:"returning"` // an earlier revision, staged from the history
	Components   []UpdateComponent `json:"components"`
	Blockers     []string          `json:"blockers"`
	Ready        bool              `json:"ready"`
}

// Postponement is a proposed revision of a source that the person put
// off. Reviewing it starts with a new check: /jobs/check-updates with
// resume. ID is what /jobs/stage-revision takes to stage exactly this
// revision instead.
type Postponement struct {
	ID     string `json:"id"`
	Source Ref    `json:"source"`
	At     string `json:"at"` // RFC 3339, UTC
	GitRef string `json:"gitRef"`
	Pins   []Pin  `json:"pins"`
	Note   string `json:"note" text:"multi"`
}

// HistoryResponse answers GET /history: what each change of one source on
// this machine did, newest first. Untracked says the source's pin is not
// the one the newest entry left. Unreadable counts damaged lines of the
// history file, and Problem says why none of it can be read. The history
// explains; a component's Approval alone says what is approved.
type HistoryResponse struct {
	Revision   int64          `json:"revision"`
	Source     Ref            `json:"source"`
	Entries    []HistoryEntry `json:"entries"`
	Revisions  []Revision     `json:"revisions"` // what the source had, most recently used first
	Untracked  bool           `json:"untracked"`
	Unreadable int            `json:"unreadable"`
	Problem    string         `json:"problem" text:"multi"`
}

// Revision is a set of pins the source had. ID is what
// /jobs/stage-revision takes. Since and Until are when a recorded run
// moved the source there and away, empty when no record says.
type Revision struct {
	ID      string `json:"id"`
	Pins    []Pin  `json:"pins"`
	Since   string `json:"since"`
	Until   string `json:"until"`
	Note    string `json:"note" text:"multi"`
	Current bool   `json:"current"`
}

// HistoryEntry is one run on a source, or a postponement (no outcome and
// no To). From and To are the pins before and after it; Proposed is the
// pins it was asked for, when it was asked for exact ones.
type HistoryEntry struct {
	ID         string             `json:"id"`
	At         string             `json:"at"` // RFC 3339, UTC
	Kind       string             `json:"kind" enum:"update|return|add|fetch|postpone"`
	Outcome    string             `json:"outcome" enum:"|applied|partial|failed"`
	GitRef     string             `json:"gitRef"`
	GitRefFrom string             `json:"gitRefFrom"` // the ref before, when the run changed it
	From       []Pin              `json:"from"`
	To         []Pin              `json:"to"`
	Proposed   []Pin              `json:"proposed"`
	Components []HistoryComponent `json:"components"`
	Note       string             `json:"note" text:"multi"`
	Error      string             `json:"error" text:"multi"`
}

// HistoryComponent is one component a run changed. Approved says the run
// also recorded its approval.
type HistoryComponent struct {
	ID       string `json:"id"`
	Change   string `json:"change" enum:"added|changed|removed"`
	Approved bool   `json:"approved"`
}

// Pin is the commit one content path (relative to upstream/) is pinned at.
type Pin struct {
	Path string `json:"path"`
	SHA  string `json:"sha"`
}

// UpdateComponent is one component a staged update adds, changes or
// removes. ID matches Component.ID; Key is what /updates/{id}/review
// takes. Destinations names the runtimes that select it.
type UpdateComponent struct {
	ID             string    `json:"id"`
	Key            Ref       `json:"key"`
	Type           string    `json:"type"`
	Name           string    `json:"name"`
	Change         string    `json:"change" enum:"added|changed|removed"`
	Selected       bool      `json:"selected"`
	Destinations   []string  `json:"destinations"`
	CurrentDigest  string    `json:"currentDigest"`
	ProposedDigest string    `json:"proposedDigest"`
	Approval       string    `json:"approval" enum:"approved|reviewed|needs-review|refused|not-needed"`
	Refused        string    `json:"refused" text:"multi"`
	Findings       []Finding `json:"findings"`
}

// Responses. Every one carries the session's revision (gui.md, One session).

// StateResponse answers GET /state, every staged edit, /save, /discard,
// /refresh and an approval.
type StateResponse struct {
	Revision int64 `json:"revision"`
	State    State `json:"state"`
}

// AdoptResponse answers /adopt. Written is the component file that got
// the installed content, relative to the config directory.
type AdoptResponse struct {
	Revision int64  `json:"revision"`
	State    State  `json:"state"`
	Written  string `json:"written"`
}

// RestoreResponse answers /restore. Changed says whether the
// destination's content changed.
type RestoreResponse struct {
	Revision int64 `json:"revision"`
	State    State `json:"state"`
	Changed  bool  `json:"changed"`
}

// PendingResponse answers GET /pending: the diff of each manifest with
// staged edits against what a save writes.
type PendingResponse struct {
	Revision int64      `json:"revision"`
	Files    []FileDiff `json:"files"`
}

// FileResponse answers GET /file.
type FileResponse struct {
	Revision int64  `json:"revision"`
	Content  string `json:"content" text:"multi"`
}

// DiffResponse answers GET /diff, /backup-diff and /upstream-diff. Old
// and New label the sides; an empty label means that side does not
// exist.
type DiffResponse struct {
	Revision int64      `json:"revision"`
	Old      string     `json:"old"`
	New      string     `json:"new"`
	Files    []FileDiff `json:"files"`
}

// SearchResponse answers GET /search. Components stand in library
// order. Truncated says a limit cut the search, so there can be matches
// it does not list.
type SearchResponse struct {
	Revision  int64         `json:"revision"`
	Query     string        `json:"query"`
	Hits      []SearchHit   `json:"hits"`
	Truncated bool          `json:"truncated"`
	Skipped   SearchSkipped `json:"skipped"`
}

// SearchHit is one matching component. ID is Component.ID, which leads
// to its origin, pin and destinations in the state; a component that
// appeared on disk since the state was read is not there yet. More says
// it has more text matches than Matches holds.
type SearchHit struct {
	ID        string        `json:"id"`
	Type      string        `json:"type"`
	Origin    string        `json:"origin"`
	Name      string        `json:"name"`
	Installed string        `json:"installed"`
	Matches   []SearchMatch `json:"matches"`
	More      bool          `json:"more"`
}

// SearchMatch is one place in a component. File is relative to the
// component and Path is what /file takes. For a match in the name, File
// is empty, Path is null and Line is 0.
type SearchMatch struct {
	Field   string `json:"field" enum:"name|description|text"`
	File    string `json:"file"`
	Path    *Ref   `json:"path"`
	Line    int    `json:"line"`
	Excerpt string `json:"excerpt"`
}

// SearchSkipped counts what the search did not read: files with a NUL
// byte, files over the size limit, links and other non-regular entries,
// entries that could not be read, and components that resolve outside
// the config directory.
type SearchSkipped struct {
	Binary     int `json:"binary"`
	Large      int `json:"large"`
	NonRegular int `json:"nonRegular"`
	Unreadable int `json:"unreadable"`
	Outside    int `json:"outside"`
}

// BackupsResponse answers GET /backups: a destination's backup
// generations, oldest first.
type BackupsResponse struct {
	Revision    int64 `json:"revision"`
	Generations []Ref `json:"generations"`
}

// UpdateReviewResponse answers /updates/{id}/review.
type UpdateReviewResponse struct {
	Revision int64  `json:"revision"`
	Review   Review `json:"review"`
}

// PlanAddResponse answers /browse/{id}/plan.
type PlanAddResponse struct {
	Revision int64     `json:"revision"`
	Lines    []AddLine `json:"lines"`
}

// JobStarted answers a job start with 202.
type JobStarted struct {
	Revision int64  `json:"revision"`
	JobID    string `json:"jobId"`
}

// Ack answers a cancel.
type Ack struct {
	Revision int64 `json:"revision"`
}

// JobInfo describes a running job. Verb is set for a run job.
// Cancellable says whether a cancel can stop the job early. It is also
// the payload of a job's "started" event.
type JobInfo struct {
	JobID       string `json:"jobId"`
	Kind        string `json:"kind" enum:"run|add|browse|vet|updates"`
	Verb        string `json:"verb" enum:"|update|check|install|uninstall|apply-update"`
	Cancellable bool   `json:"cancellable"`
}

// CurrentJob is the job that holds the session: reserved (its start is
// still checking, so it has no JobInfo yet) or running.
type CurrentJob struct {
	State string `json:"state" enum:"reserved|running"`
	*JobInfo
}

// JobsResponse answers GET /jobs/current. Current is null when no job
// is reserved or running. Last maps a job kind to the ID of the last
// finished job of that kind.
type JobsResponse struct {
	Revision int64             `json:"revision"`
	Current  *CurrentJob       `json:"current"`
	Last     map[string]string `json:"last"`
}

// JobError is why a job failed.
type JobError struct {
	Code    string `json:"code"` // one of Codes
	Message string `json:"message" text:"multi"`
}

// VetResult is a vet job's result.
type VetResult struct {
	Reviews []Review `json:"reviews"`
}

// Progress is the payload of a "progress" event: the phase of a run job
// that starts, such as "fetch" or "install".
type Progress struct {
	Line string `json:"line"`
}

// Finished is the payload of a job's "finished" event. Error is null
// when the job succeeded. A run or add job carries Report, also when it
// failed; a browse job that succeeded carries Browse; a vet job that
// succeeded carries Vet; an updates job carries the updates it checked,
// also when a cancel stopped it after some.
type Finished struct {
	Kind     string         `json:"kind" enum:"run|add|browse|vet|updates"`
	Revision int64          `json:"revision"`
	Error    *JobError      `json:"error"`
	Report   *Report        `json:"report,omitempty"`
	Browse   *Browse        `json:"browse,omitempty"`
	Vet      *VetResult     `json:"vet,omitempty"`
	Updates  *UpdatesResult `json:"updates,omitempty"`
}

// UpdatesResult is an updates job's result: the sources it checked.
type UpdatesResult struct {
	Updates []Update `json:"updates"`
}

// ErrorResponse is the body of every error answer but a security
// refusal, which has none. JobID is set on "busy" when a job is running.
type ErrorResponse struct {
	Code     string `json:"code" enum:"busy|closing|stale|approval_off|locked|unsaved|changed_on_disk|tags_changed|digest_changed|unknown_id|vendored|not_adoptable|not_restorable|stale_update|update_blocked|plan_changed|canceled|refused|bad_request|internal"`
	Message  string `json:"message" text:"multi"`
	Revision int64  `json:"revision"`
	JobID    string `json:"jobId,omitempty"`
}

// Requests. Every POST body but a cancel's carries the revision the
// page shows (gui.md, One session). A field that names something the server sent holds
// that Ref's ref; text the user typed travels as a plain string (gui.md, API types).

// RevisionRequest is the body of /save, /discard, /refresh,
// /reviews/{id}/approve, /reviews/{id}/mark-reviewed and
// /updates/{id}/discard.
type RevisionRequest struct {
	Revision int64 `json:"revision"`
}

// CancelRequest is the body of /jobs/{id}/cancel: an empty object.
type CancelRequest struct{}

// ToggleRequest is the body of /edits/toggle. OwnList, for a skill on a
// runtime that uses a preset, gives the runtime its own copy of the list
// with this change; without it such a toggle is refused.
type ToggleRequest struct {
	Revision  int64  `json:"revision"`
	Runtime   string `json:"runtime" text:"raw"`
	Type      string `json:"type" text:"raw"`
	Installed string `json:"installed" text:"raw"`
	On        bool   `json:"on"`
	OwnList   bool   `json:"ownList,omitempty"`
}

// NameItem is one name in a list edit: the ref of a name the server
// sent, or text the user typed. Exactly one is set.
type NameItem struct {
	Ref  *string `json:"ref,omitempty" text:"raw"`
	Text *string `json:"text,omitempty" text:"raw"`
}

// ListRequest is the body of /edits/list and /edits/exclude. For
// /edits/list, null Names drops the key and an empty list writes an
// empty list.
type ListRequest struct {
	Revision int64      `json:"revision"`
	Runtime  string     `json:"runtime" text:"raw"`
	Type     string     `json:"type" text:"raw"`
	Names    []NameItem `json:"names"`
}

// PresetRequest is the body of /edits/preset. An empty Preset gives the
// runtime its own copy of the list it uses.
type PresetRequest struct {
	Revision int64  `json:"revision"`
	Runtime  string `json:"runtime" text:"raw"`
	Preset   string `json:"preset" text:"raw"`
}

// PresetToggleRequest is the body of /edits/preset-toggle: it changes
// the preset, so every runtime that uses it.
type PresetToggleRequest struct {
	Revision  int64  `json:"revision"`
	Preset    string `json:"preset" text:"raw"`
	Installed string `json:"installed" text:"raw"`
	On        bool   `json:"on"`
}

// TagsRequest is the body of /tags: all tags of one component, replaced
// at once. Tags are typed; an empty list removes the entry.
type TagsRequest struct {
	Revision int64    `json:"revision"`
	ID       string   `json:"id" text:"raw"`
	Tags     []string `json:"tags" text:"raw"`
}

// OverrideRequest is the body of /edits/override. Installed is typed;
// empty removes the override.
type OverrideRequest struct {
	Revision  int64  `json:"revision"`
	Key       string `json:"key" text:"raw"`
	Installed string `json:"installed" text:"raw"`
}

// RefRequest is the body of /edits/ref.
type RefRequest struct {
	Revision int64  `json:"revision"`
	Source   string `json:"source" text:"raw"`
	GitRef   string `json:"gitRef" text:"raw"`
}

// AdoptRequest is the body of /adopt.
type AdoptRequest struct {
	Revision int64  `json:"revision"`
	Dest     string `json:"dest" text:"raw"`
}

// RestoreRequest is the body of /restore.
type RestoreRequest struct {
	Revision   int64  `json:"revision"`
	Dest       string `json:"dest" text:"raw"`
	Generation string `json:"generation" text:"raw"`
}

// RunRequest is the body of /jobs/run.
type RunRequest struct {
	Revision int64  `json:"revision"`
	Verb     string `json:"verb" enum:"update|check|install|uninstall"`
	// Source, the ref of a declared source, makes an update move only
	// that source's pin; no other verb takes it.
	Source string `json:"source,omitempty" text:"raw"`
	// PlanDigest, State.planDigest as previewed, makes an install refuse
	// with plan_changed when the plan differs; no other verb takes it.
	PlanDigest string `json:"planDigest,omitempty" text:"raw"`
}

// CheckUpdatesRequest is the body of /jobs/check-updates: the refs of
// the sources to check, or none for every declared source. Resume takes
// up the one named source's postponed update again.
type CheckUpdatesRequest struct {
	Revision int64    `json:"revision"`
	Sources  []string `json:"sources,omitempty" text:"raw"`
	Resume   bool     `json:"resume,omitempty"`
}

// StageRevisionRequest is the body of /jobs/stage-revision: the ref of a
// source, and the ID of a Revision or a Postponement of it. The commit
// comes from the server's history, never from the page.
type StageRevisionRequest struct {
	Revision int64  `json:"revision"`
	Source   string `json:"source" text:"raw"`
	ID       string `json:"id" text:"raw"`
}

// PostponeRequest is the body of /updates/{id}/postpone. Note is the
// person's reason.
type PostponeRequest struct {
	Revision int64  `json:"revision"`
	Note     string `json:"note" text:"raw"`
}

// UpdateReviewRequest is the body of /updates/{id}/review: the ref of a
// component's key and its type.
type UpdateReviewRequest struct {
	Revision int64  `json:"revision"`
	Key      string `json:"key" text:"raw"`
	Type     string `json:"type" text:"raw"`
}

// ApplyUpdateRequest is the body of /jobs/apply-update. Update is an
// update ID. Note is the person's reason, kept in the source history.
type ApplyUpdateRequest struct {
	Revision int64  `json:"revision"`
	Update   string `json:"update" text:"raw"`
	Note     string `json:"note" text:"raw"`
}

// BrowseRequest is the body of /jobs/browse: a typed URL and git ref,
// or the ref of a declared source.
type BrowseRequest struct {
	Revision int64  `json:"revision"`
	URL      string `json:"url,omitempty" text:"raw"`
	GitRef   string `json:"gitRef,omitempty" text:"raw"`
	Source   string `json:"source,omitempty" text:"raw"`
}

// PlanAddRequest is the body of /browse/{id}/plan. Name is typed; Paths
// are candidate path refs.
type PlanAddRequest struct {
	Revision int64    `json:"revision"`
	Name     string   `json:"name" text:"raw"`
	Paths    []string `json:"paths" text:"raw"`
}

// AddRequest is the body of /jobs/add. Browse is a browse ID.
type AddRequest struct {
	Revision int64    `json:"revision"`
	Browse   string   `json:"browse" text:"raw"`
	Name     string   `json:"name" text:"raw"`
	Paths    []string `json:"paths" text:"raw"`
}

// VetRequest is the body of /jobs/vet. Without Key the job reviews
// every pending component.
type VetRequest struct {
	Revision int64  `json:"revision"`
	Key      string `json:"key,omitempty" text:"raw"`
}
