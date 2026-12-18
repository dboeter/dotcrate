---
status: accepted
---

# A hook registers in each runtime's own format

Supersedes [0008](0008-hooks-are-translated-from-claude-code-s-schema-by-dotcrate-hook.md).

Runtimes disagree on hook event names, on the tool names a matcher
uses, and on the JSON a hook reads and answers. ADR 0008 bridged that
with a canonical schema and a `dotcrate hook` subcommand that every
registration called, so DotCrate ran on every tool call and translated
payloads both ways. That made DotCrate a run-time dependency of every hook
and a translation table for every runtime, which the vision rules out
as a universal runtime feature language. Instead, a hook component's
`HOOK.md` holds one registration block per runtime, written in that
runtime's own format. DotCrate replaces `{dir}` with the installed directory,
merges the blocks into the runtime's settings, and does nothing when the
hook fires. Selecting a hook for a runtime it has no block for fails the
plan. Design: `docs/plans/agent-config-manager.md` §D6.

## Considered options

- **Translate from Claude Code's schema with `dotcrate hook` (ADR 0008).**
  One block serves every runtime, but DotCrate starts installed code on every
  tool call, every hook breaks when the `dotcrate` binary moves or changes
  version, and a mistranslated deny disables a guard on every runtime at
  once. Rejected.
- **Wrappers rendered at install time.** No `dotcrate` at run time, but still
  translation, generated per runtime and per shell. Rejected.

## Consequences

- `dotcrate` still never runs upstream code, and the README's trust boundary
  stands as written.
- A hook works on a second runtime only when its author writes and tests
  a second block. That is the price of not pretending scripts are
  portable.
- DotCrate checks a block's shape, the files it names, and its event names
  against the adapter's list of the runtime's documented events, so an
  unsupported event fails before mutation. Matchers, payloads and exit
  codes are the author's, stated by writing the block.
- No executable bit: a command names its interpreter, and core keeps
  writing files without one.
