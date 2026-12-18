# DotCrate TUI specification

Status: built (design 2026-11-02, reconciled
2026-11-09). The built TUI is described in
[docs/architecture/tui.md](../architecture/tui.md), which wins where the
two differ. Since this spec was written, the facade (`internal/app`,
[facade.md](../architecture/facade.md)) took over staging, locking, and
diffing, and the TUI sits on it alone. Decisions 3, 4, 5
and 7 below say so. Story 9 (restore a backup) is built too. Uses vocabulary from `GLOSSARY.md`: runtime,
component, adapter, core, plan, managed artifact, seeded file, source.

## Problem statement

Operating DotCrate across every registered runtime and 80+ own and vendored
components requires stitching together several command outputs and manual
YAML edits:

1. **Drift diagnosis is split across tools.** `dotcrate status` prints
   `DRIFTED|claude|/home/u/.claude/skills/tdd/SKILL.md`, but seeing what
   changed requires diffing the installed file against the rendered bytes or
   locating the timestamped snapshot under `~/.dotcrate/backups/`. If an edit
   made inside a runtime to an `own` skill should stay in the config directory,
   copying it back into `skills/<name>/` by hand is tedious and error-prone.
2. **Component selection in `install.yml` scales poorly when excluding a few
   skills.** When a runtime wants almost every skill, `skills: all` cannot
   drop two incompatible skills, so `install.yml` has to list all 85
   remaining names explicitly. Seeing which runtime gets which component, how
   overrides rename colliding components, and what `SKILL.md` contains
   requires cross-referencing `install.yml`, `sources.yml`, `dotcrate plan
   --explain`, and the filesystem.
3. **Manifest edits lack immediate validation feedback.** Editing
   `install.yml` or `sources.yml` in a text editor gives no live view of how
   the composed plan or `dotcrate check` gates respond until the operator saves the
   file and runs `dotcrate check` and `dotcrate plan` separately.

## Solution

Add an interactive terminal interface to `dotcrate`, launched when `dotcrate` runs with
no arguments on a TTY or via `dotcrate tui`. The TUI uses Bubble Tea in a
dedicated `internal/tui` package and sits on the facade `internal/app`, which
fronts the existing `manifest`, `components`, `plan`, `check`, `core`, and
`fetch` packages without changing
DotCrate's ownership or mutation invariants:

- **Status and drift view.** Shows per-runtime and shared verdicts `OK`,
  `MISSING`, `DRIFTED`, and `STALE`, renders unified diffs between installed
  files, desired rendered bytes, and the five backup generations under
  `~/.dotcrate/backups/`, and lets the operator either reinstall from the
  plan or explicitly adopt a drifted `own` component back into `skills/`.
- **Component browser and runtime matrix editor.** Lists all discovered own
  and upstream skills with their origin, override rename, `SKILL.md`
  preview, and per-runtime inclusion state. Toggling a component for a
  runtime stages the change in memory and immediately recomputes the composed
  plan and `dotcrate check` findings.
- **Per-type `exclude` list in `install.yml`.** Uses the include-list form
  `skills: {all: true, exclude: [...]}` (built in `manifest.IncludeList`) so a
  runtime selecting all of a type can drop individual installed names without
  expanding `all` into a literal list.
- **Plan and check gate inspector.** Displays the live composed plan with
  attribution fields `Origin`, `Component`, `Installed`, and `Renderer`
  alongside `dotcrate check` errors and warnings grouped by gate.
- **Overrides and upstream sources editor.** Lets the operator add, edit, or
  delete override mappings in `install.yml`, edit upstream `ref` values in
  `sources.yml`, view pinned SHAs from `dotcrate.lock` and the change
  report of the last `fetch` or `lock`, save staged YAML edits while
  preserving comments, and run
  `fetch`, `lock`, `check`, `install`, `uninstall`, and `up`.

## User stories

### Invocation and locking

1. As an operator running bare `dotcrate` in an interactive terminal, I want the
   TUI to open automatically, so that I can inspect and manage DotCrate
   without typing a subcommand.
2. As an operator running `dotcrate tui`, I want the TUI to launch explicitly, so
   that scripts or aliases can invoke the interactive interface directly.
3. As an operator running bare `dotcrate` when standard output or standard input
   is not a TTY, I want `dotcrate` to print usage to standard error and exit with
   code 2, so that non-interactive pipelines never hang waiting for terminal
   input.
4. As an operator with the TUI open in one terminal, I want `dotcrate status` or
   `dotcrate check` in another terminal to succeed while the TUI is idle, so that
   an open TUI session does not hold the repo lock or machine lock across user
   think time.
5. As an operator triggering a read or write operation in the TUI while
   another `dotcrate` process holds a conflicting lock, I want the TUI to display
   the lock error with the holder PID in the status bar without crashing, so
   that I can retry once the other process finishes.

### Status and drift view

6. As an operator opening the Status view, I want to see discrepancies
   `MISSING`, `DRIFTED`, and `STALE` grouped by owner at the top and `OK`
   destinations collapsible below, so that configuration drift stands out
   immediately.
7. As an operator selecting a `DRIFTED` destination, I want to view a unified
   diff between the desired rendered bytes and the current file on disk, so
   that I can see what changed in the runtime directory before deciding how
   to resolve it.
8. As an operator selecting any managed destination that has backups under
   `~/.dotcrate/backups/`, I want to cycle through its up to five backup
   generations and diff each snapshot against the current disk file or
   desired bytes, so that I can inspect prior versions before restoring or
   overwriting.
9. As an operator viewing a backup generation for a destination, I want an
   explicit action to restore that backup generation to the destination path,
   so that I can recover an earlier version without manually copying paths
   from `~/.dotcrate/backups/`.
10. As an operator selecting a `DRIFTED` destination whose attribution origin
    is `own`, I want an explicit "Adopt drift into repo" action that writes
    the runtime file's changes back into `skills/<component>/`, so that edits
    I made to my own skill during a session can become source configuration
    deliberately. (Built: adopt is refused when the source itself changed
    since the last install, so an uninstalled source edit is never
    overwritten.)
