---
status: accepted
---

# The config directory is plain files; rig needs no git

A newcomer's config should not have to be a git repository. So `rig`
writes nothing inside the config directory: the shared skill index and
the per-config repo lock move under `~/.downhaul/`, the gitignore gate
on install goes away, and `rig init` neither runs `git init` nor
writes a `.gitignore`. `rig` finds the config itself (`$RIG_CONFIG`,
else the current directory when it holds a manifest, else
`os.UserConfigDir()/rig`), and `rig fetch`/`rig lock` print which pins
moved and which `upstream/` files were added, changed or removed.

## Consequences

- **The review gate is weaker without git.** The README calls reading
  `git diff upstream/` the only security gate. Without git, review
  means opening each file the change report lists; there is no content
  diff and no history to roll back to. Git stays the recommended way
  to keep a config, and git users keep `git diff`. A content diff in
  `rig` itself belongs to the TUI design (`docs/designs/tui-spec.md`).
- **The skill index is a managed render under `~/.downhaul/`.** It is
  tracked in install state and pruned like any other destination, so
  it stays inside the install-state contract that the skill-router
  design required of catalogs. The old in-repo entry is pruned by the
  next install.
- **One config per machine by default.** A second config is reached by
  `$RIG_CONFIG` or by running `rig` inside it. Install state was
  already machine-wide.

## Considered options

- **Keep outputs in the config directory and skip the gitignore check
  outside a git work tree.** Smaller, but the config directory keeps
  rig's clutter, and a later `git init` silently breaks validation
  until the user writes a `.gitignore`.
- **Split this repo into tool and config.** Still useful for the
  public launch, but it does not remove the git requirement.
