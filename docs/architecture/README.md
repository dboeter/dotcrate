# DotCrate architecture

## Summary

DotCrate is an agent config manager. It holds the user's own components
and selectively vendored third-party ones, and one Go CLI, `dotcrate`,
installs them into the runtimes the user selects. Vendored content is pinned to exact SHAs and
committed, so every upstream change is reviewable as plain `git diff`.
Before anything is written, `dotcrate` builds one validated **plan** that
describes the complete desired filesystem state. Install, uninstall, and
status all derive from that same plan. Runtimes never know own from
vendored: adapters shape components per runtime at install time.

Component types are skills, agent definitions and hooks, and there are six
adapters: Claude Code, Codex, Antigravity, OpenCode, Pi and Freehand. Skills
install into all six; agent definitions into all but Pi and Freehand; hooks
into Claude Code, Codex, Antigravity and Freehand. DotCrate distributes configuration
and nothing more: it does not run runtimes, dispatch work, or benchmark
anything.

| Doc | Covers |
| --- | --- |
| [vendoring-and-checks.md](vendoring-and-checks.md) | `dotcrate update` and install's fetch (vendir), `dotcrate check` gates, trust boundary |
| [planning.md](planning.md) | manifests, component discovery and selection, plan records, adapters, renderers |
| [core.md](core.md) | validation, install / uninstall / status, install state, locks, recovery |
| [facade.md](facade.md) | `internal/app`: the API interfaces drive, staged manifest edits, diffs |
| [tui.md](tui.md) | `internal/tui`: `dotcrate tui`, the five tabs, overlays, how keys map to facade calls |
| [gui.md](gui.md) | `cmd/dotcrate-ui` and `internal/ui`: the JSON API server over one facade session, its job table, local security, stopping |

### Vocabulary

Terms (runtime, component, adapter, core, plan, and the rest) are
defined in [GLOSSARY.md](../../GLOSSARY.md).

<!-- Heading kept: accepted ADR 0001 links to #vocabulary. -->

### Repository layout

The repo holds the tool only. A config directory (`~/.config/dotcrate` by
default, written by `dotcrate init`) holds the components and manifests:

```text
<config>/
├── skills/            own skills, hand-edited
├── agents/            own agent definitions, hand-edited
├── hooks/             own hook components (HOOK.md plus scripts), hand-edited
├── upstream/<source>/ vendored components, machine-managed (never hand-edited)
├── sources.yml        vendir config: upstreams, refs, includePaths
├── install.yml        per-runtime include lists, collision overrides
├── dotcrate.lock      vendir lock: SHA per source, machine-written
└── dotcrate.vetted    approval ledger: digests dotcrate review approved, append-only

dotcrate/  (this repository)
├── cmd/dotcrate/           CLI: command table, locks, output; bare dotcrate on a terminal opens the TUI
├── cmd/dotcrate-ui/        GUI binary: finds the config, binds 127.0.0.1, serves internal/ui; dotcrate does not link it
├── web/               the GUI's frontend source (Svelte, TypeScript); Vite builds it into internal/ui/dist
├── release/           build.sh packages the release archives, notices/ writes THIRD_PARTY_NOTICES (docs/releasing.md)
└── internal/
    ├── manifest/      install.yml and vendir file parsing
    ├── components/    discover own + vendored components, apply overrides, select
    ├── plan/          record type, serialization, planner registry, composition
    ├── adapters/      one file per runtime + the shared plan + renderers
    ├── core/          validate, apply install / uninstall, status, state
    ├── app/           facade for interfaces: staged edits, diffs, adopt, restore, add, vet, verbs
    ├── tui/           terminal interface (Bubble Tea) over the facade
    ├── ui/            the GUI's JSON API server over the facade: API types, job table, local security; dist/ is the built page
    ├── check/         read-only gates
    ├── vet/           approval ledger, component digest, install gate
    ├── history/       what each source change did and why; machine-local, read by no gate
    ├── fetch/         thin vendir wrapper, upstream snapshots, remote preview
    ├── flock/         cross-platform file locks
    ├── configdir/     which config directory a binary runs against
    ├── version/       what --version prints, read from Go's build information
    └── textfmt/       text helpers and escaping the CLI, the TUI and the GUI's API share
```

### Pipeline

```mermaid
flowchart LR
  get["add / update<br/>vendir → upstream/"] --> review["human review<br/>dotcrate review approves digests"]
  review --> commit["commit<br/>if in git, only on change"]
  commit --> install["install<br/>fetch if out of sync → check selected → gate<br/>→ plan → validate → apply → verify"]
```

Every verb runs against one config directory: `$DOTCRATE_CONFIG`, else the
current directory when it holds `install.yml` or `sources.yml`, else
the default directory; a verb fails when none of those is a config. The default
is `%AppData%\dotcrate` on Windows. On Linux and on a Mac it is
`$XDG_CONFIG_HOME/dotcrate` if that variable is set, else `~/.config/dotcrate`
([ADR 0025](../adr/0025-the-default-config-directory-on-a-mac-is-the-one-of-linux.md)).
`internal/configdir` holds that resolution, so that `dotcrate` and `dotcrate-ui`
find the same directory (another binary cannot import `cmd/dotcrate`'s
`package main`). `cmd/dotcrate` calls it once and passes the result
in as `plan.Config.RepoRoot`.

`dotcrate init [dir]` sits before the pipeline. It targets `dir`, else
`$DOTCRATE_CONFIG`, else the default directory, never the current
directory implicitly, and creates it. It writes the smallest config
`dotcrate install` accepts: empty `skills/`, `agents/` and `hooks/`, a `sources.yml` with only a
commented example source, and an `install.yml` that targets each runtime
whose marker exists under `HOME` (the rest stay as comments). It refuses
if `skills/`, `agents/`, `hooks/`, `upstream/`, a manifest, or the lock already exists. The
config is plain files: git is optional, and `dotcrate` never writes into the
config directory itself. Like update writing `upstream/`, init writes
only config files and never a runtime destination, so it stays outside
the plan model.

