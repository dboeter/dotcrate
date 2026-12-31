# Vendoring and checks

## Summary

**Vendoring** (`internal/fetch`) is a thin wrapper around
[vendir](https://carvel.dev/vendir/). `sources.yml` declares each
upstream's git URL, ref, and `includePaths`. vendir copies those paths
into `upstream/<source>/` and pins each source's SHA in
`dotcrate.lock`. Both files are vendir-native formats under DotCrate's
names.

| Command | Runs | Effect |
| --- | --- | --- |
| `dotcrate install` (fetch) | `vendir sync -f sources.yml --lock-file dotcrate.lock --locked`, only when `upstream/` is out of sync ([below](#install-fetches-only-when-out-of-sync)) | reproduces exactly what the lock pins |
| `dotcrate update` | the same without `--locked` | re-resolves refs and rewrites the lock; the only CLI command that moves an existing pin (dotcrate-ui's apply of a staged update or return moves one too, to the commit that was reviewed) |
| `dotcrate update <source>` | the same, with `-d upstream/<path>` for each of the source's entries | moves that source's pins only; every other lock entry keeps its bytes ([below](#updating-one-source)) |
| `dotcrate add` | `vendir sync … --locked` after pinning the new source's browsed commit | adds a source without moving any other pin ([below](#adding-a-source)) |
| dotcrate-ui check for updates | the `dotcrate update <source>` sync, in a temp copy of `sources.yml` and `dotcrate.lock` | stages the proposed revision; the config is untouched ([below](#staged-updates)) |
| dotcrate-ui apply update | `vendir sync … --locked -d upstream/<path>` after writing the staged commits into the source's lock entries | moves that source's pins to exactly the reviewed commits |

`dotcrate` adds these things around the vendir call:

- **No clone left behind.** vendir clones in `.vendir-tmp-*` in the config
  directory, and the clone's `.git/config` holds the source's URL. A killed
  vendir leaves it there, so dotcrate removes what a failed or cancelled run
  added.
- **Quiet output.** vendir's git output is kept and printed only on
  failure, with a `|` before each line: it can name a borrowed file, and a
  line break in that name must not start a line of dotcrate.
- **Change report.** Every file and symlink under `upstream/` is hashed
  before and after the call, skipping `.git/` dirs that vendir leaves for
  sources without `includePaths`. The report has one change per moved pin
  (`pin|<content path>|<old sha>|<new sha>`) and per file
  (`added|changed|removed|<path>`), and none when nothing moved. A
  `no-snapshot|upstream/<source>` change warns that a source the no-op
  check skipped changed anyway (below), so no snapshot holds its
  previous tree. There is a report on failure too. `dotcrate update` names
  the pins and the components in it, and with `-v` the files.
- **Treeless fetch.** git gets a `tree:0` partial-clone filter through
  `GIT_CONFIG_*`, so only commits come down and files arrive on demand.
- **Same bytes on every system.** git gets `core.autocrlf=false` and
  `core.eol=lf` the same way. Git for Windows otherwise writes CRLF, and an
  approval is a hash of the bytes. A repository whose own `.gitattributes`
  asks for CRLF gets it, on every system.
- **No hidden question.** git may ask for a login only when stdin is a
  terminal and no interface is open (`fetch.NoPrompts`). Otherwise prompts are
  off as for a preview, and the fetch fails with "login failed". That covers
  the askpass programs that git starts for a window, `GIT_ASKPASS` included.
  A script logs in with a git credential helper.
- **No inherited repository.** A `dotcrate` started from a git hook inherits
  `GIT_DIR` and related variables, which make every git child work in
  that repository. `dotcrate` drops them (`fetch.RepoEnv`) for vendir and
  for its own git, and keeps the user's `GIT_CONFIG_*`. The test
  packages that build fixture repositories drop them in `TestMain`.
- **Portable lock.** vendir cleans the paths of `sources.yml` with
  `filepath.Clean` and compares them as text with the lock and with `-d`. On
  Windows it therefore knows only `upstream\acme\skills`, and writes
  `path: acme\skills`. `dotcrate` gives vendir the lock and `-d` in the form
  of the system it runs on, and puts slashes back afterwards
  (`internal/manifest/lockpaths.go`). Only those characters change, so the lock
  has the same bytes on every system. v0.1.0 left backslashes on Windows;
  such a lock is read as it is, on every system, and the next successful fetch
  repairs it. `dotcrate` reads the paths of `sources.yml` cleaned as well, that of
  the directory too, so `path: acme/` there is the `acme` of the lock.
- **Stable lock.** When no SHA moved, the lock's original bytes are
  restored, so `dotcrate.lock` changes only when a pin does, or when a source
  without one (`inline`, `directory`) comes or goes. `dotcrate add`
  keeps vendir's lock instead: its new pins were written by dotcrate with a
  sha only, and vendir completes them.
- **Upstream snapshots.** Before vendir runs, each source's tree (minus
  `.git/`, symlinks stored as their target) is staged under
  `~/.dotcrate/upstream-snapshots/<hash of config path>/<source>/`.
  After the call it is kept as `<UTC time>_<old pin>` only if the sync
  changed a file or pin of that source (for a failed sync, if the tree
  differs from before); otherwise it is dropped, so a no-op or failed
  fetch never replaces the snapshot of the last real change. Each
  source keeps five. The copy is written before vendir runs, because
  once vendir has replaced a source a failed write would lose the old
  tree. Files are hashed and copied one at a time, so no tree is held in
  memory. The [facade](facade.md) diffs the newest against
  `upstream/<source>/`, which gives a line diff of an update without
  git.
- **No-op fetch copies nothing.** After each successful sync, each
  source's fingerprint (its `sources.yml` entry, its lock pins, and the
  hash of every file) is recorded as `<source>/.synced` beside its
  snapshots. An install fetch whose source still matches it skips the copy,
  since `vendir --locked` reproduces the same tree. A hand edit, a moved
  pin, or a changed entry breaks the match and the copy is made. `update`
  always copies, since it may move a ref.

### Adding a source

`dotcrate add <git-url> [--ref R] [--name N] [--pick P,...]` (and the TUI's
`A` on the Sources tab) vendors components from a repository without
hand-writing `sources.yml`:

1. **Browse.** `fetch.Preview` runs `git init`, `git fetch --depth 1 --
   <url> <ref>` and a checkout in a temp directory, never under
   `upstream/`; an empty ref asks the remote for its default branch. A
   pinned commit no ref points at (a protocol v0 server refuses it
   directly) falls back to fetching every branch and tag without file
   contents, then checking the commit out. git runs with
   `GIT_TERMINAL_PROMPT=0` and ssh in batch mode (unless the user set
   their own ssh command), a URL or ref starting with `-` is refused, and
   the clone is removed once scanned.
2. **Scan.** `components.Scan` finds skills at any depth (a directory
   holding `SKILL.md`; its subtree belongs to it), agent definitions
   (`*.md` directly in a directory named `agents`) and hook components
   (a directory holding `HOOK.md` and no `SKILL.md`), skipping `.git` and
   never following a symlink. A candidate that would fail a gate (no
   frontmatter, no `name` or `description`, an agent definition whose
   `name` is not its stem, a `HOOK.md` that sets `name` or lacks
   `description`) is listed with the reason and cannot be picked. Pick a
   hook's libraries with it: the plan refuses a hook whose `requires:`
   library is not selected.
3. **Plan the entries.** `components.Contents` lays the picks out so
   strict discovery finds each at `upstream/<source>/<type dir>/`:
   picks directly in a top-level `skills/`, `agents/` or `hooks/` share one entry
   (`path: <source>`, `includePaths` naming each, `{a,b}` alternation for
   several); anything else gets one entry per type, `path:
   <source>/<type dir>` with `newRootPath` set to the picks' parent
   (skill directories at the top of the repository need none: their
   globs are `<name>/**`); a
   type picked from several parents becomes one source per parent
   (`<source>-<parent without the type dir>`); a repository that is one
   skill becomes `path: <source>/skills/<name>` with `.git/**`
   excluded. Names and path segments must be letters, digits, `.`, `_`
   or `-`, so no glob reads them differently.
4. **Write and fetch.** Under the exclusive repo lock, `manifest.AddContents`
   appends the entries to `sources.yml` and `manifest.AddLockPins` pins
   each at the browsed commit in `dotcrate.lock`; then fetch
   (`vendir --locked`, keeping the lock vendir writes) brings in exactly
   what was browsed. Lock is not
   used, because it would also move every other source's pin
   ([ADR 0007](../adr/0007-dotcrate-add-pins-the-browsed-commit-and-fetches-instead-of-locking.md)).
   The kept lock moves no existing sha, though vendir may relabel other
   entries' describe text when the add creates a source. A `dotcrate.lock`
   changed on disk since the session loaded (a `dotcrate update` elsewhere) is
   refused first, since the plan chose hosts by the pins it read.
   A failed fetch, or one that vendored nothing for a pick (discovery
   must find every pick), undoes the add: manifests restored, new source
   directories removed, fetch run again. Then check runs: a pick can vendor cleanly and
   still fail a gate (an installed name another component already has),
   so `dotcrate add` names the errors and exits 1 when there is one, with the
   source added; an override then fixes it.

### Vendoring more from a source

Bare `dotcrate add` lists the declared sources with their ref, pin and
component count, and with `-v` their URL. `dotcrate add <source>` (a declared name wins over a URL or
path that matches it), or `v` on a source in the TUI, browses that
source's repository again **at the commit `dotcrate.lock` pins**, so
what is already vendored stays as it is. Every candidate already in
`upstream/` is marked vendored and cannot be picked; this goes by where
the candidate would land through each entry taking that URL, not by
name, so a wildcard include counts. The CLI only counts those, and names
them with `-v`.

A pick then goes one of two ways (`PlanAdd`). The TUI shows which before it
writes, and the CLI names the source that each pick went to:

- **Extends** an existing entry at the browsed commit whose layout fits
  (`components.Hosts`): one more `includePaths` glob on that entry
  (`manifest.AddIncludePaths`). An entry with `newRootPath` R and a
  content path ending in the type dir takes picks whose parent is R; a
  top-level entry takes picks directly in the top-level `skills/` or
  `agents/`; an entry with no `newRootPath` and content path
  `<source>/skills` takes skill directories at the top. An entry with
  `excludePaths` never extends, since an exclude may drop the pick. No
  origin, override, or pin changes; an add whose picks all extend keeps
  `dotcrate.lock`'s bytes.
- **Creates** a new source for picks no entry fits, under a suggested
  unused name (`<name>-2`, …), pinned at the same commit, as for a new
  URL.

Browsing a URL that is already vendored (not by name) at a different
commit marks what is on disk but extends nothing, since new files
would come from a commit their siblings are not pinned at.

The change report lists every new file as added (a new source has no
snapshot). Review it before `dotcrate install`; an `install.yml` list that is
`all` selects the new components.

To update an upstream: run `dotcrate update <source> [--ref R]`, read the
files the report lists (or `git diff upstream/`), run `dotcrate review`,
`dotcrate install`, then commit if the config is in git.

### Updating one source

`fetch.UpdateSource` passes vendir one `-d upstream/<path>` per entry of
the source. vendir then re-resolves only those directories and leaves
every other lock entry and tree as it was; `TestUpdateSourceMovesOnlyThatPin`
checks this against real vendir. Only the updated source is
snapshotted and gets a new `.synced` fingerprint, so another source that
went stale here stays stale and install still fetches it. `--ref` is
written into each of the source's entries (`manifest.SetSourceRefs`)
before vendir runs, so the fingerprint records the new entry; a failed
or cancelled sync puts the old `sources.yml` bytes back. It refuses,
before vendir runs, a source `sources.yml` does not declare, a ref that
starts with `-` or holds a line break, and a config without
`dotcrate.lock`: vendir would write a lock that pins this source alone.

### Staged updates

`dotcrate-ui` reviews an update before its pin moves (the
[facade](facade.md#staged-updates) holds the workflow). `fetch.Stage`
copies `sources.yml` and `dotcrate.lock` into a new temp directory and
runs `UpdateSource` there, so vendir resolves the ref and writes
`upstream/<source>/` and a lock exactly as `dotcrate update <source>` would,
but outside the config. `fetch.ApplyPins` later writes those commits
into the source's lock entries (`manifest.SetLockPins`, which refuses
a path the lock does not pin) after the snapshot is staged, and runs
`vendir --locked` for that source alone: the ref is never resolved
again. `fetch.StageAt` stages exact commits with that same locked sync, for a
[return to an earlier revision](facade.md#returning-to-an-earlier-revision).
The report and the snapshot name carry the old pin, and a
failed sync puts the old lock bytes back. `fetch.SourceFingerprint`
binds a staged update to its source's entries, pins and files only.

### Source history

`internal/history` records what each run did to a source
([ADR 0020](../adr/0020-source-history-is-a-machine-local-journal-that-authorizes-nothing.md)).
`history.Start` reads every source's pins and file hashes before the run, and
`Finish` reads them again after it, whatever the run returned. Both happen
under the exclusive repo lock that the run holds. A record is therefore what
changed on disk:

| Outcome | Means |
| --- | --- |
| `applied` | the run succeeded and changed the source |
| `partial` | the run failed after it changed the pin or files: a ledger write that failed after the pin moved, or a sync cut short |
| `failed` | the run failed and the source is as it was |

A run that succeeds and changes nothing leaves no record, and neither does an
apply that is refused before it starts. A new ref at the same
pin counts as a change. `internal/history/cause.go`
writes what a record says about a failure: the step, the exit status and one
cause of a fixed list. It stores no text that vendir or git printed. Run reports and job results show the tool's full output, and live only
in the memory of the running process. The kinds are `update` (the CLI, the
TUI, or a staged update applied), `return` (a staged earlier revision
applied), `add`, and `fetch` (install's fetch, which
changes files and never a pin). A `postpone` record is a decision and no run:
it has no outcome ([Postponed updates](facade.md#postponed-updates)). A failed update of every source leaves one
record per source, because vendir does not say which one failed.

### Install fetches only when out of sync

`fetch.ForInstall` runs the locked sync before an install only when a
declared source has no directory under `upstream/`, or when the
source's `.synced` fingerprint (below) exists and its entry or files
changed while its pins stayed. The fingerprint keeps one hash each for
entry, pins and files, so a moved pin, which this machine's own lock
would have recorded, reads as a bump that arrived with its tree (a
`git pull`). Such a tree, and one this machine never synced, is used as
committed: the approval gate hashes the tree on disk, so trusting it
lets nothing unreviewed through, and installs need no network. The sync
covers only the stale sources (vendir's `-d`, as in
[Updating one source](#updating-one-source)), so every other tree and
pin stays as committed, and a remote that is down fails no install that
does not need it. The entry hash covers the ref, URL, `newRootPath`,
`includePaths` and `excludePaths`. Install refuses with `ErrNoLock` when a source is declared and
`dotcrate.lock` is absent; it never resolves a ref (ADR 0014). The CLI also refuses a
source that `dotcrate.lock` has no pin for, and one to fetch with a content path
that has none, before vendir runs.

**Checks** (`internal/check`) are read-only gates over own and vendored
components (skills, agent definitions and hooks), the manifests, and the composed plan. A finding has
a level, a gate, a path and a message. Any `error` makes `dotcrate check` exit
non-zero, and a `warning` does not. The CLI names each at its component. It
gives a file with suspicious lines one row, and only counts the files with
code, which `-v` lists. `dotcrate install` names the errors that stop it, and
no warnings.

The first four gates run per component (a skill's or hook's directory,
an agent definition's file). The rest run once over the whole
repo.

| Gate | Checks | Level |
| --- | --- | --- |
| junk | `node_modules`, non-regular files, a native executable (ELF, Mach-O, PE) in a hook component (ADR 0017) | error |
| junk | other binaries (`dotcrate review` shows their size and SHA-256), files over 1 MiB | warning |
| structural | a skill has `SKILL.md` and a hook `HOOK.md`; that file (or the agent definition file itself) has frontmatter that parses with `name` and `description` (a hook's with `description`; its directory is its name); an agent definition's `name` equals its file stem | error |
| structural | relative links in markdown resolve (a skill's to any file in it, an agent definition's only to another discovered agent definition); a link in inline code or in a code block is an example and does not count, nor does an address with a scheme or a path that starts with a variable such as `{baseDir}` | error for an own component; for a vendored one a warning per file, since the user cannot repair it |
| static | code files (`.py`, `.sh`, `.js`) flagged for review | warning |
| injection | markdown heuristics: `curl … \| sh`, `base64 -d`, `eval`, "ignore previous instructions" | warning |
| collision | two components of one type claim one installed name and no override resolves it (a skill and an agent definition may share one); or an override does not resolve: its key matches no component, or its installed name is not a plain name ([planning.md](planning.md#manifests)) | error |
| override | an override renames a component to its own shipped name | error |
| lock | `upstream/`, `sources.yml`, and `dotcrate.lock` name the same sources | error |
| plan | the composed plan composes and validates (see [core.md](core.md)) | error |
| vetted | a selected vendored component has no approval in `dotcrate.vetted` (warning); one cannot be approved, or the ledger does not parse (error) | warning / error |

### Approval ledger

`dotcrate review` records the operator's review, and install enforces it
([ADR 0012](../adr/0012-install-refuses-a-vendored-component-whose-digest-is-not-approved.md)).
Package `internal/vet` holds the digest, the ledger and the gate, below
both `internal/app` and `internal/check`.

- **Digest.** `sha256-v1`: SHA-256 over a component's files, sorted by
  the bytes of their slash-separated path relative to the component;
  each file adds its path, NUL, its length in decimal ASCII, NUL, and
  its content. An agent definition's one path is its file name.
- **Vendored.** A component found under `upstream/`, or one whose
  directory or any file in it resolves into `upstream/` (a `skills/`
  linked into `upstream/` makes discovery call vendored content own).
  A vendored component must be plain files inside `upstream/`: one that
  resolves outside it, or holds a symlink or other non-regular file
  (checked without following links), can never be approved.
- **Ledger.** `dotcrate.vetted` in the config directory, one line per
  approval: `<digest> <origin>/<name> <pin> <YYYY-MM-DD>`. The pin is
  the commit `dotcrate.lock` holds for the source, or `-`. dotcrate checks
  only the digest; the rest is a record. dotcrate appends and never rewrites.
  Reading accepts lines in any order and repeated digests (so a git
  conflict resolves by keeping both sides), skips blank lines and lines
  starting with `#`, and fails on any other line that does not parse. A
  missing file approves nothing.
- **Gate.** `vet.Gate` runs after the plan composes and before
  `core.ApplyInstall`, in the CLI's install and in the facade's run. It refuses when a component any runtime selects is
  vendored and its digest is not approved, naming each one. Plan,
  status, check and uninstall need no approval. Approvals hold across
  pin moves that leave the files alone, across sources that vendor the
  same files, and across override renames.
- **Single vendored files.** The ledger approves components, so a
  `settings:` or `instructions:` file has no approval to give. The
  planner refuses one under `upstream/`, as written or once symlinks and
  Windows junctions resolve (`vendoredFile` in `internal/adapters`), so
  check's plan gate, install, uninstall, status, the TUI and the GUI all
  refuse it before any mutation. To use a vendored file, copy it into
  the config, read it, and point the key at the copy: it is then an own
  file.
- **`dotcrate review [<type>/<name>]`.** Through the facade, in two steps.
  `Vet` takes the shared repo lock and returns, per component, an ID,
  the diff
  against the newest kept upstream snapshot whose copy of the component
  the ledger approves (the whole component when none does), the
  content gates' findings for it, and its digest. The session keeps
  what it showed under that ID. `Approve` takes only the ID, so a caller
  cannot approve a view `Vet` never showed; an ID works once, in the
  session that issued it. `Approve` takes the exclusive repo lock,
  hashes the component again, refuses when the digest changed since it
  was shown, and appends the entry. No lock is
  held while the operator reads. With no argument it walks every
  selected vendored component without an approval; with a component it
  shows that one, selected or not. `<origin>/<name>` names one too. It approves
  only on a terminal, one `y` per component. Off a terminal it shows
  every component, approves nothing and exits non-zero, so no path
  approves content nobody saw. The end of the input ends the review. It exits
  non-zero while a component it was to show stays unapproved.
- **What review shows is what it approves.** The CLI escapes control
  characters, carriage returns inside a line, invalid UTF-8, and the
  invisible and bidirectional Unicode characters in everything `dotcrate review`
  prints, component names included, so content cannot hide a line on
  the terminal. Whatever else dotcrate prints from a file is escaped the
  same way: errors, findings, the listing of `dotcrate add`, change reports,
  and every screen of the TUI ([tui.md](tui.md)). An error can take several
  lines, but a path or a component's own text in it takes one, so neither
  can pass for a line of dotcrate. A snapshot in which the
  component's path runs into a file (a `skills/` that was a symlink
  then) does not hold the component. A binary file cannot be shown
  as lines, so review shows its size and SHA-256 on each side instead, and
  the operator can approve it: hooks often ship binaries. Only a binary
  side is reduced that way: a file that turns from binary to text, or
  back, shows its text side as lines. A component name, its source
  directory, the base snapshot, a file path and a finding stay on one
  line: their newlines and tabs are escaped too (`textfmt.EscapeLine`).
- **Snapshots are per machine.** After a `git pull`, or on a second
  machine, no snapshot holds approved content, and the first review shows
  the whole component.

### Trust boundary

Human review of what changed in `upstream/` before installing is the
security gate, and the only one. `dotcrate review` shows each changed vendored
component, records the approval in `dotcrate.vetted`, and install
refuses what was not approved. An approved component is not a safe
component: the ledger records a review, it does not replace one. With
git, `git diff upstream/` shows the same change, and the ledger's own
diff deserves a read before a commit, since any process that can write
the config directory can add a line. A config in git should mark
`upstream/` as `-text` in `.gitattributes`: a checkout that converts line
endings changes the bytes, and so the digest. Skills and agent definitions are
instructions that a runtime executes with its own permissions. Their main attack surface is markdown prose,
which the static and injection gates cannot meaningfully see. A green
`dotcrate check` means the tree is structurally sound. It does not mean the
content is safe. `dotcrate` itself never runs upstream code: it copies,
renders, and places bytes.

Hooks are code. A hook's script runs when the runtime fires it, on every
matching event, as the user, with no agent reading anything first. The
static gate flags its `.sh`, `.py` and `.js` files as warnings, which is
the prompt to read them. Reviewing a hook script before install matters
more than reviewing prose.

## Failure behaviour

- **vendir fails**: `dotcrate` blocks and prints vendir's output.
  `upstream/` or `dotcrate.lock` may be half-written. Restore them from
  git, or without it delete the half-written source and rerun
  `dotcrate install` (see [core.md](core.md#recovery)).
- **Another `dotcrate` holds the repo lock**: lock and install fail before
  vendir runs.
- **A snapshot cannot be written**: update and install's fetch fail before vendir
  runs; `upstream/` is untouched. A snapshot left half-staged by a crash
  is removed by the next sync.
- **`dotcrate add` fetch fails or is cancelled**: undone. `sources.yml` and `dotcrate.lock`
  get their previous bytes back, new source directories are removed, and
  fetch runs again, since the sync can fail after vendir wrote
  `upstream/`. That fetch ignores the cancel and stops after two
  minutes; if it fails too (offline), the error says to delete the
  half-written source directories and run `dotcrate install`.
- **`dotcrate add` with a taken name**: a source name `sources.yml` or
  `upstream/` already uses is refused before anything is written;
  `--name` picks another.
- **Unapproved vendored component**: install and the facade's run
  refuse before any runtime mutation and name each one; `dotcrate review`
  approves it, or deselecting it in `install.yml` lets install go ahead.
  Install's fetch before it may already have rewritten `upstream/`.
- **`dotcrate.vetted` does not parse**: check reports an error; vet,
  and install refuse, naming the line.
- **Gate errors**: `dotcrate check` names every error and exits non-zero.
  Nothing is mutated except the repo lock file under `~/.dotcrate/`.
  `dotcrate install` stops before it applies, when an error is in a selected
  component or in the manifests.

Per-gate severities are pinned in the
[failure matrix](README.md#failure-behaviour).

## Known limitations and deferred work

- The static and injection gates are known to be incomplete. They are
  prompts for a reviewer, not a verdict.
- The lock pins one SHA per source; the approval digest is what catches
  a hand edit to `upstream/` between fetches: install refuses the edited
  component until it is vetted again.
- An existing config starts with nothing approved: the first install
  after the gate shipped refuses every selected vendored component
  until `dotcrate review` has walked them. One unapproved component blocks
  every install, also one that only changes an own component.
- The no-op skip trusts `vendir --locked` to reproduce a source whose
  pin, entry, and files all match the last sync. If it ever rewrote
  one, or a failed sync left a skipped source half-written, that change
  gets no snapshot: without git the old tree is gone, and
  `UpstreamDiff` compares against an older snapshot. The change report
  then carries a `no-snapshot` line for the source, so it is never
  silent.
- Browsing a source again happens at its pin, so components added
  upstream since appear only after `dotcrate update` moves it. A source whose
  entries are pinned at different commits, or not pinned, cannot be
  browsed again until `dotcrate update` runs; an unpinned source also blocks
  any `add`. An entry without `includePaths` takes everything and is
  never extended.
- Snapshot retention is fixed at five per source. A user who vendors
  large sources may want fewer.
- In the CLI and TUI no diff exists before `update` writes `upstream/`:
  `UpstreamDiff` compares after the sync. `dotcrate-ui` stages an update and
  shows it first ([Staged updates](#staged-updates)).
- Every source must follow the `upstream/<source>/skills/<name>/` layout
  for its skills, `upstream/<source>/agents/<name>.md` for its agent
  definitions, and `upstream/<source>/hooks/<name>/` for its hook
  components, to be discovered.

## Further exploration

- `internal/fetch/preview.go`, `internal/components/scan.go`,
  `internal/app/add.go`: browse and add; `internal/app/add_test.go` runs
  real git and vendir on a local repository (skipped without them).
- `internal/fetch/fetch.go`, `internal/fetch/snapshot.go`,
  `internal/fetch/fetch_test.go` (fake vendir on `PATH`), and
  `internal/fetch/portable_test.go` (the lock on every system).
- `internal/check/check.go`, `internal/check/check_test.go`: a clean
  fixture passes every gate, and each broken fixture fails its own gate.
- `sources.yml`, `dotcrate.lock`.
