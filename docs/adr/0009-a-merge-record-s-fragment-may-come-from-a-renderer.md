---
status: accepted
---

# A merge record's fragment may come from a renderer

ADR 0003 (decision 1) makes the source of a `merge` record a JSON
fragment file in the config directory, and core refuses a renderer on
it. A hook registration cannot be such a file. DotCrate builds it from the
`HOOK.md` blocks of every selected hook component, and it holds this
machine's absolute install paths in place of `{dir}` (ADR 0011). DotCrate
writes nothing into the config directory. So a `merge` record may name
a renderer. Core then takes the fragment from
`renderer(config, source, destination)`, as a `render` record does, and
a record without a renderer reads its file as today. The `skill-index`
record is the precedent: its source is the config directory and its
renderer reads the config. This amends decision 1 of ADR 0003 only;
owned paths, per-key state and every lifecycle rule stand.

## Considered options

- **Write the built fragment to a file under `~/.dotcrate/` and name
  that as the source.** Validation requires a source inside the config
  directory, and the file is state that can go stale between the plan
  and the apply.
- **Write it into the config directory.** That breaks "DotCrate writes
  nothing into the config directory", and the file would hold one
  machine's paths in a directory that is shared through git.
- **A hand-written `hooks` key in the `settings:` fragment.** No core
  change, but the registration would not follow selection in
  `install.yml`, and the plan could not check that each registration's
  script is installed with it.

## Consequences

- The fragment loader (`fragmentPaths`) has five callers: `Validate`,
  and through `groupPaths` the gate before install and uninstall
  (`gateMerge`), install (`applyMerge`), status (`mergeVerdicts`) and
  the facade's preview (`MergePreview`). Each needs the config the plan
  was composed from.
- A renderer gets no home directory and no owner (`Renderer` is
  `func(cfg, source, destination)`). So each adapter that takes hooks
  registers its own renderer (`claude-hooks`, later `codex-hooks`). It
  knows its runtime's name, so it reads that runtime's include list and
  blocks, selecting through the same function the planner uses, as
  `skill-index` reads `install.yml`. It also knows its runtime's hooks
  directory relative to the destination's runtime directory, and builds
  each `{dir}` from it. `Renderer` does not change.
- The renderer must give the same bytes for one config and one
  destination on every call, or status shows false `DRIFTED`.
  `plan.Compose` checks planners, not renderers, so the hook renderer
  gets a test that renders twice and compares.
- Hooks own each event's array whole. Ownership of single array entries,
  which ADR 0003 deferred, stays deferred.