`dotcrate add <git-url>` also sits before the pipeline: it shallow-clones the
repository into a temp directory, lists the skills, agent definitions
and hook components
it finds at any depth, and vendors the ones picked by writing their
`sources.yml` entries, pinning the browsed commit in `dotcrate.lock`, and
running fetch ([vendoring](vendoring-and-checks.md#adding-a-source)).

`dotcrate import [<type>/<name>]` sits before the pipeline too: it lists
what stands in the runtimes' directories and in `~/.agents/skills`,
previews the import of one component, and with the preview's ID copies it
into the config as an own component ([facade.md](facade.md#import), ADRs
0021 and 0026). For a skill that `npx skills` installed, the listing also
prints the `dotcrate add` command that borrows it from its repository.

`dotcrate review [<type>/<name>]` is the review step. It shows each selected
vendored component that `dotcrate.vetted` does not approve: its diff
since the newest upstream snapshot whose content the ledger approves,
and check's content findings. On a terminal the operator approves it,
and dotcrate appends its digest to the ledger
([vendoring](vendoring-and-checks.md#approval-ledger), ADR 0012).
Install and the facade's run refuse, before any runtime mutation,
while a selected vendored component has no approval.

`dotcrate install` is the one apply verb (ADR 0014). It refuses when
`sources.yml` declares a source and `dotcrate.lock` is absent, since it
never resolves a ref. It fetches (`vendir --locked`) only when a
declared source has no directory under `upstream/`, or when this
machine synced the source before and its entry or files changed at the
same pin, and then only those sources (`fetch.ForInstall`). A fresh clone of a committed config, or
a pulled bump, therefore installs without network. It then runs the manifest
gates and the content gates over the components `install.yml` selects
(`check.ForInstall`), so a broken component nothing selects blocks no
install; then the approval gate, and compose, validate, apply, verify.
`dotcrate install --dry-run` says what install would change and fetches
nothing (ADR 0024). `core.Forecast` names each file that install would
create, replace, remove, leave behind or take over as it is, and what stops
it. `core.MergeChanges`, built on `core.MergePreview`, names the same for
each owned key of a `merge` destination. `cmd/dotcrate/changes.go` sorts both
by component and runtime, and `cmd/dotcrate/rows.go` makes one line of all files
of a component at a runtime, as it does for `status`: the mark says what happens
to the component, and the reason names a file that is an exception. A runtime
has one key for all hooks of an event, so that key is no part of one hook. When
it changes because a hook component does, only `--verbose` names it. It goes
because of a hook only when the installed `HOOK.md` registered that event. When
somebody changed it or took it out, or when it is in the config's own settings
file, it has a line of its own. A settings change shows the old and the new
value, or with `--verbose` when one is long. It shows neither when the name of
the key, or of one inside the values, suggests a secret. `--verbose` prints the
whole plan first. `install` and `uninstall` say what they did in the same words,
from the same forecast, made just before they write. When one fails, a second
forecast shows what is left, so the difference is what it did.

A verb returns one screen (`cmd/dotcrate/screen.go`): the plan when
`--verbose` asks for it, the answer in one line, what it is about, and what
to type next. `dotcrate` prints it on stdout, and an error without a screen
on stderr. Only `review` prints as it goes, since it waits for answers. Text
from outside is escaped when it becomes part of a screen, and color goes
when stdout is no terminal or `NO_COLOR` is set. Every verb lists the errors of
the checks through `finder` (`cmd/dotcrate/check.go`), which names the component
and its file, and leaves out the plan's error when that is about a clash of names
or an override, which the checks report too.

When a verb names no next step of its own, `cmd/dotcrate/next.go` loads the
config through the facade and names the command of the most urgent `Needs` item.
It names none when that item is the verb just run, or is check after `check`,
`install`, `add` or `status`, which name the errors. For drift that only the user
can repair, it names `status`, unless `status` or `install` just said it. When
the facade cannot load the config or the record of the last install, it names
`status`, which fails with the reason. `check` is about the config alone and goes
on without that record. The [guide](../guide.md#what-you-see) says what a script
can rely on.

When install would fetch a source first (`fetch.Stale`), nobody knows before
that what the source brings. So the commands name the source, and for the rest go
by the config without it. `plan.Config.Before` makes that config: it has no
component of the source, and none of the names in `install.yml` that no other
component has, since one of the source can have them. The plan and the errors
that are left are those that the fetch does not change. The facade shows the
same config with `Session.Before`. Each list keeps what it can still select of
the source (`manifest.IncludeList.Awaited`). A component at a runtime that is
among that looks as if the config dropped it, so the commands leave it out
(`coming`, `cmd/dotcrate/waiting.go`). So do they with a settings key for hooks
when a hook can still come. What `install.yml` does not select of the source goes
in any case and has a line, and so has what somebody edited there.

`dotcrate install` is the next step, unless it would fetch and then refuse: for a
component that is here and waits for a review, for an error, or for something in
its way at a runtime. A source without a pin, or with one for only a part of what
a fetch brings, gets the same treatment, and
`dotcrate update` is its next step. `dotcrate check` goes by the config as it is
on the disk, and so do the interfaces. The dry run does that for the plan that
`-v` prints and for its exit code, since scripts read those (ADR 0024).

Commits record state changes of the source of truth: a ref bump that
changed `upstream/`, or an edit to own components or manifests. Install
never commits and writes inside the config directory only through its
fetch; the skill
index, the repo lock, and upstream snapshots live under `~/.dotcrate/`
(ADR 0005). The only writes into the config are config files: `init`
scaffolding, `update` and install's fetch rewriting `upstream/` and the lock, `add`
appending a source to `sources.yml` and its pin to the lock, `review` appending an approval to
`dotcrate.vetted`, `import --apply` adding one own component, a
facade `Save` of manifest edits the operator staged, and a facade
`Adopt` copying a drifted own file back into `skills/` or `agents/`.
A facade `Restore` writes a backup generation back to its runtime
destination through core, never into the config.

CI (`.github/workflows/ci.yml`, ubuntu, macos and windows) runs lint and
`go test` with a real vendir, so borrowing and updating run on each, then `dotcrate check`, `dotcrate install`, `dotcrate status --strict`
(which fails unless the install is clean), and `dotcrate uninstall` against a config that `dotcrate init`
writes, with one own skill. Nothing is vendored, so install fetches
nothing and needs neither vendir nor the network.

### Package map

Arrows point at what a package imports (non-test code). `vet/vettest`
and `fetch/fetchtest` are helpers that only tests import, so they are
left out.
`TestPackageMapMatchesImports` in `cmd/dotcrate` fails when an edge here
and the imports differ.

```mermaid
flowchart TD
  dotcrate[cmd/dotcrate] --> adapters
  dotcrate --> check
  dotcrate --> components
  dotcrate --> configdir
  dotcrate --> core
  dotcrate --> fetch
  dotcrate --> flock
  dotcrate --> history
  dotcrate --> manifest
  dotcrate --> plan
  dotcrate --> app
  dotcrate --> tui
  dotcrate --> textfmt
  dotcrate --> vet
  dotcrate --> version
  tui --> app
  tui --> textfmt
  rigui[cmd/dotcrate-ui] --> app
  rigui --> configdir
  rigui --> fetch
  rigui --> textfmt
  rigui --> ui
  rigui --> version
  ui --> app
  ui --> textfmt
  app --> adapters
  app --> check
  app --> components
  app --> core
  app --> fetch
  app --> flock
  app --> history
  app --> manifest
  app --> plan
  app --> textfmt
  app --> vet
  check --> vet
  check --> textfmt
  vet --> components
  vet --> manifest
  vet --> plan
  vet --> textfmt
  plan --> manifest
  plan --> components
  adapters --> core
  adapters --> plan
  adapters --> components
  adapters --> manifest
  adapters --> textfmt
  check --> core
  check --> plan
  check --> components
  components --> manifest
  components --> textfmt
  check --> manifest
  core --> components
  core --> plan
  core --> flock
  fetch --> manifest
  fetch --> textfmt
  history --> components
  history --> core
  history --> fetch
  history --> manifest
```

Adapters register planners with `plan` and renderers with `core` from
`init()`. Core never imports adapters: runtime paths only reach it
inside plan records.

### Invariants

1. Adapters plan and never mutate. Only core mutates, and only through
   validated records.
2. `upstream/` is never changed after fetch. Every transform happens at
   install.
3. The whole plan validates before the first mutation.
4. Removal is proven from recorded content hashes (per owned path for
   `merge`). Drifted files are backed up and reported, never silently
   destroyed.
5. Seeded files and foreign files are never touched after placement.
6. Reapplying an unchanged plan changes nothing.
7. Core holds no runtime-specific paths (a test greps for them).
8. One `dotcrate` at a time writes install state, and no reader sees a
   half-finished fetch (see [core.md](core.md#locks)).

### Extending

- A new component type (commands, rules) is a new renderer behind the
  existing `render` kind, not a new operation kind or plan format. The
  one exception is `merge`, for settings files the runtime also writes
  to ([ADR 0003](../adr/0003-merge-operation-kind.md),
  [core.md](core.md#merge)); a hook's registration is a `merge` record
  whose fragment a renderer builds
  ([ADR 0009](../adr/0009-a-merge-record-s-fragment-may-come-from-a-renderer.md)).
- A renderer becomes shared only when a second consumer needs it, never
  in anticipation.
- Compatibility is expressed through include lists and the concrete plan
  output. There is no capability-flag matrix.
- A new runtime is a new adapter file that registers with
  `registerRuntime`, giving its name, its detection marker under `HOME`,
  its destinations (which also decide the component types it supports),
  and its planner. `adapters.Runtimes()` lists it, and `dotcrate init`
  scaffolds from that list. A test fails if any planner other than the
  shared plan bypasses `registerRuntime`, and another if the runtime
  tables in `docs/guide.md` and [planning.md](planning.md#adapters)
  differ from the destinations. Core does not change.

### Testing

Each layer is tested at its own boundary. Adapter tests assert exact
plan records against a fixed repo and a fake `HOME`, with no filesystem
mutation. Core tests assert operation semantics through test-only
planners and renderers. Neither tests through the other's
implementation. Check gates are tested in both directions: a clean
fixture passes every gate, and each broken fixture fails the gate meant
to catch it. The end-to-end suite runs the full round trip in a
temporary repo and `HOME`.

The runtime smoke tests (`cmd/dotcrate/smoke_test.go`, build tag `smoke`)
are opt-in and never part of `go test ./...`. They install a config
into a temporary `HOME` and ask each runtime binary on `PATH`, without
credentials, what it loaded; a missing binary skips its runtime. They
build only on unix (Windows runtimes read `USERPROFILE`, not `HOME`). The guide lists what each runtime can show
([Runtime smoke tests](../guide.md#runtime-smoke-tests)).

## Failure behaviour

Which failures stop a command is a reviewed decision, recorded here.
Outcomes: **block** (non-zero exit), **warn** (reported, exit zero),
**leave** (the file stays in place and is reported or skipped, exit
zero), **proceed** (handled without operator action). Every row names
the fixture that pins it, and that fixture carries a
`// matrix: <outcome>` line directly above its `func`.
`TestFailureMatrixCellsHaveFixtures` fails when a row names a missing
test, when a fixture's marker and its row disagree, or when a marked
fixture has no row. To change a severity, change the fixture's
assertion, its marker, and this row together.

<!-- failure-matrix:start -->
| Command | Failure | Outcome | Fixture |
| --- | --- | --- | --- |
| check | frontmatter missing or unparseable | block | `TestBrokenFrontmatterFailsStructural` |
| check | broken relative link in an own component | block | `TestBrokenRelativeLinkFailsStructural` |
| check, install | broken relative link in a vendored component | warn, once per file | `TestABrokenLinkInAVendoredComponentWarns` |
| check | agent definition frontmatter lacks `name` or `description` | block | `TestAgentDefinitionFrontmatterFailsStructural` |
| check | a hook component lacks `HOOK.md`, or its frontmatter does not parse or lacks `description` | block | `TestHookFrontmatterFailsStructural` |
| check | binary file in a component | warn | `TestBinaryWarnsJunk` |
| check | a native executable (ELF, Mach-O, PE) in a hook component | block; dotcrate writes no executable bit, so a hook runs through an interpreter (ADR 0017) | `TestNativeExecutableInAHookFailsJunk` |
| check | `node_modules` in a component | block | `TestNodeModulesFailsJunk` |
| check | oversized blob | warn | `TestOversizedBlobWarnsJunk` |
| check | undeclared installed-name collision | block | `TestUndeclaredCollisionFailsDeclaredOverrideResolves` |
| check | no-op override | block | `TestNoOpOverrideFailsRealRenamePasses` |
| check, install, uninstall, status | an override renames to a name that is not a plain name (a path separator, YAML syntax, or a YAML boolean, null, number or date) | block, naming the override | `TestOverrideToUnsafeNameIsRefused` |
| check | upstream/, sources.yml, lock disagree | block | `TestLockIncoherenceFailsLock` |
| check | composed plan fails validation | block | `TestInvalidPlanFailsPlanGate` |
| check | `exclude` names an unknown or repeated entry, or excludes everything | block | `TestInvalidExcludeFailsPlanGate` |
| check | code file inside a component | warn | `TestCodeFileWarnsStatic` |
| check | prompt-injection pattern | warn | `TestInjectionPatternsWarn` |
| install, uninstall, status | planner nondeterministic | block | `TestComposeRejectsNondeterministicPlanner` |
| check, install, uninstall, status | `install.yml` selects a component type the runtime has no destination for | block, naming runtime and type | `TestUnsupportedTypeFailsNamingRuntimeAndType` |
| check, install, uninstall, status | a selected hook has no block for the runtime; `HOOK.md` has an unknown key or `name`; a block names an unknown event or handler type, a handler other than `command`, a `command` starting with `{dir}`, or a `{dir}` path to a file not placed or to a library `requires` does not list; a required library is not selected; an override renames a hook | block, before any mutation, naming the hook | `TestHooksRefusals` |
| check, install, uninstall, status | an `antigravity:` hook block puts a matcher group under a session event, a bare handler under a tool event, or names an event or handler type agy lacks | block, before any mutation, naming the hook | `TestAntigravityHooksRefusals` |
| check, install, uninstall, status | a `freehand:` hook block gives an entry a matcher or a `hooks` list, or names an event or handler type Freehand lacks | block, before any mutation, naming the hook | `TestFreehandHooksRefusals` |
| check, install, uninstall, status | an agent definition selected for antigravity has a frontmatter key with no agy equivalent (`skills` included), a scoped or unmapped tool grant, no `description`, or an agy built-in name | block, before any mutation, naming the key or grant | `TestAntigravityAgentRefusals` |
| check, install, uninstall, status | an agent definition selected for codex has a key Codex cannot express, a tool grant beyond `Read`, `Glob` and `Grep`, a scoped grant, an `effort` Codex lacks, no description or an empty body; one selected for opencode has an unmapped key or grant, a scoped grant, only one of `Edit` and `Write`, or no description | block, before any mutation, naming the key or grant | `TestCodexAndOpenCodeAgentRefusals` |
| check, install, uninstall, status | the antigravity instruction rule exceeds agy's 24,000-byte limit | block, before any mutation | `TestAntigravityRefusesARuleOverTheLimit` |
| check, install, uninstall, status | the codex instruction file, one or composed, exceeds Codex's documented 32 KiB limit | block, before any mutation | `TestCodexInstructionsInstallAsAgentsMDWithinTheLimit` |
| install, uninstall, status | record fails validation | block, before any mutation | `TestValidationFailsClosedBeforeMutation` |
| check, install, uninstall, status | a `settings:` fragment owns a key its runtime writes per machine (Codex `projects`, `hooks`, `notice`; Pi `lastChangelogVersion`; agy `trustedWorkspaces`, `gcp`; Freehand `projects`, `web_projects`, `project_scripts`) | block, before any mutation, naming the key | `TestSettingsRefuseMachineKeys` |
| check, install, uninstall, status | two `merge` records of one destination name different formats | block, before any mutation | `TestValidateRefusesMixedMergeFormatsAtOneDestination` |
| check, install, uninstall, status | an `instructions:` list names a missing file, a file twice, or a vendored file | block, before any mutation, naming the file | `TestInstructionsListRefusals` |
| `install --dry-run` | a planned settings file cannot be merged (malformed, a symlink or below one, an uneditable TOML shape) | block, naming the reason and what else would change, as install would refuse | `TestDryRunRefusesAnUnmergeableSettingsFile` |
| `status --strict` | status reports anything: a check error that blocks install, a vendored component waiting for review, or a file that differs from the plan | block, after the report; plain `dotcrate status` exits zero | `TestStatusStrictFailsOnDrift` |
| check, install, `install --dry-run`, restore | a destination is secret-shaped: under a secret store in `$HOME` (`.ssh`, `.cache`, ...), in or at a path named for credentials, auth, caches, sessions or history, or a credential, session-database or history file name | block, before any mutation, naming the path and the way out (an override, or excluding the component); uninstall and status still take the plan (`TestUninstallAndStatusTakeASecretShapedPlan`) | `TestValidateRefusesSecretShapedDestinations` |
| install, uninstall, status | `state.json` unreadable, or it names a file outside the home that it was written for | block, before any mutation | `TestCorruptStateFailsClosed` |
| install, uninstall, status | the home directory was copied or renamed with its `state.json` | proceed: the records count for the files in this home, and the original's stay as they are | `TestACopiedHomeLeavesTheOriginalAlone` |
| install, uninstall | machine lock held by another dotcrate | block, before any mutation | `TestApplyFailsWhileAnotherProcessHoldsTheMachineLock` |
| install, status, `install --dry-run` | a file that install must compare, back up or remove cannot be read (no read access, a link to itself), or a named pipe or other special file is in a destination's place | block, before any mutation and without waiting, naming it; status reads `INVALID` | `TestInstallRefusesADestinationItCannotRead` |
| import preview, `install --dry-run` | a file or a settings key that DotCrate did not place equals the planned one | proceed: install writes nothing and starts to manage it, so an uninstall then removes it; both name it | `TestAdoptedRegistrationIsNamed` |
| import preview | a link that leads to nothing stands where install writes a file | proceed: install replaces it without a backup, and the preview names the link and where it led | `TestImportPreviewNamesALinkToNothing` |
| install, status | a file stands where a destination needs a directory, or a directory where it needs a file | block, before any mutation, naming it; status reads `INVALID` | `TestInstallRefusesADestinationThatCannotStandThere` |
| install (prune), uninstall | a directory stands in place of a file an install placed, or a file in place of a directory above it, or a special file | leave: it is not dotcrate's | `TestRemovalLeavesWhatReplacedAFile` |
| import preview | install would delete, replace or refuse something, for the component or beside it | proceed: named by the forecast, which the install then follows exactly | `TestImportPreviewAgreesWithInstall` |
| install, uninstall, restore | a directory between `$HOME` and a destination (planned, or stated for prune and uninstall) is a symlink | block, before any mutation, naming the link and its target | `TestInstallRefusesADestinationUnderASymlinkedDirectory` |
| install, facade run | a selected vendored component's digest is not in `dotcrate.vetted` | block, before any runtime mutation (after install's fetch, when it fetched), naming each component | `TestInstallRefusesUnapprovedVendoredComponent` |
| check, install, uninstall, status | `settings:` or `instructions:` names a file under `upstream/`, as written or through a symlink | block, before any mutation, naming the key; copy the file into the config to use it | `TestVendoredSettingsOrInstructionsFileIsRefused` |
| install, facade run, check, review | a vendored component resolves outside `upstream/`, or holds a symlink or other non-regular file | block, naming the component and the file; it cannot be approved | `TestVendoredWithSymlinkIsRefused` |
| check, review, install | a `dotcrate.vetted` line does not parse | block, naming the line | `TestLedgerMalformedLineFails` |
| check | a selected vendored component has no approval | warn | `TestUnapprovedVendoredWarnsCheck` |
| facade approve | the ID is not one `Vet` issued in this session | block, nothing written | `TestApproveTakesOnlyAnIDVetIssued` |
| review | the component's files changed between showing and approving | block, nothing written; run `dotcrate review` again | `TestApproveRefusesWhenTheComponentChangedSinceShown` |
| facade search | a component holds a link | proceed: never followed, counted as skipped; nothing outside the component is read | `TestSearchStaysInsideComponentRoots` |
| facade search | a file is binary or over the size limit | proceed: not searched, counted as skipped | `TestSearchSkipsBinaryAndLargeFiles` |
| facade check-updates | one source cannot be fetched or resolved | proceed: that source reads `failed` with the reason; the other sources are checked; nothing in the config changes | `TestCheckReportsUnchangedAndFailedSeparately` |
| facade apply-update | a selected component the update adds or changes has neither an approval nor consent, cannot be approved, or fails a content check | block, nothing written, naming each blocker | `TestApplyNeedsEveryReviewAndMovesOnlyThatSource` |
| facade apply-update | a literal include list or an exclude list names a component the update removes | block, nothing written; remove it from the list first | `TestRemovedComponentNamedByAListBlocks` |
| facade apply-update | the update would bring in an installed-name collision (with own, another source, or an override's name), checked again under the lock | block, nothing written; resolve with an override first; a collision the config already has does not block | `TestUpdateAddingACollidingNameBlocks` |
| facade apply-update | the source's entries, pins or files, or the staged files, changed since the check | block, nothing written; check again | `TestStaleInputsRefuseApply` |
| facade apply-update | the ledger write fails after the pin moved | block; the pin and files stay moved, and every approval not written stays outstanding | `TestFailedLedgerWriteLeavesApprovalsOutstanding` |
| facade apply-update | the fetched files differ from the reviewed ones | block; the pin and files stay moved, and each component that differs stays unapproved | `TestApplyNeverApprovesSubstitutedBytes` |
| install, facade run | the source history says a component was approved and `dotcrate.vetted` does not | block; only the ledger approves | `TestHistoryNeverApprovesADigest` |
| update, add, install (when it fetches), facade apply-update | the source history is missing or cannot be written | proceed; a missing one starts anew, and a record that cannot be written is reported | `TestUpdateGoesOnWithoutAHistory` |
| every verb | the source history is a FIFO, a directory, or over 4 MiB or 10,000 lines | proceed: it reads as unreadable; `dotcrate history` says why | `TestBadHistoryFileIsRefusedAtOnce` |
| update, add, install (when it fetches) | vendir fails or is cancelled | block; the clone it left in the config directory is removed, since it holds the source's URL | `TestFailedSyncLeavesNoVendirClone` |
| facade postpone-update | the source history cannot be written | block; the staged update and its consent stay | `TestPostponeThatCannotBeRecordedKeepsTheUpdate` |
| facade stage-revision | the remote no longer has the recorded commit, or the record holds no full commit id | proceed: the source reads `failed` with the reason; a staged update and its consent stay; nothing in the config changes | `TestUnavailableRevisionFailsTheCheckAlone` |
| facade install with a plan digest | the plan differs from the one previewed | block, before any runtime mutation (after install's fetch, when it fetched); preview again | `TestRunInstallRefusesAChangedPlan` |
| install | a record fails mid-apply | block; earlier records stay applied and stated | `TestFailedRendererLeavesDestinationAndRecordsPriorState` |
| install | it stops after it changed something | block; the CLI names what changed, why it stopped, and a step that is left to the user, such as `/hooks` in Codex | `TestInstallThatStopsHalfwaySaysWhatItDid` |
| install | installed state disagrees with plan after apply | block; placed files stay | `TestInstallFailsWhenInstalledStateDisagreesWithPlan` |
| install | a file dotcrate never placed, one edited since, or a link stands where a `render` record goes | proceed: replaced and reported; a file is backed up first, and what a link leads to stays | `TestInstallReportsWhatItOverwrites` |
| install | seeded destination already exists | leave | `TestSeedIsUserOwned` |
| install, uninstall | a `merge` destination is a symlink or malformed; owned paths overlap; a fragment does not parse, is a JSON value other than an object, or holds an empty object or table; for install also a non-object, other than an unedited value dotcrate wrote, where an owned path needs an object | block, before any mutation | `TestMergeRefusesBeforeAnyWrite` |
| install, uninstall, status | a `toml` merge destination does not parse, or defines a parent of an owned path as an inline table or an array of tables | block, before any mutation; status reads `INVALID` with the reason | `TestTOMLMergeRefusesWhatItCannotEditInPlace` |
| install | the runtime writes a `merge` destination between the read and the rename | block; nothing written (a backup already due stays); rerun install | `TestMergeConflictWhenFileChangesDuringInstall` |
| install (prune), uninstall | an owned path the fragment dropped was edited | leave, reported | `TestMergePruneDeletesOnlyUnedited` |
| uninstall | an owned path was edited | leave, reported; the file is never deleted | `TestMergeUninstallKeepsFileAndDriftedValues` |
| install (prune), uninstall | a delete leaves empty a parent object dotcrate created to hold an owned path | proceed: the parent goes too, up the tree; one the file held before, or one holding another key, stays (ADR 0015) | `TestMergeRemovesOnlyTheEmptyParentsItCreated` |
| install (prune), uninstall | a `merge` destination the plan dropped can no longer be merged (re-linked, malformed) | leave, reported; its owned keys are no longer managed | `TestMergeUnplannedInvalidDestinationIsLeftNotBlocking` |
| install (prune) | a `toml` destination the plan dropped can no longer be edited in place (an owned table became an inline table) | leave, reported `INVALID ... left in place`; later installs go on | `TestTOMLUnplannedDestinationItCannotEditIsLeft` |
| status | a `merge` destination fails the destination checks | warn, `INVALID` with the reason; other verdicts still reported | `TestMergeStatusReportsInvalidAndGoesOn` |
| status | a planned destination, or a stated one the plan dropped, lies under a symlinked directory | warn, `INVALID` with the reason; other verdicts still reported | `TestStatusReportsADestinationUnderASymlinkedDirectoryInvalid` |
| uninstall | an event a hook registration owns was edited by hand | leave, reported `DRIFTED ... left in place` and dropped from the state; the hook's scripts are removed, so its entries then call missing scripts (ADR 0015) | `TestHookLifecycle` |
| install (prune), uninstall | a symlink dotcrate did not place now sits at a stated destination | leave, reported `DRIFTED ... left in place`; the entry is dropped | `TestRemovalLeavesALinkAtAStatedDestination` |
| install (prune) | a file an earlier install placed was edited, and a planned file takes its place under another name in a directory the runtime loads whole (the Antigravity rule) | proceed: backed up, removed and reported | `TestInstallRetiresAnEditedFileThatAPlannedOneSupersedes` |
| uninstall | owned destination drifted | leave, backed up and reported | `TestUninstallDriftedIsBackedUpNotDestroyed` |
| status | any non-`OK` verdict | warn | `TestStatusVerdicts` |
| every locking command | lock held by a process that was killed | proceed | `TestLockLeftByDeadProcessIsTakenOver` |
| init, update, install | repo lock held by another dotcrate | block, before vendir runs or any write | `TestRepoLockHeldBlocksEveryWriter` |
| install | `sources.yml` declares a source and `dotcrate.lock` is absent | block, before vendir runs, naming `dotcrate update` | `TestForInstallRefusesWithoutLock` |
| CLI install, `install --dry-run` | `dotcrate.lock` has no pin for a declared source | block, before vendir runs, naming the source and `dotcrate update` | `TestInstallRefusesASourceWithoutAPin` |
| CLI install, `install --dry-run` | a source to fetch has a content path that `dotcrate.lock` has no pin for | block, before vendir runs, naming the path and `dotcrate update`; a source that is here installs | `TestAFetchNeedsAPinForEachEntry` |
| review | the input ends before each component has an answer | block; what was approved stays, and the end counts what is left | `TestReviewThatEndsEarly` |
| install | a check error in a component `install.yml` selects for no runtime | proceed; only `dotcrate check` reports it | `TestForInstallSkipsUnselectedComponents` |
| check, `install --dry-run`, uninstall, status | update or install running in the repo | block, before reading `upstream/` | `TestRepoWriterBlocksEveryReader` |
| init | `skills/`, `agents/`, `hooks/`, `upstream/`, a manifest, or the lock exists | block, before any write | `TestInitRefusesToOverwrite` |
| update, install (when it fetches) | vendir fails | block; recover per [core.md](core.md#recovery) | `TestVendirFailureFailsSync` |
| update with a source | the source is not declared, `dotcrate.lock` is absent (vendir would write a lock pinning that source alone), or `--ref` starts with `-` or holds a line break | block, before vendir runs or any write | `TestUpdateSourceRefusesBeforeVendir` |
| update with `--ref` | vendir fails or is cancelled after the ref was written | block; `sources.yml` gets its old bytes back | `TestUpdateSourceRestoresTheRefWhenVendirFails` |
| update, install (when it fetches) | upstream snapshot cannot be written | block, before vendir runs | `TestSnapshotFailureBlocksBeforeVendir` |
| facade toggle | the runtime has no destination for the component type | block, naming runtime and type | `TestToggleUnsupportedTypeIsRefused` |
| facade toggle | excluding the last component an `all` list selects | block, pointing at `SetList` | `TestToggleLastOffUnderAllIsRefused` |
| facade override | the installed name is not a plain name | block, nothing staged; removing the override stays allowed | `TestSetOverrideRefusesUnsafeNameAndRepairsOne` |
| facade save | a manifest changed on disk since the session read it | block | `TestSaveRefusesWhenManifestChangedOnDisk` |
| facade run | manifest edits are staged but unsaved | block, before any write | `TestRunRefusesWhileEditsAreUnsaved` |
| facade adopt | the destination is not a DRIFTED file of an own component (upstream, shared, OK, missing, stale) | block, nothing written | `TestAdoptRefusals` |
| facade adopt | the source changed since the last install (a source edit not yet installed) | block, the source is kept | `TestAdoptRefusesWhenSourceChangedSinceInstall` |
| facade adopt | a staged rename points at a destination install never wrote | block, the source is kept | `TestAdoptRefusesStagedRename` |
| facade adopt | another config's install holds the machine lock | block, nothing written | `TestAdoptUnderHeldMachineLockChangesNothing` |
| facade adopt | the source resolves into `upstream/` (a symlinked `skills/`) | block, nothing written | `TestAdoptRefusesSourceResolvingIntoUpstream` |
| add | an unknown pick, a name `sources.yml` or `upstream/` already uses, or staged edits | block, nothing written | `TestAddRefusals` |
| add | the fetch of the new source fails (no such commit, network) | block; undone: `sources.yml` and `dotcrate.lock` get their previous bytes back, new source directories removed, fetch run again | `TestAddRestoresBothManifestsWhenTheFetchFails` |
| add | a candidate already in `upstream/` (marked vendored) | block, nothing written | `TestAddRefusesAVendoredCandidate` |
| add, browsing a source again | one of its entries is unpinned, or its entries are pinned at different commits | block, before cloning; run `dotcrate update` | `TestBrowseSourceRefusesDisagreeingOrMissingPins` |
| add | the fetch vendors nothing for a pick (a path the commit lacks) | block; both manifests restored and `upstream/` fetched back | `TestAddRollsBackWhenDiscoveryMissesAPick` |
| add | `dotcrate.lock` changed on disk since the session loaded (a `dotcrate update` elsewhere) | block, nothing written | `TestAddRefusesWhenTheLockChangedSinceLoad` |
| restore | the generation is not one of the destination's backups (a path, an unknown name) | block, nothing written | `TestRestoreRefusesAGenerationNotAmongTheBackups` |
| restore | install did not place the destination, or it lies inside the repo or outside `$HOME` | block, nothing written | `TestRestoreRefusesADestinationInstallDidNotPlace` |
| restore | install placed the destination as a seed | block, nothing written | `TestRestoreRefusesASeededDestination` |
| facade inventory | a link at a component, inside one, at a known location or at a directory above it | proceed: reported `linked` with its target, never followed | `TestInventoryNeverFollowsLinks` |
| facade inventory | a known directory is swapped for a link during the scan | proceed: reported `unreadable` or `linked`, never followed | `TestInventoryDoesNotFollowADirectorySwappedForALink` |
| facade inventory | a file or directory cannot be read | proceed: reported `unreadable` with the error; the rest is listed | `TestInventoryReportsUnreadablePaths` |
| facade inventory | the install records cannot be read | proceed: `RecordsError` says why, and every ownership reads `uncertain` | `TestInventoryWithUnreadableInstallRecords` |
| facade imports | one name has different contents, also when only a nested file differs | proceed: each content is a variant with its origin, and the differing files are named | `TestImportsGroupByTheWholeTree` |
| facade imports | a translated agent definition has a key that the translation cannot write | proceed: reported with the names of the keys install would drop | `TestImportsCompareTranslatedDefinitions` |
| facade imports | the list of `npx skills` does not parse, is too large or is no regular file, or an entry in it makes no sense | proceed: the components are listed without their source, and `NpxError` says why the whole list could not be read | `TestImportsWithABrokenNpxList` |
| import | the list of `npx skills` holds an address, a ref or a path that a shell would not read as one plain word, or an address with a password | proceed: the listing prints no command for that skill, and not the address | `TestImportPrintsNoCommandWithUnsafeText` |
| import, facade import | copies with different content and no `--from`; a link; a translated form; an entry that was not read; a copy DotCrate placed, whole or in part; a name the config uses for other content | block, nothing written, with the reason and the choices | `TestImportRefusals` |
| import --apply, facade import | a file, an owner, a link, a runtime's path or the selection differs from the preview | block, nothing written; preview again | `TestImportRefusesAStalePreview` |
| import --apply, facade import | the component or its owner changes while its files are copied | block, the copy is removed | `TestImportRefusesAChangeDuringTheCopy` |
| import --apply, facade import | the copy is stopped, or the same import runs twice | proceed: nothing is half imported, the same command finishes it, and a repeat copies nothing | `TestImportRetriesAfterAnInterruption` |
| import --apply | the process is killed during the copy | proceed: nothing appears at the destination; the next import removes the leftovers | `TestApplyImportAfterAKilledOne` |
| import --apply | the destination exists, lies in `upstream/` or below a link, or a file is secret-shaped, unreadable or not the one previewed | block, the config stays as it was | `TestApplyImportRefusesAndLeavesNothing` |
| every verb that reads `install.yml` | a preset reference names no preset, a preset refers to another, or a preset stands under `agents` or `hooks` | block, before any fetch or write; the message names the runtime or the preset | `TestAnInvalidPresetReferenceStopsEveryVerbBeforeAWrite` |
| dotcrate-ui | no config is found | block, with `dotcrate`'s message; no port is bound | `TestNoConfigFoundStopsWithDotcratesMessage` |
| dotcrate-ui | the port cannot be bound | block, nothing is served | `TestPortThatCannotBeBoundStopsWithTheError` |
| dotcrate-ui API | a wrong, used or expired launch token; a missing cookie or key; a wrong `Host`, `Origin` or `Content-Type` | block: a bare `403`, nothing in the session changes | `TestSecurityRefusalIsABare403AndChangesNothing` |
| dotcrate-ui API | a short call or a job start while a job runs | block: `409 busy` naming the job, nothing changes; the job table routes still answer | `TestCallsWhileAJobRunsAreRefusedAsBusy` |
| dotcrate-ui API | a request from a tab that shows an older revision | block: `409 stale`, nothing changes | `TestRequestWithAnOldRevisionChangesNothing` |
| dotcrate-ui API | a panic in a handler, in a job start's checks, or in a job | block: `500 internal` (a job finishes with `internal`); the session is free for the next call | `TestPanicAnswersInternalAndFreesTheSession` |
| dotcrate-ui API | the browser closes during a job | proceed: the job runs to its end; a reloaded page finds it through `GET /jobs/current` and replays its events | `TestJobOutlivesItsReaderAndAReloadFindsIt` |
| dotcrate-ui API save | a manifest changed on disk since the session read it | block: `409 changed_on_disk`; `Refresh` re-reads | `TestSaveAfterTheConfigChangedOnDiskIsRefused` |
| dotcrate-ui API edit | auto-save fails (e.g. manifest changed on disk to unparseable YAML or repo lock held) | block: returns the save error (`409 changed_on_disk` / `409 locked`) and reverts the draft in memory without reading disk, leaving the session clean | `TestEndToEndFailedAutoSaveRevertsWithoutDiskRead` |
| dotcrate-ui API edit | edit would make a valid config fail to compose (`Outcome.PlanErr` non-empty, e.g. colliding override name) | block: `422 refused`, reverts the draft in memory, and leaves `install.yml` unchanged on disk | `TestEndToEndEditThatBreaksPlanIsRefusedAndReverted` |
| dotcrate-ui | Ctrl-C while a job runs that can stop early | proceed: the job is cancelled and finishes with `canceled`; `dotcrate-ui` keeps running | `TestCtrlCCancelsARunningJobAndKeepsTheServer` |
| dotcrate-ui | Ctrl-C while a job start runs its checks | proceed: `dotcrate-ui` keeps running; the job is cancelled as it starts if it can stop early | `TestCtrlCDuringAJobStartsChecks` |
| dotcrate-ui | Ctrl-C with no job and staged edits | warn first; a second Ctrl-C within 5 seconds stops and the staged edits are lost | `TestCtrlCWithStagedEditsWarnsFirst` |
| dotcrate-ui | Ctrl-C with no job and nothing staged, or `SIGTERM` | proceed: `dotcrate-ui` stops at once | `TestCtrlCOrTerminateStopsAnIdleServer` |
<!-- failure-matrix:end -->

## Known limitations and deferred work

- **Skills everywhere; other component types on some runtimes.** Agent
  definitions install into every runtime but Pi and Freehand; hooks into Claude
  Code, Codex, Antigravity and Freehand; `instructions:` into every runtime; `settings:` into every runtime (TOML for Codex). Commands and rules are not
  supported as component types. Each new component type is a new
  renderer behind the existing `render` kind, not a new operation kind.
  `merge` owns arrays whole
  ([core.md](core.md#known-limitations-and-deferred-work), ADR 0015), so on Claude
  Code, Codex and Freehand a hook registration owns each event's list whole; on
  Antigravity it owns one group per hook and event.
- **No skill router.** A prototype with generated catalogs was
  [measured](../research/skill-router-comparison.md) and dropped
  ([ADR 0002](../adr/0002-skill-router.md)). Its named presets are built
  ([planning.md](planning.md#presets)).
- **Deliberately deferred.** Machine-specific overrides wait for a
  configuration that needs one (ADR 0018). New content rules for check
  and `dotcrate review` (hidden Unicode, long encoded strings), a findings
  cache, and external scanners are deferred (ADR 0012). Bare
  `dotcrate update` moves every source's pin without asking; a confirmation
  when it moves more than one source waits until the per-source
  `dotcrate update <source>` has seen use.
- **No scheduled update job.** Upstream bumps are manual. A job that
  opens update PRs is worth building once more than a handful of
  upstreams change regularly.
- **Platforms.** The tests run on macOS with Apple silicon only; for an Intel
  Mac the release workflow just starts the programs. They carry no Apple
  signature, so macOS stops them after a download with a browser
  ([guide](../guide.md#install-a-release)).

## Evidence for the cutover

DotCrate replaced the Dotagents installer on the maintainer's machine. These
items had to be shown first. Each is pinned by tests; the smoke tests run with `-tags smoke` against the
runtimes on `PATH` ([guide](../guide.md#runtime-smoke-tests)).

| Evidence | Tests |
| --- | --- |
| Reapplying unchanged configuration changes nothing | `TestHermeticRoundTrip`, `TestTOMLMergeRoundTripKeepsEverythingElse` (mtime and backups unchanged), the property test `TestTOMLMergePropertyAcrossShapesAndUpdates` |
| Unrelated settings survive install, update and uninstall | `TestMergeUnrelatedKeySurvivesAndNeverShowsInStatus`, `TestSettingsRoundTripPerRuntime`, `TestCodexSettingsRoundTripKeepsMachineTables` |
| Removing managed configuration removes only what dotcrate owned | `TestMergePruneDeletesOnlyUnedited`, `TestMergeRemovesOnlyTheEmptyParentsItCreated`, `TestUninstallDriftedIsBackedUpNotDestroyed` |
| Drift and ownership conflicts give clear, actionable reports | `TestStatusVerdicts`, `TestDryRunShowsOwnedSettingsChanges`, `TestStatusStrictFailsOnDrift`, `TestSettingsRefuseMachineKeys`, `TestMergeConflictWhenFileChangesDuringInstall` |
| Unsupported hook or agent-definition capabilities fail before mutation | `TestHooksRefusals`, `TestAntigravityHooksRefusals`, `TestAntigravityAgentRefusals`, `TestCodexAndOpenCodeAgentRefusals`, `TestNativeExecutableInAHookFailsJunk` |
| Failed application preserves recoverable configuration | `TestFailedRendererLeavesDestinationAndRecordsPriorState`, `TestMergeRefusesBeforeAnyWrite`, `TestTOMLMergeRefusesWhatItCannotEditInPlace` (the decode check writes nothing on a bad edit) |
| Hook registration invokes the expected scripts with the expected behaviour | `TestHookLifecycle`; smoke `TestSmoke/ClaudeCodeHooks`, `TestSmoke/CodexHooks`, `TestSmoke/AntigravityHooks` (payloads and blocking, the last with an agy login) |
| Real runtimes load what dotcrate installs | smoke `TestSmoke` subtests per runtime |

## Further exploration

- `cmd/dotcrate/main.go`: the command table and lock wrappers.
- `cmd/dotcrate/hermetic_test.go`: the end-to-end round trip (install, drift,
  reinstall, uninstall, second install/uninstall).
- [ADR 0019](../adr/0019-dotcrate-and-dotagents.md): naming (DotCrate,
  `dotcrate`); [ADR 0001](../adr/0001-naming-family.md): plain verbs.

<details>
<summary>Rejected alternatives</summary>

- **Symlink install**: live edits would bypass the pipeline, and
  ownership by link text breaks as soon as a runtime needs rendered
  bytes. Copy plus hashed install state gives one install form and
  detects drift by byte comparison.
- **Compatibility declared inside components**: would mean editing
  vendored files. Include lists keep selection in one reviewable file.
- **Implicit default-all**: replaced by an explicit, greppable `all`.
- **A sparse-clone fetcher owned by `dotcrate`**: would reimplement the
  manifest, lock, and includePaths contract vendir already maintains.
- **Type-first layout** (`skills/own`, `skills/vendor`): several
  don't-touch zones instead of one machine-managed `upstream/`.
- **Submodules or live upstream references**: sparse config would live
  outside any manifest, and surprise upstream changes would reach
  runtimes unreviewed.
- **`vendor/` as the directory name**: inside a Go module it switches on
  `-mod=vendor`.

</details>
