// The shapes of dotcrate-ui's JSON API, written by hand to match
// internal/ui/types.go. The literals in ./golden are written by the Go
// golden test from the Go types and declared with these types, so tsc
// fails when the two sides differ (docs/architecture/gui.md, API types).
//
// Every string the server sends for display is already escaped: show it
// as a text node with `white-space: pre`, and never as HTML (gui.md, Frontend).

/**
 * A value the server names and the page sends back. Show `label`; send
 * `ref` back unchanged and never decode it.
 */
export interface Ref {
  label: string;
  ref: string;
}

export type ComponentType = string;
export type RuntimeState = "included" | "excluded" | "not-selected" | "unsupported";
export type ListMode = "all" | "list" | "none";
export type RecordKind = "render" | "seed" | "merge";
export type FindingLevel = "error" | "warning";
export type VerdictCode = "OK" | "MISSING" | "DRIFTED" | "STALE" | "INVALID";
export type StaleAction = "" | "none" | "delete" | "release" | "retire" | "release-other" | "refuse";
export type FileChange = "added" | "changed" | "removed" | "unchanged";
export type DiffOp = " " | "-" | "+";
export type LineEnding = "lf" | "crlf" | "none";
export type ChangeKind = "pin" | "added" | "changed" | "removed" | "no-snapshot";
export type JobKind = "run" | "add" | "browse" | "vet" | "updates";
export type Verb = "apply-update" | "update" | "check" | "install" | "uninstall";
export type ErrorCode =
  | "plan_changed"
  | "stale_update"
  | "update_blocked"
  | "busy"
  | "closing"
  | "stale"
  | "approval_off"
  | "locked"
  | "unsaved"
  | "changed_on_disk"
  | "tags_changed"
  | "digest_changed"
  | "unknown_id"
  | "vendored"
  | "not_adoptable"
  | "not_restorable"
  | "canceled"
  | "refused"
  | "bad_request"
  | "internal";

/** Everything the page shows of the session without a further read. */
export interface State {
  planDigest: string;
  updates: Update[];
  /** The revision each source waits on, put off by the person; kept across restarts. */
  postponed: Postponement[];
  tags: Tags;
  configDir: string;
  home: string;
  components: Component[];
  runtimes: Runtime[];
  records: PlanRecord[];
  findings: Finding[];
  /** Why the staged config does not compose; empty when it does. */
  planError: string;
  status: Verdict[];
  overrides: Override[];
  presets: Preset[];
  sources: Source[];
  /** The manifests with staged edits. */
  dirty: string[];
  /** What the person does next, most urgent first: the list the CLI and TUI show too. */
  needs: Need[];
}

export type NeedKind = "unsaved" | "plan" | "check" | "review" | "drift" | "unpinned";

/**
 * One thing the person has to do next. `text` is one sentence without a
 * final period that names no command; map `kind` to the screen that does it.
 */
export interface Need {
  kind: NeedKind;
  count: number;
  text: string;
}

/**
 * One discovered component. `key` is origin/name, which /edits/override
 * and /jobs/vet take; `installed` is the name the list edits take;
 * `preview` is the file /file shows for it. `runtimes` maps a runtime
 * name to the component's state there. `pins` are the commits its own
 * sources.yml entries are pinned at: none for an own component, and more
 * than one only when several entries fill it. `description` is what that
 * file says the component is for, on one line, and empty when it has none.
 */
export interface Component {
  id: string;
  vendored: boolean;
  source: string;
  pins: string[];
  approval: "own" | "approved" | "needs-review" | "refused";
  refused: string;
  digest: string;
  selected: boolean;
  update: "" | "available" | "reviewed";
  type: ComponentType;
  origin: string;
  name: string;
  description: string;
  key: Ref;
  installed: Ref;
  preview: Ref;
  runtimes: { [runtime: string]: RuntimeState };
  /** The person's own tags, for finding only. `setTags` takes `tagId`. */
  tags: string[];
  tagId: Ref;
}

/**
 * What the components do not say about tags.yml: the entries whose
 * component is gone or renamed, and why the file cannot be read.
 */
export interface Tags {
  stale: StaleTags[];
  problem: string;
}

export interface StaleTags {
  id: Ref;
  tags: string[];
}

/** One runtime and its staged include lists, by component type. */
export interface Runtime {
  name: string;
  installed: boolean;
  types: ComponentType[];
  lists: { [type: string]: List };
}

/**
 * One include list: mode "all" (minus `exclude`), "list" (`names`, in
 * plan order), or "none" (no key).
 */
