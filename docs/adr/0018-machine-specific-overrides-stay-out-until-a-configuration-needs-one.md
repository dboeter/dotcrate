---
status: accepted
---

# Machine-specific overrides stay out until a configuration needs one

The central configuration vision allows machine-specific overrides "only
when a concrete configuration needs them, with explicit precedence".
Before the Dotagents cutover we checked whether one is needed now. None
is. The values that differ per machine are keys the runtime writes
for that machine, and DotCrate refuses to own them: project trust, hook
approvals, notices, agy's trusted workspaces and project. Those stay
with the runtime. A shared preference that one machine wants different,
such as the model, is left out of the fragment on purpose (below). So `dotcrate` gets no override mechanism yet. A config is shared as
is, and one machine's difference lives in the runtime's own keys, or in
a separate config directory for that machine.

## Decision

- `install.yml`, `settings:` fragments and instruction files apply the
  same way on every machine. There is no overlay file, no per-host key,
  and no environment substitution in fragments.
- A value that must differ per machine is left out of the fragment.
  The runtime keeps it as an unowned key, which status never reports.
- A machine that needs a different selection of components uses its own
  config directory (`DOTCRATE_CONFIG`). The install state is per machine, so
  switching configs prunes what the other one placed.
- We revisit this when a migrated configuration has a value that must be
  shared on most machines but differ on one, and leaving it out of the
  fragment would lose it. The design then has to fix the precedence (the
  override wins over the fragment, per owned path), where the override
  lives (outside the shared config, since git carries the config), and
  how status reports an overridden key.

## Considered options

- **An `install.local.yml` overlay, not committed.** It is the usual
  shape, but it splits the source of truth into a shared file and an
  invisible one. Review of the shared config would no longer tell what a
  machine installs. Deferred, not rejected: it is the first candidate
  when a need appears.
- **Environment variables in fragments (`${HOST}`).** This turns
  fragments into templates whose result depends on the shell that runs
  `dotcrate`, which breaks "the plan is the reviewed source". Rejected.
- **Per-host keys inside `install.yml`.** Every machine's name would sit
  in the shared file, and the planner would need to know which machine
  it runs on. Rejected while no configuration needs it.

## Consequences

- The cutover from Dotagents moves only values that are the same
  everywhere into fragments. A Dotagents value that differs per machine
  stays a runtime-owned key, or that machine keeps its own config.
- Status, the dry run and uninstall need no override rules.