11. As an operator adopting a drifted `own` skill whose `SKILL.md` was
    renamed by an override in `install.yml`, I want the adopt action to
    restore the frontmatter `name:` field to the shipped component name
    before writing `skills/<component>/SKILL.md`, so that the source file in
    `skills/` keeps its canonical shipped name.
12. As an operator selecting a `DRIFTED` destination whose origin is an
    upstream source or `shared`, I want the "Adopt drift into repo" action
    disabled with an explanation that `upstream/` is machine-managed, so
    that the TUI never violates the invariant against editing `upstream/`.
13. As an operator viewing `MISSING`, `DRIFTED`, or `STALE` verdicts, I want
    to trigger `install` from the Status view and see the resulting backup
    and prune reports plus the refreshed all-`OK` state, so that I can
    converge the machine in one step.

### Component browser and runtime matrix editor

14. As an operator opening the Components view, I want to see a filterable
    table of all discovered skills showing each skill's installed name,
    origin, shipped name when renamed by an override, and per-runtime
    inclusion status across every runtime in `adapters.Runtimes()`, so that I
    can audit the whole catalog at a glance.
15. As an operator navigating the component list, I want a side pane that
    previews the selected skill's `SKILL.md` frontmatter, description, file
    tree, and rendered markdown body, so that I can read what a skill does
    without leaving the TUI.
16. As an operator pressing the toggle key on a skill-runtime cell in the
    matrix, I want to include or exclude that skill for that runtime in the
    staged `install.yml` draft, so that I can adjust runtime selections
    interactively.
17. As an operator unchecking a single skill on a runtime configured with
    `skills: all`, I want the staged draft to switch to
    `skills: {all: true, exclude: [...]}` and add the skill's installed name
    to that `exclude` list, so that
    `install.yml` stays concise instead of expanding to 80+ lines.
18. As an operator re-checking an excluded skill on a runtime configured with
    `skills: {all: true, exclude: [...]}`, I want the skill removed from that
    `exclude` list and the list written back as `skills: all` when empty, so that `install.yml`
    records only active departures.
19. As an operator toggling a skill on a runtime configured with an explicit
    `skills: [...]` sequence, I want the skill added to or removed from that
    sorted sequence directly, so that explicit include lists never mix with
    `exclude`.
20. As an operator focusing a runtime column, I want one action that
    selects every component in it, so that I do not tick each box.

### Overrides and upstream sources

21. As an operator viewing a component collision or inspecting the Overrides
    section, I want to add, edit, or remove an `origin/name: installed-name`
    entry in the staged `install.yml` draft, so that I can resolve naming
    collisions between upstream sources and own skills from the TUI.
22. As an operator renaming a skill via an override in the staged draft, I
    want any references to that skill's old installed name in runtime
    `skills` or `exclude` lists to update to the new installed name, so that
    renaming a component does not leave dangling references in `install.yml`.
23. As an operator opening the Sources view, I want to see each upstream
    entry from `sources.yml` alongside its configured `ref`, `includePaths`,
    and pinned SHA from `dotcrate.lock`, so that I can see what version each
    upstream tracks.
24. As an operator editing an upstream's `ref` in the Sources view, I want to
    stage the new `ref` in `sources.yml`, save it, and run `dotcrate lock` from
    the TUI, so that I can bump an upstream pin without switching tools.
25. As an operator after running `lock` or `fetch` from the TUI, I want to see
    its change report (moved pins; added, changed and removed files under
    `upstream/`) inside the TUI and open each listed file as a unified
    diff against the source's newest upstream snapshot (vendoring-and-checks.md, with
    or without git), so that I can perform the required human security
    review before installing.

### Plan and check gate inspector

26. As an operator with staged edits in `install.yml`, I want the Plan view
    and Check view to reflect the staged draft immediately before I write
    `install.yml` to disk, so that I can see whether my changes introduce a
    collision, no-op override, or invalid record before saving.
27. As an operator in the Plan view, I want to filter records by owner
    `shared` or any runtime, by kind `render`, `seed`, or `merge`,
    or by search substring, and see each record's canonical 5-field line
    alongside its `--explain` attribution and current disk verdict, so that I
    know both what `dotcrate` will do and why.
28. As an operator in the Check view, I want findings grouped by gate
    `structural`, `junk`, `collision`, `override`, `static`, `injection`,
    `lock`, `vetted`, and `plan` with `error` findings distinguished from `warning`
    findings, and pressing Enter on a finding to open the offending file or
    component in the detail pane, so that I can inspect flagged files
    directly.

### Saving and executing pipeline commands

29. As an operator with unsaved staged edits to `install.yml` or
    `sources.yml`, I want a dirty indicator in the header and a diff preview
    of the pending YAML changes, so that I always know what will be written to
    the repository manifests.
30. As an operator saving staged manifest edits, I want existing YAML
    comments and unedited formatting in `install.yml` and `sources.yml`
    preserved, so that the TUI never strips hand-written header comments and
    rationale notes.
31. As an operator attempting to run `install`, `uninstall`, or `up` while
    staged manifest edits are unsaved, I want the TUI to prompt to save the
    staged manifest first or cancel, so that core never applies a plan that
    disagrees with `install.yml` on disk.
32. As an operator attempting to quit the TUI while staged manifest edits are
    unsaved, I want a confirmation prompt with `save`, `discard`, and `cancel`
    choices, so that I do not lose pending changes by pressing `q`
    accidentally.

## Implementation decisions

### 1. CLI entrypoint and TTY detection

- `cmd/dotcrate/main.go` adds `"tui"` to the command table and routes bare `dotcrate`
  when `len(os.Args) == 1` to the TUI if both `os.Stdin` and `os.Stdout` are
  character devices via `os.ModeCharDevice` on `Stat()`.
