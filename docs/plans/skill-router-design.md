# Skill router plan: resident presets and generated catalogs

> **Status:** dropped on 2026-12-17, except for presets, which are built. A
> prototype was measured and [failed its
> criteria](../research/skill-router-comparison.md). This document stays as the
> record of what was tried.
>
> It was proposed as a post-v1 increment. Extends the built system
> in `docs/architecture/` (manifests, known limitations); decision
> recorded in ADR 0002. Vocabulary per `GLOSSARY.md`:
> runtime, component, adapter, core, plan.

## Objective

Keep the number of skill descriptions a runtime sees small and
non-overlapping, without losing access to the long tail, by
distributing a routing skill and generated catalogs as ordinary
components — no new pipeline stages, commands, or stateful modes.

## Problem, measured

Every installed skill exposes its `name` + `description` frontmatter
in the runtime's system prompt. With the author's current claude
install (`skills: all` — 81 skills after overrides):

| Measured quantity | Value |
| --- | --- |
| Sum of `name`+`description` chars, 81 skills | 20,446 |
| Estimated tokens (chars/4) | ~5,100 |

That is ~5,100 tokens occupying the system prompt of every session
before the first user message — not re-added per turn, but present
from turn 0, diluting attention across 81 overlapping descriptions
(`tdd` vs `pstack-tdd`, `code-review` vs `interrogate`,
`diagnosing-bugs` vs `figure-it-out`, 21 `principle-*` entries). The
cost model has two parts the original draft of this plan got wrong:

- The baseline is a **one-time occupancy** per session (and largely
  prompt-cached), not a per-turn cost.
- Any router pays its dispatch cost **per session, in reads that stay
  in context**: there is no free 91% reduction, only a trade.

So the design goal is: shrink what is resident, keep dispatch honest,
and measure the trade.

## What this is

- **A component**: `skills/skill-router/` (SKILL.md + catalog.yml),
    installed like any other skill.
- **A generated artifact**: per-domain catalog files rendered at
    install time next to the router skill in each runtime's skills
    directory, carrying absolute paths to every SKILL.md.
- **A manifest feature**: named include-list presets in `install.yml`.

## What this is not

- Not a new command. No `dotcrate catalog`, no `dotcrate use`. Catalog
  generation is a registered renderer behind the existing `render`
  kind; presets expand at manifest load.
- Not a stateful mode. Nothing in the pipeline gains state; presets
  are just include lists with names.
- Not a router that runs anything. DotCrate distributes configuration;
  the routing *skill* is configuration the runtime's model executes.
  (The autonomy roadmap's router — a dispatch/benchmark mechanism —
  stays out of scope; see `docs/architecture/README.md` §Summary.)

## Design

### The component (`skills/skill-router/`)

`SKILL.md` (exists, hand-maintained) contains:

- a **protocol**: resident skills win; otherwise pick a domain, read
  `catalog/<domain>.md`, read the chosen SKILL.md from its listed
  path, follow it as if resident;
- a **domain map** over six domains (investigate, design, build,
  review, principles, session) naming each domain's skills with
  trigger hints — the fallback when catalogs are absent;
- **tie-breaking rules** for the known overlaps (`tdd` vs
  `pstack-tdd`, `code-review` vs `interrogate`, `diagnosing-bugs` vs
  `figure-it-out`, `grill-me` vs `grilling`, `teach` vs
  `pstack-teach`).

`catalog.yml` (exists, hand-maintained) maps every installed name
(post-override) to a domain. It is the taxonomy source for catalog
generation.

The router's own frontmatter (~80 tokens) is the only permanently
resident cost of the whole mechanism.

### Generated catalogs

A registered `skill-catalog` renderer (in the adapters/shared layer,
not core) produces one markdown file per domain:
`catalog/<domain>.md`, one line per skill — name, first-sentence
description, **absolute path of the SKILL.md**:

```markdown
- diagnosing-bugs: Diagnosis loop for hard bugs and performance
  regressions. (/home/you/.config/dotcrate/upstream/mattpocock-engineering/skills/diagnosing-bugs/SKILL.md)
```

Absolute paths are why the catalogs must be generated, not
hand-written: they resolve the read-path problem for skills that are
not installed in the runtime. The runtime's model reads them with its
ordinary file tools; the skill then behaves as if resident.

Placement: each adapter that installs `skill-router` emits one
`render` record per domain, destination
`<runtime skills dir>/skill-router/catalog/<domain>.md`. Runtime paths
stay in adapters (safety invariant 9); the renderer is registered
shared code and receives the record's source and destination — a
minimal extension of the renderer contract (destination awareness),
recorded in ADR 0002.

A skill missing from `catalog.yml` renders under `unclassified`; a
`catalog.yml` name that resolves to no discovered skill fails check
(see Gates).

### Presets

> Built. [ADR 0022](../adr/0022-a-preset-names-one-skill-selection-that-runtimes-share.md)
> holds the rules; a preset can also be `all` with an `exclude`.

`install.yml` gains named presets, expanded at manifest load into the
same include-list mechanism — one selection axis, no second one:

```yaml
presets:
  lean: [skill-router, tdd, code-review, unslop, find-docs, ship]

runtimes:
  claude:
    skills: preset:lean      # or `all`, or a literal list, as today
  codex:
    skills: all
```

Rules: `preset:<name>` is the only new scalar; unknown preset names
fail `dotcrate check`; presets expand to a literal list before planning, so
plan output, collision detection, and override semantics are
unchanged; no preset composition (a preset may not reference another
preset).

Switching a runtime from `all` to a preset prunes every non-resident
skill from that runtime's directory on the next install — intended,
via the normal prune path (install state proves ownership; drifted
files are backed up and reported, never silently destroyed).

### Gates

One new `dotcrate check` gate — **catalog coherence**:

- a `catalog.yml` name that does not resolve to a discovered,
  post-override installed skill **fails** (stale taxonomy entry);
- a discovered skill with no `catalog.yml` entry is rendered under
  `unclassified` and **warned** (precedent: injection heuristics are
  warnings, not blocks).

Bidirectional tests per `docs/architecture/README.md` §Testing: a clean repo passes; a stale
name fails; an unlisted skill warns and still renders.

## Activation modes and measured costs

Three ways to use the mechanism; the first is the recommendation.

**Mode 1 — preset + router (recommended).** A small resident set
covers the frequent flows natively (no dispatch cost); the router
serves the long tail. Measured, per session:

| Quantity | Tokens (chars/4 est.) |
| --- | --- |
| Flat baseline, 81 resident skills | ~5,100 |
| Lean preset: router frontmatter + 5 residents | ~480 |
| Router body, loaded once when the router triggers | ~840 |
| One domain catalog, read once per domain used | ~380–1,140 |

A session that routes into one domain occupies ~2,000 tokens total
versus ~5,100 flat. Router reads stay in context and accumulate:
occupancy crosses flat at roughly the sixth distinct-domain routing.
Beyond that point router mode occupies *more* context than flat — the
durable wins are prompt-time attention (81 competing descriptions
become 6) and selection precision (tie-breaking rules), not token
count. Prompt caching sharpens this: the flat baseline is cached and
cheap per turn; router reads pay full price once.

**Mode 2 — router only.** Install just `skill-router`. Maximum
baseline reduction, but every skill request pays dispatch, including
the frequent ones — the measured trade above, with no floor of
resident skills to absorb common flows. Available; not the default.

**Mode 3 — subagent delegation.** For heavy skills, the router's
protocol suggests dispatching to a subagent where the runtime supports
one, keeping the parent context small. This is a runtime capability
the skill merely recommends; DotCrate takes no position and adds
nothing.

The routing *skill's* own trigger risk is real: a generic coordinator
description must compete for attention. Mitigations already in the
component: the description names the concrete failure cases (overlap
choice, absent capability), Mode 1 keeps the most common flows on
resident skills that never depend on the router triggering, and the
tie-breaking rules give the router a job even when all candidates are
resident.

## Roadmap

Post-v1 increment, ordered:

1. **Catalog renderer + adapter records.** `skill-catalog` renderer;
   adapters emit per-domain catalog records when `skill-router` is in
   their include list. Exit gate: adapter plan tests assert the exact
   records; a golden render test diffs `catalog/<domain>.md` output.
2. **Catalog-coherence gate** with bidirectional tests.
3. **Preset expansion** in manifest load + unknown-preset check test.
4. **Flip claude to a preset** in `install.yml` (the behavioral
   change; separate commit, reviewed as a diff — prune output
   inspected via `dotcrate install --dry-run` first).

No step touches core policy; steps 1–3 reuse `render`, the registry,
and manifest load.

## Rejected alternatives

- **Profile presets (`runtimes.claude.profile: minimal | standard |
  all`) + stateful `dotcrate use <profile>`** — a second selection axis
  (what does `profile: standard` plus a skills list mean?) and the
  pipeline's first stateful verb. Presets are include lists with
  names; expansion is visible in plan output.
- **`dotcrate catalog` command** — duplicates the existing shared
  skill-index render; generation is a renderer, not a stage.
- **Router-only installation as the default** — measured above; it
  taxes every request, including the frequent ones, and the dispatch
  reads accumulate past the flat baseline within a working session.
- **Catalog in `~/.dotcrate/`** — a new machine-local artifact
  outside the install-state contract. Catalogs are rendered
  destinations like any other, owned by adapters, tracked in install
  state, pruned by the normal path.
- **Hand-maintained catalog markdown** — cannot carry absolute paths
  (machine-specific), so it cannot solve the read-path problem that
  motivated catalogs.

## Relationship to the architecture docs

When built, this increment updates `docs/architecture/planning.md`
(preset syntax and rules in §Manifests, the `skill-catalog` renderer)
and `docs/architecture/vendoring-and-checks.md` (the catalog-coherence
gate), and removes the skill-router entry from the known limitations in
`docs/architecture/README.md`. ADR 0002 records the decision and the
renderer-contract extension.
