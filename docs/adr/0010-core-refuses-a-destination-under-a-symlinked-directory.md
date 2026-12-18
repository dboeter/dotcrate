---
status: accepted
---

# Core refuses a destination under a symlinked directory

Core validates a destination by its text: under `$HOME`, outside the
config directory. It does not look at the directories on the way. On a
machine where another installer had linked `~/.claude/agents` into its
own tree, `dotcrate install` wrote the file into that tree and `dotcrate
uninstall` deleted it there. Two installers then manage one path, which
the handover from Dotagents must rule out. So install and uninstall
check every existing directory between `$HOME` and each destination
before the first mutation, and a symlinked one fails the whole run,
naming the link and its target. `dotcrate status` reports the destination as
`INVALID` and goes on. A symlink at the destination itself is unchanged: `render`
replaces it with a regular file after a backup, and `merge` refuses it
(ADR 0003).

## Considered options

- **Resolve the links and check the resolved path** (still under
  `$HOME`, still outside the config directory). This allows a deliberate
  link, but another installer's tree under `$HOME` passes, and that is
  the case that prompted the decision.
- **Follow links, as today.** Nothing to build, and the write lands in a
  tree DotCrate does not own.
- **Warn and install.** A warning on every run of a setup the user
  chose is noise, and on a setup they did not choose it comes after the
  write.

## Consequences

- A user who links `~/.claude`, or a directory in it, into a dotfiles
  repository on purpose cannot install until that link is a real
  directory. There is no opt-out; add one when someone needs it.
- Every machine Dotagents set up needs the handover runbook before the
  first install that plans a destination under a linked directory.
- A stated destination that prune or uninstall would remove counts as
  a destination. Leaving it in place and dropping its state entry, as
  core does for a dropped settings file that fails its checks, would
  end DotCrate's ownership of a file it placed without anyone seeing it. So
  the run fails, and the handover fixes the link.
- `$HOME` itself is not checked: a user may reach their home through a
  link, and every destination is below it.
- Restore writes a destination, so it runs the same check.
- The check reads the filesystem, so it does not go in `Validate`,
  which reads no destination and which `Status` runs first. It goes in
  the gate that runs the `merge` destination checks at the start of
  install and uninstall, and status turns it into an `INVALID` verdict.