- On Windows the `NUL` device is a character device too, so `dotcrate < NUL` in
  a console opens the TUI; a redirected stdout still prints usage.
- When `len(os.Args) == 1` and either `os.Stdin` or `os.Stdout` is not a
  character device, `dotcrate` preserves its current behavior: print the usage line
  to `os.Stderr` and exit 2.
- The usage line becomes:
  `usage: dotcrate [tui|init [dir]|fetch|lock|check|plan [--explain]|install|uninstall|status|up]`.
- The TUI runs against the config directory every verb resolves
  (`$DOTCRATE_CONFIG`, else the current directory when it holds a manifest,
  else `os.UserConfigDir()/dotcrate`; ADR 0005), so bare `dotcrate` opens the same
  config from any directory. With no config found it prints the
  `dotcrate init` hint and exits 1 instead of opening.

### 2. Per-type `exclude` list in `install.yml`

The TUI edits the include-list shape `install.yml` already accepts
(`docs/architecture/planning.md` §Manifests); it adds no manifest syntax of
its own.

- `exclude` belongs to one include list, not to the runtime:
  `manifest.IncludeList` is `{All, Names, Exclude}`, one per component type
  (`skills`, `agents`). YAML accepts `all`, a sequence of names, or the
  mapping `{all: true, exclude: [names]}`; the mapping rejects `all: false`,
  a missing `all`, and unknown keys.
- `exclude` lists post-override installed names of that type to omit from
  `all`, and later from `preset:<name>`.
- To keep `install.yml` canonical and obey the "departures, not restatements"
  rule:
  - `exclude` with an explicit sequence cannot be written in YAML (the
    mapping form requires `all: true`); a draft built in code that combines
    them is rejected by `components.Select`, so planning and `dotcrate check`
    (plan gate) fail: an explicit list excludes by omission.
  - Naming an unknown post-override name of that type in `exclude`, or
    repeating a name, fails planning and `dotcrate check` (plan gate) with an
    error naming the runtime, the type, and the offending entry.
  - Excluding every discovered component of the type fails as "selects zero
    components", like a non-empty literal list that selects nothing. A bare
    `all` over an empty directory selects nothing without error. So when the
    operator unchecks the last included component of a type, the TUI writes
    the literal list `[]` (or drops the key) instead of an `exclude` that
    covers everything.
- `components.Select` applies the list for every adapter (and later the
  facade): it filters out any resolved component of the type whose
  `Installed` name appears in `Exclude` when `All` is true.
- When `exclude` becomes empty, the writer emits the scalar `all`; the
  mapping form exists only while `exclude` has entries.

### 3. In-memory manifest staging and live recomposition

- The facade holds the on-disk bytes and the working draft of `install.yml`
  and `sources.yml` (`app.Session`). Every toggle or override edit stages
  into the draft and recomposes the plan, the manifest gates, and status
  over it, without touching the filesystem; `plan.Config.Install` carries
  the draft to the adapters and `check`.
- Saving goes through the pure writers in `internal/manifest`
  (`SaveInstall`, `SetSourceRefs`), which edit only changed nodes of the
  original YAML tree so comments and hand-chosen order survive, and write
  through a temp file and rename. See
  [facade.md](../architecture/facade.md) §Writing manifests.

### 4. Architecture and package boundaries

- Add `internal/tui`, imported only by `cmd/dotcrate`. It imports
  `internal/app` and none of `adapters`, `check`, `core`, `fetch`,
  `flock`, `manifest`, `plan`, or `components` (facade.md). It declares
  the facade methods it calls as its own `tui.Facade` interface.
- Core's invariant 1 and invariant 7 hold without exception: the TUI
  mutates nothing itself. Install and uninstall go through `Run`, which
  calls core; manifest writes go through `Save`; adopt goes through the
  facade's `Adopt`.
- Lock discipline is the facade's (facade.md §Locks): shared while it
  reads, exclusive for `Save`, `Adopt`, `fetch`, `lock`, and `up`, the
  machine lock inside core for `install` and `uninstall`. The facade
  holds no lock between calls, and `cmd/dotcrate` does not wrap `tui` in a
  repo lock, so the TUI never holds one while waiting for input.

### 5. Drift resolution and backup operations

- **Unified diff.** The facade computes diffs in process: `Diff(dest)`
  (installed against what the staged plan renders), `BackupDiff(dest,
  generation)` (a backup against installed), `UpstreamDiff(source)`.
- **Backup browsing.** `Backups(dest)` lists generations; `[` and `]`
  step through them.
- **Backup restore.** `Restore(dest, generation)` in the
  facade, through `core.Restore`: machine lock, the current file backed
  up first when it differs, install state left alone so the destination
  reads `DRIFTED` until install or adopt (ADR 0006). `b` restores the
  backup the comparison shows; with none picked it asks for `[` or `]`.
- **Adopt drift into repo.** `Adopt(dest)` in the facade:
  - permitted only when the record's origin is `own` and the destination
    is `DRIFTED`;
  - refused (`ErrNotAdoptable`) for upstream sources, `shared` records,
    and `OK`, `MISSING`, or `STALE` destinations;
  - when the record uses `skill-name` or `agent-name` (an override
    renamed the component), sets the frontmatter `name:` back to the
    shipped name before writing the source through a temp file and
    rename, then rescans so the destination reads `OK`.

### 6. TUI layout and state machine

The Bubble Tea root model `tui.Model` is a single state machine with five
top-level tabs switched by number keys `1` through `5`, in the GUI's sidebar
order, so a number names the same screen in both interfaces. `Tab` and
`Shift+Tab` move focus between the panes of the current tab. A persistent
top bar shows the config directory, a `● unsaved: <file>` badge when staged
manifests differ from disk, and the repo lock state; the tab bar carries
the counts of what needs doing; a bottom bar shows the current tab's keys:

