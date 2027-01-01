# User guide

How to set up and use DotCrate day to day. For how it is built, see
[docs/architecture/](architecture/README.md); for the words it uses,
[GLOSSARY.md](../GLOSSARY.md); for the names,
[ADR 0019](adr/0019-dotcrate-and-dotagents.md).

## Install and first run

You need `dotcrate`, from a [release archive](#release-archives) or built with Go
as below, and [vendir](https://github.com/carvel-dev/vendir/releases)
once you vendor something. Install `dotcrate` on its own; your config is a
plain directory of your own, not a clone of this repo.

```sh
go install github.com/dboeter/dotcrate/cmd/dotcrate@latest
dotcrate init
dotcrate install
```

`init` writes `~/.config/dotcrate`: empty `skills/`, `agents/` and `hooks/`,
`sources.yml` and `install.yml`. This first `install` places no component yet.

`install.yml` targets the runtimes `dotcrate init` found in your home
directory; the others are listed as comments. Add a skill of your own as
`skills/<name>/SKILL.md` or an agent definition as `agents/<name>.md`, or
vendor one: `dotcrate add <git-url>` lists what the repository holds, and
`dotcrate add <git-url> --pick <path>` writes `sources.yml`, pins the commit,
and fetches it. `dotcrate review` shows each new component and approves it, then
`dotcrate install` installs. Bare `dotcrate add` lists your sources;
`dotcrate add <source>` browses one again to vendor more from it. Update
`dotcrate` the way you installed it; that never touches your config.

`dotcrate` writes nothing into the config directory, so git is optional. It is
still the recommended way to keep one: `git init` in it gives you history
and `git diff upstream/` for reviewing upstream changes. To keep the
config somewhere else, run `dotcrate init <dir>` and either run `dotcrate` from
that directory or set `DOTCRATE_CONFIG=<dir>`.

Which config a command uses: `$DOTCRATE_CONFIG` if set, else the current
directory if it holds an `install.yml` or `sources.yml`, else
`~/.config/dotcrate`. On Windows that last one is `%AppData%\dotcrate`; on Linux
and macOS it is `$XDG_CONFIG_HOME/dotcrate` if you set that variable.
This repo holds only the tool: no `install.yml`, so running `dotcrate`
inside a clone uses `~/.config/dotcrate`. Personal components never go in
the repo. The maintainer keeps theirs in a separate, private repository.
`dotcrate init` gives you an empty config of your own. A machine holds one installed config at a
time: `dotcrate install` from another config removes what the previous one
placed.

### Coming from `npx skills`

[`npx skills`](https://github.com/vercel-labs/skills) keeps a list of the skills
that it installed for your user account (its option `-g`), with the repository of
each. DotCrate reads that list, so it can get the same skills from the same place:

1. Run `dotcrate import`. It names one `dotcrate add` command for each
   repository. Run those. They get the newest version, which can be newer than
   your copy.
2. Run `dotcrate review`, and read and approve each skill.
3. Run `dotcrate import` again. It now names an `npx skills remove` command
   for the skills that your config has. Run that too. It deletes its copies of
   them and the links to those, so your runtimes miss these skills until the next
   step. While something else would stop that step, such as a skill to approve,
   the listing names that instead of the command.
4. Run `dotcrate install`. It puts a copy in each runtime that you selected.
   A skill that `install.yml` selects for no runtime would not come back, so
   step 3 names it and leaves it out of the command.

`npx skills` supports many more runtimes than DotCrate, and step 3 takes the
skills away from all of them. If you also use one that DotCrate does not install
into, such as Cursor, keep `npx skills` for the skills that you need there, and do
not add those to your config.

Do not skip step 3. DotCrate refuses to install over the links of `npx skills`.
Codex, OpenCode and Pi also read `~/.agents/skills` themselves, so a skill that
stays there shows up twice.

Some skills cannot come from a repository. One that came from a directory on your
computer gets no `dotcrate add` command. And when a repository has dropped a skill
since, `dotcrate add` names it, and you leave it out of the command. Import your
own copy of such a skill between steps 2 and 3: `dotcrate import skills/<name>`
([Importing a component](#importing-a-component)). It is then your own: DotCrate
asks for no review of it and never updates it.

If your copy differs from what your config has, or DotCrate could not read it,
step 3 says so and gives a separate command for it. Save the copy first if you
changed it yourself, because `npx skills remove` can delete it. Step 3 also
names the skills directories that DotCrate did not read, such as one behind a
link. Look there yourself first.

Skills that `npx skills` installed in a project, without `-g`, stay as they are.
DotCrate manages only your user account.

### Coming from another installer

Two installers must never manage one path. DotCrate stops, before it writes
anything, when a directory on the way to a destination is a symlink, or when a
settings file is one. `dotcrate import` lists the links that are in the way. To
move over:

1. Put the component in your config. If a runtime has a real copy of it, or a
   link to a copy in `~/.agents/skills`, use
   [`dotcrate import`](#importing-a-component). If it has another link, copy the
   component by hand from where the link leads. Compare the whole directory, not
   only `SKILL.md`.
2. Remove it from the other installer's list, so that its next run does not link
   it again.
3. Replace the link by a real copy. Make the copy on the same disk first. With
   GNU `mv` 9.5 or newer the swap is one step, so an open session never misses a
   file:

   ```sh
   cp -a ~/.config/dotcrate/skills/<name> ~/<name>.new
   mv --exchange -T ~/<name>.new ~/.claude/skills/<name>
   ```

   `~/<name>.new` is now the old link. Keep it as the way back. Without that
   `mv`, as on macOS, the swap takes two steps, and `~/<name>.old` is the link:

   ```sh
   mv ~/.claude/skills/<name> ~/<name>.old
   mv ~/<name>.new ~/.claude/skills/<name>
   ```

4. Run `dotcrate install --dry-run`, then `dotcrate install`. Equal files are
   taken over without a write, and others are backed up first. The dry run names
   both.

Look for these before you remove the old installer:

- **Things with no component type**, such as a status line script, themes and
  commands in `~/.local/bin`. Keep them as links that you make yourself.
- **Skills that other tools placed through a link of the old installer.** They can
  exist only in its checkout.
- **Hooks of other tools** on an event that your config also uses. Add them to
  your config as a component, or install removes them.
- **Its own uninstall command.** It can remove more than you moved, and put old
  backups back.

[Handover](architecture/core.md#recovery) has the commands for directories and
settings files.

### Importing a component

`dotcrate import` brings skills, agent definitions and hook components that
already stand in a runtime's directory into your config, one at a time. The first
of these commands lists what is there and what differs, and the second shows a
preview. Only the last one writes, and it writes only to the config:

```sh
dotcrate import
dotcrate import skills/<name> --from claude
dotcrate import skills/<name> --from claude --apply <ID from the preview>
```

An import looks at the directories that DotCrate itself installs into
([Supported today](#supported-today)), and at `~/.agents/skills`, which it calls
`common`. Several runtimes read that one, and other installers keep their copies
there. Skills in other places that a runtime reads, such as `~/.gemini/skills`,
are not listed. Copy those into your config by hand.

The listing names each component that you can import, and where its copies are.
A `≠` stands between copies that differ, or that DotCrate cannot compare because
one is a link or cannot be read. Such a component needs `--from`, with the name
of a runtime or `common`. Skills that `npx skills` installed have a part of their
own ([Coming from `npx skills`](#coming-from-npx-skills)). What you cannot import
is only counted. `-v` names that too, with every path, whose it is and what
differs, also when that is only that a file is executable.

The preview has two parts:

1. **`import`** is what the import copies, and to where. It never changes
   `install.yml`.
2. **`install`** is what the next `dotcrate install` then does in your runtimes. It
   manages equal files without a write, and replaces others after a backup. It
   deletes files that an earlier install placed and that nothing selects any
   more. For a hook, the preview also names the settings file and each event, and
   says when the hook of another tool is replaced. An entry that equals the
   planned one becomes DotCrate's without a write, so `dotcrate uninstall` then
   removes it. If no runtime selects the component, this part says what to add to
   `install.yml`. It comes from the same plan and checks as the install, so it
   also counts what waits for an install already.

When something would block that install, the preview starts with it, marked `✗`.
Often that is a link of another installer. Install then refuses to run until you
replace that link (step 3 above) or leave the component out for that runtime.
`-v` adds each file, what stays as it is, and how to undo it.

To work this out, the preview copies the component to the system's temporary
directory and deletes that copy at the end, also when you stop the command. Only
a killed process leaves it there, as `dotcrate-import-*`; you can delete it.

The ID stands for exactly that preview. If a file, its owner, a link or your
selection changes before you apply it, the import stops and you preview again.
After an interruption, run the same command again: nothing is half imported.

**Undo before an install:** delete the component from the config. No runtime has
changed.

**Undo after an install:** the paths are DotCrate's now, so both `uninstall` and
an install without the component remove them. To keep them:

1. Copy `~/.config/dotcrate/skills/<name>` to a place outside the config.
2. Delete it from the config. If a list in `install.yml` names it, take the name
   out.
3. Run `dotcrate install`. It removes the files that it manages.
4. Put your copy back in the runtimes' directories.

Files that install replaced are under `~/.dotcrate/backups/`.

An import refuses, with the reason:

- a link: it follows none, but it can take the copy in `~/.agents/skills` that a
  link leads to;
- a component that holds a file named like a credential (`.npmrc`, `id_rsa`,
  `.env` and its variants except `.env.example`, and the like), or a cache or
  `.git`; move that out of it first;
- an agent definition in the form of Codex, OpenCode or Antigravity; write
  `agents/<name>.md` yourself. When Claude Code has it too, `--from claude` takes
  that one, and the preview names the keys that the others would lose;
- a copy that DotCrate placed, whole or in part;
- a name for which the config has other content: it never overwrites;
- a file name that holds `|` or a line break.

DotCrate refuses files that are named like a secret, but it does not look for
secrets inside a file. An imported component is your own, so `dotcrate review`
does not ask about it. Read it before you install it, above all when you did not
write it.

## Release archives

A release holds `dotcrate` and `dotcrate-ui` as ready programs, so you need
neither Go nor Node. There is an archive for Linux and one for Windows, both for
64-bit Intel and AMD computers. For macOS 13 and newer there are two: `arm64` for
Apple silicon and `amd64` for Intel. New to DotCrate? The
[walkthrough](walkthrough.md) tries it in a throwaway directory first. The
archive also holds DotCrate's licence, `LICENSE`, and the licences of the
software and fonts inside the programs, `THIRD_PARTY_NOTICES`.

### Install a release

1. Install [git](https://git-scm.com/downloads) if you want to borrow from other
   repositories.
2. Download the archive for your system and `SHA256SUMS` from the
   [releases page](https://github.com/dboeter/dotcrate/releases), compare the
   checksum, and unpack. Step 1 of the [walkthrough](walkthrough.md) has the
   commands, for [vendir](https://github.com/carvel-dev/vendir/releases) too.
   Do not use a file whose checksum differs.
3. Put the programs in a directory on your `PATH`.

On Linux, in the directory with the downloads. `~/.local/bin` is on the `PATH`
of most distributions; if you had to create it, sign in again:

```bash
tag=v0.4.0
mkdir -p ~/.local/bin
tar -xzf "dotcrate_${tag}_linux_amd64.tar.gz" -C ~/.local/bin dotcrate dotcrate-ui
install -m 755 vendir-linux-amd64 ~/.local/bin/vendir
```

On macOS, in the directory with the downloads. The last line adds `~/.local/bin`
to your `PATH`; leave it out if that directory is there already. Open a new
terminal after it:

```bash
tag=v0.4.0
arch=amd64; if [ "$(uname -m)" = arm64 ]; then arch=arm64; fi
mkdir -p ~/.local/bin
tar -xzf "dotcrate_${tag}_macos_${arch}.tar.gz" -C ~/.local/bin dotcrate dotcrate-ui
install -m 755 "vendir-darwin-${arch}" ~/.local/bin/vendir
echo 'export PATH="$HOME/.local/bin:$PATH"' >>~/.zprofile
```

The programs are not signed by Apple. macOS lets you start them when you
downloaded them with `curl`, as the walkthrough does. A browser marks a download,
and macOS then refuses to start the program. If that happens, compare the
checksum of the download first, then remove the mark:
`xattr -d com.apple.quarantine <program>`.

On Windows, in PowerShell. The last two lines add the directory to your `PATH` if
it is not there yet; open a new window after them:

```powershell
$tag = 'v0.4.0'
$dir = "$env:LOCALAPPDATA\Programs\dotcrate"
Expand-Archive -Force "dotcrate_${tag}_windows_amd64.zip" $dir
Copy-Item vendir-windows-amd64.exe "$dir\vendir.exe"
$path = @([Environment]::GetEnvironmentVariable('Path', 'User') -split ';' -ne '')
if ($path -notcontains $dir) { [Environment]::SetEnvironmentVariable('Path', ($path + $dir) -join ';', 'User') }
```

Check with `dotcrate --version`, then go on with `dotcrate init` as in
[Install and first run](#install-and-first-run).

### Upgrade

Stop `dotcrate-ui` and the terminal interface. Download and check the new
archive, then unpack it over the old programs with the same command. Keep the
old archive. An upgrade changes only the two programs: your config, pins,
approvals and installed files stay as they are.

Then run `dotcrate --version` and `dotcrate status`. A new version can plan
something differently, so look at `dotcrate install --dry-run` before you
install. To upgrade a borrowed skill, use `dotcrate update` instead.

### Recover

- **The new version does not work for you.** Unpack the archive of the old
  version over it, then run `dotcrate status`. The old version uses the same
  config and records. Read the release notes first: they say when that is not
  possible.
- **An installed file was changed or deleted.** `dotcrate status` names it, and
  `dotcrate install` puts it back.
- **You want the version that `install` replaced.** DotCrate keeps the five
  newest copies of each file it replaced in `~/.dotcrate/backups/`. In the
  terminal interface, open Status, pick a copy with `[` or `]`, and press `b`.
  You can also copy the file by hand.
- **The computer is new, or `~/.dotcrate` is lost.** Put your config directory
  back, from git or from your own backup, and run `dotcrate install`. The config
  holds the borrowed files and your approvals, so this needs no network. A lost
  `~/.dotcrate` also loses the backups in it.
- **You copied or renamed your home directory.** Run `dotcrate install` in the new
  place, because your runtimes call hooks by their full path. It changes only the
  files there, never those of the original. Backups from before stay in
  `~/.dotcrate/backups/` under the old path, so copy one back by hand if you need
  it. Do not run v0.3.0 or older in a copy: it deletes the files that DotCrate
  placed in the original.
- **`dotcrate` refuses to run because of a damaged file or a link.**
  Where the message does not say what to do,
  [Recovery](architecture/core.md#recovery) has the steps.

### Uninstall

1. Run `dotcrate uninstall`. It removes the files and settings keys that
   DotCrate placed, and nothing else. A file that you edited stays, and the
   command names it. A file that `install` replaced does not come back by
   itself: its copy is in `~/.dotcrate/backups/`.
2. Delete the programs `dotcrate`, `dotcrate-ui` and `vendir` from the directory
   where you put them.
3. Delete `~/.dotcrate` and your config directory if you do not need them again.
   The first holds the backups, the second everything you wrote and approved.

To remove one borrowed skill and keep the rest, exclude it for each runtime in
`install.yml`, and run `dotcrate install`:

```yaml
runtimes:
  claude:
    skills: {all: true, exclude: [commit-message]}
```

## Commands

| Command | Does |
| --- | --- |
| `dotcrate init [dir]` | scaffold an empty config in `dir`, else `$DOTCRATE_CONFIG`, else `~/.config/dotcrate`, targeting the runtimes found under `HOME`; says how the other commands come to use it when they would take another config here; refuses if a config, or a part of one such as `skills/`, is already there |
| `dotcrate add [<git-url>\|<source>]` | bare: list the sources added so far; with a URL, list a repository's skills, agent definitions and hook components (any depth; a hook is a directory holding `HOOK.md`); with a source name, browse that source again at its pin, and only count what you have already; with `--pick` (paths or names, comma-separated), vendor them at the browsed commit, and name what was added, what of it no runtime selects yet, the errors that the config has then (exit 1, the source still added) and, as `update` does, each source that it removed; picks that fit an existing source extend it; on a terminal without `--pick` it opens the TUI to pick, and then names what that added; `--ref`, `--name` |
| `dotcrate import [<type>/<name>]` | bare: list the skills, agent definitions and hook components that you can import from the runtimes' directories and from `~/.agents/skills`, with where their copies are, and the commands that bring over what [`npx skills`](#coming-from-npx-skills) installed; with a component: preview copying it into the config, without writing; `--from <runtime>` (or `--from common`, for `~/.agents/skills`) chooses between copies that differ; `--apply <ID>` copies exactly what the preview with that ID showed (exit 1 when that brings a check error, the component still imported); never installs, never changes `install.yml` ([Importing a component](#importing-a-component)) |
| `dotcrate update [<source>] [--ref R] [--note <reason>]` | resolve refs, write `dotcrate.lock` and sync `upstream/` (the only command that moves an existing pin; `dotcrate add` only adds new ones); names the pins that moved, the components that changed and each source that it removed because `sources.yml` no longer has it, with `-v` also the files; with a source, only that source's pin moves; `--ref` first writes `R` as the source's ref in `sources.yml` (put back if the sync fails); a source needs an existing `dotcrate.lock`; `--note` keeps your reason in the source history |
| `dotcrate history [<source>]` | list the recorded changes of a source, or of every source, newest first: the pins before and after, the changed components, how the run ended and your reason, with `-v` also what you approved in the same run ([Source history](#source-history)) |
| `dotcrate review [<type>/<name>]` | show each selected vendored component that `dotcrate.vetted` does not approve (check's findings, its diff since the last approved snapshot, with `-v` its digest) and, on a terminal, approve it one `y` at a time; off a terminal it shows and approves nothing; one that can never be approved, since it holds a link for example, is named with the reason; exit 1 when something that it was to show is still not approved; what comes from a source that is not fetched yet waits for that; `install` refuses while a selected vendored component has no approval |
| `dotcrate check` | run all read-only gates: name the errors, the vendored components that wait for a review, and the warnings, and count the files with code; exit 1 when there is an error; change nothing (beyond the repo lock file under `~/.dotcrate/`) |
| `dotcrate install` | fetch when `upstream/` is out of sync with the lock (a declared source has no directory, or its files or `sources.yml` entry changed at the same pin since this machine last synced it), never moving a pin; refuse when `dotcrate.lock` has no pin for a declared source, or for a path of one that it has to fetch; run the gates over the components `install.yml` selects; refuse an unapproved vendored component; then compose plan → validate whole plan → apply → verify with status; name what changed, always with a line of its own for a file or settings key it replaced that dotcrate had not written, or that was edited since (a copy is in `~/.dotcrate/backups/`; a replaced link is named with its target); when it stops halfway, name what changed before that and why it stopped |
| `dotcrate install --dry-run` | name what install would change, per component, settings key and file of a runtime, and change nothing. A line says so when install would replace your edit or a file that dotcrate did not write, when something stays because you edited it, and when install would take over what is there because it is equal; `dotcrate uninstall` later removes what install took over. When install would refuse (a settings file it cannot merge included), say why, name what it would change otherwise, and exit 1. When install would first fetch a source, say which, and leave out what only that fetch decides; exit 1 then too, unless install would take the source as it is here. `-v` first prints the whole plan and an empty line, also the files that stay as they are: `kind\|owner\|source\|destination\|argument`, then each component's origin, override and the reason it is selected |
| `dotcrate uninstall` | remove what dotcrate placed, planned or not, and name what stays because you edited it |
| `dotcrate status` | name what needs attention: the check errors that block install (an error in a component no runtime selects is left to `dotcrate check`), the vendored components that wait for a review, and what is installed and differs from the config, such as a file that is missing or that somebody edited there; when nothing does, count what is installed per runtime; of a source that is not fetched yet, name only the source, what you edited of it at a runtime, and what `install.yml` no longer selects of it; exits 0 whatever it reports and 1 when it cannot read the config or its record of the last install (one does not parse, or another dotcrate holds the repo lock); `dotcrate status --strict` exits 1 in both cases and also when something needs attention, for scripts and CI (a source that only waits for its fetch does not fail it) |
| `dotcrate status --runtimes` | report, per runtime, whether it reads what dotcrate installs: a file can match the plan and still be ignored ([Installed but ignored](#installed-but-ignored)); reads files only, starts no runtime, counts nothing as drift, and exits 0 whatever it reports |
| `dotcrate tui` | terminal interface: an overview, the component matrix, status and drift, plan and check, sources; bare `dotcrate` on a terminal opens it too |
| `dotcrate --help`, `dotcrate <command> --help` | list the commands; show how to type one, with examples and its flags |
| `dotcrate --version` | print the version, the commit when Go recorded one, the Go release and the platform; a build without version control says `development build` |

### What you see

Every command answers in one form: the answer in one line, then what it is about,
then the command that you most likely want next. This is `dotcrate status`:

```text
! 2 components and 1 setting need attention

  + skills/mine     claude, codex   missing
  ~ skills/unslop   claude          edited there, install replaces your edit
  ~ settings.json   claude          model, out of date

→ dotcrate install
```

| Mark | Means |
| --- | --- |
| `✓` | it is done, or all is well |
| `!` | look at this |
| `✗` | this stops the command, or the next install |
| `+` `~` `-` | new, changed, gone |
| `=` | equal already: install writes nothing and manages it from then on, so an uninstall removes it too |
| `?` | DotCrate does not know |

- **`-v` gives the details.** It works on every command, and adds each file, path
  and reason. `--verbose` is the same.
- **A setting shows its old and new value**, or with `-v` when that is long: of a
  list, the entries that go and come. A value is left out when the name of its key,
  or of one inside it, suggests a secret, such as a token, a command or an address.
- **A long list gets short.** More than 15 things that change or need attention
  are counted per runtime. Your own work keeps a line of its own, such as an edit
  that install replaces. `dotcrate history` keeps a line for each change of a source,
  the newest 15. `-v` names all of them. An `install` that has run cannot
  tell you later what it changed, so it adds the names below the count.
- **`→` is the next step.** It is not there when nothing needs you, or when no
  command helps: then the lines above it say what to repair. The Overview of the
  terminal interface lists all that needs you, under **Needs you**.
- **Color is only for a terminal.** It is off in a pipe and when you set
  `NO_COLOR`. The marks say the same.

The exit code is 0 when all went well, 1 when a command could not do what you
asked or found what it checks for, and 2 for a command line that DotCrate does not
understand. The answer goes to stdout. When a command stops before it did what you
asked, the reason goes to stderr.

These words are for people, and they can change. A script goes by the exit code,
such as that of `dotcrate status --strict`, or reads the plan that
`dotcrate install --dry-run -v` prints first.

## Graphical interface

`dotcrate-ui` opens the same config in a browser. The binary embeds the page
and needs no Node installation. The bar at the foot of every screen names the
next thing to do and holds the button for it, unless you do it in the list
above.

**Components** is a table with a row for each component and a column for each
runtime. Click the place where they meet to select the component for that
runtime, or to clear it. The page saves each click in your config at once. The
runtimes themselves change only when you install, and an orange mark shows what
the next install changes. The head of a column can select all components of a
type, or none. Click a name for its details: the file, the installed name, your
tags, and the installed files that differ.

Use the search field in **Components** to find a component by its name,
its description or the text in its files. The filters also apply to the
result. Each result shows whether the component is your own or borrowed,
the pin of a borrowed one, and other components with the same name. Two
components that would install under one name block install: rename one
in its details. Choose a match to open the file at that line. The page
says when it did not search some files or did not list every match. A
search changes no selection and no review.

Search finds a component you know something about. To list everything about a
subject, give components **tags**: open a component, type your own words such
as `writing, planning`, and choose **Save tags**. The list then has a tag
filter. Its choice **No tags** lists what you have not tagged yet, such as a
component you added later. Look there too when you need every component about
a subject. Tags select, approve and install nothing. They live in `tags.yml`
in your config directory, so they travel with it:

```yaml
tags:
  skills/own/release-notes: [writing]
```

You can edit the file yourself. The key is `<type>/<origin>/<name>` with the
name as shipped, so a rename under `overrides:` keeps the tags. When you rename
a component's directory, tag it again. **Components** lists the old entry, where
you can remove it.

From new files to an install:

1. **Review** opens the borrowed components that wait for your approval, one
   after the other, with their files. **Approve** works at any time. It records
   the digest once for all selected runtimes and opens the next component.
   **Skip** leaves one for later. A component that cannot be approved, such as
   one with a link among its files, blocks the install until no runtime takes
   it: **Choose its runtimes** opens the place to clear it.
2. **Check for updates** in **Sources** fetches temporary copies. Choose
   **Review update** on a source, and **Mark reviewed** for each change you
   trust. These decisions last for this session. Discarding an update or
   successfully checking the source again clears them. A failed check
   keeps the last staged update and its reviews. The CLI and TUI update
   first and review after: run `dotcrate update`, choose **Refresh** here,
   and approve the new files as in step 1.
3. **Update source** applies the reviewed revision to the config. Check
   the whole list first. Components from the same source move together.
   A pending update leaves the current config available for installation.
   You can type a reason, which the [source history](#source-history) keeps.
   To decide later, choose **Postpone**. Nothing in your config changes, and
   a check that finds the same revision says it is postponed. **Resume
   review** in Sources checks the source again, also after a restart.
4. **Preview install** lists what the next install changes on each runtime,
   whatever the filters in Components show. **Compare** shows the difference
   in a file. **Install** applies the list. If the plan changed after you
   opened it, the page shows you the new one first.

Did you edit an installed file in its runtime? The preview then says so at that
file, because the next install replaces it and keeps a backup. **Adopt** copies
your edit of a component of your own back into your config, so that it stays.

**Install** has two more views. **Checks** lists the errors that block install,
and the notes that do not. **All files** lists every installed file, with its
source, its comparison and its backups. **Runtimes** shows what each runtime
takes and by which rule, and is the place to give one a
[preset](#share-one-selection-of-skills).

```sh
go install github.com/dboeter/dotcrate/cmd/dotcrate-ui@latest
dotcrate-ui
```

It opens the launch URL in your browser; with `--no-open` it only prints the URL.
`dotcrate-ui --version` prints the version, as `dotcrate --version` does.

It finds the config as `dotcrate` does and serves it on 127.0.0.1 on a
random port. The launch URL works once, for 60 seconds; press Enter in
the terminal for a new one, Ctrl-C to stop. Closing the browser stops
nothing. Approving a vendored component works only when you started
`dotcrate-ui` from a terminal, as with `dotcrate review`. When the browser reaches
the server under another host name (a Windows browser with `dotcrate-ui` in
WSL2), change `127.0.0.1` in the URL to `localhost`. Design and
security: [docs/architecture/gui.md](architecture/gui.md).

## Layout and use

`dotcrate` runs against the config directory chosen as [Install and first run](#install-and-first-run) describes.

- `skills/` — own skills, hand-edited; `agents/` — own agent definitions.
  Selection is per runtime and per type in `install.yml`: `all`, a list,
  or `{all: true, exclude: [...]}`. Several runtimes can share one
  selection of skills through a preset ([below](#share-one-selection-of-skills)).
- `settings: <file>` under a runtime in `install.yml` names a fragment
  in the config; `dotcrate` owns exactly its keys in that runtime's settings
  file ([Supported today](#supported-today)) and leaves the rest alone.
  The settings file must be a regular file, not a symlink.
- `hooks/<name>/` — own hook components: scripts plus a `HOOK.md` whose
  frontmatter holds one block per runtime (`claude:`, `codex:`,
  `antigravity:`, `freehand:`), exactly what that runtime documents for one hook, with
  `{dir}` for the installed directory. `dotcrate` copies the scripts to the
  runtime's hooks directory (table below) and writes the blocks of every
  selected hook into its registration file; it translates nothing. agy
  names each hook at the top level of `hooks.json`: `dotcrate` writes one group
  per hook component, named after it, and leaves other groups alone;
  uninstall removes the group it created. A registration owns each event it uses whole: an entry you
  added by hand under that event is replaced (after a backup in
  `~/.dotcrate/backups/`; install names it), and uninstall does not
  bring it back. Codex runs a new or changed hook only after you trust it with
  `/hooks` in Codex; `dotcrate install` says so when
  `~/.codex/hooks.json` changed, and never writes those approvals. A `HOOK.md` with no block is a library other hooks reach at
  `{dir}/../<library>/` and list under `requires:`.
- `instructions: <file>` under a runtime names a file in the config that
  installs whole as that runtime's instruction file (table below). A
  list, `instructions: [shared.md, claude.md]`, composes the files in
  that order into the one instruction file, a blank line between them,
  so text shared by several runtimes lives in one file. Codex reads
  `~/.codex/AGENTS.md` only while `~/.codex/AGENTS.override.md` is
  absent or holds only white space, and `dotcrate` never writes the override; `dotcrate` refuses a Codex
  instruction file over 32 KiB, Codex's documented limit. A link
  there (from another installer) is replaced by a regular file after a
  backup. For Antigravity it installs as the always-on rule
  `~/.gemini/config/rules/dotcrate.md`: `dotcrate` adds `trigger: always_on` to
  its frontmatter unless the file sets its own trigger, and refuses a rule over agy's
  24,000-byte limit. A Freehand instruction file installs at any
  length, but Freehand gives the model only its first 40,000 characters,
  with the path of the full file.
- `upstream/<source>/` — vendored components, machine-managed by
  `dotcrate add`, `dotcrate update` and `dotcrate install`'s fetch (never hand-edited); review the files their
  change report lists.
- `sources.yml` — what comes from where, at which ref.
  `install.yml` — what goes into which runtime, under what name.
  `dotcrate.lock` — machine-written pins.
  `dotcrate.vetted` — the digests `dotcrate review` approved, one line each,
  append-only. Commit it with the config; in git, mark `upstream/` as
  `-text` in `.gitattributes` so line endings, and so the digests, stay
  the same on every machine.
- `tags.yml` — optional: your own tags for finding components in
  `dotcrate-ui`. No `dotcrate` command reads it.

### Share one selection of skills

Give a skill selection a name under `presets:` in `install.yml`, and use it
in each runtime with `preset:<name>`:

```yaml
presets:
  everyday:              # every skill but one
    all: true
    exclude: [draft-notes]
  lean: [tdd, code-review]
runtimes:
  claude:
    skills: preset:everyday
  codex:
    skills: preset:everyday
  pi:
    skills: preset:lean
```

- The result is the same as when you write the list at each runtime: the
  same plan, the same reviews, the same removals.
- A preset holds skills only. It is a list, or `all` with or without
  `exclude`, of installed names (after `overrides`).
- `preset:<name>` stands alone. You cannot add names to it, exclude names
  from it, or use a preset in another preset. A runtime that differs has its
  own list or its own preset.
- With a name that no preset has, `install.yml` does not load. Every command
  that reads it then stops before it changes anything. `dotcrate update`
  does not read it, so it still runs.
- `dotcrate install --dry-run --verbose` ends each component's line with the
  reason: `selected by preset:everyday`, `selected by all` or
  `selected by list`.

When you select or deselect a skill on a runtime that uses a preset,
`dotcrate-ui` and the TUI ask what you mean:

- **Change the preset** changes every runtime that uses it. The question
  names them.
- **Own list** copies the preset's list to this runtime first. The other
  runtimes keep the preset, and later changes of the preset no longer reach
  this runtime.

**Runtimes** in `dotcrate-ui` shows which preset a runtime uses. To let a
runtime use another one, choose it there (in the TUI, press `p` in
Components). You see what is added and removed. Nothing changes in a
runtime's directory until you install, and the install preview lists every
removal. To create, rename or delete a preset, edit `install.yml`.

A config repo is self-contained once committed (upstream content is
committed too, with its approvals): `dotcrate install` on a fresh clone
checks everything and installs into the runtimes' native directories
without network, and so does an install after a `git pull` that moved a
pin with its tree. Commit `upstream/` together with `dotcrate.lock`.

To bump an upstream: `dotcrate update <source> --ref <ref>` (or without
`--ref` to follow the ref it already has), read the files it reports (or
`git diff upstream/`), `dotcrate review` (or `V` in the TUI) to approve each
changed component, `dotcrate install`, then commit if you use git. Bare
`dotcrate update` moves every source's pin.

### Source history

DotCrate records every change of a source on this machine: what ran, when,
the pins before and after, the components that changed, and how the run
ended. A run that failed is recorded too, with what it left behind. Add a
reason with `dotcrate update --note "..."`, or in the browser when you update or
postpone. `dotcrate history`, or **History** beside a source in the browser,
shows the records.

The history is an explanation, not an approval. Install reads only
`dotcrate.vetted`. The history lives under `~/.dotcrate/source-history/`,
readable by your account only, and does not travel with the config. DotCrate
writes
no URL and no output of `vendir` or `git` into it, since those can hold a
password. A failure reads, for example, "the fetch failed: exit status 1: the
server refused access (HTTP 403)". The terminal and the browser show the full
output while you are there. Your reason is kept as you typed it. DotCrate
keeps the newest 50 changes, 10 failed runs and 10 postponements of each source.

You can delete the history. Pins, approvals and installed files stay, and the
next change starts a new one. A postponed update then shows up as available
again. A damaged line is skipped and counted. When a
pin moved without a record, for example through a `git pull` or an older
tool, `dotcrate history` says so.

### Returning to an earlier revision

In `dotcrate-ui`, open **History** beside a source and choose **Preview
return** for an earlier revision. DotCrate fetches that exact commit and
shows what would change, what would go away and which runtimes it affects.
Files whose approval is still in `dotcrate.vetted` need no new review; all
others do. **Return to this revision** moves that source only. Your runtimes
change when you install.

The ref in `sources.yml` stays, so the next check offers the newer revision
again. Postpone it if you want to wait. If the remote no longer has the
commit, the preview fails and nothing changes. From the terminal, or when the
history does not list the commit, use `dotcrate update <source> --ref <commit>`.
That also makes the commit the source's ref, so the source stays there until
you change the ref. Then run `dotcrate review` and `dotcrate install`.

Restoring a backup is a different thing:

| | Return to a revision | Restore a backup |
| --- | --- | --- |
| Changes | the source's pin and files in your config | one installed file in one runtime |
| Checks | the same reviews and approvals as an update | none: it is the copy DotCrate kept when it replaced the file |
| Afterwards | install brings every runtime in line | `dotcrate status` says that the file was edited there, and the next install replaces it |

## Writing a hook for several runtimes

A hook component may serve more than one runtime, but the runtimes do not
read a hook's answer in the same way. `dotcrate` copies your block and your
script unchanged, and it does not check the answers. An answer that stops
a command in one runtime can let it run in another.

This is what each runtime documents for `PreToolUse`, the event that runs
before a tool call, and for Freehand's `pre_bash`, which runs before a
shell command (read 2026-12-17; `dotcrate`'s tests do not check it):

| Runtime | Block the call | Ask the user | If the hook fails |
| --- | --- | --- | --- |
| [Claude Code](https://code.claude.com/docs/en/hooks) | exit 2 with the reason on stderr, or `permissionDecision: "deny"` | `permissionDecision: "ask"` | the call goes on |
| [Codex](https://learn.chatgpt.com/docs/hooks) | exit 2 with the reason on stderr, or `permissionDecision: "deny"` | not supported: Codex reports an error and **runs the call** | not stated for every case; assume the call goes on |
| [Antigravity](https://antigravity.google/docs/hooks/) | exit 0 and print `{"decision": "deny", "reason": "..."}` | `"decision": "ask"` | the call goes on; every non-zero exit, 2 included, is a failure |
| [Freehand](https://github.com/microsoft/FreeHand/blob/main/src/freehand/hooks.py) | any non-zero exit, with the reason on stderr (or stdout) | not supported: Freehand ignores what a hook prints when it exits 0, and **runs the command** | the command is blocked; a timeout (15 seconds unless `timeout_s` says otherwise, at most 120) blocks it too |

`permissionDecision` goes inside `hookSpecificOutput`, next to
`hookEventName: "PreToolUse"`. OpenCode and Pi take no hook components.

Keep the rules in one script, and let each runtime's block say what that
runtime can do. Here the script asks in Claude Code, and the `--no-ask`
flag makes it block in Codex instead:

```yaml
claude:
  PreToolUse:
    - matcher: "Bash"
      hooks:
        - type: command
          command: bash "{dir}/guard.sh"
codex:
  PreToolUse:
    - matcher: "^Bash$"
      hooks:
        - type: command
          command: bash "{dir}/guard.sh" --no-ask
```

- Name the capability in the flag (`--no-ask`), not the runtime, so the
  rules never depend on a runtime's name. `--no-ask` is this script's own
  flag, not a `dotcrate` feature.
- When a runtime cannot ask, block and give the reason. Make the script
  block on an argument it does not know, so a typing error in a block
  cannot disable the rule.
- Freehand lists handlers directly under an event, with `command` and
  `timeout_s` only: no `matcher`, no `hooks` list, and no `args`. Its
  payload has the shell command in the top-level field `command`.
- Antigravity also needs its own output and input: it sends the tool call
  in other fields than Claude Code and Codex do.
- Do not rely on environment variables of one runtime, such as Claude
  Code's `CLAUDE_PROJECT_DIR`.
- Test the script with each block's arguments, then try one blocked
  command in each runtime.

## Trust boundary

- A green `dotcrate check` does not make a skill or agent definition safe. Its gates are
  structural checks and known-incomplete heuristics; markdown prose is
  the main attack surface and scanners cannot see it.
- A vendored skill's or agent definition's instructions execute inside
  the runtime with that runtime's permissions. Installing one grants it
  what the runtime can do.
- A hook is code. It runs when the runtime fires it, on every matching
  event, as you, with no agent reading anything first. Read a hook's
  scripts before you select it, and before every install that changes
  them. `dotcrate` checks that a hook's registration and its scripts install
  together; it does not check what the scripts do.
- `dotcrate` never runs upstream code: it copies bytes, renders them, and
  places them. That is why reading what changed in `upstream/` before
  installing works as the security gate, and it is the only one.
  `dotcrate review` shows the change and records your approval of each
  vendored component's exact content in `dotcrate.vetted`; `dotcrate
  install` refuses anything vendored you have not approved. A `settings:`
  or `instructions:` file under `upstream/` is refused outright, since
  approvals cover whole components: copy it into the config, read it,
  and point the key at the copy. An approval
  records that you read it, not that it is safe. With
  git, `git diff upstream/` shows every changed line. Without it, the
  `dotcrate update` report lists the files and you open each one: weaker, and
  there is no history to roll back to (ADR 0005).
- `dotcrate` never writes where tools keep secrets: validation refuses any
  destination under `~/.ssh`, `~/.cache` and similar stores, in a
  directory named `auth`, `cache`, `credentials`, `history`, `sessions`
  and the like, or with a credential, session-database or history file
  name. A component whose installed name is one of those words, or that
  holds such a file, is refused too: rename it with an override in
  `install.yml`, or exclude it for that runtime. `dotcrate uninstall` and
  `dotcrate status` still work on such a config.

## Platforms

Linux, macOS and Windows. CI runs the tests on all three, on macOS only with
Apple silicon. Only the verbs that reach a remote need anything on the PATH. `dotcrate add` with a URL or source name needs `git` to browse;
`dotcrate add --pick`, `dotcrate update`, and `dotcrate install` when it has to fetch,
need [vendir](https://github.com/carvel-dev/vendir/releases),
which fetches with `git`. On Windows vendir is `vendir-windows-amd64.exe` saved as
`vendir.exe`.

A config works on every system: `dotcrate.lock` and the borrowed files have
the same bytes on each. Version 0.1.0 did not do this on Windows. It could not
update one source by name there, add a source from a nested directory, fetch
during `dotcrate install`, or check for updates in `dotcrate-ui`, and it wrote
backslashes into `dotcrate.lock`. Later versions read such a lock and
repair it the next time they fetch. A borrowed text file that 0.1.0 fetched on
Windows can have CRLF line ends. The next fetch replaces them, and then
`dotcrate review` asks for that component again.

`dotcrate` asks for a login only when you run it in a terminal. `dotcrate-ui`,
the TUI and scripts never ask, and the fetch fails instead. Log in with git
first, for example with `git ls-remote <url>`. A script can
set up a git credential helper. `GIT_ASKPASS` has no effect there: an editor's
terminal sets it too, and it opens a window.

## Supported today

| Runtime | Skills | Agent definitions | Hooks | Instructions | Settings |
| --- | --- | --- | --- | --- | --- |
| Claude Code | `~/.claude/skills/` | `~/.claude/agents/` | `~/.claude/hooks/`, registered in `settings.json` | `~/.claude/CLAUDE.md` | `~/.claude/settings.json` |
| Codex | `~/.codex/skills/` | `~/.codex/agents/<name>.toml`, translated | `~/.codex/hooks/`, registered in `hooks.json` | `~/.codex/AGENTS.md` | `~/.codex/config.toml` (TOML) |
| Antigravity (agy) | `~/.gemini/config/skills/` | `~/.gemini/config/agents/<name>/agent.md`, translated | `~/.gemini/config/hooks/`, registered in `hooks.json` | `~/.gemini/config/rules/dotcrate.md` | `~/.gemini/antigravity-cli/settings.json` |
| Freehand | `~/.freehand/skills/` | no | `~/.freehand/hooks/`, registered in `config.json` | `~/.freehand/AGENTS.md` | `~/.freehand/config.json` |
| OpenCode | `~/.config/opencode/skills/` | `~/.config/opencode/agents/<name>.md`, translated | no (JS plugins) | `~/.config/opencode/AGENTS.md` | `~/.config/opencode/opencode.json` |
| Pi | `~/.pi/agent/skills/` | no | no (extensions) | `~/.pi/agent/AGENTS.md` | `~/.pi/agent/settings.json` |

These are each runtime's default locations, and `dotcrate` always uses
them. `dotcrate install` does not follow the variables that move a runtime's directory,
such as `CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `PI_CODING_AGENT_DIR` and
`FREEHAND_HOME`. If you set one, `dotcrate` still installs into the default
location, without a warning, and the runtime does not see those files.
For Codex only, `dotcrate status --runtimes` reports it
([Installed but ignored](#installed-but-ignored)).

A `settings:` fragment owns only the keys it holds; everything else in
the file stays the runtime's. It is JSON, except for Codex, where it is
TOML and dotcrate edits only its own lines of `config.toml`, so comments
and layout stay. A fragment may not own a key the runtime writes per
machine (Codex's `projects`, `hooks` and `notice` tables, Pi's
`lastChangelogVersion`, agy's `trustedWorkspaces` and `gcp`, Freehand's
`projects`, `web_projects` and `project_scripts`). OpenCode also reads `opencode.jsonc`
after `opencode.json`, so a key you set there wins over dotcrate's; dotcrate does
not merge into `.jsonc`.

Components are placed as-is (identity render); a renamed skill's
`SKILL.md` and a renamed agent definition get their frontmatter `name:`
rewritten to the installed name. Selecting a component type for a
runtime that does not take it fails the plan.

Antigravity takes Claude Code agent definitions through a translation,
taken from agy's own migration guide: the body passes through; the
frontmatter becomes `name` (the installed name), `description`
(required), `subagent: true`, `mainAgent: false`, and `tools` in agy's
names. `Read`, `Glob` and `Grep` become `read_file`; `Edit` and
`MultiEdit` become `edit_file`; `Write` becomes `write_file`; `Bash`
becomes `run_command` and `manage_task`; `WebSearch` and `WebFetch`
become `search_web`. No `tools` key means every one of those, since agy
reads a missing key as read-only. `model`, `color` and `effort` are
dropped. Any other key (`skills` included: agy's takes paths), a
scoped grant such as `Bash(git *)`, a grant with no agy name, and a name
agy reserves (`self`, `browser`, `research`, `deepagent`, `review-agent`)
fail the plan; exclude the agent
definition for `antigravity` or change it.

Codex takes an agent definition as an agent role file,
`~/.codex/agents/<name>.toml`: `name` (the installed name),
`description` (required), and the body as `developer_instructions`
(it must not be empty). Codex has no per-agent tool list, only a
sandbox: no `tools` key keeps Codex's own, a list of only `Read`, `Glob`
and `Grep` becomes `sandbox_mode = "read-only"` (which still lets the
agent run shell commands that write nothing, more than Claude Code's
list allows), and any other grant fails the plan. `effort` `low`, `medium` or `high` becomes
`model_reasoning_effort`; another value fails. `model` and `color` are
dropped; any other key, and a scoped grant, fails.

OpenCode takes an agent definition as a subagent,
`~/.config/opencode/agents/<name>.md`: `description` (required),
`mode: subagent`, and the body as its prompt; the name comes from the
file name. A `tools` list becomes OpenCode's `tools` map: `"*": false`
first, so every tool the list does not grant is denied, then each mapped
tool on or off: `Read`, `Glob`, `Grep`, `Edit` and `MultiEdit`,
`Write`, `Bash`, `WebFetch`, `WebSearch`. OpenCode governs `Edit` and
`Write` with one permission, so a list granting only one of them fails;
so does a grant with no mapping or a scope. `model`, `color` and
`effort` are dropped; any other key fails.

OpenCode also reads `~/.claude/skills/`, so a skill selected for both
`claude` and `opencode` loads twice in OpenCode; select it for one, or
set `OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=1`. agy also reads
`~/.gemini/skills/`; a skill another installer placed there and `dotcrate`
in `~/.gemini/config/skills/` loads twice.

Freehand has no sandbox and asks for no approval: it runs the model's
commands with your permissions. A `pre_bash` hook can refuse a command,
but it is not a sandbox. The skills and the `AGENTS.md` that `dotcrate`
installs load in every folder, also in one you have not trusted.
Freehand supports Linux and macOS, not native Windows.

## Installed but ignored

`dotcrate status` compares files with the plan. A file can match the plan
while the runtime ignores it. `dotcrate status --runtimes` reports that
separately, with the evidence and the next step for a file that is ignored:

```text
! 1 installed file is ignored

  claude   ? skills
  codex    ! AGENTS.md   ? skills

  ! ~/.codex/AGENTS.md
    ~/.codex/AGENTS.override.md holds text. Codex reads only the first non-empty file of ...
    move what you want to keep from ...

  ? = DotCrate has no test for it yet
```

| Mark | Means |
| --- | --- |
| `✓` | by the runtime's documented rules, it reads the installed file |
| `!` | the runtime does not read the installed file; or the check could not finish, because it cannot read a file; or the file is not UTF-8 text, so the runtime gets damaged instructions |
| `?` | DotCrate cannot tell: it has no check for it, or, as the line then says, the runtime's program is not on `PATH` or the file is not installed yet |

`-v` gives the evidence for each of them.

These checks are static: they apply a runtime's documented rule to the
files on disk. They do not start the runtime or read its version. The
one check today is Codex's: `~/.codex/AGENTS.override.md` replaces
`~/.codex/AGENTS.md` unless it is missing or holds only white space. If
`CODEX_HOME` names another directory in the environment where you run
dotcrate, Codex reads neither file and the installed one is ignored; dotcrate
cannot see a value that only Codex gets. dotcrate reports an ignored file, and one
that it cannot check, also when the program is not on `PATH`.

## Runtime smoke tests

Unit and end-to-end tests prove what `dotcrate` writes. The smoke tests prove
that the real runtimes load it. They are opt-in, because they need the
runtime binaries:

```sh
go test -tags smoke ./cmd/dotcrate -run Smoke -v -count=1 -timeout 30m
```

Each test runs `dotcrate install` into a temporary `HOME`, then runs the
runtime with only `PATH` and paths inside that `HOME` in its environment
(anything else is refused) and with no
login, so no runtime reads or writes your own `HOME`. The one login is
the opt-in agy hook test below, which copies the token file you name
into the temporary `HOME`. Of the tests that run without opting in, only
the Codex hook test reaches the network: `codex exec` retries its model
request, without credentials, before it fails. The suite does not build
on Windows, where runtimes find the home directory through
`USERPROFILE`, and it skips Claude Code on macOS, whose login lives in
the Keychain whatever `HOME` says. Each runtime runs in its own process
group, which is killed after every call, so nothing it started keeps
running; `TestSmoke` checks that the runtime config files in your `HOME`
are unchanged around the runtime tests (`-count=1` stops Go from reusing
a cached result after a runtime upgrade).

The run ends with one line per check: program, version, check, outcome,
what the runtime did, and the reason. `go test` prints `ok` even when checks
were skipped, so read these lines:

| Outcome | Means |
| --- | --- |
| `verified` | the runtime did what the check expects |
| `failed` | it did not |
| `runtime unavailable` | its program is not on `PATH` |
| `login unavailable` | it does not get that far without a login, and the tests use none |
| `not run` | another reason, such as the platform |

`DOTCRATE_SMOKE_RECORD=/path/results.json` also writes them as JSON. The
results of the last recorded run are in
[runtime-compatibility.md](research/runtime-compatibility.md).

| Runtime | Command | Checks |
| --- | --- | --- |
| Claude Code | `claude -p hi --output-format stream-json --verbose` (stops at the missing login after its init event) | agent definition, skill, `settings.json` (model) |
| Codex | `codex debug prompt-input` | `AGENTS.md`, skill, agent role file, `config.toml` |
| OpenCode | `opencode debug agents --standalone`, `opencode debug config --standalone` | agent definition (as a subagent, with its tool denials), `opencode.json` |
| Pi | RPC `get_commands` and `get_state` (`pi --mode rpc --offline`) | skill, `settings.json` (steering mode) |
| Antigravity | `agy agents` | the agent definition dotcrate translated, as a main-agent copy: agy lists only main agents, and dotcrate installs subagents |
| Freehand | `freehand -p` against a model server the test runs on 127.0.0.1 | skill, `AGENTS.md`, `config.json` (model), hooks: `on_session_start` and `pre_bash` fire, and exit 2 from `pre_bash` blocks the command with the hook's stderr as the reason |

Four more Codex checks compare the static answer of `dotcrate status
--runtimes` with what `codex debug prompt-input` holds, for an
`AGENTS.override.md` that is absent, empty (white space only), effective
and unreadable. For an unreadable one dotcrate says that it could not check
it, and the smoke check records what Codex does. Only the answers of `status --runtimes`
are static. Every check in this section starts the runtime.

The other hook tests install a hook component that records each event's
payload in the temporary `HOME` and blocks a prompt holding `BLOCKME`,
in each runtime's own way:

| Runtime | Checks |
| --- | --- |
| Claude Code | `SessionStart`, `InstructionsLoaded` (naming the `CLAUDE.md` dotcrate installed) and `UserPromptSubmit` (with the prompt) fire before the login check; exit 2 blocks the prompt, with the hook's stderr as the reason |
| Codex | with `--dangerously-bypass-hook-trust`, `SessionStart` and `UserPromptSubmit` fire and exit 2 stops the prompt before any model request; without it no hook runs. In real use that flag is the manual step `/hooks` in Codex, which trusts each new or changed hook (`dotcrate install` names it when `hooks.json` changes). The runs that reach the model request take about 15 to 40 seconds while Codex retries. Since 0.177.4 `codex exec` stops at a missing login before any hook, so there the outcome is `login unavailable` |
| Antigravity | agy runs no hook before its OAuth login, so this test runs only when `DOTCRATE_SMOKE_AGY_TOKEN` names an agy token file (`~/.gemini/antigravity-cli/antigravity-oauth-token`), which it copies into the temporary `HOME`. `SessionStart` and `PreInvocation` (with the prompt) fire, and `PreInvocation` blocks the prompt before any model call. agy ignores exit codes here: a hook blocks by printing `{"injectSteps":[{"errorMessage":{"userMessage":"..."}}],"terminationBehavior":"terminate"}` |

What no runtime shows offline is not checked: OpenCode's skills and
`AGENTS.md`, Pi's `AGENTS.md`, and agy's skills, rules and settings.
Close other runtime sessions while the suite runs: a running Claude
Code session rewrites `~/.claude.json`, which `TestSmoke` then reports
as changed. A change of `~/.codex/models_cache.json` is only logged: any
running Codex refreshes that cache, and it holds no configuration.

Run the checks of one runtime before you upgrade it:
[Before you upgrade a runtime](research/runtime-compatibility.md#before-you-upgrade-a-runtime).

## What is not built

Pi and Freehand take no agent definitions, and Cline, Hermes, Cursor and Droid have
no adapter. Each architecture document
ends with its known limitations and deferred work.

The [product direction](plans/product-direction.md) outlines proposed
priorities for migration, onboarding and component maintenance. Related
plans cover [more runtime adapters](plans/more-runtime-adapters.md).