export interface List {
  mode: ListMode;
  names: Ref[];
  exclude: Ref[];
  /** The preset a runtime's list comes from; empty for its own list. */
  preset: string;
}

/**
 * One named skill list of install.yml. `runtimes` use it and `selects`
 * holds the installed names it picks. `problem` says why its list is not
 * valid. The name is a plain one: send it back as it is.
 */
export interface Preset {
  name: string;
  list: List;
  runtimes: string[];
  selects: Ref[];
  problem: string;
}

/**
 * One plan record. `origin`, `component` and `installed` are empty for
 * a record no component decided.
 */
export interface PlanRecord {
  line: string;
  kind: RecordKind;
  owner: string;
  source: Ref;
  destination: Ref;
  componentId: string;
  origin: string;
  component: string;
  installed: string;
  renderer: string;
}

/** One gate result. `path` is null when the finding names no file. */
export interface Finding {
  gate: string;
  level: FindingLevel;
  path: Ref | null;
  message: string;
  /** In a component no runtime selects: install never reads it, so it blocks nothing. */
  unselected: boolean;
}

/**
 * One status verdict. `key` is the owned path inside a settings file
 * and `reason` says why the verdict is INVALID; both are empty
 * otherwise. `action` is what install does with a STALE file or key,
 * which stays when it was edited; it is empty for any other code. No
 * record plans a STALE destination, so it has no `owner`, `origin` or
 * `component`: `runtime`, `type` and `installed` come from its path, and
 * `componentId` is the one component that has that name now, if any.
 */
export interface Verdict {
  code: VerdictCode;
  owner: string;
  /** The runtime that reads the destination; empty for DotCrate's own skill index, and for a STALE one where no runtime looks now. */
  runtime: string;
  destination: Ref;
  key: string;
  reason: string;
  action: StaleAction;
  componentId: string;
  type: ComponentType | "";
  origin: string;
  component: string;
  installed: string;
  /** Somebody edited this DRIFTED file in its runtime. */
  edited: boolean;
  /** And `POST /adopt` can take that edit back into the config. */
  adoptable: boolean;
}

export interface Override {
  key: Ref;
  installed: string;
}

/**
 * One sources.yml content entry. `stagedGitRef` is the unsaved ref,
 * empty when none is staged; `pin` is the commit dotcrate.lock pins.
 */
export interface Source {
  name: Ref;
  contentPath: string;
  url: string;
  gitRef: string;
  stagedGitRef: string;
  pin: string;
  newRootPath: string;
  includePaths: string[];
}

/**
 * One file's line diff. A side that is binary has no lines; it has its
 * size in bytes and its SHA-256 instead. Show both for every side whose
 * SHA-256 is not empty, whatever `binary` says (gui.md, Frontend).
 */
export interface FileDiff {
  path: string;
  change: FileChange;
  binary: boolean;
  lines: DiffLine[];
  oldSize: number;
  newSize: number;
  oldSha256: string;
  newSha256: string;
}

/**
 * One line of a diff. A line number is 1-based, and zero on the side
 * the line is absent from. `text` excludes the line ending, which `eol`
 * names.
 */
export interface DiffLine {
  op: DiffOp;
  text: string;
  eol: LineEnding;
  oldLine: number;
  newLine: number;
}

/**
 * One change-report line of lock or of install's fetch. `file` is the changed file
 * inside `source`, which /upstream-diff takes; it is null for a pin or
 * no-snapshot line.
 */
export interface Change {
  kind: ChangeKind;
  path: string;
  old: string;
  new: string;
  source: Ref;
  file: Ref | null;
}

/** What a run or add job did, also when it failed. */
export interface Report {
  verb: string;
  changes: Change[];
  findings: Finding[];
  lines: string[];
  failed: boolean;
  /** Why the source history does not hold this run and its reason; empty when nothing is missing there. */
  unrecorded: string;
}

/**
 * One component found in a remote repository. A candidate with a
 * `problem` or a `vendored` source cannot be picked.
 */
export interface Candidate {
  type: ComponentType;
  name: string;
  path: Ref;
  description: string;
  preview: string;
  problem: string;
  vendored: string;
}

/**
 * A remote repository's candidates at one commit, kept in the server
 * under `id`. `name` suggests an unused source name.
 */
export interface Browse {
  id: string;
  url: string;
  gitRef: string;
  commit: string;
  name: string;
  source: string;
  candidates: Candidate[];
  vendored: string[];
}

export interface AddLine {
  path: string;
  source: string;
  extends: boolean;
}

/**
 * One vendored component as dotcrate review shows it. `id` is what
 * /reviews/{id}/approve takes; it is empty when `refused` says the
 * component can never be approved. When `base` is empty, `files` holds
 * the whole component.
 */
