# Windsurf naming family: repo "Downhaul", CLI "rig"

## Status

[ADR 0019](0019-dotcrate-and-dotagents.md) supersedes the product and CLI
names. The rule about plain command verbs still applies.

Accepted. Ported from `ai-agent-config` ADR 0009 as Downhaul's founding
naming decision. Two adaptations: vocabulary aligned with
[`docs/architecture/README.md` §Vocabulary](../architecture/README.md#vocabulary)
(runtime, component, adapter, core, plan), and the `rig status` row added
to the command table.

Superseded by [0014](0014-rig-install-is-the-one-apply-verb-and-never-moves-a-pin.md) for the command table and `rig up`.

## Context

Downhaul needed a brand and a vocabulary for its pipeline stages and
modules. The repo owner is a windsurfer, and real rigging jargon happens to
map onto the pipeline cleanly. Candidate names had to survive daily typing
(CLI verbs), casual reading (paths and module names), and namespace
collision checks.

## Decision

The repo brand is **Downhaul** (the control line that tensions the sail and
so determines the rig's shape — exactly what a tool does when it pins source
state and installs it into runtimes) and the CLI binary is **rig**, because
rigging is the action a windsurfer performs on the gear, which is the
relationship between the tool and the repo.

The governing rule: **flavour on nouns, plain verbs on commands.** Nouns are
read occasionally and carry the brand; verbs are typed daily and must be
guessable without a translation table. An earlier draft put jargon on the
verbs (`rig uphaul`, `rig downhaul`, `rig launch`, `rig derig`) and every
one of them needed a glossary lookup to use — a permanent tax on the reader
to buy charm the author enjoys once.

First corollary: **the metaphor stops at the directory tree.** Vendored
sources live in plain `upstream/<source>/`. The first choice was `vendor/` —
the convention Go, Composer and `cargo vendor` established for "third-party
code committed into this repo" — but the Go toolchain reserves a top-level
`vendor/` inside a module: its presence switches builds to `-mod=vendor` and
`go mod vendor` claims ownership of the tree, so a repo that is both a Go
module and a config monorepo cannot use the name. `upstream/` is the plain
runner-up: self-describing, and already the plan's word for the concept. An
earlier draft called it `windward/` (the direction wind comes from =
upstream), which was defensible — "upstream" is itself a direction
metaphor — but it came from a different drawer than the rest of the family:
downhaul is a line, rig is gear, while windward is a *bearing*. More
importantly, a brand that colonizes every path segment stops reading as a
brand and starts reading as a dialect. Keeping `upstream/` plain gives the
flavoured names contrast to land against.

Second corollary: **module vocabulary stays plain.** The working concepts —
runtime, component, adapter, core, plan — are ordinary words (`docs/architecture/README.md`
§Vocabulary). ADR 0009 named per-runtime shaping "camber" (camber inducers
force a per-sail profile = per-runtime shaping); Downhaul retires that in
favour of plain **adapter**, for the same reason the verbs went plain:
module names are read and typed in code daily, and a flavoured module name
is a glossary tax paid on every read.

| Concept | Term | Windsurf meaning |
|---|---|---|
| Repo brand | Downhaul | the line that sets sail tension, fixing the rig's shape |
| CLI binary | `rig` | rigging = preparing and configuring the gear |
| Upstream source dirs | `upstream/<source>/` | *deliberately plain* — see above |
| Lockfile | `downhaul.lock` | the line holds the sail at its chosen tension |
| Per-runtime planners | adapter | *deliberately plain* — formerly "camber", see above |

Commands are plain verbs, with one composite that earns its name:

| Command | Does |
|---|---|
| `rig fetch` | pull upstreams into `upstream/` |
| `rig lock` | resolve and write `downhaul.lock` |
| `rig check` | validation gate; verifies lock matches sources |
| `rig install` | install into configured runtimes |
| `rig uninstall` | remove from runtimes |
| `rig status` | report installed-state drift; mutates nothing |
| `rig up` | fetch + lock-if-absent + check + install |

`rig status` is Downhaul's addition to ADR 0009's table: a plain verb like
the rest, read-only, reporting drift in plan vocabulary (`MISSING`,
`DRIFTED`, …).

`rig up` is the only flavoured verb kept, because it is both a real windsurf
term ("time to rig up" — the pre-session assembly ritual) and a match for
`docker compose up` muscle memory, and because it genuinely composes four
steps rather than aliasing one. Metaphor and convention agreeing on the same
word is rare enough to spend.

**`rig up` does not re-lock when `downhaul.lock` exists.** It resolves only
when the lock is absent; updating pins is always the explicit `rig lock`.
This is the `npm ci` / `npm install` split, and it means CI runs plain
`rig up` + `rig check` with no frozen-mode flag, and that `rig lock` stays a
meaningful command instead of something `up` quietly does behind you.

Collision checks (2026-08-16): `downhaul` is unregistered on npm, PyPI and
crates.io, and GitHub repo search returns zero hits — the cleanest name in
the family. `rig` as a *binary* collides with r-lib/rig (R Installation
Manager) and Debian's ancient `rig` identity generator; the `rig` and
`rig-core` crates are taken by 0xPlaygrounds/rig, an LLM application library
(a library, so no `rig` binary in `PATH`, but the crates.io namespace is
unavailable under that name). The `rig` collisions are accepted: both binary
clashes are `PATH`-level, resolvable at install time rather than reasons to
rename. `camber` was additionally crowded as a company brand (Camber
healthcare/VC) — moot now that the concept is plain `adapter`.

### Considered options

- **`boardbag` as repo brand** — the padded bag carrying the whole quiver; a
  good passive-container metaphor, but it names the *storage* while Downhaul
  names the *tension/pinning*, which is what the tool actually does.
  Downhaul also gives the lockfile its name for free.
- **Jargon verbs** (`rig uphaul` fetch, `rig downhaul` lock, `rig launch`
  install, `rig derig` uninstall) — rejected wholesale. `rig downhaul`
  additionally overloaded the brand three ways (repo, lockfile, subcommand);
  `rig up` was mis-assigned to a single leaf step when the term means the
  whole assembly; `rig derig` stutters; `rig launch` means going on the
  water, i.e. running, not installing.
- **`camber` for per-runtime shaping** — ADR 0009's choice, retired here;
  see the second corollary above.
- **`rig sync` for fetch** — bidirectional word for a unidirectional pull;
  leaves the reader wondering whether it pushes back or prunes. `fetch`
  costs nothing and says it.
- **`windward/` for the upstream dir** — see above; wrong drawer (bearing, not
  gear) and one metaphor touchpoint too many. Also crowded as a company
  brand (Windward Software/Studios/ai).
- **`loft/` for the upstream dir** — the gear-family answer, and semantically
  the most precise windsurf word available, since sail lofts *are* the
  upstream makers. Lost to a plain name on the same grounds as windward: a
  stranger reads a plain name without pausing.
- Other plain candidates weighed: `vendor/` (the ecosystem convention and
  the original choice, ruled out because the Go toolchain reserves it inside
  a module — see the first corollary), `third_party/` (unambiguous,
  verbose), `external/` (says "not ours", not "vendored copy"), `deps/`
  (implies a managed dependency tree rather than committed copies),
  `components/` (collides with the UI convention). `upstream/` mildly
  collides with the git remote name in conversation; accepted as the least
  bad trade.
- **`rig down` as uninstall composite** — deferred, not rejected. Today it
  would be a second name for `rig uninstall` alone, and two names for one
  operation make readers guess which is canonical. Add it when teardown
  genuinely composes more than one step.
- **`harness`** — the best metaphor, but "agent harness" already means
  runtime scaffold in the AI space, and the name is crowded on GitHub.
- **`quiver`** — the correct windsurf term for a curated gear set, but reads
  as archery to everyone else.
- **`rig` as repo brand** — too generic and collision-prone as a *name*;
  fine as the CLI binary where subcommands carry the meaning.
- **`uphaul` as repo brand + CLI** — clean namespace and active-verb energy,
  but once `rig` became the CLI, uphaul had no home left: the fetch verb
  went plain, and the container metaphor lost to the tension metaphor.
- **`loft` family** (repo `loft`, `shaper` persona) — sail lofts as upstream
  makers; rejected for the Loft Labs (loft.sh) collision. "Lofts" survives
  only informally for upstream gear makers.
- **Generic-nautical family** (`seachest`/`bosun`/`locker`) — coherent but
  not windsurf-specific.
- Also rejected: `rigger` (3D-animation collision, mishearing risk),
  `outhaul` as fetch verb (the real outhaul adjusts millimeters of clew
  tension — fine trim, not retrieval; the pun fought the semantics),
  `wishbone` (Wishbone FPGA bus), `batten` (generic-nautical idiom),
  `mastfoot` (adapter metaphor lives better at module level), `tack`,
  `trim` (standalone), `agentrig`, `rigfit`, and variants.

## Consequences

- The daily-typed surface — command verbs and module vocabulary — needs no
  glossary; the brand lives in Downhaul, `downhaul.lock`, and the single
  flavoured composite `rig up`.
- `upstream/` and `adapter` read instantly to strangers, and the flavoured
  names keep contrast to land against.
- The `rig` binary's `PATH`-level collisions (r-lib/rig, Debian `rig`) are
  accepted and left to install time.
- Adding a flavoured verb, module name, or path segment means revisiting
  this decision, not just picking a fun word.
