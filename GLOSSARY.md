# Glossary

DotCrate's working vocabulary. Docs, code, and commits use these terms;
never the bare word "agent" where one of them is meant. Naming rationale:
[ADR 0019](docs/adr/0019-dotcrate-and-dotagents.md).

- **Agent config manager**: the product description of DotCrate. It is
  the one sanctioned use of the word "agent" besides "agent definition".
- **Runtime**: a tool that consumes installed configuration (Claude Code,
  Codex, Antigravity, OpenCode, Pi, Freehand).
- **Component**: a unit of distributable configuration. Each has a
  component type: skill, agent definition, or hook.
- **Skill**: a component type; a directory `skills/<name>/` holding
  `SKILL.md` (YAML key `skills`, Go constant `components.Skill`).
- **Agent definition**: a component type; one file `agents/<name>.md` with
  `name` and `description` frontmatter (directory `agents/`, YAML key
  `agents`, Go constant `components.Agent`). Prose says "agent definition".
- **Include list**: a runtime's selection of one component type in
  `install.yml`: `all`, `all` minus `exclude`, or a literal list of
  installed names.
- **Preset**: a skill include list with a name, under `presets:` in
  `install.yml`. A runtime uses it with `preset:<name>`, and several
  runtimes can share it ([ADR 0022](docs/adr/0022-a-preset-names-one-skill-selection-that-runtimes-share.md)).
- **Own list**: an include list written at the runtime itself, not taken
  from a preset.
- **Tag**: the person's own word for what a component is for, kept in
  `tags.yml`. It helps to find components and never selects, approves or
  installs one ([ADR 0023](docs/adr/0023-tags-are-finding-aids-in-their-own-file.md)).
- **Adapter**: one runtime's planner. It owns that runtime's paths and
  component selection, and it plans without ever mutating anything.
- **Core**: validates and applies plans. It owns all mutation and holds
  no runtime-specific paths.
- **Plan**: the ordered, validated list of desired filesystem operations.
- **Managed artifact**: a destination whose lifecycle DotCrate owns
  after installing it.
- **Seeded file**: copied only when absent, then user-owned forever.
- **Settings fragment**: a JSON or TOML file in the config holding only
  the keys of a runtime's settings file the config owns (`settings:` in
  `install.yml`). It becomes a `merge` record.
- **Hook component**: a directory `hooks/<name>/` with a `HOOK.md` and
  the scripts it calls. Its frontmatter holds `description`,
  `requires`, and one **block** per runtime: what that runtime documents
  as the value of its `hooks` key, with `{dir}` for the component's
  installed directory. A hook component with no block is a **library**:
  its files install and nothing is registered.
- **Hook registration**: the `hooks` entries dotcrate writes into a runtime's
  settings file from the blocks of every selected hook, one `merge`
  record per runtime, built by that runtime's renderer (`claude-hooks`).
- **Instruction file**: the file a runtime reads as standing
  instructions (`~/.claude/CLAUDE.md`). `instructions:` in `install.yml`
  names one config file, or an ordered list of them composed into one,
  installed whole there as a `render` record.
- **Owned path**: a JSON Pointer to one leaf (a scalar or an array,
  owned whole) of a settings fragment. A `merge` record owns, compares,
  and removes owned paths, never the rest of the file.
- **Created parent**: an object a `merge` record created to hold an
  owned path. State records it, and a delete of owned paths (a dropped
  path, prune, or uninstall) that leaves it empty removes it (ADR 0015).
- **Secret-shaped destination**: a destination where runtimes and tools
  keep credentials, auth, caches, sessions or history. Core refuses to
  write one (`internal/core/secret.go`).
- **Upstream / source**: a third-party repository vendored under
  `upstream/<source>/`.
- **Config directory**: the plain directory holding `skills/`, `agents/`,
  `hooks/`, `upstream/`, the manifests and the lock; git is optional. Code calls
  it the repo (`plan.Config.RepoRoot`). `dotcrate` writes no state or output
  into it; only config files change (init, update, install's fetch, add, import, review, a
  facade save, adopt or tag).
- **Facade**: `internal/app`, the API every interface drives.
- **Adopt**: copy an installed file of an own component that was edited
  in the runtime back over its source in the config directory, undoing
  an override rename. Refused when the source changed since install.
- **Backup generation**: one prior version of a destination, kept under
  `~/.dotcrate/backups/`, five per destination. **Restore** writes one
  back over the destination; it then reads `DRIFTED` until install or
  adopt.
- **Inventory**: the facade's read-only report of what stands at the
  runtimes' known configuration paths, and of what DotCrate placed there.
- **Import**: copy one component from a runtime's directory, or a skill
  from the common directory, into the config as an own component. It
  starts from a preview and never installs. **Variant**: the copies of
  one component whose whole trees are equal.
- **Common directory**: `~/.agents/skills`. Several runtimes read it, and
  other installers keep their copies there. DotCrate reads it for an
  import and never installs into it. The commands call it `common`.
- **Handover**: replace another installer's link by a real directory, so
  that DotCrate may manage what is there.
- **Staged edit / draft**: a manifest change held in memory by the
  facade, recomposed and checked but not yet saved.
- **Candidate**: a component found in a remote repository that `dotcrate add`
  browsed but has not vendored yet.
- **Approval / ledger**: `dotcrate review` approves a vendored component's
  **digest**, a SHA-256 over its files as they are in `upstream/`, by
  appending a line to the ledger `dotcrate.vetted` in the config
  directory. Install refuses a selected vendored component whose digest
  the ledger does not hold (ADR 0012).
- **Source history**: the record of what each change of a source did on this
  machine and why, kept under `~/.dotcrate/source-history/` (ADR 0020). It
  explains and authorizes nothing: the ledger approves and the lock pins.
- **Postponement**: the decision to put off one proposed revision of a
  source, kept in the source history. It changes no pin, approval or runtime
  file, and a check that finds the same revision again reports it as
  postponed.
- **Return**: move a source back to an earlier revision that the source
  history names. DotCrate stages the exact commit and applies it as any
  update, with the same checks and approvals. Not a **restore**, which writes
  one backup generation back and leaves drift.
- **Upstream snapshot**: a source's tree as it was before the last sync
  that changed it, kept under `~/.dotcrate/upstream-snapshots/`.
