#!/usr/bin/env bash
# Runs the checks that a pull request has to pass (.github/workflows/ci.yml),
# as far as Ubuntu can run them. Works from a fresh clone: a missing tool goes
# into a directory under ~/.cache, and only system packages need root or sudo.
# Every check runs, also after a failure. The exit status is 1 if one failed.
#
# Left to CI: the Windows job, the release rehearsal and the Claude review.
set -uo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.." || exit 1
root=$PWD

# A git hook exports GIT_DIR and GIT_INDEX_FILE. With those set, the git that
# the tests run would write into this repository (githooks/pre-commit).
# shellcheck disable=SC2046
unset $(git rev-parse --local-env-vars)

vendir_version=0.47.0 # the same release as in ci.yml
go_version=$(awk '$1 == "go" { print $2 }' go.mod)
node_version=$(<web/.nvmrc)
tools=${XDG_CACHE_HOME:-$HOME/.cache}/dotcrate-check
case $(uname -m) in
  aarch64 | arm64) arch=arm64 node_arch=arm64 ;;
  *) arch=amd64 node_arch=x64 ;;
esac

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
failed=()

# Two runs would replace each other's node_modules, dist and tool downloads.
mkdir -p "$tools"
exec 9>"$tools/lock"
flock -n 9 || { echo "waiting for another run to end"; flock 9; }

# --- Running and reporting ---

report() { # name, exit status, seconds, log
  if [ "$2" -eq 0 ]; then
    echo "ok    $1 (${3}s)"
  else
    failed+=("$1")
    echo "FAIL  $1 (${3}s)"
    sed 's/^/      /' "$4"
  fi
}

# Runs in this shell, so that a setup step can change PATH.
run() { # name, command...
  local name=$1 start=$SECONDS status=0
  shift
  "$@" >"$tmp/run.log" 2>&1 </dev/null || status=$?
  report "$name" "$status" $((SECONDS - start)) "$tmp/run.log"
}

names=() pids=()
stop() {
  local pid
  for pid in "${pids[@]}"; do kill -- "-$pid" 2>/dev/null; done
  exit 130
}
trap stop INT TERM

