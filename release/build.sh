#!/usr/bin/env bash
# Builds the release archives and SHA256SUMS (docs/releasing.md).
#   release/build.sh <tag> <output directory>
# HEAD must carry <tag> in a clean tree: Go reads the version from there.
# The output directory must be outside the clone, or it makes the tree dirty.
set -euo pipefail
[ $# -eq 2 ] || { echo "usage: release/build.sh <tag> <output directory>" >&2; exit 2; }
tag=$1
mkdir -p "$2"
out=$(cd "$2" && pwd)
cd "$(dirname "$0")/.."

# Fixed times and owners, so one commit gives the same archives every time.
export TZ=UTC CGO_ENABLED=0
mtime="@$(git log -1 --format=%ct)"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

for platform in linux/amd64 windows/amd64; do
  os=${platform%/*} arch=${platform#*/}
  name="dotcrate_${tag}_${os}_${arch}"
  dir="$work/$name"
  mkdir "$dir"
  GOOS=$os GOARCH=$arch go build -buildvcs=true -trimpath -ldflags='-s -w' \
    -o "$dir/" ./cmd/dotcrate ./cmd/dotcrate-ui

  # Go gives another version when the tag is not valid for this module, is
  # not on HEAD, or the tree has changes. None of those may be released.
  for binary in "$dir"/*; do
    version=$(go version -m "$binary" | awk '$1 == "mod" { print $3 }')
    if [ "$version" != "$tag" ]; then
      echo "$(basename "$binary") has version $version, want $tag" >&2
      exit 1
    fi
  done

  cp LICENSE THIRD_PARTY_NOTICES "$dir/"
  touch -d "$mtime" "$dir"/*
  if [ "$os" = windows ]; then
    (cd "$dir" && zip -qX "$out/$name.zip" dotcrate.exe dotcrate-ui.exe LICENSE THIRD_PARTY_NOTICES)
  else
    tar -C "$dir" --owner=0 --group=0 --numeric-owner -czf "$out/$name.tar.gz" dotcrate dotcrate-ui LICENSE THIRD_PARTY_NOTICES
  fi
done

cd "$out"
sha256sum "dotcrate_${tag}_linux_amd64.tar.gz" "dotcrate_${tag}_windows_amd64.zip" | tee SHA256SUMS