```go
type Tab int

const (
	TabOverview   Tab = iota // 1: what goes where, what needs the operator, last run, sources, checks
	TabComponents            // 2: skill catalog, runtime inclusion matrix, SKILL.md preview
	TabStatus                // 3: runtime verdicts, unified diff, backups, adopt/reinstall
	TabPlanCheck             // 4: composed records with attribution + check findings by gate
	TabSources               // 5: sources.yml refs, dotcrate.lock SHAs, overrides, change report
)
```

Global actions available from any tab:
- `w`: write staged `install.yml` and `sources.yml` edits to disk after a YAML
  diff confirmation modal.
- `i`: run `install`, prompting to save first if staged edits are dirty.
- `u`: run `up`, prompting to save first if staged edits are dirty.
- `X`: run `uninstall` after a confirmation modal that only `y` confirms.
  Uninstall is deliberately not on `U`, one Shift away from `up`.
- `c`: re-run `check` and `status` refresh.
- `f` and `L`: run `fetch` and `lock`.
- `/`: filter the active table or list.
- `?`: show every key for the current tab.
- `Esc`: close an overlay, cancel an inline edit, or leave a full-width
  detail pane.
- `q` and `Ctrl+C`: quit, prompting if staged edits are dirty.

Tab-specific keys (`a`, `b`, `d`, `e`, `m`, `o`, `r`, `t`, `[`, `]`,
`Space`, `h`/`l`) never shadow a global key; see the UI visualization below.

### 7. Change report source

- `Run("fetch")`, `Run("lock")`, and `Run("up")` return the change report
  in `app.Report.Changes`; the TUI keeps the last one in memory for the
  review pane. Nothing persists a report, so a `dotcrate lock` run from the CLI
  before the TUI opened leaves the pane empty. `Enter` on a source still
  diffs its newest upstream snapshot against `upstream/<source>/`
  (`UpstreamDiff`), which needs no report and no git.

## UI visualization

The tab mockups are the TUI's own render at 120 columns, colour
stripped, over a config in daily use on 2026-11-26: 39 skills and 27
hooks, 400 plan records, 409 installed files. Antigravity is not installed
on that machine, so its 108 files read `MISSING`. The names of components and
sources are replaced by invented ones. The overlay mockups keep their earlier
sample data.

### Shell anatomy and responsive breakpoints

Every screen shares a three-band shell: a two-line top bar for scope and
navigation, a main workspace, and a one-line footer for contextual keys
and command feedback. The look follows the GUI (`dotcrate-ui`): panes are flat,
a heading and a rule with no frame, and hue goes on data, not chrome.

- **Top bar, line 1.** `dotcrate` and the config directory on the left; on the
  right the unsaved badge `● unsaved: install.yml` while a draft differs
  from disk, `✗ plan does not compose` when it does not, and the repo
  lock state (`free`, `shared`, `exclusive`, or `held by another dotcrate`).
- **Top bar, line 2.** The views with their number keys. The active one is
  bold on a pill one tone step from the ground. A view carries a count
  when something in it needs doing, coloured by the worst of it.
- **Wide terminal, 120 columns or more.** Master pane on the left at 55%
  width, detail pane on the right at 45%. Plan & check is the one exception:
  its tables need the full width, so its detail opens full-width as in narrow
  mode.
- **Narrow terminal, under 120 columns.** Single-pane mode. The master pane
  takes the full width; `Enter` opens the detail pane full-width and `Esc`
  returns to the list.
- **Truncation.** Cells that overflow their column end in `…`. The full value
  always appears in the detail pane title, so truncation never hides
  information.

### Focus, cursor, and navigation

One model for every view, so keys never change meaning between tabs:

- `1`–`5` switch views. `Tab` and `Shift+Tab` move focus between the panes of
  the current view. `j`/`k` (or arrows) move inside the focused pane; `h`/`l`
  move between columns only where a pane has columns (the runtime matrix).
- The focused pane's heading is in the accent and underlined with `━`; an
  unfocused pane's heading is bold over a light `─` rule. The underline
  carries focus under `NO_COLOR`. Dialogs that float over the panes (save,
  quit, uninstall, discard) are the one place with a full light frame.
- The cursor row has `›` in the gutter, bold text, and the selected-row
  fill; the focused cell of the runtime matrix is reverse video. Group rows use `▸`
  (collapsed) and `▾` (expanded), never `›`.
- `?` opens a key overlay listing every key for the current view.

### Color palette and glyph tokens

The palette is the GUI's (`web/src/app.css`). On a light terminal it uses the
GUI's tokens; on a dark one the same hues are lifted to read on a dark
ground. Bubble Tea reports the terminal's background after start-up and DotCrate
picks the variant; until then it assumes a dark background. Body text uses
the terminal's own foreground. Every state pairs a colour with a glyph, and
focus and cursor rely on the heading underline, `›`, and reverse video, so
nothing depends on hue. With `NO_COLOR=1` the glyphs, underlines, and bold
remain. The earlier orange and blue from `docs/assets/banner.svg` gave way
so the two interfaces read as one product.

| Role | Light | Dark | Glyph | Meaning |
| --- | --- | --- | --- | --- |
| Accent | `#1b6c80` | `#62b6cb` | `━` | Focused pane heading, active view, the routing bars |
| Chrome | `#c9cdd0` | `#3d4145` | `─` `│` | Rules under headings, the divider between panes |
| Secondary text | `#5d5f60` | `#9a9ea2` | | Origins, SHAs, column headers, key descriptions |
| OK | `#1e7b4f` | `#4ec27f` | `✓` | Disk matches plan; runtime includes the component |
| Drift, warning, unsaved | `#b45309` | `#e3a33b` | `~` `!` `●` | `DRIFTED`, check warning, unsaved draft |
| Error, missing | `#c4242a` | `#f0686a` | `✗` | `MISSING`, check error, lock conflict |
| Stale, excluded | `#6b6e70` | `#80858a` | `−` | `STALE`, component in a runtime's exclude list |
| Selected row | `#e3e8e9` | `#2d3237` | `›` | Fill behind the cursor row and the active view |

