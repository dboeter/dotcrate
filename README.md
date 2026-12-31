<p align="center">
  <img src="docs/assets/banner.svg" alt="DotCrate: a dotfiles manager for AI coding agents" width="100%">
</p>

<p align="center">
  <a href="https://github.com/dboeter/dotcrate/actions/workflows/ci.yml"><img src="https://github.com/dboeter/dotcrate/actions/workflows/ci.yml/badge.svg?branch=main" alt="ci"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/go-1.27-00ADD8?logo=go&logoColor=white" alt="Go 1.27"></a>
  <img src="https://img.shields.io/badge/platforms-linux%20%7C%20macos%20%7C%20windows-2b5d80" alt="platforms: linux | macos | windows">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-3b7d4f" alt="license: MIT"></a>
  <a href=".golangci.yml"><img src="https://img.shields.io/badge/lint-golangci--lint-1f6feb" alt="lint: golangci-lint"></a>
  <a href="https://carvel.dev/vendir/"><img src="https://img.shields.io/badge/vendored%20with-vendir-ff7a1a" alt="vendored with vendir"></a>
</p>

**Your agent config in one place, installed into the runtimes you use.**

Coding runtimes like Claude Code, Codex, Antigravity, OpenCode, Pi and Freehand get better with
good skills, agent definitions, instructions and hooks. Over time those
pile up: some you wrote, some you copied from other people, each tool
with its own folder. DotCrate gives that setup a home. You keep it in
one directory, and `dotcrate` installs it into each runtime you choose.

## What DotCrate believes

**Your setup is something you write.** The config directory is the
source; what lands in each runtime is the output. You edit and review in
one place, then apply. A change reaches a runtime only when you apply
it, so what is installed is always what you chose.

**Borrow freely, and stay in control.** Other people write great
skills. DotCrate lets you take exactly the pieces you want from any
repository and keep them next to your own. Each borrowed piece is pinned
to an exact version. You read it, and approve that version, before it
reaches a runtime. Updates arrive when you ask for them, and DotCrate
shows you every file that changed.

**One setup for all your runtimes.** You describe once what goes where.
DotCrate shapes each piece for each runtime that supports it, so you can
switch tools or use several side by side from the same config.

**Changes you can trust.** `dotcrate uninstall` removes exactly what was
placed. Nothing you edited by hand is silently lost: it is backed up and
reported. DotCrate tells you when a runtime has drifted from your
config, and puts it back when you ask.

**Plain files you own.** Your config is an ordinary directory. Git is
optional; with it you also get history and a line-by-line view of every
borrowed change. DotCrate copies files and never runs the code it
borrows. The same config gives the same result on every machine.

## Quickstart

New here? [Try DotCrate in five minutes](docs/walkthrough.md): borrow one
skill, see what would change, install it into two runtimes and remove it
again, all in a directory that you throw away.

To use it for real, [download a release](docs/guide.md#release-archives) for
Linux, macOS or Windows, or build it with [Go](https://go.dev/dl/):
`go install github.com/dboeter/dotcrate/cmd/dotcrate@latest`. To borrow from
other repositories you also need git and
[vendir](https://github.com/carvel-dev/vendir/releases).

| Command | What it does |
| --- | --- |
| `dotcrate init` | creates your config in `~/.config/dotcrate` |
| `dotcrate add <git-url>` | shows what a repository offers |
| `dotcrate add <git-url> --pick <path>` | takes the pieces you want |
| `dotcrate review` | shows each new piece, for you to read and approve |
| `dotcrate install` | installs everything into your runtimes |
| `dotcrate status` | says what needs attention, or that all is in place |

Write your own skills in `skills/<name>/SKILL.md` and they install the
same way. Do your runtimes hold skills already? `dotcrate import` shows
them and brings the ones you choose into your config, one at a time
([Importing a component](docs/guide.md#importing-a-component)). For the ones
that you installed with `npx skills`, it prints the commands that get them from
their own repositories
([Coming from `npx skills`](docs/guide.md#coming-from-npx-skills)).

Prefer a screen to commands? Run `dotcrate` on its own for the
terminal interface, or `dotcrate-ui` for one in your browser. A release
holds both programs; with Go, install
`github.com/dboeter/dotcrate/cmd/dotcrate-ui@latest` as well.

The [user guide](docs/guide.md) covers every command, the layout of the
config directory, the security model, and which runtimes take which
pieces.

## Contributing

Contributions are welcome. This repository holds the tool only; personal
skills and configs live in your own config directory, never here.

```sh
git clone https://github.com/dboeter/dotcrate && cd dotcrate
git config core.hooksPath githooks
golangci-lint run
go test ./...
```

The `git config` line makes git run the linter and the tests before each commit.
You need Go 1.27 and [golangci-lint](https://golangci-lint.run/). Node
(see `web/.nvmrc`) is only needed when you change the browser interface
in `web/`. Run the checks that "Developing the page" in
[docs/architecture/gui.md](docs/architecture/gui.md) lists, and commit
the rebuilt `internal/ui/dist` with your change: the build output is
committed.

Before a structural change, read the relevant page in
[docs/architecture/](docs/architecture/README.md) and the decisions in
[docs/adr/](docs/adr/); [ADR 0019](docs/adr/0019-dotcrate-and-dotagents.md)
explains the names. [GLOSSARY.md](GLOSSARY.md) fixes the vocabulary.
When a change alters behaviour that a doc describes, update the doc in
the same change. Proposals for work not yet built live in
[docs/plans/](docs/plans/).

Found a security problem? [SECURITY.md](SECURITY.md) says how to report it.

## License

DotCrate is available under the [MIT License](LICENSE). The released programs
also contain software and fonts of others;
[THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES) holds their licences.
