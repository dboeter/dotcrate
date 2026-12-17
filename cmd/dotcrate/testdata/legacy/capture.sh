#!/usr/bin/env bash
# Captures install.txtar: a home directory as a pre-rename rig leaves it.
#
#   capture.sh <rig binary> <output file>
#
# Build the binary from a commit before the DotCrate rename; the committed
# archive names its commit in the first line. Needs git, vendir, jq and
# script(1), on Linux. No network: git rewrites the example URL to a local
# repository. TestLegacyInstall* reads the archive (legacy_test.go).
#
# Placeholders: {{HOME}} is the home directory, {{CONFIGKEY}} the directory
# name rig derives from the config's path, {{SHA256 x}} the hash of x once
# {{HOME}} is replaced (a hook registration holds an absolute path).
set -euo pipefail
rig=$(realpath "$1") out=$(realpath -m "$2")
commit=$(go version -m "$rig" | sed -n 's/.*vcs\.revision=//p')
H=$(mktemp -d); trap 'rm -rf "$H"' EXIT
cfg=$H/.config/rig
run() { (cd "$H" && env -i HOME="$H" PATH="$PATH" TERM=dumb GIT_CONFIG_GLOBAL="$H/gitconfig" "$@"); }
put() { mkdir -p "$(dirname "$1")"; cat >"$1"; }

# what the runtimes and the user had before rig
put "$H/.claude/CLAUDE.md" <<<'Notes from before rig.'
put "$H/.claude/skills/mine/SKILL.md" <<<'A skill rig never installed.'
put "$H/.claude/settings.json" <<'J'
{
  "model": "opus",
  "cleanupPeriodDays": 99,
  "env": {
    "MINE": "keep"
  },
  "hooks": {
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "echo mine"
          }
        ]
      }
    ]
  }
}
J
put "$H/.codex/config.toml" <<'T'
# my own comment
model = "gpt-5"

[projects."/work/app"]
trust_level = "trusted"
T

# one vendored source
put "$H/origin/skills/greet/SKILL.md" <<<$'---\nname: greet\ndescription: Greets.\n---\n\nGreet the user.'
run git -c init.defaultBranch=main init -q origin
run git -C origin add -A
GIT_DATE='2026-01-01T00:00:00Z'
run env GIT_AUTHOR_DATE=$GIT_DATE GIT_COMMITTER_DATE=$GIT_DATE \
  git -C origin -c user.name=demo -c user.email=demo@example.invalid commit -qm greet
put "$H/gitconfig" <<<"[url \"$H/origin\"]
	insteadOf = https://example.invalid/demo.git"

# the config
put "$cfg/skills/hello/SKILL.md" <<<$'---\nname: hello\ndescription: Says hello.\n---\n\nSay hello.'
put "$cfg/hooks/mark/HOOK.md" <<'M'
---
description: Appends one line per stop, so a test can count runs.
claude:
  Stop:
    - hooks:
        - type: command
          command: bash "{dir}/mark.sh"
---

# mark
M
put "$cfg/hooks/mark/mark.sh" <<<$'#!/usr/bin/env bash\necho ran >>"$HOME/mark.log"'
put "$cfg/instructions/claude.md" <<<'Instructions rig installs.'
put "$cfg/settings/claude.json" <<<$'{\n  "cleanupPeriodDays": 30,\n  "env": {\n    "SHARED": "1"\n  }\n}'
put "$cfg/settings/codex.toml" <<<$'[tui]\nanimations = false'
put "$cfg/sources.yml" <<'Y'
apiVersion: vendir.k14s.io/v1alpha1
kind: Config
directories:
  - path: upstream
    contents:
      - path: demo
        git:
          url: https://example.invalid/demo.git
          ref: main
        includePaths:
          - skills/greet/**
Y
put "$cfg/install.yml" <<'Y'
runtimes:
  claude:
    skills: all
    hooks: all
    instructions: instructions/claude.md
    settings: settings/claude.json
  codex:
    skills: all
    settings: settings/codex.toml
Y
run "$rig" update >&2
# approval needs a terminal, so give review one
run script -qec "'$rig' review" /dev/null <<<y >&2
run "$rig" install >&2
run "$rig" status --strict >&2

key=$(basename "$H"/.downhaul/upstream-snapshots/*)
stop=$(jq -cSj '.hooks.Stop' "$H/.claude/settings.json")
hash=$(printf %s "$stop" | sha256sum | cut -d' ' -f1)
grep -q "$hash" "$H/.downhaul/state.json" || { echo "the Stop hash is not the one rig recorded" >&2; exit 1; }

template=${stop//"$H"/'{{HOME}}'} template=${template//\\/\\\\}

{
  echo "Captured by capture.sh from rig at commit ${commit:-unknown}. Do not edit."
  cd "$H"
  find .claude .codex .config .downhaul -type f ! -name '*.lock' ! -path .downhaul/lock -print \
    | cat - <(echo .config/rig/downhaul.lock) | LC_ALL=C sort | while read -r f; do
    name=${f//$key/'{{CONFIGKEY}}'}
    case $f in .downhaul/backups/*) name=${f//"${H#/}"/'{{HOME}}'} ;; esac
    note=; [ -z "$(tail -c1 "$f")" ] || note=' (no final newline)'
    echo "-- $name$note --"
    sed -e "s|$hash|{{SHA256 $template}}|" -e "s|$H|{{HOME}}|g" "$f"
    [ -z "$note" ] || echo
  done
} >"$out"