### Words on screen

- Actions keep one name from key to result: `a Adopt` shows `Adopted
  skills/sprint/SKILL.md`; `b Restore` shows `Restored`; `i Install` shows
  `Installed`; `w Save` shows `Saved install.yml`.
- Verdict labels on rows and in tables appear in full as `dotcrate status`
  prints them: `OK`, `MISSING`, `DRIFTED`, `STALE`, `INVALID`. Counts on group rows and
  in the Overview read as plain words (`2 drifted`, `1 missing`); a tab's
  count is a bare number beside its name.
- Origins appear under one name everywhere: the directory under `upstream/`
  (`demo-owner-engineering`), or `own`. The vendir path
  (`demo-owner-engineering/skills`) appears only in the Sources detail.
- Titles and labels use sentence case. Disabled actions say why and what to
  do instead. Errors say what happened, that nothing changed if so, and how
  to continue.

### Tab 1: Overview

The landing tab answers what the GUI's Overview answers: is what the config
says installed in every runtime, and what needs the operator next? One
sentence under the tab bar gives the answer, in the GUI's order: a plan
that does not compose, check errors, components waiting for approval,
installed files that differ, or that everything matches.

- **What goes where.** One row per runtime: per component type, how many it
  selects of how many exist, over a bar of that share in the accent; `–`
  where the runtime does not take the type; `not installed` under a runtime
  whose marker is missing from this machine; and its installed files, `✓ In
  sync` or `✗ N differ`, with their count. A `Shared` row covers the files
  every runtime reads.
- **Needs you.** What needs doing, most urgent first: unsaved edits, a plan
  that does not compose, check errors, components waiting for approval,
  installed files that differ, sources not locked. `j`/`k` move and `Enter`
  opens the place where it is done: the save dialog, a tab, or the vet
  review. With nothing to do it says so and shows the config's size.
- **Last run**, **Sources** (five rows, with refs and short pins, `not
  locked` in amber), and **Checks** (errors and warnings per gate, errors
  first).

From 140 columns What goes where and the other panes sit side by side;
narrower, they stack with Needs you first. A terminal too short for the
stack drops the bars first, then `pgdn` and `pgup` scroll the rest.

```text
 dotcrate  ~/.config/dotcrate                                                                           repo lock: free
  1 Overview   2 Components   3 Status 108   4 Plan & check 44   5 Sources

  ✗ 108 of 409 installed files differ from the plan.

  Needs you  1
  ━━━━━━━━━━━━────────────────────────────────────────────────────────────────────────────────────────────────────────
  › ✗ 108 installed files differ from the plan: 108 missing.
      enter opens 3 Status

  What goes where
  ────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
  Runtime      Skills                      Hooks                       Agent definitions                        Files
  antigravity  35 of 39                    0 of 27                     0 of 0                       ✗ 108 differ  108
  not installed ━━━━━━━━━━━━━━━━━━━━━━───  ──────────────────────────
  claude       35 of 39                    27 of 27                    0 of 0                          ✓ In sync  176
               ━━━━━━━━━━━━━━━━━━━━━━━───  ━━━━━━━━━━━━━━━━━━━━━━━━━━
  codex        35 of 39                    4 of 27                     –                               ✓ In sync  124
               ━━━━━━━━━━━━━━━━━━━━━━━───  ━━━━──────────────────────
  opencode     0 of 39                     –                           –                                            0
               ──────────────────────────
  pi           0 of 39                     –                           –                                            0
               ──────────────────────────
  Shared       files every runtime reads                                                                 ✓ In sync  1

  Last run
  ────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
  No verb has run in this session.

  Sources
  ────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
  acme-agentics-subagent-cli-skills                                                      main                ad662e5
  demo-owner-engineering                                                                 main                4ae2317
  demo-owner-productivity                                                                main                4ae2317
  sample-labs-skills                                                                     main                92a9a34

  Checks
  ────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
  Gate                                                                                                Errors  Warnings
  static                                                                                                   0        39
  injection                                                                                                0         5
  0 errors, 44 warnings in total

 j/k move   enter open   i install   c recheck   u up   f fetch   w save                         V vet   ? keys   q quit
```

### Tab 2: Components and runtime matrix editor

The master pane is the skill-by-runtime matrix. The second header row shows
how many components each runtime selects (`35/39`). `m` selects the whole
focused column. The focused column header is
in the accent and the focused cell is reverse video. `Space` toggles
the focused cell:

- `✓` selected.
- `○` not selected, whatever the list's form; `n/a` the runtime does not
  take the type.

`*` after an installed name marks an override rename; the detail pane shows
the shipped name. The legend stays at the bottom of the matrix.

```text
 dotcrate  ~/.config/dotcrate                                                                           repo lock: free
  1 Overview   2 Components   3 Status 108   4 Plan & check 44   5 Sources
  Skills: 39   / filter                                                    │  api-conventions
  ━━━━━━━━━━━━━━━━━━━━━──────────────────────────────────────────────────  │  ────────────────────────────────────────
    Installed       Origin            antig… claude codex  openc… pi       │  Origin      own
                    selected          35/39  35/39  35/39  0/39   0/39     │  File        skills/api-conventions/SKIL…
    ─────────────────────────────────────────────────────────────────────  │
  › api-conventions own                ○      ○      ○      ○      ○       │  ---
    changelog-writ… own                ✓      ✓      ✓      ○      ○       │  name: api-conventions
    find-docs       own                ○      ○      ○      ○      ○       │  description: Keep endpoints consistent. 
    import-checker  own                ✓      ✓      ✓      ○      ○       │  ---
    note-taker      own                ✓      ✓      ✓      ○      ○       │
    ship            own                ○      ○      ○      ○      ○       │  Use these rules when you add an endpoin…
    skill-router    own                ○      ○      ○      ○      ○       │
    sprint          own                ✓      ✓      ✓      ○      ○       │  Scope: every public route of the servic…
    claude-code     acme-agentics-su…  ✓      ✓      ✓      ○      ○       │
    cline-cli       acme-agentics-su…  ✓      ✓      ✓      ○      ○       │  For each new endpoint, do this in order:
    codex-cli       acme-agentics-su…  ✓      ✓      ✓      ○      ○       │
    kilocode-cli    acme-agentics-su…  ✓      ✓      ✓      ○      ○       │  1. Name the resource with a plural noun.
                                                                           │  2. Return errors in the one shared shap…
    ✓ selected  ○ not selected  n/a not taken  * renamed                   │  3. Add one example request and its repl…
 j/k row   h/l runtime   space select   m select all   t type   r rename   / filter       V vet   ? keys   q quit
```

