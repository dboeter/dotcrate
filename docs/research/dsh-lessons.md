# Lessons from DeepSeek Harness (DSH) for DotCrate

> **Status:** Research note, 2026-11-01. Not a plan and not authority:
> `docs/architecture/` and the ADRs remain authority for what
> DotCrate does. This records what a different configuration-composition
> system got right, where it paid for it, and which parts transfer.
>
> **Subject:** `@deepseek-ai/dsh` 0.2.0-rc.2 (installed, developer
> preview), plus repository docs at `HEAD`.
>
> **Verification:** DSH claims come from docs shipped in the installed
> package (`node_modules/@deepseek-ai/dsh-*/README.md`) and from
> `github.com/deepseek-ai/deepseek-harness` at `HEAD`. DotCrate claims
> were checked against this repo's code and plan. No DSH runtime
> behaviour was exercised, so mechanism descriptions are as documented,
> not as observed.

## Why DSH is comparable at all

DSH is a coding-agent harness; DotCrate distributes configuration into
other harnesses. They are different products solving the same shape of
problem: **compose declared layers from several owners into a concrete
runtime state, validate before mutating, and keep ownership provable so
the state can later be undone.**

DSH's version: a profile is a directory with a `package.json` whose
`dsh.profile.bundles` list orders plugin bundles; each bundle contributes
a patch layer; the profile's own `cordis.patch.yml`, a home-level
`$DSH_HOME/cordis.patch.yml`, and `--patch` overlays apply after them.
Later layers win per row. A patch replaces a row's entire `config`; it
does not deep-merge keys. DotCrate's version: `sources.yml` pins
upstreams, `install.yml` selects per runtime with overrides and presets,
adapters emit records, core validates and applies, `~/.dotcrate/state.json`
records what was placed.

Differences that matter when reading the lessons:

| | DSH | DotCrate |
| --- | --- | --- |
| Owns the runtime? | Yes — it boots the plugins | No — installs into Claude Code, Codex, Antigravity |
| Composition moment | Every boot / hot reload | Explicit `dotcrate install` |
| Mutation scope | Profile dir, `node_modules`, pnpm lockfile | Runtime config dirs under `$HOME` |
| Undo layer | Snapshot/restore of two package files | Git for repo, backups + hash state for `$HOME` |
| Extensibility | Everything is a plugin (288 packages installed) | Two operation kinds, three adapters |

## Lessons, ordered by payoff for DotCrate

### L1. The preview artifact carries layer attribution

**DSH:** `dsh --dump-config` prints the exact composed entry list as one
loadable document, "grouped under comments naming each source file and
the patch layers that changed it". Patches that match no row are
reported with their layer label. Previews are not debug output; they are
the supported way to answer "why is this value what it is".

One wart to not copy: DSH's dump "initializes missing profile files" —
the preview writes. A preview that mutates cannot be run casually on a
machine you are diagnosing.

**DotCrate today:** `dotcrate plan` prints `kind|owner|source|destination|argument`.
That answers *what* will happen, not *who decided it* or *what was
overridden*. After a rename, a preset expansion, or `all`, the record is
the only thing a reviewer sees. `dotcrate plan` is pure (planners run twice to
prove determinism), and should stay that way.

**Do:** keep the five-field canonical line for golden tests, add
attribution beside it (`--explain`, or trailing fields in a
non-canonical mode): origin (`own` / source name), the `install.yml` key
that selected it, the override applied, the preset that expanded. Collision
detection already knows the origin; surfacing it in `dotcrate plan` is
bookkeeping, not new machinery. This is the cheapest single improvement
available from DSH, and it strengthens the review artifact the whole
pipeline is built around.

### L2. Replace whole values; never deep-merge

**DSH:** a patch replaces one entry's whole `config` — "restating the
fields you keep" — and can insert entries. There is no recursive object
merge and no array-merge rule to get wrong. Its cost is verbosity: to
change one key you restate the block. There is also no unset/tombstone:
removal is expressed as `disabled: true`, so DSH never has to track what
it previously wrote. Its granularity is chosen to avoid that bookkeeping.

**DotCrate today:** `install.yml` overrides rename a whole component;
ADR 0003's `merge` kind owns JSON Pointers and deliberately owns whole
arrays, never appends. That is the same discipline one level down.

