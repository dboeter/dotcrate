# Skill router: a distributed component, not a pipeline feature

## Status

**Withdrawn on 2026-12-17, except for presets** (decision 3), which are
built: see [ADR 0022](0022-a-preset-names-one-skill-selection-that-runtimes-share.md).
A prototype of the router and its catalogs (decisions 1, 2 and 4) was built
and measured, and not merged. It failed three of the five criteria that were
fixed beforehand. Tasks that need a skill succeeded in 85 % of the sessions,
against 94 % with every skill listed, because the model does not look for a
skill when it believes it can do the work itself. The
[comparison](../research/skill-router-comparison.md) has the numbers, what is
uncertain, and the library size at which to look at this again. The prototype
is not public. The text below is the original decision.

It was accepted as a design, with the implementation as the post-v1 increment
in `docs/plans/skill-router-design.md`. Amends the built system:
manifests ([planning.md §Manifests](../architecture/planning.md#manifests),
presets) and known limitations
([README.md](../architecture/README.md#known-limitations-and-deferred-work)).

## Context

The claude runtime installs all 81 discovered skills (`skills: all`),
exposing every skill's `name` + `description` frontmatter in the
runtime's system prompt: 20,446 measured characters, ~5,100 estimated
tokens occupying every session from turn 0, across heavily overlapping
descriptions (`tdd`/`pstack-tdd`, `code-review`/`interrogate`, 21
`principle-*`). An earlier draft of the router plan proposed solving
this with pipeline features: profile presets per runtime
(`profile: minimal | standard | all`), a stateful `dotcrate use <profile>`
command, and a `dotcrate catalog` command.

Measured against the v1 plan's cost model, that draft had two errors:
it counted the flat baseline as a per-turn cost (it is one-time
occupancy, largely prompt-cached), and it ignored the router's own
per-session cost (dispatch reads that stay in context).

## Decision

Skill routing ships as **distributed configuration, not pipeline
machinery**:

1. **`skills/skill-router/` is an ordinary component** — SKILL.md
   (protocol, domain map, tie-breaking rules) plus `catalog.yml`
   (hand-maintained domain assignment). Installed like any skill.
2. **Catalogs are generated, not commanded.** A registered
   `skill-catalog` renderer (adapters/shared layer) emits
   `catalog/<domain>.md` beside the router skill in each runtime's
   skills directory, one line per skill with an absolute SKILL.md
   path — machine-resolved at render time, which is what makes
   non-resident skills readable. Adapters emit the render records;
   runtime paths stay in adapters (invariant 9); core policy is
   unchanged.
3. **Presets are include lists with names.** `install.yml` gains
   `presets:` and the `preset:<name>` scalar; expansion happens at
   manifest load into the existing selection mechanism. Unknown
   preset names fail check; presets do not compose.
4. **One new check gate** — catalog coherence: a `catalog.yml` name
   resolving to no discovered skill fails; a discovered skill with no
   entry renders under `unclassified` and warns.

Recommended usage is **preset + router**: a small resident set for
frequent flows, the router for the long tail. Measured per session:
~480 tokens resident (router frontmatter + five skills) versus ~5,100
flat; router body ~840 once; each domain catalog ~380–1,140. Router
reads accumulate — occupancy crosses flat around the sixth
distinct-domain routing — so the durable wins are prompt-time
attention and selection precision, not token count. That is why
router-only installation is available but not the default.

### Renderer-contract extension

Renderers may receive the record's destination in addition to its
source. Needed so one registered renderer can emit per-domain
catalogs; renderers remain registered functions in the adapters/
shared layer, and no core policy changes.

## Considered options

- **Profile presets + `dotcrate use`** — a second selection axis (what
  does `profile: standard` plus a skills list mean?) and the
  pipeline's first stateful verb, against a plan where every command
  derives from manifests. Rejected.
- **`dotcrate catalog` command** — a new pipeline stage duplicating the
  existing shared skill-index render. Rejected: generation is a
  renderer behind the existing `render` kind, per the growth-
  discipline rule.
- **Router-only installation as the default** — measured above;
  taxes every request including the frequent ones, and dispatch reads
  accumulate past the flat baseline within a working session.
  Rejected as default, kept as an option.
- **Catalog in `~/.dotcrate/`** — a new machine-local artifact
  outside the install-state contract. Rejected: catalogs are rendered
  destinations — owned by adapters, tracked in install state, pruned
  by the normal path.
- **Hand-maintained catalog markdown** — cannot carry absolute paths
  (machine-specific), so it cannot solve the read-path problem for
  non-resident skills that motivated catalogs.

## Consequences

- The router's trigger risk is accepted and mitigated, not assumed
  away: the description names concrete failure cases; the preset
  keeps frequent flows off the router entirely; tie-breaking rules
  give the router work even when all candidates are resident.
- `catalog.yml` must track installed names or check fails (stale
  entries) — forced, visible taxonomy upkeep; new vendored skills
  warn until classified.
- Switching a runtime from `all` to a preset prunes non-resident
  skills via the normal prune path (install state proves ownership;
  drifted files backed up and reported) — intended, and inspected via
  `dotcrate plan` before the flip.
- Token claims about this mechanism cite the measured numbers in
  `skill-router-design.md`, not percentages; the original draft's
  "-91.2%" framing is dead.