### Tab 3: Status and drift view

Rows that need attention come first, grouped by owner. Clean `OK` records
collapse into one row per owner that expands on `Enter`. The detail pane
diffs the highlighted destination. `[` and `]` step the comparison from
`plan vs disk` through each backup generation; `d` switches a backup's
comparison between disk and plan. The diff header always names both sides,
so the direction of an adopt or install is never a guess.

```text
 dotcrate  ~/.config/dotcrate                                                                           repo lock: free
  1 Overview   2 Components   3 Status 108   4 Plan & check 44   5 Sources
  Needs attention: 108 of 409                                     │  /home/alice/.gemini/config/skills/changelog-writ…
  ──────────────────────────────────────────────────────────────  │  ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
    ▾ antigravity  108 missing   ~/.gemini/config/skills/         │  From     own/changelog-writer
      ✗ MISSING  changelog-writer/LICENSE                         │  Compare  installed vs plan     [ / ] backups (0)
      ✗ MISSING  changelog-writer/NOTICE                          │
      ✗ MISSING  changelog-writer/README.md                       │  Not installed. The plan writes:
      ✗ MISSING  changelog-writer/SECURITY.md                     │
      ✗ MISSING  changelog-writer/SKILL.md                        │  --- (nothing)
      ✗ MISSING  changelog-writer/changelog_writer.py             │  +++ plan: what install writes
      ✗ MISSING  changelog-writer/scripts/__init__.py             │  @@ -0,0 +1,202 @@
      ✗ MISSING  changelog-writer/scripts/__main__.py             │  +
      ✗ MISSING  changelog-writer/scripts/benchmark.py            │  +                                 Apache License
      ✗ MISSING  changelog-writer/scripts/cli.py                  │  +                           Version 2.0, January…
      ✗ MISSING  changelog-writer/scripts/compress.py             │  +                        http://www.apache.org/l…
      ✗ MISSING  changelog-writer/scripts/detect.py               │  +
      ✗ MISSING  changelog-writer/scripts/validate.py             │  +   TERMS AND CONDITIONS FOR USE, REPRODUCTION, …
      ✗ MISSING  import-checker/.claude-only                      │  +
      ✗ MISSING  import-checker/SKILL.md                          │  +   1. Definitions.
      ✗ MISSING  import-checker/import_checker.py                 │  +
 j/k move   enter expand   tab pane   [ ] backup   b restore   a adopt   i install   w save      V vet   ? keys   q quit
```

Detail pane states:

- **Backup selected.** `Compare  backup 1 of 3, 2026-11-01 22:14Z vs disk`.
  `b Restore` becomes active; at `plan vs disk` it stays dimmed with the hint
  shown above.
- **Upstream or shared record.** The adopt line reads
  `a  Adopt unavailable: upstream/cursor-pstack is machine-managed. Install
  restores the vendored version.`
- **`MISSING`.** No diff; the pane shows the plan bytes and `i  Install:
  write plan version`.
- **`STALE`.** No plan side; the pane reads `Not in the plan any more.
  Install backs it up and removes it.`
- **Everything `OK`.** The master pane shows `All 1149 destinations match
  the plan.` with the owner rows collapsed below it.

### Tab 4: Plan and check gate inspector

The gate bar sits in the findings pane title, so a failing gate is visible
without scrolling. Gates with findings come first, errors before
warnings, so a narrow terminal cuts only passing gates. Findings come first because they block `install`; the
plan table follows with owner (`o`) and kind (`t`) filters and live disk
verdicts. Both panes reflect the staged draft.

```text
 dotcrate  ~/.config/dotcrate                                                                           repo lock: free
  1 Overview   2 Components   3 Status 108   4 Plan & check 44   5 Sources
  Gates  ! static 39  ! injection 5  ✓ structural  ✓ junk  ✓ collision  ✓ override  ✓ lock  ✓ vetted  ✓ plan
  ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━──────────
  › ! static     …changelog-writer/changelog_writer.py  code file flagged for review
    ! static     …changelog-writer/scripts/__init__.py  code file flagged for review
    ! static     …changelog-writer/scripts/__main__.py  code file flagged for review

  Plan: 400 records   owner: all   kind: all
  ────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
    Verdict   Kind    Owner        Destination                              From
    ✓ OK      render  shared       ~/.dotcrate/skill-index.txt              skill-index renderer
    ✗ MISSING render  antigravity  …/config/skills/changelog-writer/LICENSE own/changelog-writer
    ✗ MISSING render  antigravity  …i/config/skills/changelog-writer/NOTICE own/changelog-writer
    ✗ MISSING render  antigravity  …onfig/skills/changelog-writer/README.md own/changelog-writer
    ✗ MISSING render  antigravity  …fig/skills/changelog-writer/SECURITY.md own/changelog-writer
    ✗ MISSING render  antigravity  …config/skills/changelog-writer/SKILL.md own/changelog-writer
    ✗ MISSING render  antigravity  …ls/changelog-writer/changelog_writer.py own/changelog-writer
    ✗ MISSING render  antigravity  …ls/changelog-writer/scripts/__init__.py own/changelog-writer
    ✗ MISSING render  antigravity  …ls/changelog-writer/scripts/__main__.py own/changelog-writer
    ✗ MISSING render  antigravity  …s/changelog-writer/scripts/benchmark.py own/changelog-writer
 j/k move   enter open   tab pane   o owner   t kind   / filter   c recheck   i install          V vet   ? keys   q quit
```