export interface Review {
  update: string;
  baseLabel: string;
  current: FileDiff[];
  currentPin: string;
  proposedPin: string;
  destinations: string[];
  id: string;
  key: Ref;
  type: ComponentType;
  source: string;
  digest: string;
  base: string;
  files: FileDiff[];
  findings: Finding[];
  approved: boolean;
  refused: string;
}

// Responses. Every one carries the session's revision.

export interface StateResponse {
  revision: number;
  state: State;
}

export interface AdoptResponse extends StateResponse {
  written: string;
}

export interface RestoreResponse extends StateResponse {
  changed: boolean;
}

export interface PendingResponse {
  revision: number;
  files: FileDiff[];
}

export interface FileResponse {
  revision: number;
  content: string;
}

/** An empty `old` or `new` means that side does not exist. */
export interface DiffResponse {
  revision: number;
  old: string;
  new: string;
  files: FileDiff[];
}

/** One place in a component. A name match has no file, a null path and line 0. */
export interface SearchMatch {
  field: "name" | "description" | "text";
  file: string;
  path: Ref | null;
  line: number;
  excerpt: string;
}

/** `id` is a component's id; `more` says it has more text matches than listed. */
export interface SearchHit {
  id: string;
  type: string;
  origin: string;
  name: string;
  installed: string;
  matches: SearchMatch[];
  more: boolean;
}

/** What a search did not read, counted. */
export interface SearchSkipped {
  binary: number;
  large: number;
  nonRegular: number;
  unreadable: number;
  outside: number;
}

/** `truncated` says a limit cut the search, so matches can be missing. */
export interface SearchResponse {
  revision: number;
  query: string;
  hits: SearchHit[];
  truncated: boolean;
  skipped: SearchSkipped;
}

export interface BackupsResponse {
  revision: number;
  generations: Ref[];
}

export interface PlanAddResponse {
  revision: number;
  lines: AddLine[];
}

export interface JobStarted {
  revision: number;
  jobId: string;
}

export interface Ack {
  revision: number;
}

/**
 * A running job, and the payload of its "started" event. `verb` is set
 * for a run job.
 */
export interface JobInfo {
  jobId: string;
  kind: JobKind;
  verb: Verb | "";
  cancellable: boolean;
}

/** The job that holds the session: reserved (still checking) or running. */
export type CurrentJob = { state: "reserved" } | ({ state: "running" } & JobInfo);

/** `last` maps a job kind to the ID of the last finished job of it. */
export interface JobsResponse {
  revision: number;
  current: CurrentJob | null;
  last: { [kind in JobKind]?: string };
}

/** The payload of a "progress" event: the phase of a run job that starts. */
export interface Progress {
  line: string;
}

export interface JobError {
  code: ErrorCode;
  message: string;
}

export interface VetResult {
  reviews: Review[];
}

/**
 * The payload of a job's "finished" event. `error` is null when the job
 * succeeded. A run or add job carries `report`, also when it failed; a
 * browse job that succeeded carries `browse`; a vet job that succeeded
 * carries `vet`.
 */
export interface Finished {
  kind: JobKind;
  revision: number;
  error: JobError | null;
  report?: Report;
  browse?: Browse;
  vet?: VetResult;
  updates?: { updates: Update[] };
}

/** `jobId` is set on "busy" when a job is running. */
export interface ErrorResponse {
  code: ErrorCode;
  message: string;
  revision: number;
  jobId?: string;
}

// Requests. Every POST body but a cancel's carries the revision the
// page shows. A field that names something the server sent holds that
// Ref's `ref`; text the user typed is a plain string.

export interface RevisionRequest {
  revision: number;
}

export type CancelRequest = Record<string, never>;

/**
 * `ownList`, for a skill on a runtime that uses a preset, gives the
 * runtime its own copy of the list with this change.
 */
export interface ToggleRequest {
  revision: number;
  runtime: string;
  type: ComponentType;
  installed: string;
  on: boolean;
  ownList?: boolean;
}

/** The ref of a name the server sent, or text the user typed. */
export type NameItem = { ref: string } | { text: string };

/**
 * The body of /edits/list and /edits/exclude. For /edits/list, null
 * `names` drops the key and an empty list writes an empty list.
 */
export interface ListRequest {
  revision: number;
  runtime: string;
  type: ComponentType;
  names: NameItem[] | null;
}

/** An empty `preset` gives the runtime its own copy of the list it uses. */
export interface PresetRequest {
  revision: number;
  runtime: string;
  preset: string;
}

