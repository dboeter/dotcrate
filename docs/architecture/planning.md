# Planning

## Summary

Planning turns the repository into one ordered list of operation
records: the plan. Nothing is mutated while planning. `dotcrate install --dry-run` lists
what the plan would change, `dotcrate check` validates it, and install, uninstall, and status
each compose it afresh and hand it to [core](core.md).

```mermaid
flowchart LR
  inst[install.yml] --> comps["components.Discover + Resolve<br/>own + upstream, overrides applied"]
  repo["skills/, agents/, hooks/,<br/>upstream/*/{skills,agents,hooks}/"] --> comps
  comps --> shared["shared plan<br/>skill index"]
  comps --> adapters["adapters, via components.Select<br/>antigravity, claude, codex, freehand, opencode, pi"]
  shared --> compose["plan.Compose<br/>shared first, then sorted owners;<br/>each planner run twice"]
  adapters --> compose
  compose --> records["[]plan.Record"]
```

### Manifests

`install.yml` answers "what goes into which runtime, under what name":

```yaml
overrides:                     # origin/name → installed name, all runtimes and types
  cursor-pstack/tdd: pstack-tdd
runtimes:
  claude:
    skills:                    # all, minus post-override installed names
      all: true
      exclude: [pstack-tdd]
    agents: all                # explicit wildcard
    hooks: [guard, hook-lib]   # hook components, libraries included
    settings: settings/claude.json  # keys of ~/.claude/settings.json the config owns
    instructions: instructions/claude.md  # installed whole as ~/.claude/CLAUDE.md
  codex:
    skills: [tdd, pstack-tdd]  # post-override installed names
```

Each runtime has one include list per component type: `skills`,
`agents` for agent definitions, and `hooks` for hook components. A list is `all`, a sequence of names,
or `{all: true, exclude: [...]}`. An absent key or an empty sequence
selects nothing of that type. `components.Select` applies a list for
every adapter, in one place:

- `all` selects every component of the type in discovery order; a
  sequence selects in its own order, every component of the type whose
  installed name matches.
- `exclude` names must be known installed names of that type, each at
  most once, and must leave something selected. The mapping form needs
  `all: true` (`all: false`, a missing `all`, or another key fails to
  parse), so a sequence never carries an exclude.
- A bare `all` over an empty directory selects nothing without error;
  `dotcrate init` scaffolds `agents: all` that way. It writes `hooks: all`
  only as a comment: a hook runs code on every matching event, so
  selecting hooks is the user's choice.