`Enter` on a record or finding opens the detail full-width. A record shows
its canonical 5-field line, its `--explain` attribution, renderer, verdict,
and the diff; a finding shows the flagged file scrolled to the offending
line:

```text
 dotcrate  ~/.config/dotcrate                                                                           repo lock: free
  1 Overview   2 Components   3 Status 108   4 Plan & check 44   5 Sources
  /home/alice/.gemini/config/skills/changelog-writer/LICENSE
  ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━──────────────────────────────────────────────────────────
  Record   render|antigravity|/home/alice/.config/dotcrate/skills/changelog-writer/LICENSE|/home/alice/.gemini/config…
  From     own/changelog-writer
  Renderer identity   Verdict ✗ MISSING

  --- installed: what antigravity has now
  +++ plan: what install writes
  @@ -0,0 +1,202 @@
 j/k move   enter open   tab pane   o owner   t kind   / filter   c recheck   i install          V vet   ? keys   q quit
```

### Tab 5: Sources and overrides editor

Upstream sources with their `dotcrate.lock` pins sit above the `overrides`
from `install.yml`; `Tab` moves focus between them and the review pane. The
review pane shows the change report of the last `fetch` or `lock` run from
the TUI this session (see decision 7);
`Enter` on a file opens it as a diff against the source's newest upstream
snapshot; `Enter` on a source diffs the whole source. `e` edits the focused ref or override in place on its row; `Enter`
stages the edit and `Esc` abandons it.

```text
 dotcrate  ~/.config/dotcrate                                                                           repo lock: free
  1 Overview   2 Components   3 Status 108   4 Plan & check 44   5 Sources
  Upstream sources                                                │  Review
  ━━━━━━━━━━━━━━━━──────────────────────────────────────────────  │  ─────────────────────────────────────────────────
    Origin                       Ref            Pinned            │  No change report this session. A fetch or lock
  › acme-agentics-subagent-cli-… main           ad662e5cde48      │  run here lists its changes; one run from the CLI
    demo-owner-engineering       main           4ae2317ddb22      │  printed them there.
    demo-owner-productivity      main           4ae2317ddb22      │
    sample-labs-skills           main           92a9a34ac3bf      │  Enter on a source diffs its newest snapshot (the
                                                                  │  tree before its last changing sync) against
  Overrides                                                       │  upstream/ now.
  ──────────────────────────────────────────────────────────────  │
    Component                    Installed as                     │
    No overrides. a adds one.                                     │
                                                                  │
 j/k move   tab pane   enter review   e edit   A add source   v vendor more   a add override     V vet   ? keys   q quit
```

### Overlays

Overlays take focus and close with `Esc`. Destructive choices never sit on
`Enter`. The dialogs (save, quit, uninstall, discard) float centred over the
panes in a light frame, the one framed element on screen; the run log, the
vet review, the add overlay, and the key list take the whole workspace as
a pane.

**Save.** `w`, or `i` and `u` with an unsaved draft, opens the YAML diff
produced by the `yaml.Node` writer, so the operator sees comments and
untouched sections survive. `Tab` switches between `install.yml` and
`sources.yml`; long runs of removed or added lines fold, and `e` expands
them. The confirm label names what happens: `Save install.yml` from `w`,
`Save install.yml and install` from `i`, `Save install.yml and run up` from
`u`.

```text
╭─ Save and install? ──────────────────────────────────────────────────╮
│ [install.yml  +6 −86]   sources.yml  no changes      tab file        │
│ ──────────────────────────────────────────────────────────────────── │
│   # install.yml — what goes into which runtime, under what           │
│   # name.                                                            │
│     codex:                                                           │
│ -     skills:                                                        │
│ -       - api-conventions                                            │
│ -       ⋯ 84 more removed lines (e to expand)                        │
│ +     skills:                                                        │
│ +       all: true                                                    │
│ +       exclude:                                                     │
│ +         - import-checker                                           │
│ +         - skill-router                                             │
│ +         - sprint                                                   │
│                                                                      │
│ enter  Save install.yml and install      esc  Cancel                 │
╰──────────────────────────────────────────────────────────────────────╯
```

**Quit with unsaved changes** (story 32):

```text
╭─ Quit with unsaved changes? ─────────────────────────────────────────╮
│ install.yml has changes you have not saved.                          │
│                                                                      │
│ s  Save and quit     d  Discard and quit     esc  Keep editing       │
╰──────────────────────────────────────────────────────────────────────╯
```

**Uninstall.** `X` opens a confirmation that names the scale of the change.
Only `y` confirms:

```text
╭─ Uninstall everything dotcrate installed? ───────────────────────────╮
│ Removes 1149 files from antigravity, claude, codex and shared.       │
│ Each file is backed up to ~/.dotcrate/backups/ first.                │
│                                                                      │
│ y  Uninstall     esc  Cancel     (enter does nothing here)           │
╰──────────────────────────────────────────────────────────────────────╯
```

**Run log.** `install`, `uninstall`, `up`, `fetch`, `lock`, adopt, and
restore stream their report into a full-width drawer above the footer. While
running, its title reads `Installing…`; afterwards it summarizes the result
and keeps the backup and prune lines (story 13). `Esc` closes it; the footer
keeps the one-line summary until the next action.

```text
  Installed: 3 written, 2 backed up, 0 pruned
  ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━─────────────────────────────────────────────────────────────────────────
  ✓ backed up ~/.claude/skills/sprint/SKILL.md
  ✓ wrote     ~/.claude/skills/sprint/SKILL.md
  ✓ wrote     ~/.claude/skills/grill-me/SKILL.md
  ✓ backed up ~/.codex/skills/pstack-tdd/SKILL.md
  ✓ wrote     ~/.codex/skills/pstack-tdd/SKILL.md
    pruned    nothing
  
  All 1149 destinations match the plan.
 j/k scroll  esc close
```