/** Changes the preset, so every runtime that uses it. */
export interface PresetToggleRequest {
  revision: number;
  preset: string;
  installed: string;
  on: boolean;
}

/** An empty `installed` removes the override. */
export interface OverrideRequest {
  revision: number;
  key: string;
  installed: string;
}

/** All tags of one component, replaced at once; none removes the entry. */
export interface TagsRequest {
  revision: number;
  id: string;
  tags: string[];
}

export interface RefRequest {
  revision: number;
  source: string;
  gitRef: string;
}

export interface AdoptRequest {
  revision: number;
  dest: string;
}

export interface RestoreRequest {
  revision: number;
  dest: string;
  generation: string;
}

export interface RunRequest {
  planDigest?: string;
  revision: number;
  verb: Verb;
  /** The ref of a declared source: an update then moves only its pin. No other verb takes it. */
  source?: string;
}

/** A typed URL and git ref, or the ref of a declared source. */
export type BrowseRequest =
  | { revision: number; url: string; gitRef?: string }
  | { revision: number; source: string };

export interface PlanAddRequest {
  revision: number;
  name: string;
  paths: string[];
}

export interface AddRequest {
  revision: number;
  browse: string;
  name: string;
  paths: string[];
}

/** Without `key` the job reviews every pending component. */
export interface VetRequest {
  revision: number;
  key?: string;
}

export interface Update {
  id: string;
  source: Ref;
  result: "available" | "unchanged" | "failed";
  checkedAt: string;
  error: string;
  stale: boolean;
  gitRef: string;
  currentPins: Pin[];
  proposedPins: Pin[];
  pinOnly: boolean;
  /** This very revision was put off, and not resumed since. */
  postponed: boolean;
  /** An earlier revision of the source, staged from its history. */
  returning: boolean;
  components: UpdateComponent[];
  blockers: string[];
  ready: boolean;
}

/**
 * A proposed revision the person put off. Review resumes with a new
 * check; `id` is what /jobs/stage-revision takes for exactly this one.
 */
export interface Postponement {
  id: string;
  source: Ref;
  at: string;
  gitRef: string;
  pins: Pin[];
  note: string;
}

/**
 * What each change of one source did on this machine, newest first. It
 * explains; `Component.approval` alone says what is approved.
 */
export interface HistoryResponse {
  revision: number;
  source: Ref;
  entries: HistoryEntry[];
  /** What the source had, most recently used first. */
  revisions: Revision[];
  /** The source's pin is not the one the newest entry left. */
  untracked: boolean;
  /** Damaged lines of the history file. */
  unreadable: number;
  /** Why none of it can be read; empty when it can. */
  problem: string;
}

/** Pins the source had. `since` and `until` are empty when no record says. */
export interface Revision {
  id: string;
  pins: Pin[];
  since: string;
  until: string;
  note: string;
  current: boolean;
}

/** One run on a source, or a postponement (no outcome and no `to`). */
export interface HistoryEntry {
  id: string;
  at: string;
  kind: "update" | "return" | "add" | "fetch" | "postpone";
  outcome: "" | "applied" | "partial" | "failed";
  gitRef: string;
  /** The ref before, when the run changed it. */
  gitRefFrom: string;
  from: Pin[];
  to: Pin[];
  proposed: Pin[];
  components: HistoryComponent[];
  note: string;
  error: string;
}

export interface HistoryComponent {
  id: string;
  change: "added" | "changed" | "removed";
  approved: boolean;
}

export interface Pin {
  path: string;
  sha: string;
}

export interface UpdateComponent {
  id: string;
  key: Ref;
  type: "skills" | "agents" | "hooks";
  name: string;
  change: "added" | "changed" | "removed";
  selected: boolean;
  destinations: string[];
  currentDigest: string;
  proposedDigest: string;
  refused: string;
  approval: "approved" | "reviewed" | "needs-review" | "refused" | "not-needed";

  findings: Finding[];
}

export interface UpdateReviewResponse {
  revision: number;
  review: Review;
}

export interface CheckUpdatesRequest {
  revision: number;
  sources?: string[];
  /** Takes up the one named source's postponed update again. */
  resume?: boolean;
}

export interface StageRevisionRequest {
  revision: number;
  source: string;
  id: string;
}

export interface PostponeRequest {
  revision: number;
  note: string;
}

export interface UpdateReviewRequest {
  revision: number;
  key: string;
  type: string;
}

export interface ApplyUpdateRequest {
  revision: number;
  update: string;
  /** Why, in the person's words; the source history keeps it. */
  note: string;
}
