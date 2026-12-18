# Naming: flavour on nouns, plain verbs on commands

## Status

Accepted. [ADR 0019](0019-dotcrate-and-dotagents.md) decides the product and
CLI names.

Superseded by [0014](0014-dotcrate-install-is-the-one-apply-verb-and-never-moves-a-pin.md) for the command table and `dotcrate up`.

## Context

The tool needed a vocabulary for its commands, pipeline stages and modules.
Candidate names had to survive daily typing (CLI verbs), casual reading
(paths and module names), and namespace collision checks.

## Decision

The governing rule: **flavour on nouns, plain verbs on commands.** Nouns are
read occasionally and carry the brand; verbs are typed daily and must be
guessable without a translation table. An earlier draft put jargon on the
verbs and every one of them needed a glossary lookup to use — a permanent tax
on the reader to buy charm the author enjoys once.

First corollary: **the brand stops at the directory tree.** Vendored
sources live in plain `upstream/<source>/`. The first choice was `vendor/` —
the convention Go, Composer and `cargo vendor` established for "third-party
code committed into this repo" — but the Go toolchain reserves a top-level
`vendor/` inside a module: its presence switches builds to `-mod=vendor` and
`go mod vendor` claims ownership of the tree, so a repo that is both a Go
module and a config monorepo cannot use the name. `upstream/` is the plain
runner-up: self-describing, and already the plan's word for the concept. A
brand that colonizes every path segment stops reading as a brand and starts
reading as a dialect. Keeping `upstream/` plain gives the flavoured names
contrast to land against.

Second corollary: **module vocabulary stays plain.** The working concepts —
runtime, component, adapter, core, plan — are ordinary words (`docs/architecture/README.md`
§Vocabulary). Per-runtime shaping is a plain **adapter**, for the same reason
the verbs are plain: module names are read and typed in code daily, and a
flavoured module name is a glossary tax paid on every read.

| Concept | Term |
|---|---|
| Upstream source dirs | `upstream/<source>/` |
| Lockfile | `dotcrate.lock` |
| Per-runtime planners | adapter |

Commands are plain verbs:

| Command | Does |
|---|---|
| `dotcrate fetch` | pull upstreams into `upstream/` |
| `dotcrate lock` | resolve and write `dotcrate.lock` |
| `dotcrate check` | validation gate; verifies lock matches sources |
| `dotcrate install` | install into configured runtimes |
| `dotcrate uninstall` | remove from runtimes |
| `dotcrate status` | report installed-state drift; mutates nothing |
| `dotcrate up` | fetch + lock-if-absent + check + install |

`dotcrate up` was the one composite. It matched `docker compose up` muscle
memory, and it composed four steps rather than aliasing one.

**`dotcrate up` does not re-lock when `dotcrate.lock` exists.** It resolves only
when the lock is absent; updating pins is always the explicit `dotcrate lock`.
This is the `npm ci` / `npm install` split, and it means CI runs plain
`dotcrate up` + `dotcrate check` with no frozen-mode flag, and that `dotcrate lock` stays a
meaningful command instead of something `up` quietly does behind you.

### Considered options

- **Jargon verbs** for fetch, lock, install and uninstall — rejected
  wholesale: each needs a translation table.
- **`dotcrate sync` for fetch** — bidirectional word for a unidirectional pull;
  leaves the reader wondering whether it pushes back or prunes. `fetch`
  costs nothing and says it.
- Other plain candidates for the upstream dir: `vendor/` (the ecosystem
  convention and the original choice, ruled out because the Go toolchain
  reserves it inside a module — see the first corollary), `third_party/`
  (unambiguous, verbose), `external/` (says "not ours", not "vendored copy"),
  `deps/` (implies a managed dependency tree rather than committed copies),
  `components/` (collides with the UI convention). `upstream/` mildly
  collides with the git remote name in conversation; accepted as the least
  bad trade.
- **`dotcrate down` as uninstall composite** — deferred, not rejected. Today it
  would be a second name for `dotcrate uninstall` alone, and two names for one
  operation make readers guess which is canonical. Add it when teardown
  genuinely composes more than one step.

## Consequences

- The daily-typed surface — command verbs and module vocabulary — needs no
  glossary.
- `upstream/` and `adapter` read instantly to strangers.
- Adding a flavoured verb, module name, or path segment means revisiting
  this decision, not just picking a fun word.
