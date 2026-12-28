---
status: accepted
---

# The dry run lists what changes, and --verbose adds the plan

[ADR 0014](0014-dotcrate-install-is-the-one-apply-verb-and-never-moves-a-pin.md)
made `dotcrate install --dry-run` print the plan: one line for every file that
DotCrate manages. With 75 components on three runtimes that was 433 lines, also
when nothing changed. A plan line does not say either whether its file exists or
what happens to it, and a file that install removes has no line.

The dry run now lists only what install would change: the files it creates,
replaces, removes or leaves behind, the settings keys it touches, and what stops
it. When that is nothing it prints `no changes`. `--verbose` prints the whole
plan before the list, with where each component comes from and why it is
selected.

`--explain`, which added that origin and reason to the plan, is gone. It names
its replacement and exits 2, as the verbs of ADR 0014 do. The rest of ADR 0014
stands: the dry run fetches nothing, and it fails when install would refuse.

## Considered options

- **Keep the plan, and list the changes below it.** The changes then stand
  between hundreds of lines and the standing warnings. Rejected.
- **Print only the plan lines that change.** They have no words for a removal,
  or for an edit that install overwrites. Rejected.
- **Keep the name `--explain`, or use `--debug`.** The flag now mostly adds
  lines, and people know `--verbose` for that. `--debug` suggests logs about
  DotCrate itself. Rejected.

## Consequences

The default output is for people and can change. A script uses
`dotcrate status --strict`, or the canonical plan lines of `--verbose`, which
end before the tab.