start() { # name, command...; finish waits for it
  local name=$1 id=${#names[@]}
  shift
  set -m # a process group for each check, so that stop reaches its children
  (
    begin=$SECONDS status=0
    "$@" >"$tmp/$id.log" 2>&1 </dev/null || status=$?
    echo $((SECONDS - begin)) >"$tmp/$id.seconds"
    exit "$status"
  ) &
  set +m
  names+=("$name") pids+=($!)
}

finish() {
  local id status
  for id in "${!names[@]}"; do
    status=0
    wait "${pids[$id]}" || status=$?
    report "${names[$id]}" "$status" "$(cat "$tmp/$id.seconds")" "$tmp/$id.log"
  done
  names=() pids=()
}

# --- Setup: each step does nothing when the tool is already there ---

at_least() { [ "$(printf '%s\n' "$1" "$2" | sort -V | head -n 1)" = "$2" ]; }

can_be_root() {
  [ "$(id -u)" -eq 0 ] || sudo -n true || {
    echo "system packages are missing, and there is no root or passwordless sudo to install them"
    return 1
  }
}

fetch() { curl -fsSL --retry 3 -o "$1" "$2"; }

apt_install() {
  can_be_root || return
  local sudo=()
  [ "$(id -u)" -eq 0 ] || sudo=(sudo -n)
  "${sudo[@]}" apt-get update &&
    "${sudo[@]}" env DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "$@"
}

setup_curl() { command -v curl || apt_install curl ca-certificates; }

# A Go without a LICENSE file (some distributions) skips TestNoticesAreCurrent.
have_go() {
  local version
  version=$(go env GOVERSION) && at_least "${version#go}" "$go_version" && [ -f "$(go env GOROOT)/LICENSE" ]
}

setup_go() {
  have_go && return
  local version=$go_version
  [[ $version == *.*.* ]] || version+=.0
  local name=go$version.linux-$arch.tar.gz dir=$tools/go-$version
  if [ ! -d "$dir" ]; then
    mkdir -p "$tools" "$tmp/go" &&
      fetch "$tmp/$name" "https://dl.google.com/go/$name" &&
      fetch "$tmp/$name.sha256" "https://dl.google.com/go/$name.sha256" &&
      echo "$(cat "$tmp/$name.sha256")  $tmp/$name" | sha256sum --check &&
      tar -xzf "$tmp/$name" -C "$tmp/go" &&
      mv "$tmp/go/go" "$dir" || return
  fi
  export PATH=$dir/bin:$PATH
  have_go
}

have_node() { [ "$(node --version)" = "v$node_version" ]; }

setup_node() {
  have_node && return
  local name=node-v$node_version-linux-$node_arch
  local url=https://nodejs.org/dist/v$node_version dir=$tools/$name
  if [ ! -d "$dir" ]; then
    mkdir -p "$tools" "$tmp/node" &&
      fetch "$tmp/$name.tar.gz" "$url/$name.tar.gz" &&
      fetch "$tmp/SHASUMS256.txt" "$url/SHASUMS256.txt" &&
      (cd "$tmp" && sha256sum --check --ignore-missing SHASUMS256.txt) &&
      tar -xzf "$tmp/$name.tar.gz" -C "$tmp/node" &&
      mv "$tmp/node/$name" "$dir" || return
  fi
  export PATH=$dir/bin:$PATH
  have_node && return
  # a bare Ubuntu lacks this library, which Node links to
  apt_install libatomic1 && have_node
}

# golangci-lint refuses a module that is newer than the Go it was built with.
have_golangci_lint() {
  local built
  built=$(golangci-lint version | grep -oE 'built with go[0-9.]+') && at_least "${built#built with go}" "$go_version"
}

setup_golangci_lint() {
  export PATH=$PATH:$tools/bin
  have_golangci_lint && return
  export PATH=$tools/bin:$PATH
  have_golangci_lint && return
  GOBIN=$tools/bin go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest && have_golangci_lint
}

have_vendir() { vendir version | grep -qF "version $vendir_version"; }

setup_vendir() {
  have_vendir && return
  export PATH=$tools/vendir-$vendir_version:$PATH
  have_vendir && return
  local url=https://github.com/carvel-dev/vendir/releases/download/v$vendir_version name=vendir-linux-$arch
  fetch "$tmp/$name" "$url/$name" &&
    fetch "$tmp/checksums.txt" "$url/checksums.txt" &&
    (cd "$tmp" && sha256sum --check --ignore-missing checksums.txt) &&
    mkdir -p "$tools/vendir-$vendir_version" &&
    install -m 755 "$tmp/$name" "$tools/vendir-$vendir_version/vendir" &&
    have_vendir
}

setup_npm_packages() {
  local stamp=web/node_modules/.check-stamp want
  want="$node_version $(sha256sum <web/package-lock.json)"
  [ "$(cat "$stamp")" = "$want" ] && return
  (cd web && npm ci) && echo "$want" >"$stamp"
}

chromium_starts() {
  (cd web && node --input-type=module -e '
    import { chromium } from "@playwright/test";
    await (await chromium.launch()).close();')
}

setup_chromium() {
  chromium_starts && return
  (cd web && npx playwright install chromium) || return
  chromium_starts && return
  can_be_root && (cd web && npx playwright install-deps chromium) && chromium_starts
}

# --- Checks ---

in_web() { cd web && "$@"; }

# A test that skips for want of a program would hide a fault, as in ci.yml.
go_tests() {
  local log=$tmp/go-test.log
  go test -v ./... >"$log" 2>"$log.err" || {
    grep -v '^go: downloading' "$log.err" # compile errors
    # only the packages that failed; each one ends with an ok, FAIL or ? line
    grep -v -- '^ *--- \(PASS\|SKIP\)\|^=== ' "$log" |
      awk '{ block = block $0 "\n" } /^FAIL\t/ { printf "%s", block } /^(ok  |FAIL|\?   )\t/ { block = "" }'
    return 1
  }
  ! grep -E '_test\.go:[0-9]+: (git|vendir|sh) not on PATH' "$log"
}

# The empty environment keeps the install out of the runtimes of the person who
# runs this: HOME, CODEX_HOME and XDG_CONFIG_HOME all lead to real ones.
dotcrate_round_trip() {
  local home=$tmp/home
  local config=$home/dotcrate-config
  mkdir -p "$home" && go build -o "$tmp/dotcrate" ./cmd/dotcrate || return
  local dotcrate=(env -i "HOME=$home" "PATH=$PATH" "DOTCRATE_CONFIG=$config" "$tmp/dotcrate")
  "${dotcrate[@]}" init "$config" &&
    mkdir -p "$config/skills/hello" &&
    printf -- '---\nname: hello\ndescription: Says hello.\n---\nSay hello.\n' >"$config/skills/hello/SKILL.md" &&
    "${dotcrate[@]}" check &&
    "${dotcrate[@]}" install &&
    "${dotcrate[@]}" status --strict &&
    "${dotcrate[@]}" uninstall
}

[ "$(id -u)" -ne 0 ] || echo "note: this is root, so the few Go tests that need a normal user skip"

run "setup: curl" setup_curl
run "setup: Go" setup_go
run "setup: Node" setup_node
run "setup: golangci-lint" setup_golangci_lint
run "setup: vendir" setup_vendir
run "setup: npm packages" setup_npm_packages
run "setup: Chromium" setup_chromium

# First and alone: it empties and rewrites internal/ui/dist, which Go embeds.
run "internal/ui/dist matches the source" web/check-dist.sh

start "golangci-lint" golangci-lint run
start "go test ./..." go_tests
start "dotcrate check, install, status, uninstall" dotcrate_round_trip
start "tsc" in_web npx tsc --noEmit
start "svelte-check" in_web npx svelte-check --fail-on-warnings
start "eslint" in_web npx eslint .
# Without CI=true, these two accept a test.only that CI refuses.
start "vitest" in_web npx vitest run --allowOnly=false
finish

# Each flow has its own server and config, so the shards are independent. They
# have time limits, so they do not share the processor with the checks above.
# A flow makes a file read-only, which root ignores; so root gives up that power.
as_user=()
if [ "$(id -u)" -eq 0 ]; then
  as_user=(setpriv "--bounding-set=-dac_override,-dac_read_search")
  "${as_user[@]}" true || {
    echo "note: root keeps its power over read-only files here, so the ledger flow in updates.spec.ts will fail"
    as_user=()
  }
fi
shards=1
[ "$(nproc)" -lt 4 ] || shards=3
for ((i = 1; i <= shards; i++)); do
  mkdir -p "web/test-results/shard-$i"
  start "playwright $i/$shards" in_web "${as_user[@]}" npx playwright test --reporter=list --forbid-only \
    --shard="$i/$shards" --output="$root/web/test-results/shard-$i"
done
finish

echo
if [ ${#failed[@]} -eq 0 ]; then
  echo "All checks passed (${SECONDS}s)."
else
  echo "Failed (${#failed[@]}):"
  printf '  - %s\n' "${failed[@]}"
  exit 1
fi
