---
status: accepted
---

# Hooks run through an interpreter; DotCrate writes no executable bit

A hook component can ship scripts, and could ship native binaries. Core
writes every placed file with mode 0644 and no executable bit, and ADR
0011 already refuses a `command` that starts with `{dir}`, so a command
must name its interpreter (`bash "{dir}/guard.sh"`). We keep that rule
and make it complete. Hooks stay interpreter-invoked only. `dotcrate check`
blocks a native executable (an ELF, Mach-O or PE file) inside a hook
component, because nothing could run it, and the hook would fail on
every event. Other binary data in a hook still only warns.

## Considered options

- **Model the executable bit in plan records.** A `render` record would
  carry a mode, core would write it, and status would compare it. That
  adds a field to the record line, a per-platform meaning (Windows has
  no such bit), and a new kind of drift (a mode change) for every
  component, all to run native code that review cannot read. Rejected.
- **Let a command start with `{dir}` and set the bit only for that
  file.** That is the same record change with a narrower trigger, and
  it would also make `dotcrate` decide which file is a program. Rejected.
- **Allow native binaries through an interpreter trick** (a loader, or
  `sh -c` around a copy that gets `chmod +x` at run time). A hook that
  changes its own files at run time defeats install-state drift
  detection. Rejected; the check cannot catch every trick, but it
  blocks the plain case.

## Consequences

- A hook written for Dotagents that calls a compiled helper needs a
  script instead, or it stays with Dotagents until one exists.
- The security story stays as the guide states it: `dotcrate` places readable
  scripts, and review reads them. A native binary would have been
  unreadable in review.
- Core is unchanged: `TestRenderWritesNoExecutableBit` pins the mode,
  and `TestNativeExecutableInAHookFailsJunk` pins the check.
