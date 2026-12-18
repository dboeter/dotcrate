---
status: accepted
---

# Hooks are translated from Claude Code's schema by `dotcrate hook`

Superseded by [0011](0011-a-hook-registers-in-each-runtime-s-own-format.md)

Runtimes disagree on hook event names, on the tool names a matcher
uses, and on the JSON a hook reads and answers. A hook component is
written once against Claude Code's hook schema, which is canonical:
its events, its tool names and input shapes, its answers. Most hooks
already target it, and Claude needs no translation. DotCrate maps events and
matchers per runtime at plan time, and a `dotcrate hook <runtime> <event>`
subcommand, which every registration calls, translates the payload both
ways when the hook fires. Design: `docs/plans/agent-config-manager.md`
§D6.

## Rules

- **Pinned snapshot.** The canonical schema is a snapshot of Claude
  Code's, versioned with DotCrate's translation. When Claude changes its
  schema, Claude gets a translation too, like any other runtime.
- **Support is a table, refused at plan time.** A runtime supports an
  event or a tool only when DotCrate's table maps it. A tool counts as
  supported only when its input translates both ways without loss
  (Claude's `Edit` versus a patch-based edit tool, for example);
  otherwise it counts as missing. Selecting hooks for a runtime with no
  translation, or a hook whose event or matcher tool a selected runtime
  lacks, fails the plan.
- **An answer the runtime cannot express fails closed.** Whether a
  hook answers `ask`, adds context, or rewrites the tool input is only
  known when it runs. When the runtime cannot express that answer,
  `dotcrate hook` turns it into a deny with a reason naming the lost answer.
  A guard that cannot be honoured blocks; it never silently allows.
- **The subcommand is the shim.** It never loads the config or takes
  the repo lock. Each registration names the absolute path of the `dotcrate`
  binary that installed it and the translation version; `dotcrate hook`
  refuses a version mismatch, and `dotcrate status` reports a missing binary
  or a stale version as drift. Its arguments change only with a new
  translation version.

## Considered options

- **Translate nothing; per-runtime registration in frontmatter.** DotCrate
  stays a file placer, but each hook author handles every runtime's
  payload, and a hook selected for a runtime the author never targeted
  installs and misbehaves. Rejected.
- **A schema of DotCrate's own.** Neutral, but every existing hook
  needs porting, and Claude needs translation from day one. Rejected.
- **Wrappers rendered at install time.** No `dotcrate` needed when hooks
  fire, and changes show up as drift, but translation code is
  generated per runtime and per shell, which is harder to test, and
  needs bash on Windows. Rejected.

## Consequences

- `dotcrate hook` starts the script, so `dotcrate` runs installed code. Nothing
  from `upstream/` runs during `fetch`, `lock`, `check` or `install`,
  so reviewing it before installing stays the gate. When hooks ship,
  the README's "never runs upstream code" becomes "the pipeline never
  runs upstream code; `dotcrate hook` runs installed hooks for the runtime
  when they fire", and `docs/architecture/vendoring-and-checks.md`
  changes with it.
- Every installed hook depends on the `dotcrate` binary. Removing it
  quietly disables them (Claude treats most failing hooks as
  non-blocking), so `dotcrate uninstall` comes first.
- Translation is security-relevant: a mistranslated deny disables a
  guard on every runtime at once. The deny path gets a test per
  runtime.
