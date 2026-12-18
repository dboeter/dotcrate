---
status: accepted
---

# Restore writes a backup generation through core and leaves drift

Restoring a backup generation writes a runtime destination, so it is a
core mutation, `core.Restore`, and not a facade-side file copy. It takes
the machine lock, refuses a destination the install state does not name
or names as seeded, picks the generation by name from the destination's
own backups (never a path), backs up the current file when it differs,
and writes through a temp file and rename. It deliberately leaves the
install state alone: the recorded hash keeps naming what install wrote,
so the restored file reads `DRIFTED`, the next install replaces it (backed
up again), uninstall backs it up and leaves it, and `Adopt` can carry it
into an own component.

## Considered options

- **Record the restored bytes as installed.** Status would read `OK`
  against nothing the plan renders, uninstall would delete the restored
  file as owned, and `Adopt` would refuse it (its source-moved check
  compares the recorded hash with the render). Restore would become a
  second way to install.
- **Restore any path that has backups.** A destination uninstall left in
  place because it drifted keeps its backups but is no longer owned; DotCrate
  writes only destinations its install state proves it placed.