**Vet.** `V` on any tab, or from the run log after install refused an
unapproved vendored component, opens one review per component, full width,
in `dotcrate vet`'s order. Rows wrap and are never cut; a continuation row starts
with `↪`. `y` approves only after the last row has been on screen since the
view was shown, never on `Enter`, and does not move on by itself; `n` and `p`
change view, each starting at its top again. Without a terminal the review
shows but cannot approve, and the footer says why.

```text
  Vet 1 of 2: demo-owner-productivity/teach (skills)
  ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━───────────────────
  from upstream/demo-owner-productivity
  Changes since snapshot 20261101T090000.000000000_84fdeffd, the newest
  ↪ this ledger approves
  
  ! static teach/run.sh  Code file: review before install
  
  --- snapshot 20261101T090000.000000000_84fdeffd
  +++ upstream/demo-owner-productivity
  SKILL.md  changed
  @@ -3,1 +3,1 @@
  -Teach one idea at a time.
  +Teach one idea at a time, then check understanding before moving
  ↪ on.
  
  digest sha256-v1:5e0c…
 y approve   j/k scroll  n/p next/previous  esc close
```

**Lock conflict** (story 5). The footer turns red, names the holder, and says
the action did not run:

```text
 ✗ Another dotcrate process (pid 4821) holds the repo lock. Nothing changed. Press the key again to retry.
```

## Testing decisions

### What makes a good test

Tests assert observable state transitions, rendered view summaries, and on-disk
effects across manifest files, runtime files under fake `$HOME`, and
`state.json` in response to key messages and commands. Tests never assert
lipgloss ANSI escape sequences, pixel-exact padding, or private helper
internals.

### Testing seam

All TUI and `exclude` behavior is tested through three seams:

1. **Top-level `tui.Model` seam in `internal/tui/tui_test.go`.** `New(f)`
   takes a `tui.Facade`; tests pass an in-memory fake, drive the model
   synchronously with key messages, run returned commands to completion,
   and assert on the rendered text (ANSI stripped) and the facade calls
   made. One test (`internal/tui/e2e_test.go`) drives a real
   `app.Session` over a hermetic config through toggle, save (comments
   survive), and install.
2. **Existing adapter, check, and hermetic CLI seams.** Extend the existing
   tests in `internal/adapters/`, `internal/check/`, and `cmd/dotcrate/` to cover:
   - `exclude` filtering in adapter plan output and invalid `exclude` usage
     (unknown, repeated, or excluding everything) in the `dotcrate check`
     failure matrix are covered by `TestExcludeDropsFromAll` and
     `TestInvalidExcludeFailsPlanGate`; the TUI adds no new cases;
   - non-TTY bare `dotcrate` exiting 2 in `cmd/dotcrate`.
3. **Manifest writer seam in `internal/manifest`.** Table tests feed original
   YAML bytes plus a draft into the writers and assert the output bytes:
   - header and inline comments survive an edit;
   - an unchanged draft yields byte-identical output;
   - unedited sequences and maps keep their original order;
   - an include list whose `exclude` emptied is written as the scalar `all`,
     and an emptied `overrides` entry is removed;
   - an override rename updates references in runtime `skills` and `exclude`
     lists (story 22).
   The `tui.Model` seam still checks one save end to end; comment and ordering
   edge cases live here, where a failure points at the writer.

### Prior art in the codebase

- `cmd/dotcrate/hermetic_test.go`: hermetic temporary repo and temporary `HOME`
  end-to-end round trips for `install`, drift, reinstall, and `uninstall`.
- `internal/check/check_test.go` and `TestFailureMatrixCellsHaveFixtures`:
  bidirectional gate fixtures paired with rows in `docs/architecture/README.md`
  `<!-- failure-matrix:start -->`.
- `internal/adapters/*_test.go`: exact plan record assertions against a fixed
  repo and fake `HOME`.

## Out of scope

- **Editing skill prose inside the TUI.** The TUI previews `SKILL.md` and can
  adopt drifted `own` files from a runtime back into `skills/`, but it is not
  a text editor for authoring skills from scratch.
- **Adding new upstream repositories from scratch.** Operators can edit
  existing upstream `ref` values in `sources.yml`, run `dotcrate lock` and `dotcrate
  fetch`, and inspect the change report, but adding a new vendir directory
  entry with `newRootPath` and `includePaths` remains a manual edit in
  `sources.yml`. The `sources.yml` writer from decision 3 is the piece a
  later `dotcrate add` (and a TUI action on top of it) would reuse.
- **Preset controls, and editing `settings:`.** Presets were built later:
  [tui.md](../architecture/tui.md) describes them. `settings:` is read-only in
  the TUI.
- **Automatic background file watching or hot-reloading.** In line with
  DotCrate's explicit composition model, the TUI refreshes state on startup,
  after TUI actions, and on explicit refresh via `c`, rather than running a
  background filesystem watcher daemon.

## Further notes

- Bubble Tea v2 (`charm.land/bubbletea/v2`) and lipgloss v2
  (`charm.land/lipgloss/v2`) are the first third-party dependencies beyond
  `golang.org/x/sys` and `gopkg.in/yaml.v3`; `bubbles` is not used.
  Confining those imports to `internal/tui`
  keeps `internal/app`, `internal/core`, `internal/plan`, `internal/adapters`,
  `internal/check`, `internal/manifest`, `internal/components`, `internal/fetch`,
  and `internal/flock` free of UI dependencies.
- `docs/architecture/planning.md` §Manifests and the failure matrix in
  `docs/architecture/README.md` (`TestInvalidExcludeFailsPlanGate`) describe
  the `exclude` manifest form.
