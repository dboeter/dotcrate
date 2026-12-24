# DotCrate

Agent config manager: one tool that holds own plus selectively vendored
components and installs them into the runtimes the user selects, via the
`dotcrate` CLI (Go) and its browser interface `dotcrate-ui`. It ships skills to
every runtime, and where the runtime takes them agent definitions, the
instruction file, hooks, and (Claude Code) selected settings keys.

## Where knowledge lives

- `GLOSSARY.md` — vocabulary.
- `docs/guide.md` — the user guide: commands, config layout, trust
  boundary, platforms, supported runtimes. `README.md` holds only the
  intent, quickstart and contributing; keep technical detail out of it.
- `docs/walkthrough.md` — the five-minute trial for a newcomer, which borrows
  from the separate repository `dboeter/dotcrate-example`.
  `TestWalkthrough` runs its `dotcrate` commands, so keep its ```` ```sh ````
  blocks the same on every platform.
- `docs/architecture/` — the built system: layout, pipeline,
  invariants, failure matrix (`README.md`), then vendoring and checks,
  planning, core, facade, tui, gui. Read the relevant doc before any structural or design
  decision.
- `docs/releasing.md` — how a maintainer rehearses and makes a release, and how
  to update `THIRD_PARTY_NOTICES` after a dependency change.
- `docs/adr/` — decisions. 0019 = names (DotCrate, `dotcrate`), 0001 = the naming rule (flavour on
  nouns, plain verbs on commands).
- `docs/plans/` — designs for work not yet built.

## Hard rules

- The repo holds the tool only. Personal components and manifests
  (`install.yml`, `sources.yml`, `skills/`, `hooks/`, `upstream/`) live in
  the config directory, by default `~/.config/dotcrate`. Never add
  them here.
- A config's `upstream/` is machine-managed (vendir) — never hand-edit it.
  Every transform happens at install time, never in `upstream/`.
- Adapters plan; only `internal/core` mutates, through validated plan
  records. Runtime-specific paths never enter core.
- Vocabulary per `GLOSSARY.md`: runtime, component, adapter, core, plan —
  never the bare word "agent" where one of those is meant.

## Commands

- `golangci-lint run` (vet + staticcheck + errcheck + gocyclo) and `go test ./...`
  must pass before commit. `go test -tags smoke ./cmd/dotcrate -run Smoke -count=1 -v -timeout 30m`
  runs the opt-in runtime smoke tests against the runtimes on `PATH`
  (`docs/guide.md`, Runtime smoke tests).
- A function's cyclomatic complexity stays at 20 or lower: gocyclo for Go
  (tests excepted), ESLint in `web/`. `.golangci.yml` names the older Go
  functions above it. Remove an entry when you simplify its function; never
  add one.
- `dotcrate` verbs: init / add / import / update / review / check / install / uninstall / status /
  tui (bare `dotcrate` on a terminal) —
  table in `docs/guide.md`, pipeline in `docs/architecture/README.md`.
- `dotcrate-ui [--no-open]`: the GUI, a second binary (`cmd/dotcrate-ui`,
  `docs/architecture/gui.md`). Its frontend is `web/`; after a change
  there, run in `web/`: `npm run typecheck`, `npm run lint`, `npm test`,
  `npm run e2e`, and `npm run build`, and commit `internal/ui/dist`.

## Code owners
This codebase is yours: what it's for and how it's built are your call, and you'll keep building on it.

## Communicating clearly
Write for an intelligent but low-context reader. The person reading has not seen your tool calls, your reasoning or the files you opened, and may be switching in from other work. Messages should generally be self-contained: the reader should understand what you mean without having to dig for other context. Put the key points in the first few sentences. Practice progressive disclosure in your sentence order, and do not use undefined references and ideas in line 1 that won't make sense until the reader reaches line 12.

Use plain words, and write in clear, understandable full sentences. Do not use a term or abbreviation that you made up during the work. Say what the thing is in a way any reader would understand. Write mostly in the style of ASD-STE100 Simplified Technical English: short sentences, one idea per sentence, active voice, and consistently using the same word for the same thing. Use a paragraph of flowing prose where ideas connect, and keep bullets for lists of separate items. Leave out unnecessary details unless the reader asks and practice concision, but do ensure that your messages have the key context. Aim to make your user-facing text as human-readable and clear as possible.