`settings` is not an include list: it names a fragment, relative to the
config and inside it, in the settings file's format, holding the keys of
the runtime's settings file the config owns. Neither `settings` nor `instructions` may name a
file under `upstream/` (as written or through a symlink): the approval
ledger covers components only, so the plan refuses such a vendored file
([vendoring](vendoring-and-checks.md#approval-ledger)). The settings
column of the table below lists each runtime's file; setting it on a
runtime without one fails the plan. A fragment that owns a key the
runtime writes per machine (the adapter's list, in the table's notes)
fails the plan too, naming the key. The facade never edits it and keeps it
when it rewrites the runtime.

`instructions` is not an include list either: it names one file, or a
sequence of files, relative to the config and inside it, that become
the runtime's instruction file, owned whole. Each file must exist when
the plan is composed, and may be listed once. One file is the record's
source, as before. Several compose in the listed order: each file's
bytes, ended by a newline, with one blank line between files (an empty
file adds nothing), through
the runtime's `<runtime>-instructions` renderer, whose source is the
config (it reads the list from `install.yml`, as the hook renderers
read hook components). Antigravity's composed text then gets the same
rule treatment as one file. Every runtime has an instruction file
(table below). The facade keeps the
key, as written, as it keeps `settings`; adopt refuses an instruction
file, one or composed, since it comes from no component.

Discovery reads `skills/` and `upstream/<source>/skills/` (a skill is a
directory), then `agents/` and `upstream/<source>/agents/` (an agent
definition is a regular `<name>.md` file; its name is the stem), then
`hooks/` and `upstream/<source>/hooks/` (a hook component is a
directory). The
origin is `own` for the config's own directories or a source name for
`upstream/`. An override key is `origin/name` without a type, so it
renames every type sharing that key; a key that matches no discovered
component is an error. An override's installed name becomes a
destination path segment and the unquoted frontmatter `name` of the
renamed component. It must therefore be a plain name: letters, digits,
`.`, `_` and `-`, starting with a letter, digit or `_`, and not a word
YAML reads as a boolean, null, number or date (`true`, `no`, `123`).
A runtime missing from `runtimes` gets nothing.

### Presets

A **preset** is a skill include list with a name, so that several runtimes
share one selection
([ADR 0022](../adr/0022-a-preset-names-one-skill-selection-that-runtimes-share.md)
has the decision table):

```yaml
presets:
  everyday: {all: true, exclude: [draft-notes]}
runtimes:
  claude: {skills: preset:everyday}
  codex: {skills: preset:everyday}
```

`manifest.ParseInstall` replaces each reference with a copy of the
preset's list and keeps the name in `IncludeList.Preset`
(`internal/manifest/presets.go`). Selection, planning, the gates, the
approval gate, status and prune see an ordinary list, so a preset and the
same list written out give the same result
(`TestAPresetEqualsItsExplicitList`). The name is not in a plan record.
`dotcrate install --dry-run --verbose` reads it from the manifest and ends
each component's line with `selected by all`, `selected by list` or
`selected by preset:<name>`.

A preset that does not exist, refers to another preset, has no value, or
stands under `agents` or `hooks` fails the load of `install.yml`. `install`
loads the manifest before it fetches, so nothing is written then. An
unknown skill in a preset fails the plan, as in a list, and the message
names the preset.

### Records

A record is one desired filesystem operation. Its canonical
serialization is the pipe-delimited line that `dotcrate install --dry-run --verbose` prints and that
golden tests diff:

```text
kind|owner|source|destination|argument
render|claude|/repo/skills/tdd/SKILL.md|/home/u/.claude/skills/tdd/SKILL.md|managed
```

| Kind | Meaning | Argument |
| --- | --- | --- |
| `render` | a registered renderer produces bytes, and core owns the destination | `managed` (under `$HOME`, never inside the repo) |
| `seed` | copy only when absent, then user-owned forever | empty |
| `merge` | own the keys of a JSON or TOML file that the fragment holds, leaving the rest ([core.md](core.md#merge)) | `json` or `toml` |

The owner is `shared` or a runtime ID. A record also carries fields
outside the line: the renderer name, and an attribution (origin, shipped
name, installed name) that only `dotcrate install --dry-run --verbose` prints. Core
ignores the attribution.

### Adapters

An adapter is a pure function, `(cfg, home) → []Record`, registered
under its runtime ID with the component types it supports. Each runtime
has one file in `internal/adapters/`, and each file only names that
runtime's destination directory per supported type under `home`:

| Runtime | Skills | Agent definitions | Hooks | Instructions | Settings |
| --- | --- | --- | --- | --- | --- |
| `claude` | `~/.claude/skills/<installed>/` | `~/.claude/agents/<installed>.md` | `~/.claude/hooks/<name>/` | `~/.claude/CLAUDE.md` | `~/.claude/settings.json` |
| `codex` | `~/.codex/skills/<installed>/` | `~/.codex/agents/<installed>.toml` | `~/.codex/hooks/<name>/` | `~/.codex/AGENTS.md` | `~/.codex/config.toml` |
| `antigravity` | `~/.gemini/config/skills/<installed>/` | `~/.gemini/config/agents/<installed>/agent.md` | `~/.gemini/config/hooks/<name>/` | `~/.gemini/config/rules/dotcrate.md` | `~/.gemini/antigravity-cli/settings.json` |
| `freehand` | `~/.freehand/skills/<installed>/` | unsupported | `~/.freehand/hooks/<name>/` | `~/.freehand/AGENTS.md` | `~/.freehand/config.json` |
| `opencode` | `~/.config/opencode/skills/<installed>/` | `~/.config/opencode/agents/<installed>.md` | unsupported | `~/.config/opencode/AGENTS.md` | `~/.config/opencode/opencode.json` |
| `pi` | `~/.pi/agent/skills/<installed>/` | unsupported | unsupported | `~/.pi/agent/AGENTS.md` | `~/.pi/agent/settings.json` |

Codex's settings file is TOML, merged in place (ADR 0016); every other
settings file is strict JSON. Keys a runtime writes per machine cannot
be owned: Codex's `projects` (trust), `hooks` (hook approvals) and
`notice` tables; Pi's `lastChangelogVersion`; Antigravity's
`trustedWorkspaces` and `gcp`; Freehand's `projects` (trust),
`web_projects` and `project_scripts`. Antigravity's other file,
`~/.gemini/config/config.json`, is agy's own (mode 0600, permission
grants) and never merged into. OpenCode also reads `opencode.jsonc`,
after `opencode.json`, so a key set in both takes the `.jsonc` value;
dotcrate does not merge JSONC (ADR 0016).

An adapter with an instruction file emits one `render` record from the
runtime's `instructions` file, after the components: identity, except
for codex, whose `codex-agents-md` renderer refuses a file over Codex's
documented 32 KiB `project_doc_max_bytes` (Codex's source exempts the
global file, its docs do not; dotcrate takes the stricter reading), and
for antigravity, whose `antigravity-rule` renderer adds the
`trigger: always_on` agy reads from a rule's frontmatter (unless the
file sets its own trigger) and fails over
agy's 24,000-byte rule limit. An adapter with a settings file also
emits one `merge` record from its `settings` fragment to that file.
When a selected hook has a `claude:` (or `freehand:`) block,
a second `merge` record into the same file follows, last: the hook
registration (below). Every `render` record comes before both, because
core applies every `merge` record of one file at the first of them, so
an interrupted install leaves scripts nothing calls, never a
registration that calls a missing script.

### Known locations

`Runtime.Locations(home)` (`locations.go`) lists the paths in the table
above for one runtime, from the same destinations its planner uses. Each
has a kind, the shape of one entry (`*/SKILL.md`, `*.toml`), the merge
format of a settings file and its per-machine keys. The
[inventory](facade.md#inventory) reads exactly these paths, so a new
adapter is inventoried without further code. A location of translated
agent definitions also has `Translate`, the function behind its renderer,
so an [import](facade.md#import) can compare without a source file on
disk. `PlaceOf(home, path)` goes the other way: the runtime, component
type and installed name a destination belongs to, also when no plan has
it any more.

`CommonSkills(home)` is `~/.agents/skills`. Codex, OpenCode and Pi read it
beside their own directory, and other installers keep their copies there.
It is no runtime's location and no plan uses it. The inventory reads it for
an import.

An adapter may also set `unsupported`: paths its runtime reads and
DotCrate does not manage, each with the reason. No plan uses them. They
are `~/.claude/commands`, `~/.codex/AGENTS.override.md`,
`~/.config/opencode/opencode.jsonc` and `~/.gemini/AGENTS.md`.

### Hooks

A hook component places every regular file of its directory, as a skill
does, by identity. Its registration follows
[ADR 0011](../adr/0011-a-hook-registers-in-each-runtime-s-own-format.md):
the author writes one block per runtime in `HOOK.md`, exactly what that
runtime documents under its `hooks` key, and dotcrate translates nothing. The
`claude-hooks` renderer builds `{"hooks": {<event>: [...]}}` from the
`claude:` blocks of every selected hook: per event, each block's
entries in component name order whatever the include list order, with
`{dir}` replaced by the component's installed directory in forward
slashes. The record's source is the config directory and its owner the
runtime; it owns each used event's list whole
([ADR 0009](../adr/0009-a-merge-record-s-fragment-may-come-from-a-renderer.md)).
The record merges into `~/.claude/settings.json`. Codex works the same
way: the `codex-hooks` renderer builds the fragment from `codex:` blocks,
files go to `~/.codex/hooks/<name>/`, and the record merges into
`~/.codex/hooks.json` (Codex's events and handler types are in
`codex.go`, from openai/codex rust-v0.169.0). Antigravity's
`antigravity-hooks` renderer differs in shape, as agy 1.5.12 documents
it: each top-level key of `~/.gemini/config/hooks.json` names a hook, so
the fragment is `{<hook name>: {<event>: [...]}}`, one group per hook
component, and groups other tools wrote are never owned paths. Its tool
events (`PreToolUse`, `PostToolUse`) take matcher groups as Claude's do;
the others take handlers directly, and an entry of the wrong shape for
its event fails the plan. A handler without `type` is a command
handler. Uninstall removes the group, since core created it and the
delete leaves it empty (ADR 0015). Freehand's `freehand-hooks` renderer
builds Claude's outer shape, `{"hooks": {<event>: [...]}}`, and the
record merges into its settings file, `~/.freehand/config.json`; every
event takes handlers directly, without a matcher or a `type`
(`freehand.go`, from microsoft/FreeHand 0.1.5). Codex stores each hook's
approval in `config.toml`, keyed by the entry's position in its event's
list and a hash of that entry. dotcrate never writes those approvals: a
`settings:` fragment may own keys of `config.toml`, but not its
`hooks` table. So a
changed entry, or one shifted by a hook added before it in name order,
waits for the user to trust it with `/hooks` in Codex. An adapter can
register an install note for such a step: `dotcrate install` (and install
from the TUI) names the file and the step when that file
changed during the run.
The planner calls the same function, so each of these fails the plan
before any mutation, naming the hook:

- a `HOOK.md` key other than `description`, `requires`, or a runtime
  name dotcrate knows (`name` included: the directory is the name);
- a selected hook with blocks but none for this runtime (exclude it for
  the runtime, or add a block); a hook with no block is a library;
- an empty block, or an event with no entries (a guard nothing calls);
- an event or handler type the adapter's list for its runtime does not
  hold (Claude Code's list is in `claude.go`, from its hooks reference),
  or a handler other than `type: command`;
- a `command` that starts with `{dir}`, after any whitespace or quotes
  (core writes no executable bit, so a command names its interpreter;
  [ADR 0017](../adr/0017-hooks-run-through-an-interpreter-dotcrate-writes-no-executable-bit.md),
  and `dotcrate check` blocks a native executable in a hook component);
- a `{dir}/<path>` in a `command` or `args` element that is not a file
  the component places, or a `{dir}/../<library>/<path>` whose library
  `requires:` does not list or which places no such file; a path ends
  at whitespace or a quote, and each segment must be a plain name
  through real directories (no `.`, `..` or empty segment, no symlink),
  since dotcrate installs neither empty directories nor links; bare `{dir}`
  names the component's directory;
- a library in `requires:` not selected for the same runtime;
- an override that renames a hook (a sibling path names the library's
  directory, and nothing rewrites scripts). An override key renames
  every type sharing its `origin/name`, so renaming a skill that shares
  a hook's key is refused too. The collision gate reports such an
  override even for a hook no runtime selects, and advises dropping one
  of two same-named hooks from discovery rather than an override.

The registration is built from the selected `HOOK.md` blocks, never
written by hand under `settings:`. So dropping a hook removes its
registration, and the plan checks script and registration together.
When no selected hook has a block (only libraries, or nothing), no
registration record is planned. Matchers, payloads, exit codes and
handler fields other than `type` and `command` are the author's and are
written through.

The shared helper, `planTypes`, plans type by type (skills, agent
definitions, then hooks). It emits one `render` record per regular file of every
selected skill, and one `render` record per selected agent definition
(identity renderer, or `agent-name` when an override renamed it). For
antigravity the record goes to `<installed>/agent.md` through the
`antigravity-agent` renderer, which translates Claude Code frontmatter
with the table in `antigravity_agents.go` (from agy's own migration
guide); `docs/guide.md` lists what it maps, drops and refuses. A
renderer that can fail this way runs once at plan time too, so its
failure comes before mutation, and adopt refuses its records, since a
translation cannot be reversed. An include list selecting a type the runtime has no
destination for fails the plan, naming the runtime and the type. For
codex an agent definition installs as `<installed>.toml` through the
`codex-agent` renderer, and for opencode as `<installed>.md` through
`opencode-agent` (`agents_more.go`); `docs/guide.md` lists what each
maps, drops and refuses. Pi and Freehand have no agent definition files. The **shared plan** is not an adapter, but it follows
the same contract. It renders `~/.dotcrate/skill-index.txt`: one
line per skill, giving its installed name and `origin/name`.

An adapter can also register a **diagnosis** (`diagnose.go`): the
runtime's program name, and checks that predict from files alone whether
the runtime reads what dotcrate installs. Codex has one check, for
`AGENTS.override.md` (its rule and sources are beside
`codexReadsAgentsMD`). `Diagnose` runs the checks over the plan's records,
and names everything without a check as `untested`, so a new adapter needs
no diagnosis to be reported honestly. The results never enter core: they
are not verdicts, and install, status and uninstall do not read them.

To add a runtime, add an adapter file and its `init()` registration,
and a row in the table above and in the guide's
([Supported today](../guide.md#supported-today));
`TestRuntimeTablesMatchTheAdapters` compares both with the adapters'
destinations. Core does not change.

### Renderers

Renderers are registered Go functions, `(config, source, destination)
→ bytes`, with no side effects. The config is the one the plan was
composed from, so a renderer that reads `install.yml` (the skill index)
sees a staged draft exactly as the planners did.

| Renderer | Registered in | Does |
| --- | --- | --- |
| `identity` | core | the source bytes, unchanged |
| `skill-name` | adapters | rewrites the frontmatter `name:` of a renamed skill's `SKILL.md` to its installed name (the destination directory); every other byte passes through |
| `agent-name` | adapters | the same rewrite for a renamed agent definition, taking the installed name from the destination file stem |
| `skill-index` | adapters (shared plan) | the skill index |
| `claude-hooks` | adapters (claude) | the fragment of the Claude hook registration, for a `merge` record |
| `codex-hooks` | adapters (codex) | the same for Codex, merged into `~/.codex/hooks.json` |
| `codex-agents-md` | adapters (codex) | the instruction file, refused over 32 KiB |
| `codex-agent` | adapters (codex) | an agent definition translated to a Codex agent role file (TOML) |
| `freehand-hooks` | adapters (freehand) | the fragment of the Freehand hook registration, merged into `~/.freehand/config.json` |
| `opencode-agent` | adapters (opencode) | an agent definition translated to an OpenCode subagent |
| `<runtime>-instructions` | adapters (each runtime with an instruction file) | the runtime's instruction files composed in `install.yml` order |

## Failure behaviour

- **A bad preset or reference** ([Presets](#presets)): `install.yml` does not
  load, and every verb that reads it stops before it writes.
- **Planner error** (unknown name in an include list or `exclude`, a
  repeated `exclude` entry, an `exclude` leaving nothing selected,
  override key matching nothing, an override to a name that is not a
  plain name, non-empty include list producing zero
  records, a selected type the runtime does not support): the command
  blocks and names the planner.
- **Nondeterministic planner**: `plan.Compose` runs every planner twice
  and blocks if the two outputs differ.
- **Duplicate planner registration**: panics at startup. It is a
  programming error.

Invalid records are caught by [core validation](core.md#validation),
not by planning.

## Known limitations and deferred work

- Component types are skills, agent definitions and hooks, plus each
  runtime's settings fragment and instruction file. On Claude Code,
  Codex and Freehand a hook registration owns each event's list whole, so an entry
  added by hand to an event a hook uses is overwritten after a backup and
  reported; on Antigravity it owns only its own hook's
  groups. OpenCode and Pi take no hooks. Include lists (with `exclude`) are the only selection
  mechanism, and a preset is a named one. Presets hold skills only, and do
  not compose ([ADR 0022](../adr/0022-a-preset-names-one-skill-selection-that-runtimes-share.md)).
- A Claude Code plugin's `hooks/hooks.json` is not a hook component. It
  uses `${CLAUDE_PLUGIN_ROOT}` where `HOOK.md` has `{dir}`, and its
  scripts read that variable and load files from the whole plugin,
  which a block cannot set and the plan cannot see. To be decided when
  a source vendors a plugin's hooks.
- Pi and Freehand take no agent definitions. Codex, OpenCode and Antigravity take
  them through a translation from Claude Code's format, which refuses
  what it cannot express. A reference to a skill or
  another agent definition by name inside one is not rewritten when an
  override renames that target.
- Discovery skips anything in `agents/` that is not a regular `.md` file
  (subdirectories, other files, symlinks), as it skips non-directories
  in `skills/` (such as `.gitkeep`). No gate reports such an entry
  itself, but it is never installed, so a link to it from an agent
  definition fails the structural gate.
- A link from one agent definition to another passes the structural
  gate when the target is discovered, even if a runtime excludes it or
  an override renames it; the installed link is then broken. Gates check
  the repo, not each runtime's selection.
- Gates run on every discovered component, selected or not, as for
  skills. A vendored `upstream/<source>/agents/` that holds a `README.md`
  or definitions written for another runtime therefore fails `dotcrate check`
  (frontmatter, name, or links). Fix: narrow that source's `includePaths`
  in `sources.yml` to the files that are agent definitions. An upstream
  agent definition whose frontmatter `name` differs from its file stem
  fails the same way, and an override cannot clear it (the gate compares
  the shipped stem), so it cannot be vendored as is.
- The skill index lists skills only.
- No adapter emits `seed` records, and `install.yml` has no key for
  them: a seeded file is the user's after its first copy, so it would
  not manage shared preferences (ADR 0015). Core supports the kind, and
  tests exercise it through test-only planners.
- `plan.Config` carries the repo root and, optionally, a staged
  `install.yml` (`Install`) that planners and `check.Run` read instead
  of the file; the [facade](facade.md) uses it to recompose unsaved
  edits; core passes the same config to every renderer. `Before(sources)`
  gives the config as far as it is known before a fetch of those sources
  ([pipeline](README.md#pipeline)).

## Further exploration

- `dotcrate install --dry-run`, with and without `--verbose`, on a config.
- `internal/plan/plan.go`: `Record`, `RegisterPlanner`, `Compose`.
- `internal/components/components.go`: `Discover`, `Resolve`, `Select`.
- `internal/adapters/adapters.go`: `planTypes`, `renderSkillName`.
- `internal/adapters/*_test.go`: exact normalized records for `all`,
  include lists, `exclude`, agent definitions, and override renames,
  against a fixed repo and a fake `HOME`.
- `cmd/dotcrate/plan_test.go`: plan and `--verbose` goldens, with and without
  agent definitions.
