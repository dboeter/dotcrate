---
status: accepted
---

# Selected-key merge in TOML edits the file in place; JSONC is not merged

A `merge` record owned keys of strict JSON files only. Codex keeps its
preferences in `~/.codex/config.toml`, next to tables Codex writes
itself: project trust, hook approvals, notices. Re-encoding that file
would drop the user's comments and layout. We add a second merge
format, `toml`, with the same ownership semantics as `json`. Core
decodes the file to compute the merge, and then edits only the lines of
the keys it owns, so every other byte stays as it was. We do not add a
JSONC format: OpenCode reads a strict `opencode.json` as well as
`opencode.jsonc`, so DotCrate merges into the strict file.

## Contract

- **Record.** `merge|<owner>|<fragment>|<destination>|toml`. The
  fragment is a TOML document. All merge records of one destination
  must share one format, or validation fails.
- **Key paths.** An owned path is a JSON Pointer over the decoded
  document, as for JSON: tables recurse, and every other value is a
  leaf owned whole (a scalar, an array, an array of tables, a date).
  The pointer, the overlap rule, the state entry, and the verdict lines
  are the same for both formats. Core holds no runtime path or key name.
- **Merge semantics.** These are unchanged: write when absent, adopt
  when equal, overwrite after a backup when the value differs and is not
  what DotCrate wrote (`OVERWROTE`), prune only unedited values, and remove
  the parents DotCrate created once they are empty (ADR 0015). Core runs one
  implementation over the decoded document for both formats.
- **Value comparison.** Two values are equal when their decoded values
  encode to the same canonical JSON. The exception is a value that holds
  a type only TOML has (a float, a date, a time or a datetime): it
  compares by its TOML text, behind a prefix that no JSON text has. So
  `1` and `1.0`, or a date and the string that spells it, differ. A
  retyped fragment value is therefore written, since a typed reader such
  as Codex's may reject the wrong type. `nan` and `inf` compare too.
  JSON values never hold those types, so JSON comparison and its
  recorded hashes stay as they were.
- **Writing.** JSON is re-encoded whole, as before. For TOML, core
  works out per owned path whether to set, add or delete it, and edits
  only those lines:
  - A changed value replaces the `key = value` span. The key as written
    and any trailing comment stay.
  - A new key goes after the last key of the table that holds it, as a
    dotted key relative to that table. When no such table exists, it
    goes under a new `[table]` header at the end of the file, or before
    the first header for a root key.
  - A deleted key loses its whole line. A table header DotCrate created goes
    once its table is empty.
  - Values are written inline: basic strings, integers, floats, bools,
    dates, arrays, and inline tables for an array of tables.
- **Refusals.** These come before any write, and status reports them as
  `INVALID`. A TOML destination that does not parse is refused, as
  malformed JSON is. So is an owned path whose parent the file defines
  as an inline table or an array of tables, since an in-place edit
  there would have to rewrite a value the runtime owns. The user moves
  that key into a plain table, or drops it from the fragment.
- **Uninstall and conflicts.** These are unchanged: the re-read before
  the rename, the backup, and the reports are the same for both formats.

## Considered options

- **Re-encode TOML whole, as for JSON.** Rejected. Every install would
  drop comments and reorder a file the user edits by hand. Codex also
  writes it, so a reformatted file would make every diff noisy.
- **A TOML library that round-trips comments.** None of the Go TOML
  libraries edits a document in place. go-toml v2's parser gives the
  byte span of each key and value, and that is all an in-place edit
  needs.
- **A JSONC format for OpenCode.** Rejected for now. Keeping comments
  in JSONC needs its own in-place editor, and OpenCode also reads strict
  JSON from `opencode.json`. A user who keeps comments in
  `opencode.jsonc` keeps that file. DotCrate owns keys in `opencode.json`,
  and a key that both files set takes the value of `opencode.jsonc`,
  which OpenCode loads last.

## Consequences

- A TOML install changes only owned lines, so `git diff` of a tracked
  `config.toml` shows only DotCrate's keys.
- New key lines follow DotCrate's layout (`key = value`, inline values), not
  the user's alignment.
- An `opencode.json` that holds comments is malformed JSON and is
  refused, as for any JSON destination.
