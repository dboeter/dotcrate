#!/bin/bash
# mkproj.sh <fixture dir> <skills dir or ""> <destination>: one trial project.
set -eu
rm -rf "$3"; mkdir -p "$3"; cp -r "$1/." "$3/"
mkdir -p "$3/.claude/skills"
[ -z "$2" ] || cp -r "$2/." "$3/.claude/skills/"
export GIT_AUTHOR_DATE='2026-01-01T00:00:00Z' GIT_COMMITTER_DATE='2026-01-01T00:00:00Z'
cd "$3"; echo .claude/ > .gitignore
git init -q -b main; git add README.md src tests docs .gitignore
git -c user.name=trial -c user.email=trial@example.invalid -c core.hooksPath=/dev/null commit -qm 'parcel tracker'
