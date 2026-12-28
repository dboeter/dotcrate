# Try DotCrate in five minutes

You borrow one skill from another repository, read it, see what DotCrate would
write, install the skill into two runtimes, and remove it again. Everything
happens inside one trial directory that you delete afterwards. Your own
runtimes and settings are not touched.

The walkthrough uses Claude Code and Codex. You do not need to have them
installed: DotCrate only writes files into their directories.

You need a Mac with macOS 13 or newer, or a 64-bit Intel or AMD computer with
Linux or Windows. You also need [git](https://git-scm.com/downloads). Check it
with `git --version`; a Mac without git then offers to install it. You do not
need Go or Node.

## 1. Get the programs

Take the newest version from the
[releases page](https://github.com/dboeter/dotcrate/releases) and put it in
`tag`. These commands download DotCrate and
[vendir](https://github.com/carvel-dev/vendir), the program that fetches
borrowed files. They compare each download with its published checksum.

On **Linux**, open a new terminal:

```bash
mkdir ~/dotcrate-trial && cd ~/dotcrate-trial && mkdir bin
tag=v0.2.0
curl -fLO "https://github.com/dboeter/dotcrate/releases/download/$tag/dotcrate_${tag}_linux_amd64.tar.gz"
curl -fLO "https://github.com/dboeter/dotcrate/releases/download/$tag/SHA256SUMS"
curl -fLO https://github.com/carvel-dev/vendir/releases/download/v0.47.0/vendir-linux-amd64
curl -fLO https://github.com/carvel-dev/vendir/releases/download/v0.47.0/checksums.txt
sha256sum --check --ignore-missing SHA256SUMS checksums.txt
```

On **macOS** (from v0.3.0 on), open a new terminal:

```bash
mkdir ~/dotcrate-trial && cd ~/dotcrate-trial && mkdir bin
tag=v0.3.0
arch=amd64; if [ "$(uname -m)" = arm64 ]; then arch=arm64; fi
curl -fLO "https://github.com/dboeter/dotcrate/releases/download/$tag/dotcrate_${tag}_macos_${arch}.tar.gz"
curl -fLO "https://github.com/dboeter/dotcrate/releases/download/$tag/SHA256SUMS"
curl -fLO "https://github.com/carvel-dev/vendir/releases/download/v0.47.0/vendir-darwin-${arch}"
curl -fLO https://github.com/carvel-dev/vendir/releases/download/v0.47.0/checksums.txt
shasum -a 256 --check --ignore-missing SHA256SUMS checksums.txt
```

On **Windows**, open a new PowerShell window:

```powershell
mkdir ~\dotcrate-trial; cd ~\dotcrate-trial; mkdir bin
$tag = 'v0.2.0'
curl.exe -fLO "https://github.com/dboeter/dotcrate/releases/download/$tag/dotcrate_${tag}_windows_amd64.zip"
curl.exe -fLO "https://github.com/dboeter/dotcrate/releases/download/$tag/SHA256SUMS"
curl.exe -fLO https://github.com/carvel-dev/vendir/releases/download/v0.47.0/vendir-windows-amd64.exe
curl.exe -fLO https://github.com/carvel-dev/vendir/releases/download/v0.47.0/checksums.txt
foreach ($file in "dotcrate_${tag}_windows_amd64.zip", 'vendir-windows-amd64.exe') {
  $sum = (Get-FileHash $file).Hash
  if (Select-String -Quiet -SimpleMatch "$sum  $file" SHA256SUMS, checksums.txt) { "${file}: OK" } else { "${file}: FAILED" }
}
```

You must see `OK` for both files. If you do not, stop and delete them.

## 2. Make an isolated home

These commands unpack the programs and give this one terminal another home
directory. It holds two empty runtimes, each with a note that stands for a file
of your own.

On **Linux**:

```bash
tar -xzf "dotcrate_${tag}_linux_amd64.tar.gz" -C bin
install -m 755 vendir-linux-amd64 bin/vendir
mkdir -p home/.claude home/.codex
echo "my own file" | tee home/.claude/note.txt > home/.codex/note.txt
export PATH="$PWD/bin:$PATH" HOME="$PWD/home" XDG_CONFIG_HOME="$PWD/home/.config"
unset DOTCRATE_CONFIG
```

On **macOS**:

```bash
tar -xzf "dotcrate_${tag}_macos_${arch}.tar.gz" -C bin
install -m 755 "vendir-darwin-${arch}" bin/vendir
mkdir -p home/.claude home/.codex
echo "my own file" | tee home/.claude/note.txt > home/.codex/note.txt
export PATH="$PWD/bin:$PATH" HOME="$PWD/home" XDG_CONFIG_HOME="$PWD/home/.config"
unset DOTCRATE_CONFIG
```

On **Windows**:

```powershell
Expand-Archive "dotcrate_${tag}_windows_amd64.zip" bin
Copy-Item vendir-windows-amd64.exe bin\vendir.exe
mkdir home\.claude, home\.codex
'my own file' | Set-Content home\.claude\note.txt, home\.codex\note.txt
$env:PATH = "$PWD\bin;$env:PATH"; $env:USERPROFILE = "$PWD\home"; $env:APPDATA = "$PWD\home\AppData\Roaming"
$env:DOTCRATE_CONFIG = $null
```

Use this same terminal for the rest of the walkthrough. From here on, the
commands are the same on every system.

## 3. Borrow one skill

```sh
dotcrate init
dotcrate add https://github.com/dboeter/dotcrate-example --pick skills/commit-message
```

`init` makes your config: a directory of plain files that says what goes where.
It found both runtimes. `add` copies one skill into the config and pins it to
an exact commit. Nothing is in a runtime yet.

The [example repository](https://github.com/dboeter/dotcrate-example) holds
three skills. To choose from a list, leave out `--pick`.

## 4. Review it

```sh
dotcrate review
```

You see every line of the skill. A runtime follows these instructions with your
permissions, so read them, then answer `y`. DotCrate refuses to install a
borrowed skill that you did not approve.

## 5. Preview, then install

```sh
dotcrate install --dry-run
```

This changes nothing. It lists what `install` would change. Here `~` stands for
the trial home, which the real output writes in full:

```text
files
  + ~/.dotcrate/skill-index.txt (dotcrate's own list of your skills)
  + ~/.claude/skills/commit-message/SKILL.md
  + ~/.codex/skills/commit-message/SKILL.md
```

A `+` marks a new file, so the same skill goes into Claude Code and into Codex.
Add `--verbose` to see where each file comes from and why it is selected. The
[guide](guide.md#commands) explains the other marks.

Before you go on, say which files the next command will write. Then run it:

```sh
dotcrate install
dotcrate status --strict
```

Both commands print nothing when all is well.

## 6. See it, and remove it again

List the files in both runtimes. On **Linux** and **macOS**:

```bash
find ~/.claude ~/.codex -type f
```

On **Windows**:

```powershell
(Get-ChildItem home\.claude, home\.codex -Recurse -File).FullName
```

You see the skill and your own note in each runtime. Now remove what DotCrate
installed, and list the files again with the same command:

```sh
dotcrate uninstall
```

Only your two notes are left. Your config still holds the skill and your
approval, so `dotcrate install` would put it back.

## 7. Clean up, or use it for real

Close the terminal and delete the directory `dotcrate-trial` in your home
directory. Nothing else was changed.

To use DotCrate with your own runtimes, install the programs as
[the guide describes](guide.md#release-archives). Then do steps 3 to 5 in a new
terminal, without the isolated home. `init` now finds the runtimes that you
really use. After `install`, start a new session in a runtime and ask it which
skills it has. `dotcrate status --runtimes` reports whether each runtime reads
the skill.

If you already have a skill with the same name, `install` keeps a copy of it in
`~/.dotcrate/backups/` and puts the borrowed one in its place. The preview names
such a file and says what happens to it, and `install` prints it with
`OVERWROTE`.
