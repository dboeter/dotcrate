# Selected-key settings: a `merge` operation kind

## Status

Accepted 2026-10-07 (design; not yet implemented). The design is in
`docs/plans/selected-key-settings.md`. This ADR amends these parts of
`docs/architecture/`:

- [planning.md §Records](../architecture/planning.md#records) and
  [core.md](../architecture/core.md) (install, uninstall, status): adds
  `merge`.
- [core.md §Validation](../architecture/core.md#validation): shared
  destinations; destination checks.
- [README.md §Invariants](../architecture/README.md#invariants): 4
  (hash-proven removal) and 6 (reapply changes nothing), applied per key.
- [README.md §Extending](../architecture/README.md#extending): grants an
  exception.

Superseded by [0004](0004-merge-detects-concurrent-runtime-writes.md)

## Context

Runtime settings files hold two kinds of key side by side. Some are
shared preferences that the repo should own. Others the runtime writes
during sessions. One `~/.claude/settings.json` in daily use has 52
top-level keys. Shared ones (`permissions`, `hooks`, `env`,
`statusLine`, `outputStyle`) sit next to keys the runtime writes
(`theme`, `model`, `effortLevel`, `enabledPlugins`, `tui`).

The v1 kinds can't manage a file like that:

- `render` owns the whole file. Every runtime write shows up as
  `DRIFTED`, and the next install backs up the file and discards the
  runtime's change. Uninstall proves ownership with a whole-file hash,
  which will almost never match on a file the runtime writes to, so
  uninstall ends up leaving the file in place every time.
- `seed` hands the file to the user after the first copy, so shared
  preferences stop being managed.

The growth-discipline rule says new component types become renderers
behind `render`. That doesn't work for settings. A `Renderer` receives
`(source, destination)` and returns bytes. It never sees install state,
so it can't know which keys it wrote last time and must now remove. The
semantics that have to change (state shape, prune, uninstall, status)
live in core, not in a renderer.

## Decision

1. **New operation kind `merge`.** Record:
   `merge|<owner>|<fragment>|<destination>|json`. The source is a JSON
   fragment that holds only the keys the repo owns. The argument names
   the format. `json` is the only value for now.
2. **Ownership unit: the owned path.** This is a JSON Pointer derived
   from the fragment. Objects recurse down to their leaves. A scalar or
   array is owned whole, so an owned array is replaced, never appended
   to. An empty object in the fragment is rejected.
3. **Per-key install state.** A `merge` entry records
   `keys: {<pointer>: {owner, hash}}` instead of a file hash. The hash
   covers the canonical encoding of the value DotCrate last wrote.
   Comparisons are always semantic, never byte equality of the file.
4. **Invariants 4 and 7, applied per key.** Prune and uninstall delete
   an owned key only when its recorded hash still matches. A drifted
   value is left in place and reported, and the whole file is backed up
   before any change. Reapplying an unchanged fragment writes nothing.
   Keys outside the owned set are never read for status, compared, or
   removed. The file itself is never deleted.
5. **Shared destinations.** Several `merge` records may target one
   destination when no owned path equals or prefixes another. This
   relaxes v1 §Validation ("two operations claiming one destination")
   for `merge` only. Mixing `merge` with `render` or `seed` on one
   destination still fails.
6. **Destination checks during validation.** For `merge`, validation
   reads the destination. Three conditions fail the whole plan before
   the first mutation:
   - the destination is a symlink, because an atomic rename would
     replace the link and cut its target out of the configuration;
   - the destination is not valid JSON or its root is not an object;
   - a segment of an owned path holds something other than an object.

   `dotcrate status` is the exception. It reports a new verdict,
   `INVALID <dest>`, and goes on reporting the rest, so diagnosis
   still works on a machine that isn't ready.
7. **Runtime paths stay in adapters** (invariant 9). The Claude adapter
   emits the record from an optional `settings:` field per runtime in
   `install.yml`. Core sees only the validated record.

## Considered options

- **A merge renderer behind `render`.** The renderer reads the
  destination and returns the merged bytes. Rejected: it can't remove
  keys dropped from the source, and status, prune, and uninstall would
  keep their whole-file semantics. They would report drift on every
  runtime write, and uninstall would never prove ownership.
- **A third `render` policy (`owned-keys`) in the argument field.**
  This follows the precedent of `local-generated`. Rejected: it changes
  the state shape and every lifecycle verb, so it is a new kind in
  everything but name, hidden behind a field that elsewhere only picks
  where a file may go.
- **Ownership that includes array entries** (`permissions.allow`
  entries, hook groups in `hooks.<Event>`). Deferred, not rejected. It
  needs an identity rule for entries and per-entry hashes. Owning whole
  arrays is the smallest model that keeps uninstall provable.
- **A separate settings file that the runtime never writes to**
  (managed or `--settings` layers), owned whole by `render`. Not chosen
  here. It depends on runtime-specific layering that hasn't been
  checked, and it does nothing for Codex `config.toml`. It can still be
  added later as an adapter choice that needs no core change.
- **Preserving formatting and key order.** Not needed for JSON: the
  file is strict JSON with no comments, and the runtime rewrites its
  layout anyway. Writes re-encode with sorted keys and two-space
  indentation.

## Consequences

- Core gains a second ownership model, with per-key state, prune,
  uninstall, and status. The estimate is about 300 lines plus tests,
  stdlib only. Install, uninstall, and status still go through the one
  core implementation (invariant 10).
- The state file schema grows: entries for `merge` destinations carry
  `keys`, not `hash`. Existing entries are unaffected.
- Owned arrays are all-or-nothing. When the runtime adds entries to an
  owned `permissions.allow`, status reports `DRIFTED` and the next
  install overwrites those entries after a backup.
- Each machine needs a manual handover first. Where Dotagents is installed,
  `~/.claude/settings.json` is a symlink into it. Until it is
  replaced by a regular file, `dotcrate install` and `dotcrate uninstall` refuse
  the whole plan there, skills included, once the `settings:` field is
  committed. Do the handover on every machine before that commit
  reaches it.
- A runtime write between the merge's read and its rename is lost
  (last writer wins). This is a documented limit: run install with no
  session open.
- Growth discipline still holds for everything else. Hooks, subagents,
  and commands remain renderers behind `render`. A hooks component that
  has to register in `settings.json` does so by owning `/hooks/...`
  through `merge`, not through a further kind.
