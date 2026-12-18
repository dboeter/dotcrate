# Runtime compatibility: what was observed

What each runtime did with files dotcrate installed, seen by running it.
The [runtime smoke tests](../guide.md#runtime-smoke-tests) produce these
results, each in a temporary `HOME` without a login.

## Results of 2026-12-17 on Linux

| Runtime | Version | Check | Outcome |
| --- | --- | --- | --- |
| Claude Code | 2.1.349 | agent definition, skill, settings | verified |
| Claude Code | 2.1.349 | hooks | verified |
| Codex | 0.177.4 | `AGENTS.md`, skill, agent role file, settings | verified |
| Codex | 0.177.4 | hooks | login unavailable: `codex exec` asks for a login before it runs any hook |
| Codex | 0.177.4 | override absent | verified: loads `AGENTS.md` |
| Codex | 0.177.4 | override empty (white space only) | verified: loads `AGENTS.md` |
| Codex | 0.177.4 | override effective | verified: loads `AGENTS.override.md`, not `AGENTS.md` |
| Codex | 0.177.4 | override unreadable | verified: loads `AGENTS.md` |
| OpenCode | 2.5.1 | agent definition, settings | verified |
| Pi | 1.4.0 | skill, settings | verified |
| Antigravity | 1.5.32 | agent definition | verified |
| Antigravity | 1.5.32 | hooks | login unavailable: agy runs no hook before its login |

A second run, with `PATH` holding neither `codex` nor `opencode`, reported
all their checks as `runtime unavailable` and none as verified.

`dotcrate status --runtimes` predicted each Codex override result from the
files alone, except for the unreadable one, where it says `failed`: it
cannot see whether the file holds text.

Not observed, because no runtime shows it offline: OpenCode's skills and
`AGENTS.md`, Pi's `AGENTS.md`, and agy's skills, rules and settings.

Freehand was added on 2026-12-18 and checked on Linux that day. Version
0.1.5: skill, `AGENTS.md`, settings and hooks verified.

## Codex versions compared

The Codex checks also ran on 2026-12-17 against other versions, installed
with npm into a temporary directory. The recordings are in
`cmd/dotcrate/testdata/runtime-observations/`.

| Check | 0.130.0 | 0.175.0 | 0.177.4 | 0.178.0 |
| --- | --- | --- | --- | --- |
| `AGENTS.md`, skill, settings | shown | shown | shown | shown |
| agent role file | **not shown** | shown | shown | shown |
| hooks | not run: no `--dangerously-bypass-hook-trust` | verified | login unavailable | login unavailable |
| override absent, empty or unreadable | loads `AGENTS.md` | same | same | same |
| override effective | loads `AGENTS.override.md` | same | same | same |

"Shown" means present in `codex debug prompt-input`. Codex 0.115.0 has no
such command, so nothing was observed for it.

## Decision: no pre-upgrade report

We built a prototype (`cmd/dotcrate/compat_test.go`) that compares two
recordings and calls each check `verified`, `changed` or `unknown`.
**We do not ship it as a command.** The reasons:

- **The report finds little to act on.** For the upgrade from 0.175.0 to
  0.178.0 it says five checks are verified, none changed, and hooks are
  unknown. The unknown one means Codex now asks for a login first. It says
  nothing about the hooks, and no change to the configuration follows from it.
- **It needs a recording of the new version.** Without one, every answer is
  `unknown`. Whoever makes the recording has already run the smoke tests,
  and those give the answer directly.
- **Recordings age fast.** npm got eight Codex releases between 9 and 15
  December 2026. Recordings shipped with dotcrate would mostly be missing
  the version a user asks about.

From 0.130.0 to 0.177.4 it did find a real change: the agent role file. That
shows the comparison works, but it spans months of releases.

Reconsider this when a runtime upgrade breaks an installed configuration
that a recording would have caught, or when CI records new versions by itself.

## Before you upgrade a runtime

Run the smoke checks against the new version first, without changing the
installed one. For Codex:

```sh
dir=$(mktemp -d)
npm install --prefix "$dir" --ignore-scripts @openai/codex@<version>
PATH="$dir/node_modules/.bin:$PATH" go test -tags smoke ./cmd/dotcrate \
  -run 'TestSmoke$/^Codex' -v -count=1 -timeout 30m
```

Run them again after an upgrade of a runtime, and after a change to an
adapter or a renderer. When a rule in a runtime's documentation changes,
also review the static check in its adapter.

These need a check by hand, because no smoke check covers them without a
login or at all:

- hooks in Codex 0.177.4 and later, and in Antigravity: start a session
  and see that the hook runs;
- OpenCode's skills and `AGENTS.md`, Pi's `AGENTS.md`, and agy's skills,
  rules and settings: ask the runtime in a session what it loaded;
- a custom `CODEX_HOME`, and instruction files inside a project.
