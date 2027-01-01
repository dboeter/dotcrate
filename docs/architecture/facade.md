# Facade

## Summary

`internal/app` is the one package an interface (the TUI in
[tui.md](tui.md), the GUI's API server in [gui.md](gui.md)) drives. It exposes plain functions over plain structs, with no terminal
or HTTP types, and its own view types, so an interface imports none of
`manifest`, `components`, `plan`, `check`, `core`, or `fetch`. `cmd/dotcrate`
uses it for `dotcrate tui`, `dotcrate add`, `dotcrate import`, `dotcrate review`, `dotcrate history`, `dotcrate status`, `dotcrate check`, and the
next step that a verb names; every other verb calls those packages
directly, and `TestFacadeAgreesWithCLI` keeps the two in step on one
fixture (plan, check, install, status, uninstall).

A `Session` is one open config. `app.Load(repoRoot, home)` reads both
manifests and derives everything from them. Edits are **staged**: they
change an in-memory draft of `install.yml` or `sources.yml`, never the
files, and each one recomposes the plan, reruns every gate, and
recomputes status over the draft.

```mermaid
flowchart LR
  load["Load<br/>read manifests"] --> draft["draft<br/>install.yml + refs"]
  draft --> derive["recompose<br/>components · plan · gates · status"]
  edit["Toggle · SetExclude · SetList<br/>TogglePreset · ToggleOwn · UsePreset<br/>SetOverride · SetRef"] --> draft
  draft --> save["Save<br/>manifest writers"]
  run["Run(verb)<br/>saved config only"] --> load
  save --> load
```

| Call | Does |
| --- | --- |
| `Components`, `Runtimes`, `Records`, `Findings`, `PlanError`, `Status`, `Overrides`, `Sources` | read the derived state; a component reads `included`, `excluded`, `not-selected`, or `unsupported` per runtime; a record carries its renderer; a content finding in a component no runtime selects is marked `Unselected`, since it blocks no install |
| `Components` (description) | `Description` is the frontmatter's `description` on one line, read from the first 64 KiB of the preview file on every rescan, with the readers `Search` uses, so a link is not followed and a FIFO does not block. It is empty when the file has none or cannot be read: the content gates report that file |
| `Status` (attribution) | a verdict carries the component, the type and the runtime of the record that planned its destination. No record plans a `STALE` one, so it has no `Owner`, `Origin` or `Component`. Its `Runtime`, `Type` and `Installed` come from the path ([known locations](planning.md#known-locations)), and `ComponentID` is the one component that has that name now, or empty when there is none or more than one. `Edited` marks a `DRIFTED` file or key that somebody edited in its runtime, `Moved` one for which the config has another content since the last install, `Removed` a `MISSING` key that somebody took out, `Rendered` a key that registers hook components and not one of the config's settings file, and `Adoptable` a file whose edit `Adopt` takes: the plan did not move, the file comes from an own component, and its renderer can be reversed |
| `Components` (approval) | each component also carries its identity `ID` (`<type>/<origin>/<name>`, unique where `origin/name` is not), `Selected`, and for the files in the config now `Vendored`, `Source`, `Pins` (of the `sources.yml` entry that provides it, since the entries of one source can differ), `Digest` and `Approval`: `own`, `approved`, `needs-review` or `refused` (with `Refused`). The digests and the ledger are read under the lock on every rescan and after an approval, never by the view. `Update` is `available` or `reviewed` while a staged update changes the component |
| `PlanDigest` | a fingerprint of the complete install plan: every record, the bytes it places (a merge or seed by its source file), and every status verdict; empty when the plan does not compose |
| `RunInstall(ctx, digest, progress)` | `RunProgress("install")` that refuses with `ErrPlanChanged`, after the fetch and checks and before the approval gate and any runtime mutation, when the plan it would apply has another `PlanDigest` than `digest` (an empty digest installs as `RunProgress` does) |
| `CheckUpdates(ctx, sources, progress)`, `Updates` | stage each named source's proposed revision (every source when none is named) outside the config and compare it with the config; one result per source, `available`, `unchanged` or `failed` ([Staged updates](#staged-updates)) |
| `ReviewUpdate(id, key, type)` | one changed component of a staged update as `Vet` shows it, from the last approved copy to the proposed files, plus `Current` (config's files → proposed) when those are not the base; checks the source fingerprint under the shared lock (`ErrStaleUpdate`, clearing earlier consent and reviews) and issues an ID for `MarkReviewed` only |
| `MarkReviewed(id)` | checks the source fingerprint (`ErrStaleUpdate`, clearing earlier consent and reviews) and the staged digest (`ErrDigestChanged`), then records consent for the exact proposed digest in the session; writes nothing |
| `DiscardUpdate(id)` | drops a staged update, its consent and its files |
| `PostponeUpdate(id, note)` | puts off a staged update: one record in the source history, then drops the staged files and the consent ([Postponed updates](#postponed-updates)) |
| `ResumeUpdate(ctx, source, progress)` | `CheckUpdates` for one source whose result counts as an ordinary update for the rest of the session, postponed or not |
| `Postponements` | per declared source, the revision it waits on |
| `StageRevision(ctx, source, id, progress)` | stages exactly a revision the source history names, as `CheckUpdates` stages what the ref names ([Returning to an earlier revision](#returning-to-an-earlier-revision)) |
| `CanApplyUpdate(id)` | pre-checks against the session's cached views whether `ApplyUpdate` can start: refuses unsaved edits (`ErrUnsaved`), an unknown or stale update, or remaining blockers (`ErrUpdateBlocked`); `ApplyUpdate` checks again under the exclusive lock |
| `ApplyUpdate(ctx, id, note, progress)` | moves the source to exactly the staged commits and appends the consented approvals; never installs; the source history keeps the outcome with `note` |
| `History(source)` | the recorded changes of one source, or with an empty name of every declared one, newest first, read from disk under the shared lock ([source history](vendoring-and-checks.md#source-history)); `Untracked` when the pin is not the one the newest record left, `Unreadable` and `Problem` when the file is damaged; a name that neither `sources.yml` nor the history has is a `NoSourceError`. Never an input to a gate |
| `Close` | removes the staged updates' files (dotcrate-ui calls it when it stops) |
| `Needs` | what the operator has to do next, most urgent first: unsaved edits, a plan that does not compose, check errors, components waiting for approval, drift, unpinned sources; each with a count, a sentence that names no command or key, and the CLI command that does it (empty for a save, a manifest fix, and drift that install would refuse and only the user can repair). `NeedsOf` computes the same list from views a front end already holds |
| `Before(sources)` | a copy of the components, records, findings, status and needs of the saved config as far as they are known before a fetch of `sources` (`plan.Config.Before`), and of all of it without any; the CLI goes by it while a source is not fetched |
| `Diagnose` | per runtime of the staged plan, whether it reads what dotcrate installs (`ignored`, `read`, `failed`, `unavailable`, `untested`), with evidence and next step, and what is left without an answer (`Contents`); reads files at the call, starts no runtime, and stays out of `Status` and `Needs`; fails when the plan does not compose |
| `ConfigDir`, `Home` | the config directory and the home directory the session targets |
| `File(path)` | one file inside the config directory, absolute or relative to it (a preview, a finding's path); anything outside it after symlinks are resolved, or a directory, is refused |
| `Search(ctx, query)` | the components whose name, description or text files hold the query, with each match's file, line and excerpt; reads the files anew on every call, within fixed limits ([Search](#search)) |
| `Toggle(runtime, type, installed, on)` | on an `all` list, edits `exclude` (excluding the last one is refused: select none with `SetList`); on a literal list, inserts in sorted position (appends when the list is not sorted) or removes |
| `SetExclude`, `SetList` | replace one include list (`all` minus names, or literal names in plan order); a list selecting nothing is accepted even for a type the runtime cannot place, which is how a saved selection of one is cleared |
| `Presets` | the presets, each with its list, the runtimes that use it, the installed names it selects, and the problem of a list that selects nothing valid |
| `TogglePreset(preset, installed, on)` | `Toggle` on a preset's list, so in every runtime that uses it |
| `ToggleOwn(runtime, installed, on)` | gives a runtime that uses a preset its own copy of the list with this one change, as one edit; the preset stays as it is |
| `UsePreset(runtime, preset)` | makes the preset the runtime's skill selection; an empty name gives the runtime its own copy of the list it uses, which leaves the plan as it is |
| `SetOverride(key, installed)` | sets or (empty, or the shipped name) removes an override, including a stale one whose component is gone; references to the old installed name (per the draft's overrides) in every list of that type, and in every preset for a skill, follow the rename, unless another component of the type shares that name; an installed name that is not a plain name ([planning.md](planning.md#manifests)) is refused |
| `Tags()`, `SetTags(id, tags)` | the tags by component ID, the entries of `tags.yml` without a component, or why the file cannot be read; replace the tags of one component, written at once and never staged ([Tags](#tags)) |
| `SetRef(source, ref)` | stages a `sources.yml` ref; the plan does not change until saved and updated |
| `Dirty`, `Pending` | which manifests have staged edits, and their YAML diff |
| `Save`, `Discard`, `Refresh` | write the draft; drop it; re-read the repo (a clean session also re-reads the manifests) |
| `Diff(dest)` | installed file vs what the staged plan renders there (an existing seed reads as unchanged; a settings file shows what the merge would leave, via `core.MergePreview`) |
| `Backups(dest)`, `BackupDiff(dest, generation)` | backup generations of a destination, and one against the installed file |
| `UpstreamDiff(source)` | the source's newest snapshot vs `upstream/<source>/` now |
| `Adopt(dest)` | copies the installed file at a DRIFTED destination over the own component file it is rendered from, when the install state shows the runtime copy changed and the source still renders what the last install wrote, with the frontmatter `name` set back to the shipped name when an override renamed it; `core.Adopt` checks the install state, writes the source, and records the runtime file as installed, all under the machine lock, so uninstall and prune still own it and lock contention leaves nothing half done; returns the written path relative to the config directory, then rescans (staged edits survive). A source that is not a regular file, or that resolves into `upstream/` (a symlinked `skills/`), is refused |
| `Restore(dest, generation)` | writes one backup generation back over dest through `core.Restore` (machine lock; the current file is backed up first when it differs); dest then reads DRIFTED until install, or `Adopt` makes it source; reports whether dest changed, then recomputes status (staged edits survive) |
| `Browse(ctx, url, ref)` | shallow-clones the repository into a temp directory, lists its candidates (type, name, repo-relative path, description, preview, and why one cannot be picked), marks each candidate already in `upstream/` (`Vendored`, by where it would land), suggests an unused source name, names sources already vendored from that URL, and removes the clone; writes nothing |
| `BrowseSource(ctx, source)` | `Browse` of a declared source's URL at the commit `dotcrate.lock` pins it to (every entry pinned, at one commit, else refused), so picks extend it without moving the pin |
| `PlanAdd(browse, name, paths)` | per pick, whether `Add` extends an existing source or creates `name`; refuses a new name that `sources.yml` or `upstream/` already uses (`Add` checks again under the lock); writes nothing |
| `Add(ctx, browse, name, paths)` | vendors the picked candidates in one call (not a staged edit): a pick an existing entry at the browsed commit fits becomes one more `includePaths` glob on it; the rest become source `name` with new `sources.yml` entries pinned at the browsed commit in `dotcrate.lock`; runs fetch, checks that discovery finds every pick, and runs check (its findings ride in the report: an add can succeed and still fail a gate, a name collision say), then re-reads; a failed fetch restores both manifests ([vendoring](vendoring-and-checks.md#adding-a-source)) |
| `Vet(key)` | with an empty key, every selected vendored component `dotcrate.vetted` does not approve (or cannot); with `origin/name`, that vendored component; each as a `VetView`: an ID for `Approve`, the diff against the newest snapshot whose copy the ledger approves (`Base`, empty for the whole component), the content gates' findings, the digest, `Approved`, and `Refused` when it can never be approved ([ADR 0012](../adr/0012-install-refuses-a-vendored-component-whose-digest-is-not-approved.md)) |
| `VetBefore(sources)` | `Vet` with an empty key, as far as that is known before a fetch of `sources` |
| `Approve(id)` | takes the ID of a view `Vet` issued in this session (once; anything else is `ErrUnknownReview`), hashes the component again and appends its digest to the ledger; refuses with `ErrDigestChanged` when the files changed since `Vet` showed them; an approved digest is not appended twice; once the ledger holds the digest it recomputes, inside the same lock, so `Findings` drop the `vetted` warning (a failed recompute leaves the old findings until `Refresh` and is not an error) |
| `IsUnapproved(err)` | a predicate, not a method: true for the install gate's refusal (`vet.ErrUnapproved`), so a front end can offer the review without importing `internal/vet` |
| `Inventory(ctx, home)` | a function, not a method: what stands at every runtime's known configuration paths and what DotCrate placed there ([Inventory](#inventory)); writes nothing |
| `Imports(ctx)` | the components in the runtimes' directories and the skills in `~/.agents/skills` that DotCrate does not manage in full, grouped by type and name, and what `npx skills` installed ([Import](#import)); changes nothing |
| `PreviewImport(ctx, type, name, from)` | what importing one component would copy, what the next install would do at each runtime's path, and the `ID` of exactly this answer; changes nothing; refuses with `ErrNotImportable`, as a `NotImportableError` that holds what is wrong with each copy ([Import](#import)) |
| `Import(ctx, type, name, from, id)` | copies the component into the config exactly as the preview with `id` showed it, through `core.ApplyImport`, then rescans; `ErrStaleImport` when anything it showed has changed; `Already` when the config has an equal one; reports the check findings it added ([Import](#import)) |
| `Run(verb)` | `update`, `check`, `install`, `uninstall` with the CLI's semantics, then re-reads; `install` fetches when `upstream/` is out of sync, runs the gates over the selected components, and refuses before any runtime mutation while a selected vendored component has no approval |
| `RunContext(ctx, verb)` | `Run` that kills `vendir` when `ctx` ends (a `git` child of it may outlive the kill; `Run` stops waiting for it after 2 s), and stops `install` before it applies; `check`, `uninstall` and install's apply run to the end |
| `UpdateSource(ctx, source, progress)` | `RunProgress("update")` for one source: only its pins move (`fetch.UpdateSource`), every other pin and tree stays; same refusal of staged edits, same lock, a report whose verb is `update` and one `update` phase. A new ref goes through `SetRef` and `Save` first; the TUI's `u` and direct API callers call it |
| `RunProgress(ctx, verb, progress)` | `RunContext` that calls `progress` with each phase as it starts: within `install`, `fetch` (only when it fetches), `check` and `install`; the one phase of any other verb; `RunContext` passes nil. It is called on the caller's goroutine with the repo lock held, so it must not block. `vendir`'s output stays buffered, and install and uninstall lines stay in the report, because core returns them only when it finishes |

A runtime's skills are its own list or a preset's, and no edit turns one
into the other by itself. While a preset decides them, `Toggle`, `SetList`
and `SetExclude` of that runtime's skills are refused, and the message
names every runtime that uses the preset. The caller chooses
`TogglePreset` (all of them) or `ToggleOwn` (this one).
`Lists[...].Preset` in `Runtimes` tells an interface which of the two it
has. All of these are staged edits, so `Status` then lists every file that
the plan no longer names as `STALE`, and its `Action` says whether an
install removes it or leaves it because it was edited. `PlanDigest` covers
that action, so an edit after a preview makes the preview out of date.

### Inventory

`app.Inventory(ctx, home)` reports the configuration files that already
stand in the runtimes' directories, so that an import can start from
them. It is a function, not a `Session` method, because it needs no
config. [Import](#import) builds on it.

It takes the paths from the adapters
([planning.md](planning.md#known-locations)) and opens nothing else, so
credentials, sessions and caches beside the configuration are never
listed. One of them, `~/.agents/skills`, belongs to no runtime. The result
is nested:

| Level | Says |
| --- | --- |
| `InventoryView` | `Home`, `RecordsError`, one `InventoryRuntime` per registered runtime, and `Common`, the location `~/.agents/skills` |
| `InventoryLocation` | one known path: its `Kind`, its `State`, the `Link` and `Target` that stopped the scan, and whether its components or instruction file are `Translated` (kept in another form than a config's) |
| `InventoryItem` | one component, or the one file at a location that is a file: `State`, `Ownership`, and a `Digest` of its whole tree, computed as an approval digest is, so it compares with other copies and with a config's component |
| `InventoryFile` | one entry of a component: `State`, `Ownership`, size, mode and SHA-256 |
| `InventoryKey` | one JSON Pointer of a settings or registration file with its `Ownership`, and `Machine` for a key the runtime keeps per machine; never a value, since settings may hold secrets |

`State` says what could be read, and `Ownership` what DotCrate's install
records prove. They are independent.

| State | Meaning |
| --- | --- |
| `ok` | read in full, in a form DotCrate manages |
| `absent` | a location that does not exist |
| `linked` | a symlink or Windows junction at the path, or above it; not followed |
| `unreadable` | reading failed; `Reason` holds the error |
| `unsupported` | not a form DotCrate manages: a skill directory without `SKILL.md`, a loose hook script, `opencode.jsonc`, a settings file that does not parse |
| `excluded` | not opened because of its name: what core calls secret-shaped ([core.md](core.md#validation)), and `.git`, `node_modules`, `__pycache__` and `.venv` |
| `too-large` | over a limit below, so not taken in; it has no digest |
| `incomplete` | a component with at least one entry in one of the states above; it has no digest, and its files say which |

| Ownership | Meaning |
| --- | --- |
| `managed` | DotCrate placed it, and it is unchanged |
| `unmanaged` | no record of DotCrate placing it (a seeded file too) |
| `mixed` | DotCrate placed part of it, and the rest is unmanaged |
| `uncertain` | a link, changed since DotCrate placed it, missing a file or settings key DotCrate placed, not read although DotCrate has records for it, or the records themselves cannot be read |

The scan writes nothing and runs nothing. It takes no lock, because
taking one creates the lock file. It checks each directory from the home
directory down with `Lstat` before opening what lies below. After each
open it checks the same steps again and that it got the file it looked
at, so a directory swapped for a link meanwhile is not followed. The home directory
itself may be a link, as for core, and so may DotCrate's own state
directory and `state.json`, which hold nothing it reports. An open never waits on a FIFO.

Memory use is bounded. Files are hashed as a stream
(`vet.Digester` computes the approval digest that way), so a file of any
size in a component is taken in, and ending `ctx` stops the read between
two chunks of 64 KiB. The limits (`inventoryLimits`) are 1 MiB for a
JSON settings or registration file and 256 KiB for a TOML one, since it
must be parsed, which `ctx` does not interrupt; 10,000 entries
directly in a location; 10,000 files and directories in one component;
and 100,000 in all components together. Whatever is over a limit reads
`too-large`, and the scan goes on.

### Import

`Imports` (`internal/app/imports.go`) groups the
[inventory](#inventory) by component, so that a user can see what there
is before taking one component into the config.

**Variants.** Copies of one type and name are the same variant only when
their digests are equal, so every file of the tree counts. Variants are
numbered from 1 in the order of the runtimes' names. `Differs` says file
by file how a copy differs from variant 1. A digest leaves out the
executable bit, so `Differs` names that difference also between copies of
one variant. The component the config itself installs under that name is
compared in the same way (`Config`).
Each copy keeps its runtime and path. A copy in `~/.agents/skills` has
`common` (`CommonPlace`) for a runtime and comes last.

**Translated agent definitions.** Codex, OpenCode and Antigravity hold
an agent definition in their own form, so its bytes never equal those of
the source. `Imports` therefore translates each variant with the
adapter's own translator (`Location.Translate`) and compares the result
with the file. Equal bytes make it the same variant. Otherwise `Lost`
names the keys that install would drop and `Changed` those it would
overwrite, by name and never by value. `TranslateError` says why install
would refuse the definition for that runtime. A definition over 256 KiB
is not compared.

**What can be imported.** `Blocked` is empty only for a copy that was
read in full, is in the form a config uses, has a plain name, and is
`unmanaged`. Everything else says why not: a link, an entry that was not
read, a translated form, or ownership that the install records do not
settle. `Owner` explains the ownership in a sentence. A link is evidence
of another installer, because DotCrate places none. `SameAs` marks a link
to the copy in `~/.agents/skills`. It goes by the path that the link names,
so that import still follows no link: the user imports the copy itself.
`InTheWay` marks a link that makes install refuse to run, as the status
verdicts say (`Verdict.Link`).

**Notes** are what no import covers: a link over a whole directory, an
entry that is no component, an instruction file, settings keys, and
hooks that another tool registered. `Unread` marks a place that was not
looked in, `InTheWay` a link that stops an install, and `Target` says where
a link leads. A component of which DotCrate placed
every copy is only named (`Managed`). When a link stops an install, core
sends the user to this listing. So the notes also name each such link that
no copy names: one inside a component, or one outside the runtimes'
directories, such as `~/.dotcrate`.

**Skills of `npx skills`.** That installer
([vercel-labs/skills](https://github.com/vercel-labs/skills), format read at
v1.13.1) keeps a list of what it installed for the user account, in
`~/.agents/.skill-lock.json` or `$XDG_STATE_HOME/skills/.skill-lock.json`.
`npxskills.go` reads the list, never writes it, and runs nothing.
`ImportComponent.Npx` says where it got a skill.

- `Add` groups the skills that the config lacks by repository, so that an
  interface can print one `dotcrate add` command for each. Skills that one
  `dotcrate add` refuses together, such as two of one name, get a group
  each. The import borrows nothing itself: fetching, pinning and approving
  stay with `add` and `review`.
- `Handover` names the skills that both have. `npx skills remove -g` takes
  them out. That command deletes the copy in `~/.agents/skills` and the
  links to it, and it can delete a real copy in a runtime's directory; in
  which directories depends on its version. It follows a link in a directory
  above a copy. So `Differs` marks a skill with a copy that has a file the
  config's lacks or has with other content, or that could not be compared,
  wherever that copy is. `NpxUnread` names the skills directories that were
  not read at all: behind a link, or moved with `CLAUDE_CONFIG_DIR`,
  `CODEX_HOME` or `XDG_CONFIG_HOME`, which DotCrate does not follow. Neither
  covers the many runtimes that only `npx skills` knows.
- `npx skills` takes a skill away before install puts it back. So `Waits`
  names, as needs, what would make install refuse also after that. A link
  that `npx skills` takes away is not among them. From Claude Code and
  Antigravity it takes any link of that name, from Codex, OpenCode and Pi
  only one to the copy in `~/.agents/skills`, and from Freehand none
  (`npxRuntimes`). `Unselected` marks a skill that `install.yml` selects for
  no runtime. An interface shows no remove command in either case.
- `npx skills` calls a skill by the name in its `SKILL.md`, and DotCrate by
  its directory in the repository. So a skill also counts as in the config
  when the config vendors it from the same place under another name
  (`vendoredFrom`, `ImportConfig.Name`).
- The list holds text from other people's repositories, and users paste the
  commands into a shell. An address, a ref or a path goes into a command
  only when it matches a strict pattern: a plain word in every shell, and
  no option. An address that can hold a password is not shown at all.
- `NpxError` says why the list could not be read. The components are then
  listed without their source.

**Preview.** `PreviewImport` reads one component, under the shared repo
lock. `from` names the runtime whose copy to read, or `common`. Without it,
every copy of that name must have equal content, and a copy that could not
be read counts as different, because which content to keep is the user's
choice. A skill of `npx skills` can be imported too, because its repository
can have dropped it
([ADR 0026](../adr/0026-an-import-may-take-a-copy-that-npx-skills-manages.md)).
`Npx` is then set, so that an interface can say how to keep the source.
Every import makes an own component, without a review and without updates,
and an interface says so before it asks for the ID.
It also refuses a copy that is `Blocked`, a name that the config already
uses for other content, and an override that would rename the import. A
config that holds an equal component reads `InConfig`: there is nothing
to copy.

The rest of the preview is a forecast of the next install
(`importforecast.go`). It holds no rule of its own, so it cannot
disagree with the install:

1. `core.StageImport` copies the files to a temporary directory, with
   every check of the apply. A file that could not be imported stops the
   preview here.
2. The staged component is added to the plan's config
   (`plan.Config.Added`). The real planners compose the plan, and the
   gates of `dotcrate install` check it.
3. `core.Forecast` says what install would do with each destination
   ([core.md](core.md#forecast)), the ones an earlier install placed and
   the plan no longer names included.

The same forecast of the config without the component tells what the
import causes from what waits for an install anyway (`Already`).
`TestImportPreviewAgreesWithInstall` runs preview, import and install
over many setups and compares every file of the home with the preview.

`Refused` names every reason that install checks before it writes: links,
files it cannot read or place, and failed gates. A reason about one path
also comes apart, as `Path` and `Message`. While there is one,
install changes nothing, and the rest says what it does once the
reasons are gone. When the plan of one runtime does not compose, the
others are composed one by one, so their forecast still shows.
`Targets` holds the component's path in each runtime that takes the type:

| `Effect` | Meaning |
| --- | --- |
| `none` | install changes nothing there and does not manage it afterwards |
| `create` | nothing is there |
| `take-over` | equal files (`Taken`) or settings keys with equal values (`Adopted`) are there; install writes nothing and records them, so an uninstall then removes them |
| `unchanged` | an earlier install placed equal files |
| `replace` | install changes what is there: `Created`, `Replaced` (after a backup), `DeadLinks` (links that lead to nothing, replaced without a backup, with their targets) and `Deleted` list the files |
| `delete` | an earlier install placed it and `install.yml` no longer selects it there, so install deletes it, without a backup |
| `handover` | a link is in the way, and install refuses to run until something real replaces it ([ADR 0010](../adr/0010-core-refuses-a-destination-under-a-symlinked-directory.md)) |
| `fails` | install refuses for another reason, such as a key that the runtime's form cannot express |

`Kept` are files there that are not DotCrate's. `Released` are files that
an earlier install placed and someone edited since: they stay, and are no
longer managed. `Settings` names the settings files that the import makes
install change, per key and never with a value. A hook that another tool
registered for the same event is replaced, and the key says so. `Others`
are all other files that the same install changes or starts to manage.

`Findings` are check's other findings about the component. DotCrate has
rules for names that look like a secret, and such a file stops the
import. It has none for the content of a file, and the command says so.

`ID` is a hash of the whole preview. Any change that it shows gives
another ID: a file, an owner, a link, a path in a runtime, or the
selection.

**Apply.** `Import` (`internal/app/importapply.go`) holds the repo lock
exclusively and refuses staged edits.

1. It reads the manifests again and builds the preview again. An equal
   component in the config ends it here with `Already`, so repeating an
   import is safe. Another `ID` is `ErrStaleImport`.
2. `core.ApplyImport` copies the files to a directory beside their
   destination ([core.md](core.md#import)). Each file is opened as the
   inventory opens it, with no link on the way, read as a stream, and must
   have the size and hash of the preview.
3. Under the machine lock, the manifests are read again and the preview is
   built a third time. It finds a file that was added, an owner that
   changed, or an edit of `install.yml` during the copy.
4. The component appears in the config in one step.

Nothing else is written: no manifest, no install record and no runtime's
directory. Installing is the next, separate `Run("install")`.

### Staged updates

`Run("update")` and `UpdateSource` move a pin before anyone sees the
new files: `Vet` can show them only once they are in `upstream/`. A
staged update reverses that order for one source at a time.

1. **Check.** `CheckUpdates` reads `sources.yml` and `dotcrate.lock`
   under the shared lock, records the source's fingerprint (its
   `sources.yml` entries, its lock pins and the hash of every file under
   `upstream/<source>/`, `fetch.SourceFingerprint`), and releases the
   lock. `fetch.Stage` copies both manifests into a temp directory and
   runs the same one-source vendir sync there that `dotcrate update <source>`
   runs, so the staged tree is exactly what vendir writes for the
   source's `includePaths`, `newRootPath` and `excludePaths`. A git URL
   that is a relative local path is rewritten in the copy to the
   absolute path git reaches from vendir's clone directory under the
   config (`<config>/.vendir-tmp-*/incoming/git`), so it names the
   repository a sync of the config names. Under the
   shared lock again it compares the staged components with the
   config's by component ID and digest, and runs the content gates on
   the changed ones. The same pins and files read `unchanged`, and
   nothing stays staged. A check that cannot run reads `failed` for that
   source alone. Nothing in the config, the ledger or any runtime
   changes.
2. **Review.** `ReviewUpdate` verifies the source's fingerprint under
   the shared lock (returning `ErrStaleUpdate` and clearing earlier
   consent and review IDs when the source changed on disk), hashes the
   staged component again (`ErrStaleUpdate` when it changed), and diffs
   it against the config's files when the ledger approves them, else
   against the newest approved snapshot, else shows every file.
   `MarkReviewed` takes only the ID it issued, verifies the source
   fingerprint (`ErrStaleUpdate`, clearing earlier consent and review
   IDs) and hashes the staged files again (`ErrDigestChanged`), and
   keeps the consent in the session. Staged files that changed expire
   the whole update, whichever call finds it: it reads `Stale`, every
   consent and review ID goes, and putting the old bytes back does not
   revive it.
3. **Apply.** `CanApplyUpdate` pre-checks the session's cached state so
   the UI can refuse before starting a job. `ApplyUpdate` takes the
   exclusive lock, refuses with
   `ErrStaleUpdate` when the source's fingerprint or a staged digest
   changed, and with `ErrUpdateBlocked` while blockers remain under the
   saved `install.yml` and the ledger: a selected component the update
   adds or changes that has neither an approval nor consent, cannot be
   approved, or has an error finding; a component it removes that a
   literal include list, an `all` list's `exclude` list, or an override
   names; and each installed-name
   collision the update would bring in. For collisions it runs the
   collision gate on the candidate config (the config's components,
   discovered again under the lock, with the source's replaced by the
   staged ones, under the saved overrides) and blocks on each finding
   the config does not already have. The gate ignores selection, so a
   name an `all` list would pick up, an override's name, and another
   source's or an own component's name all count. Then `fetch.ApplyPins` writes the staged
   commits into the source's lock entries and runs `vendir --locked` for
   that source alone, so the ref is never resolved again and a remote
   that moved since cannot bring in unseen bytes. Every other pin and
   tree stays, the old tree is snapshotted under the old pin, and the
   report names the moved pin and files. The facade hashes each changed
   component as it landed, and appends one ledger line per consented
   digest that landed unchanged. It never installs.

Staged updates live beside the draft, not in it: `reload`, `Revert`
and every manifest edit keep them. A source's new check replaces its
update; a check that fails keeps the staged update and its consent, and
says so in `Error`. `Updates` marks an update `Stale` when its source's
fingerprint (refreshed on every rescan) differs, so applying one source
leaves another source's update valid. An unselected changed component
needs no consent: it lands unapproved and counts as a review once
something selects it.

### Postponed updates

A postponement is keyed to the source and the exact proposed pins. It is a
record in the [source history](vendoring-and-checks.md#source-history), so it
outlives the session. The staged files do not: `PostponeUpdate` drops them,
and review resumes with a new check.

- **What it changes.** The history file. No pin, ledger line, component,
  manifest or runtime file.
- **The same revision again.** `UpdateView.Postponed` is true, and no
  component reads `available` for it. `ResumeUpdate` checks again and clears
  that for the session. The consent starts empty, as after any check.
- **Another revision.** The ref moved on, so the check reports an ordinary
  update. `Postponements` still names the revision that was put off.
- **When it ends.** When a record shows the source at that revision, before
  or after its run. So a `git pull` that brought the source there counts from
  the next recorded run on. One that went there and back between two records
  leaves no trace, and the revision stays postponed.
  `Postponements` also leaves out one that was made at other pins than the
  source has now, because the choice then was a different one. The revision
  stays marked if a check proposes it again.

An update that proposes the pin the source already has (only files differ)
has no revision to put off and is refused.

### Returning to an earlier revision

`History` lists the revisions a source had (`Revisions`), and
`StageRevision` stages one by its ID. The history supplies one thing: which
commit to fetch. Everything after that is an ordinary staged update.

1. Under the shared lock it reads the record, requires a full commit id for
   each content path `sources.yml` declares now, and takes the source's
   fingerprint. A content path the record does not know takes the recorded
   commit when there was only one, and is an error otherwise.
2. `fetch.StageAt` runs the locked sync of `ApplyPins` in the staging
   directory. So a commit that the remote no longer has fails here and not
   during the apply. It uses the `includePaths` of today.
3. `ReviewUpdate`, `MarkReviewed`, `CanApplyUpdate` and `ApplyUpdate` run as
   for any update. Digests the ledger holds need no new review. Others do,
   whatever the history says about them. Components the old revision lacks
   are listed as removed, and block while `install.yml` names them.
4. The apply moves that source's pins only and never installs. Its history
   record has the kind `return`.

The ref in `sources.yml` stays, so the next check offers what it names.
That update can be postponed. `UpdateView.Returning` marks a staged return,
which cannot itself be postponed. `StageRevision` also takes a
`PostponementView.ID`, which stages the postponed revision itself after the
ref moved on.

A return is not a restore. `Restore` writes one backup generation of one
installed file and leaves drift ([ADR 0006](../adr/0006-restore-writes-a-backup-generation-through-core-and-leaves-drift.md)).
A return changes what the config vendors, and the runtimes follow at the
next install.

Diffs are line diffs computed in process (common prefix and suffix
trimmed, LCS on the rest, a file with a NUL byte is binary). Lines are
compared with their endings; `DiffLine.EOL` carries each ending, and
`Hunks` groups the lines into blocks. `Unified` escapes line text,
marks a CRLF ending with `␍` and writes no raw carriage return, so a
change of line ending alone is visible; a missing ending gets
`\ No newline at end of file`. `BinaryNotes` gives the lines that show a
binary side by size and SHA-256, which `Unified` writes and a front end
that draws `Hunks` itself shows too. No diff library is a dependency.

Edits rerun only the gates that read the manifests (collision, no-op
overrides, lock coherence, plan); the content gates read component
files, which edits never change, so their findings are reused until
`Refresh`, `Discard`, `Save`, or `Run` re-reads the repo. Every record,
the skill index included, is rendered from the draft: core hands
renderers the plan's config.

### Search

`Search` (`internal/app/search.go`) finds a component by its contents.
It covers every discovered component, selected or not. The query is
literal text on one line. Upper and lower case are equal.

**Matches.** A hit carries the component's `ID`, which leads to the
origin, approval and runtimes in `Components`, and its matches:

| Field | What matched | Location |
| --- | --- | --- |
| `name` | the shipped name or the installed name under the staged overrides | none |
| `description` | the frontmatter description, read as one line of text | the line of the main file that holds the match, or the line of the `description` key when the match runs over a line break |
| `text` | a line of any text file in the component, the main file included | the file and the line; one match per line |

A line reported as the description is not reported again as text. An
excerpt holds at most 60 characters on each side of the match. It is raw
text, so an interface escapes it. Hits stand in discovery order.

**No stale hits.** There is no index. Each call takes the repo lock
shared, discovers the components again and reads their files. So the
next search sees an edit, an add, an update or a removed component
without a `Refresh`. The files of a staged update are outside the
config, so a search does not find them until `ApplyUpdate` lands them.
A component that appeared on disk since the last `Refresh` can have an
`ID` that `Components` does not list yet.

**Component roots.** A skill's or a hook's root is its directory. An
agent definition's root is its one file, so nothing else in `agents/` is
read. Reads go through `os.Root`, and a file must be the same regular
file before and after it is opened, so a link that replaces a file
during a search is not followed out of the component.

| Entry | Behaviour |
| --- | --- |
| symlink, junction, socket, device | never followed or opened, also when its target is inside the component; counted in `Skipped.NonRegular` |
| file with a NUL byte | binary, as in a diff; counted in `Skipped.Binary` |
| file over 1 MiB | not searched; counted in `Skipped.Large`. The description of a large main file is still found, because the search reads the first 64 KiB of it for the frontmatter |
| text that is not UTF-8 | searched; the excerpt holds its raw bytes |
| entry that cannot be read, or that changes while it is read | counted in `Skipped.Unreadable`; the search goes on |
| component whose type directory links out of the config directory | only its name can match, as `File` refuses its files too; counted in `Skipped.Outside`. A type directory that links to another place in the config is searched |

A hard link is a regular file, so the search reads it.

**Limits.** Names and descriptions of all components come first and no
limit cuts them. The text matches are limited:

| Limit | Per component | Per search |
| --- | --- | --- |
| text matches returned | 10 (then `More` is set on the hit) | 500 |
| bytes read | 8 MiB | 64 MiB |
| directory entries visited | 2,000 | 20,000 |
| time | | 5 seconds |

The main file is read first, then the others by path. A limit per
component ends that component, and the search goes on with the next one.
A limit per search ends the search. In both cases `Truncated` is set.
The `Skipped` counts cover what the search reached. An empty query, one
over 256 bytes, one with a line break or NUL byte, and one that is not
UTF-8 are refused. The time limit exists because a search keeps other
API calls and writers waiting. Time and `ctx` are checked before every
directory entry and file, so one file can run over.

**Latency.** `BenchmarkSearch` generates its collection: skills with ten
text files in nested directories, agent definitions, a quarter of them
vendored, and some binary files. Run it with
`go test ./internal/app -run '^$' -bench Search`. Measured on
2026-12-17 in a Linux virtual machine on a desktop computer (4 CPUs, 6 GB of
memory, ext4), with the files in the page cache and three
runs per query:

| Collection | Word in one file | No match | No match, word with ä | Word in most files |
| --- | --- | --- | --- | --- |
| 40 components, 336 files, 3 MiB (the size of a real config) | 16 to 19 ms | 16 to 23 ms | 95 to 108 ms | 8 to 11 ms |
| 400 components, 3,360 files, 31 MiB | 143 to 147 ms | 146 to 147 ms | 945 to 969 ms | 23 to 24 ms (stops at 500 matches) |

Times vary with the load of the machine: an earlier run beside other work
took up to 606 ms for the large collection without a match. A query with
a character beyond ASCII goes through a regular expression, which is
several times slower.

### Tags

A tag is the person's own word for what a component is for. Tags help to find
a component and decide nothing
([ADR 0023](../adr/0023-tags-are-finding-aids-in-their-own-file.md)). The
facade alone reads `tags.yml` (`internal/app/tags.go`). Planning, core, the
checks, vetting and the CLI do not know the file.

- **Key.** The component ID with the shipped name, so an override keeps the
  tags.
- **Form.** Tags are compared in lower case, without surrounding space, sorted
  and each once. A tag has 1 to 40 printing characters and no comma, and a
  component takes at most 20. A character that `textfmt.EscapeLine` escapes is
  refused, such as the variation selector in some emoji: the page would show
  the escape and save it. A file written by hand is read the same way.
- **Reading.** Only `Tags` and `SetTags` open `tags.yml`. `Load` does not, so no
  CLI verb and no TUI screen reads it. `Tags` reads it once, and again after the
  session has read the component files again (`Refresh`, `Save`, `Run`). It
  follows a link, opens through `core.OpenRead` so a FIFO cannot hold it up, and
  takes only a regular file of at most 256 KiB with one YAML document.
- **Writing.** `SetTags` reads the file again under the exclusive lock and
  changes one entry. An outside edit of another entry survives. When the entry
  itself is not the one `Tags` showed, `SetTags` writes nothing, shows the new
  tags and returns `ErrTagsChanged`. It leaves a staged edit alone, and `Revert`
  and `Discard` do not undo it.
- **Layout.** An edit keeps CRLF line endings and comments. A comment above a
  removed entry moves to the next entry, or stays below the last one. Lost are
  a comment beside a tag that goes, the comment of the only entry, and blank
  lines.
- **Stale entries.** A component that is gone or renamed leaves its entry.
  `Tags` lists it and `SetTags` can only remove it.

`tags_test.go` holds that digests, approvals, the plan and `PlanDigest`, the
findings, the status and the selections are the same with and without tags.

### Writing manifests

`Save` goes through pure writers in `internal/manifest`:
`SaveInstall(orig, draft)` and `SetSourceRefs(orig, refs)`. Each parses
the original bytes into a yaml.v3 node tree, rewrites only the nodes
that changed, and marshals it, so comments, key order, and the style of
untouched entries survive. An unchanged draft returns the original
bytes. A changed include list is written canonically: scalar `all`,
`{all: true, exclude: [...]}` with `exclude` sorted, or a flow sequence
in draft order. A mapping that gains a key (`overrides`, `runtimes`) is
re-sorted. An emptied `overrides` stays as a null key. Before an edit,
every YAML alias is expanded into a copy of its anchored node and the
anchors dropped, so an edit never leaks through a shared node or leaves
an alias without its anchor; a saved manifest that used anchors spells
each shared value out.

A list that comes from a preset is written back as `preset:<name>`. A
changed preset is edited entry by entry: a comment stays beside its name,
follows a rename, and goes when its name goes. A preset that only a YAML
merge key (`<<`) brings in gets an explicit entry, which wins over the
merged one.
`SaveInstall` refuses a draft in which a runtime's list differs from the
preset it refers to, because the reference would drop that difference.

`SaveInstall` reads its own output back. When that is not the draft, or a
`settings` or `instructions` key is gone (a runtime that a merge key
brings in can cause it), it refuses. The facade makes this check on every
edit, so such an edit is refused before it is staged.

Each file is written through a temp file and rename. A symlinked
manifest is written at its target, so the link survives, and an
existing file keeps its mode.

Manifests are config files the operator asked to change, as `dotcrate init`
writes them. `dotcrate` still writes no state or output into the config
directory.

### Locks

The session holds no lock between calls, so `dotcrate status` or `dotcrate check`
in another terminal runs while an interface is idle.

| Call | Repo lock |
| --- | --- |
| `Load`, every edit that recomposes (all but `SetRef`), `Refresh`, `Discard`, `UpstreamDiff`, `File`, `Search`, `Imports`, `PreviewImport` | shared, while it reads |
| `Save`, `Adopt`, `Add`, `Approve`, `PostponeUpdate`, `SetTags` | exclusive |
| `Import` | exclusive, with the machine lock inside core |
| `Vet`, `VetBefore` | shared, while it reads `upstream/`, the snapshots and the ledger |
| `Before` | shared, while it reads the components of the other sources and what is installed |
| `Browse`, `BrowseSource`, `PlanAdd` | none: they read only the remote, the sources already loaded, and `upstream/` |
| `Restore` | shared, with the machine lock inside core |
| `Run` | as the CLI verb: exclusive for `update` and `install` (which may fetch); shared otherwise, with the machine lock inside core for `install` and `uninstall` |
| `UpdateSource` | exclusive, as `update` |
| `RunInstall`, `ApplyUpdate` | exclusive, as `install` and `update` |
| `CheckUpdates`, `ResumeUpdate`, `StageRevision` | shared while it reads the config and while it compares; none while git and vendir fetch into the temp directory |
| `ReviewUpdate`, `MarkReviewed`, `History` | shared |
| `DiscardUpdate`, `Updates`, `Postponements`, `PlanDigest` | none |
| `Inventory` | none, so it creates no lock file |

## Failure behaviour

- **Edit names an unknown runtime, type, component, override key, or
  source**, or **toggles a type the runtime has no destination for**
  (the planner error of [planning.md](planning.md#failure-behaviour)):
  refused with an error naming them; nothing is staged.
  Clearing such a list (`SetList` with no names) is the exception.
- **Override to a name that is not a plain name**: refused, nothing is
  staged. Removing an override is never refused, so a saved config that
  holds such a name can be repaired.
- **Toggle off the last component an `all` list still selects, or
  `SetExclude` naming every installed component**: refused, pointing at
  `SetList`. An `exclude` covering everything
  fails the plan, and rewriting the list as `[]` would silently stop it
  picking up components added later.
- **`Search` meets a file it cannot search** (binary, too large, a link,
  unreadable): not an error. `Skipped` counts it, and a limit sets
  `Truncated`.
- **`tags.yml` cannot be read** (a FIFO, a device, over 256 KiB, its YAML,
  content after the first document, or a tag that is not allowed): not
  an error. `Tags` says why, no component has tags, and everything else works.
  `SetTags` refuses until the file is corrected, and never replaces it.
- **The entry changed on disk since it was shown**: `SetTags` returns
  `ErrTagsChanged`; nothing is written and the new tags are shown.
- **`SetTags` would change another entry** (an alias that loses its anchor):
  refused; nothing is written.
- **`Search` while another `dotcrate` writes**: `ErrLocked`, so a
  half-finished fetch is never searched.
- **Staged config does not compose**: not an error. `PlanError` says
  why, `Records` and `Status` are empty, and the plan gate reports it.
- **Lock held by another `dotcrate`**: the call fails with an error that
  `errors.Is(err, app.ErrLocked)` and that names the holder; an edit
  whose recomposition cannot take the lock is not staged.
- **`Save` after a manifest changed on disk**: refused with
  `ErrChangedOnDisk`; nothing is written. `Discard` re-reads.
- **`Run` while edits are staged**: refused with `ErrUnsaved` before any
  lock or write, so core never applies a plan that disagrees with the
  files on disk.
- **`Adopt` of anything but a DRIFTED own file**: refused with an error
  that `errors.Is(err, app.ErrNotAdoptable)` and says why (vendored:
  `upstream/` is machine-managed; shared, OK, missing, or stale);
  nothing is written. An unmanaged path is an ordinary error.
- **`Adopt` when the source or the plan changed since the last install**
  (a source edit not yet installed, a staged rename): DRIFTED says only
  that installed and render differ, so `Adopt` compares both with the
  hash core recorded at install and refuses with `ErrNotAdoptable`
  unless only the runtime copy moved. The source is kept.
- **`Adopt` while another config's install holds the machine lock**:
  `ErrLocked`; the source and the install state are unchanged, so a
  retry works.
- **`Adopt` of a source that resolves into `upstream/`** (`skills/` or
  `agents/` a symlink into it): refused with `ErrNotAdoptable`; nothing
  is written.
- **`Restore` of a generation that is not one of dest's backups, or of
  a destination install did not place (or seeded)**: refused with an
  error that `errors.Is(err, app.ErrNotRestorable)`; nothing is written.
  An unmanaged path is an ordinary error.
- **`Add` with staged edits**: refused with `ErrUnsaved`, as `Run`.
- **`Add` of a candidate already in `upstream/`**: refused with
  `ErrVendored`; nothing is written.
- **`BrowseSource` of a source with an unpinned entry, or entries pinned
  at different commits**: refused before cloning; `dotcrate update` first.
- **`Add` of an unknown path, a flagged candidate, or a source name
  `sources.yml` or `upstream/` already uses**: refused; nothing is
  written. A `sources.yml` changed on disk since `Load` is
  `ErrChangedOnDisk`.
- **`Add` whose fetch fails, or vendors nothing for a pick**: undone:
  `sources.yml` and `dotcrate.lock` get their previous bytes back, the
  new source directories are removed, and fetch runs again;
  `Report.Failed` with no changes.
- **`Add` after `dotcrate.lock` changed on disk since `Load`**:
  `ErrChangedOnDisk`; nothing is written.
- **`Add` succeeds but check cannot run**: the add stands; the report
  carries a line saying so.
- **`Approve` after the component changed since `Vet`**: refused with
  `ErrDigestChanged`; nothing is written.
- **`Approve` of an ID `Vet` did not issue in this session, or one
  already used**: refused with `ErrUnknownReview`; nothing is written.
  A refused view has no ID.
- **`CheckUpdates` of a source that cannot be fetched**: that source's
  result is `failed` with the reason; the others are checked. A cancel
  stops the check; the sources checked before keep their results.
- **`ReviewUpdate`, `MarkReviewed`, `DiscardUpdate` or `ApplyUpdate`
  with an ID the session does not hold**: `ErrUnknownUpdate` (a review
  ID: `ErrUnknownReview`). An update review's ID never approves through
  `Approve`.
- **`StageRevision` with an ID the source's history does not name**:
  `ErrUnknownRevision`. A commit that cannot be fetched is a `failed` result,
  and an update staged before stays.
- **`PostponeUpdate` when the history cannot be written**: refused; the
  staged update and its consent stay.
- **`ApplyUpdate` after the source or the staged files changed**:
  `ErrStaleUpdate`; nothing is written. Check again.
- **`ApplyUpdate` with blockers**: `ErrUpdateBlocked` naming each one;
  nothing is written.
- **`ApplyUpdate` whose vendir sync fails**: the old `dotcrate.lock`
  bytes go back and the session re-reads. `upstream/<source>/` may be
  half written; the next install's fetch restores it from the old pin.
  The update stays, marked stale when the files moved.
- **`ApplyUpdate` whose ledger write fails, or whose landed files differ
  from the reviewed ones**: the pin and files stay moved and the error
  says why; every approval not written stays outstanding, so install
  refuses those components until they are reviewed. The staged update is
  dropped, since nothing of it is left to apply.
- **`RunInstall` after the plan changed since its preview**:
  `ErrPlanChanged`, before any runtime mutation; preview again.
- **`RunContext` cancelled**: `vendir` is killed and `Run` returns an
  error wrapping `context.Canceled` with `Report.Failed` set; the
  snapshot bookkeeping of fetch runs as on any failed sync.
- **`Inventory` meets a path it cannot read, a link, or unreadable
  install records**: it reports that path, or `RecordsError`, and goes on.
  It returns an error only for a home that is not an absolute path to a
  directory, and when `ctx` ends.
- **A verb fails**: `Run` returns its error with `Report.Failed` set and
  whatever the verb reported before failing (changes, findings, lines).

The rows are in the [failure matrix](README.md#failure-behaviour).

The sentinel errors named above are listed in `app.Errors`. An
interface that turns errors into stable codes (the GUI's API) tests its
table against that list, and `TestErrorsListsEverySentinel` fails when a
new sentinel is not in it.

## Known limitations and deferred work

- `Inventory` is a snapshot without a lock. An install that runs at the
  same time records its files at the end, so a file it just placed can
  read `unmanaged`. Whoever acts on the result compares the digests again.
- `Inventory` looks only where the adapters place things, and in
  `~/.agents/skills`. Other paths a runtime reads are not listed, such as
  `~/.gemini/skills` and other rules in `~/.gemini/config/rules/`. A few
  that DotCrate cannot manage are named as `unsupported`
  ([planning.md](planning.md#known-locations)). Empty directories inside
  a component are not listed, and recorded components that are gone
  altogether are reported by `dotcrate status` only.
- `Imports` gives no `dotcrate add` command for a skill of `npx skills`
  below a directory whose name starts with a dot (`.claude/skills/x`),
  since `add` does not take one. It does not know a skill whose name has
  no Latin letter or digit, and it reads no list of a project. After
  `dotcrate add`, only the listing says that `npx skills` still manages the
  same skill, unless a link of it is in the way of install.
- No comparing a backup generation against the plan; `BackupDiff`
  compares it against the installed file only.
- Saving loses blank lines inside an edited manifest; yaml.v3's node
  tree does not keep them.
- `PlanDigest` renders every record once more on each recompute, beside
  `core.Status`.
- Staged updates live in the session only: a restarted `dotcrate-ui` checks
  again. Only the decision to postpone one is kept. The CLI and TUI keep their update-then-review flow.
- `UpstreamDiff` compares against the newest snapshot only. A source
  that no sync on this machine has changed has none, and every file
  reads as added. Only sources `sources.yml` still declares are
  snapshotted, so removing a source keeps no copy of its tree.
- `cmd/dotcrate` runs `init`, `update`, `install` and `uninstall` without the
  facade. Whether every verb should go through it, for one code path, is open.
- Deferred: each edit still composes the plan twice (once in
  `check.Config`'s plan gate, once for the records) and validates it
  three times (`check`, `recompute`, `core.Status`). On the author's config (39
  components, 331 records) an edit takes about 15 ms, so it is not worth
  the API change yet. The fix is a plan gate that takes precomposed
  records; do it when a toggle on a large config nears 100 ms. The
  content gates, the costly part, are already cached.

- `Search` matches one literal text. It has no word splitting, ranking
  or file name match. A search of a library near the 64 MiB limit takes
  more than half a second, or stops at the time limit for a query beyond
  ASCII, and an index would then be worth its upkeep.

## Further exploration

- `internal/app/app_test.go`: staging, save, conflict, refusal, run,
  diff, backup, and snapshot behaviour against a hermetic config.
- `internal/app/adopt_test.go`: adopt (plain and renamed), its
  refusals, that `Adoptable` foretells both, and `File`'s boundary.
- `internal/app/search_test.go`, `search_bench_test.go`: what a search
  reads, its limits, and fresh results after edits, adds and updates.
- `internal/app/restore_test.go`: restore, then adopt the restored file.
- `internal/app/updates.go`, `updates_test.go`: staged updates against a
  local repository with real git and vendir; `approval.go`: the cached
  approval state, `PlanDigest` and `RunInstall`.
- `internal/app/inventory.go`, `inventory_test.go`: the inventory, over a
  fixture per runtime that compares the whole home before and after.
- `internal/app/add_test.go`: browse and add against a local repository
  with real git and vendir.
- `internal/manifest/write_test.go`: the writer table (comments, order,
  canonical forms).
- `cmd/dotcrate/app_parity_test.go`: facade and CLI agree.