**Do:** keep it. When `merge` and later settings work tempt a
"merge objects recursively" rule, DSH is evidence that composition
systems converge on whole-value replacement because the merge rules
otherwise grow without bound. Whole-array ownership (already chosen) is
the correct stopping point; per-entry array identity stays deferred until
a runtime forces it. One cheap gate to copy: DSH deletes overrides that
merely restate the bundle default instead of recording them, so a no-op
override never survives in the file. `dotcrate check` should reject an
override that renames a component to its existing installed name, and a
preset entry that changes nothing — the same "the file records
departures, not restatements" rule.

### L3. Detect conflicting writers; don't document them away

**DSH:** cooperating writers serialize through a file lock
(`writeFileAtomic` + `withFileLock`: fresh inode, caller-selected
permission bits, PID-liveness takeover, bounded exponential backoff).
Non-cooperating ones are surfaced as conflicts rather than lost silently:
the settings service answers a stale write with `settings-conflict`.
Where DSH cannot control a writer it says so — HMR reloads deliberately
do not take the package-manager lock, and that gap is documented.

**DotCrate today:** no locking anywhere (`grep -rn flock` finds nothing).
`~/.dotcrate/state.json` is load–modify–save across a whole apply, so two
`dotcrate install` runs rotate. `dotcrate lock` shells out to vendir, which rewrites
`upstream/` and `dotcrate.lock` in place; an interrupted or concurrent run
leaves them half-written. ADR 0003 accepts a lost update in
`~/.claude/settings.json` as a documented limit ("run install with no
session open") — the same class of problem DSH turns into a
`settings-conflict`.

**Do, in order of cost:**

1. Compare-and-swap `merge`: re-read the destination immediately before
   the atomic rename; if its hash changed since the read, abort that
   record with an actionable conflict verdict instead of overwriting the
   runtime's write. This narrows the race to the gap between re-read and
   rename; it does not close it. `selected-key-settings.md` already lists
   this guard as optional; the change is making it required.
2. A lock for cooperating `dotcrate` processes — one machine-local lock for
   apply/uninstall/state writes; a repo lock for `lock`/`fetch`.
3. `dotcrate lock` failure recovery: snapshot `dotcrate.lock`+`upstream/` and
   restore on failure, or state plainly that git is the restore mechanism
   (`git stash push --include-untracked -- upstream dotcrate.lock`) because upstream content
   is committed (374 tracked files today). The second is cheaper and
   honest; DSH snapshots because pnpm state has no git.

### L4. A failure matrix is a tested artifact, not prose

**DSH:** one table enumerates, per failure pattern, what happens to an
optional entry, a required entry, and a live reload — warn-and-continue,
stop-startup, or omit. Expected-outcome matrices are checked in as e2e
fixtures (`web-failure-matrix.expected.e2e.ts`). "Optional" and
"required" are explicit properties, not per-site judgement calls.

**DotCrate today:** severity is split inside `internal/check`
(`error` for structure/junk/collision/lock coherence/plan validation;
`warning` for static analysis and injection heuristics) and documented as
a paragraph. Apply semantics are documented as a sequence.

**Do:** write the matrix (gate × failure → block / warn / leave) beside
the check gates, with one fixture per cell — the existing bidirectional
gate tests are the right home. It pays off exactly when the second
severity model appears: capability rejections in future component types,
`dotcrate status --strict`, and non-blocking adapter warnings. A matrix makes
"which failures are fatal" a reviewable decision instead of an emergent
one.

Also copy DSH's separation of *delegated success* from *published
state*: "pnpm's zero exit code does not mean publication succeeded", so
it re-reads and reports `application: failed` after a successful install.
For `dotcrate`, the honest success criterion is verified installed state, not
surviving `writeAtomic` calls. Cheapest form: after apply, re-run status
internally and fail the command unless it is silent for the planned
destinations (absent verdicts are how `dotcrate status` reports agreement;
there is no `PRESENT` code to add). The hermetic suite already asserts
this end to end; asserting it in the command makes the exit code
meaningful.

### L5. Version compatibility as exact pairs with non-inheritable exemptions

**DSH:** each plugin declares `engines.dsh` or DSH peer ranges. They are
checked at composition boundaries, so an incompatible plugin never
imports. An escape hatch exists but is deliberately awkward: exact
`package@version` ↔ exact runtime version pairs in a **separate**
`compatibility.json` (granting one changes no dependency, bundle, or
patch), requires explicit risk acceptance, and **is never inherited by a
plugin or runtime upgrade**. A malformed compatibility file never blocks
startup — accepted records apply, rejected ones are reported, and the
file is made read-only so a grant refuses rather than overwriting the
user's content.

**DotCrate today:** component formats are defined by upstream skills; no
compatibility concept exists, correctly, because there is nothing to
check yet.

**Do:** when a component format or adapter capability starts being
versioned, copy the shape, not just the idea: exact-pair grants, a file
of their own, no inheritance across upgrades, explicit acceptance, and
fail-open-but-refuse-to-write on a malformed local file. Keep it out of
`install.yml`; an exemption is not a selection. Two supporting details
from the same design: a refusal is structured data (code plus
`name`/`version`/`runtimeVersion`/`requirements`), so each surface renders
it without parsing prose; and a refusal never mutates the declarations —
DSH's denied row exists only in the launcher's composed copy, with no
change to patch, manifest, or bundle list. A gate that fails must leave
`sources.yml`, `install.yml`, and the lock byte-identical.

### L6. Recovery is a separate, explicitly invoked path

**DSH:** `sanitizeProfile` repairs a profile without loading anything:
call it only after stopping the profile and excluding concurrent writes;
it renames the patch to a timestamped `.bak` sibling, restores the bundle
list, preserves installed packages. Normal boot never calls it. Recovery
is not a mode of the happy path.

**DotCrate today:** corrupt `state.json` fails closed (good), but there is
no documented recovery: the operator deletes files and guesses. A
half-applied install leaves state that is internally consistent
(state is saved even after a record fails) but has no guided repair.

**Do:** one documented recovery command or recipe (`dotcrate doctor` or a docs
runbook) that renames the unreadable file to a timestamped `.bak`, prints
what it found, and takes no other action unless asked. Repo-side repair is
already a git restore; runtime-side repair is the backups directory. Write
that two-line recovery story down in the plan's safety section — it is
currently implicit.

### L7. State the trust boundary in every direction

**DSH:** `SAFETY.md` is blunt — developer preview, no security audit,
"Sandboxing, approval prompts, and permission controls can reduce risk,
but they do not guarantee isolation"; version checks "are not a sandbox
against malicious package code"; install-time build scripts are "permission
to execute the package's code on your machine at install time"; plugin
indexes are third-party content DSH "checks the file format but not those
claims".

**DotCrate today:** the plan already says human diff review of `upstream/`
is the actual security gate and scanners are advisory. That is the same
posture and it is the strongest paragraph in the plan.

**Do:** mirror DSH's explicitness in the README, one non-negotiable
sentence per direction: `dotcrate check` green does not make a skill safe; a
vendored skill's instructions execute in the runtime with the runtime's
permissions; `dotcrate` never runs upstream code, and that is why review works.
Also copy the documentation template for the packages that carry it:
summary, failure behaviour, known limitations and deferred work, further
exploration, implementation notes folded away. DSH's docs are heavy, but
the *skeleton* is good; DotCrate's `docs/architecture/` entries will need
"failure behaviour" and "known limitations" sections before they are
trustworthy.

### L8. "Everything is a plugin" is the bill, not the benefit

**DSH's tree:** 288 installed `@deepseek-ai/dsh-*` packages, a Web UI, a
desktop shell, ACP/SDK/headless app surfaces, HMR, i18n, telemetry, a
plugin manager with install/inspect/registry fallbacks, and exact-version
exemption tooling — all to make plugin composition survivable. The README
warns compatibility will break. The user docs still have 404s.

**DotCrate today:** two operation kinds, three adapters, one binary,
offline, git-native. Its growth discipline section exists precisely to
stay there.

**Do:** treat DSH as the quantified counterfactual for that discipline.
Each new component type is not just a renderer: DSH needed management
tooling, capability gating, compatibility exemptions, and a UI to toggle
and repair the freedom it granted. When a later component type is
proposed, price its management surface (status, prune, handover, repair)
in the same ADR, not just the renderer. And note the inverse: DSH needed a
`plugin_manager` because hand-toggling composition was untenable — DotCrate
should keep its config small enough that hand-editing `install.yml` stays
the whole interface.

### L9. Keep delegating, but check before and restore after

**DSH:** package operations are pnpm's, but DSH owns the boundary: it
snapshots `package.json` and the lockfile before pnpm runs and restores
them when installation fails or is cancelled; a failed removal deliberately
does not roll back, and reports the partial state instead; a `dsh plugin`
escape hatch forwards raw pnpm arguments; `inspect` answers what a spec is
before anything downloads.

**DotCrate today:** vendir owns fetch/lock, DotCrate only carries the file
names. Correct. Missing: pre-flight beyond source-name parsing, and
failure recovery.

**Do:** add the two boundary behaviours that cost little: validate what
must hold before delegating (`sources.yml` parses, every upstream dir
matches a lock entry — `dotcrate check` already gates this, so run coherence
before sync too), and define the failure story in the plan (git restore,
L3.3). A raw-argument passthrough only if a vendir flag becomes necessary;
do not build an escape hatch preemptively. DSH's `inspect`-before-install
is worth copying only if `dotcrate` ever gains an `add` command.

### L10. One config truth; machine-local state is not a config layer

**DSH:** four layers, later wins, and the home-level
`$DSH_HOME/cordis.patch.yml` deliberately outranks the per-profile layer.
That is a designed footgun for tooling: anything that writes only the
profile patch can be silently beaten by a home file. DSH documents it;
DotCrate should not build it.

**DotCrate today:** config resolution is entirely in the repo
(`sources.yml`, `install.yml`, `dotcrate.lock`); `state.json` records what
was placed, not what should be. That separation is cleaner than DSH's
layer stack and is the premise DotCrate is selling.

**Do:** keep machine-local files out of composition. If a per-machine
override is ever demanded, express it as a checked-in `install.yml` preset
or a new manifest axis with one documented precedence table — never as a
silent layer above the repo. DSH shows both the convenience and the exact
failure mode (a writer that does not know it lost).

## What not to import

- **A layer stack with home-level precedence.** See L10.
- **Hot reload, app surfaces, GUI, plugin inventory.** DotCrate's
  composition moment is an explicit command; live recomposition is what
  forced DSH's HMR serialization and reload failure policy.
- **The 288-package decomposition, i18n, telemetry, desktop packaging.**
  Not the problem DotCrate has.
- **`engines`-style compatibility gating as a v1 feature.** DSH needed it
  because third-party plugins load arbitrary code into its own process.
  DotCrate places bytes; the trust gate is human review (L7), and
  compatibility only becomes real when component formats are versioned.
- **Deep-merge patch semantics.** See L2.

## Concrete follow-ups this note argues for

1. Required re-read guard for `merge`: re-read the destination before
   rename, emit a conflict verdict if it changed (L3.1). Edit
   `docs/plans/selected-key-settings.md` to make the guard required.
   ADR 0003 is accepted and immutable, so if its concurrency bullet has
   to change, a new ADR supersedes it.
2. Verify after apply: `dotcrate install` re-runs status internally and fails
   unless the planned destinations are silent (L4).
3. `dotcrate check` rejects no-op overrides (a rename to the existing
   installed name) and preset entries that change nothing (L2).
4. `dotcrate plan --explain`: attribution beside the canonical line (L1).
   Origin and override are already on `components.Component`; preset and
   `install.yml` selection key need new plumbing.
5. Process lock for `dotcrate`: one machine-local lock for
   apply/uninstall/state writes, one repo lock for `lock`/`fetch` (L3.2).
6. A failure/severity matrix (gate × failure → block / warn / leave)
   beside the check gates, with one fixture per cell (L4).
7. Recovery runbook in the plan's safety invariants: timestamped `.bak`
   for unreadable state, backups directory for runtime files, and
   `git stash push --include-untracked -- upstream dotcrate.lock` for an interrupted
   `dotcrate lock` (L3.3, L6, L9).
8. README trust-boundary paragraph and a docs skeleton for
   `docs/architecture/` (L7).

Item 1 gates planned work (the `merge` increment). The rest are
independent.

## Sources

- Installed package docs (`@deepseek-ai/dsh` 0.2.0-rc.2):
  `dsh-app-boot/README.md` (profiles, patch composition, startup/reload
  failure table, `dump-config`), `dsh-plugin-manager/README.md`
  (write lock, snapshot/restore, version exemptions, failure behaviour),
  `dsh-atomic-write/README.md`, `dsh-api-settings-controller/README.md`
  (stale writes → `settings-conflict`).
- Repository at `HEAD`: `README.md`, `SAFETY.md`, `docs/architecture.md`,
  `docs/subsystems/{boot,approval,sandbox,credentials,settings}/*`,
  `docs/user/develop/*`, `packages/boot/{app-boot,plugin-manager,hmr}/README.md`,
  `apps/cli/composition.md`, `apps/cli/reference/README.md`,
  `vendor/include/README.md`.
- DotCrate: `docs/architecture/`,
  `docs/adr/0003-merge-operation-kind.md`, `internal/{plan,core,check,fetch}`,
  and two plans that are no longer in the repository, for selected settings
  keys and for central configuration.
