#!/usr/bin/env bash
# Dependency maintenance. Run through the Makefile: `make deps-check`, `make deps-update`, `make deps`.
#
#   check   read-only report; exits non-zero if anything needs attention
#   update  set the go directive, update Go modules, extras and GitHub Actions; never commits, tests or pushes
#   gates   gofmt on changed files, go mod tidy is a no-op, then the gates configured below
#   all     update, then check, then gates
#
# Ginkgo supports the Go releases Go itself supports: the two newest. The go directive is the oldest
# of them, as 1.N.0. The top of this file is this repository's configuration; everything below the
# marker line is the shared core, kept identical across ginkgo, gomega and biloba. This copy is canonical.

set -uo pipefail

# ============================== CONFIG (per repository) ==============================

# Modules held below their latest release, as "module@version  reason". deps-check reports them as
# held; deps-update pins them after `go get -u`. Re-check each week: drop a hold once the latest
# release fits the oldest supported Go again.
HELD=(
  "github.com/maruel/natural@v1.3.0  v1.3.1 needs go 1.27.3 (test-only, via go-snaps)"
  "github.com/mfridman/tparse@v0.18.0  v0.19.0+ needs go 1.26.7 (test-only)"
)

# go.mod directories (relative to the root) that deps-update leaves alone, as "dir|reason".
MODULE_EXCLUDE=(
  "integration/_fixtures/version_mismatch_fixture|pins an old Ginkgo on purpose, for the version-mismatch specs"
  "ginkgo/performance/_fixtures/performance_fixture|broken; being fixed separately"
)

# GitHub Actions that deps-update must not move, as "owner/repo|reason".
ACTION_EXCLUDE=()

# Extra checks and updates, each backed by extra_check_<name> and extra_update_<name>.
EXTRAS=()

repo_gates() {
  section "go vet"; go vet ./... || return 1
  section "unit tests"; go test -count=1 ./internal/... ./types/... ./ginkgo/... ./reporters/... . || return 1
  section "the CI run"; go run ./ginkgo -r -randomize-all -randomize-suites -race -trace -procs=2
}

# ---- shared core: keep identical across ginkgo, gomega, biloba ----

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
SELF=${BASH_SOURCE[0]}
FAILED=0
cd "$ROOT" || exit 1

section() { printf '\n== %s ==\n' "$*"; }
note() { echo "  note: $*"; }
problem() { echo "  NEEDS ATTENTION: $*"; FAILED=1; }

# Matches an entry of a "name|reason" list such as MODULE_EXCLUDE.
listed() { # listed name entry...
  local name=$1 e; shift
  for e in "$@"; do [ "${e%%|*}" = "$name" ] && return 0; done
  return 1
}
module_excluded() { listed "$1" ${MODULE_EXCLUDE[@]+"${MODULE_EXCLUDE[@]}"}; }
action_excluded() { listed "$1" ${ACTION_EXCLUDE[@]+"${ACTION_EXCLUDE[@]}"}; }

# Every go.mod in the repository that is not excluded, as a directory relative to the root.
go_modules() {
  local f d
  while IFS= read -r f; do
    d=$(dirname "$f"); d=${d#./}
    module_excluded "$d" || echo "$d"
  done < <(find . -name go.mod -not -path './.git/*' -not -path '*/node_modules/*' | sort)
}

go_directive() { (cd "$ROOT/$1" && go mod edit -json | sed -n 's/.*"Go": *"\(.*\)".*/\1/p'); }

# HELD entries are "module@version  reason"; sets HELD_VERSION and HELD_REASON, fails if not held.
held_lookup() {
  local e spec rest
  for e in ${HELD[@]+"${HELD[@]}"}; do
    spec=${e%%[[:space:]]*}
    if [ "${spec%@*}" = "$1" ]; then
      HELD_VERSION=${spec#*@}
      rest=${e#"$spec"}
      HELD_REASON=${rest#"${rest%%[![:space:]]*}"}
      return 0
    fi
  done
  return 1
}
held_modules() { local e spec; for e in ${HELD[@]+"${HELD[@]}"}; do spec=${e%%[[:space:]]*}; echo "${spec%@*}"; done; }

# Prints "<newest> <oldest>": the two newest Go minor versions, which are the supported ones.
supported_go() {
  local dir rc; dir=$(mktemp -d)
  cat >"$dir/supported.go" <<'GOEOF'
//go:build ignore

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
)

func main() {
	resp, err := http.Get("https://go.dev/dl/?mode=json")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer resp.Body.Close()
	var releases []struct{ Version string }
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	seen := map[int]bool{}
	var minors []int
	for _, r := range releases {
		parts := strings.Split(strings.TrimPrefix(r.Version, "go"), ".")
		if len(parts) < 2 || parts[0] != "1" {
			continue
		}
		if m, err := strconv.Atoi(parts[1]); err == nil && !seen[m] {
			seen[m] = true
			minors = append(minors, m)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(minors)))
	if len(minors) < 2 {
		fmt.Fprintln(os.Stderr, "fewer than two supported Go releases found")
		os.Exit(1)
	}
	fmt.Printf("1.%d 1.%d\n", minors[0], minors[1])
}
GOEOF
  (cd "$dir" && go run supported.go)
  rc=$?; rm -rf "$dir"; return $rc
}

# Prints "owner/repo[/path] N" for every action pinned as @vN in the workflows.
action_refs() {
  grep -rhoE 'uses:[[:space:]]*[A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+@v[0-9]+([[:space:]#]|$)' "$ROOT/.github/workflows" 2>/dev/null |
    sed -E 's/uses:[[:space:]]*//; s/@v([0-9]+).*/ \1/' | sort -u
}
have_gh() { command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1; }
latest_action_major() { # owner/repo; returns 1 if the lookup fails, 2 if the tag is not vN
  local tag
  tag=$(gh api "repos/$1/releases/latest" --jq .tag_name 2>/dev/null) || return 1
  [[ "$tag" =~ ^v([0-9]+)(\..*)?$ ]] || return 2
  echo "${BASH_REMATCH[1]}"
}
# Calls "handler path current latest" for every pinned action whose latest major is known.
scan_actions() {
  have_gh || { note "gh is missing or not authenticated; skipping GitHub Actions"; return 0; }
  local path cur repo lat rc
  while read -r path cur; do
    [ -z "$path" ] && continue
    repo=$(echo "$path" | cut -d/ -f1,2)
    if action_excluded "$repo"; then note "$path@v$cur excluded"; continue; fi
    lat=$(latest_action_major "$repo"); rc=$?
    case $rc in
      0) "$1" "$path" "$cur" "$lat" ;;
      2) note "$path: latest release tag is not vN; skipped" ;;
      *) note "$path: could not read the latest release; skipped" ;;
    esac
  done < <(action_refs)
}
report_action() {
  if [ "$3" -gt "$2" ]; then echo "  $1 v$2 -> v$3"; problem "$1 is behind"; else echo "  $1 v$2 (latest v$3)"; fi
}
bump_action() {
  [ "$3" -gt "$2" ] || return 0
  echo "  $1 v$2 -> v$3"
  local f p=${1//./\\.}
  for f in "$ROOT"/.github/workflows/*.y*ml; do
    [ -f "$f" ] || continue
    sed -i.bak -E "s#(uses:[[:space:]]*${p}@)v$2([[:space:]#]|\$)#\1v$3\2#" "$f" && rm -f "$f.bak"
  done
}

# The shared core is everything from the marker line to the end of the file. Ginkgo's copy is canonical.
core_text() { sed -n '/^# ---- shared core: /,$p' "$1"; }
check_core_drift() {
  local src=${DEPS_CORE_SOURCE:-$ROOT/../ginkgo/scripts/deps.sh}
  if [ ! -f "$src" ]; then note "no canonical copy (../ginkgo/scripts/deps.sh or \$DEPS_CORE_SOURCE); skipping the drift check"; return; fi
  if [ -z "$(core_text "$src")" ]; then problem "$src has no shared core marker"; return; fi
  if diff <(core_text "$SELF") <(core_text "$src") >/dev/null; then echo "  matches $src"
  else problem "the shared core differs from $src; sync it from there"; fi
}

cmd_check() {
  local want m e sup
  section "Go directive"
  if sup=$(supported_go); then
    want="$(echo "$sup" | cut -d' ' -f2).0"
    echo "  supported Go: $sup (newest, oldest); directive should be go $want"
  else
    problem "could not read supported Go releases from go.dev"; want=""
  fi
  for e in ${MODULE_EXCLUDE[@]+"${MODULE_EXCLUDE[@]}"}; do note "${e%%|*} excluded: ${e#*|}"; done
  for m in $(go_modules); do
    local have; have=$(go_directive "$m")
    if [ -n "$want" ] && [ "$have" != "$want" ]; then problem "$m/go.mod has go $have, want go $want"; else echo "  $m: go $have"; fi
  done

  section "Go module dependencies"
  for m in $(go_modules); do
    echo "-- $m"
    local rows any=0 path cur lat
    if ! rows=$(cd "$ROOT/$m" && go list -m -u -f '{{if and (not .Main) (not .Indirect) .Update}}{{.Path}} {{.Version}} {{.Update.Version}}{{end}}' all); then
      problem "go list failed in $m"; continue
    fi
    while read -r path cur lat; do
      [ -z "$path" ] && continue
      if held_lookup "$path" && [ "$cur" = "$HELD_VERSION" ]; then
        echo "  held: $path $cur (latest $lat): $HELD_REASON"
      else
        echo "  $path $cur -> $lat"; any=1
      fi
    done <<<"$rows"
    if [ "$any" = 1 ]; then problem "$m has direct dependencies with newer versions"; else echo "  all current"; fi
  done

  section "govulncheck"
  for m in $(go_modules); do
    echo "-- $m"
    (cd "$ROOT/$m" && go run golang.org/x/vuln/cmd/govulncheck@latest ./...) || problem "govulncheck reports problems in $m"
  done

  section "GitHub Actions"
  scan_actions report_action

  local x
  for x in ${EXTRAS[@]+"${EXTRAS[@]}"}; do "extra_check_$x"; done

  section "Shared core"
  check_core_drift

  echo
  if [ "$FAILED" = 0 ]; then echo "deps-check: nothing needs attention"; else echo "deps-check: some items need attention"; fi
  return "$FAILED"
}

# Lists the modules whose own go directive is above $2, which is what raised $1's directive.
go_offenders() {
  local path gomod need
  while read -r path gomod; do
    [ -f "$gomod" ] || continue
    need=$(sed -n 's/^go[[:space:]]\{1,\}\([0-9.]*\).*/\1/p' "$gomod" | head -1)
    [ -n "$need" ] && [ "$(printf '%s\n%s\n' "$need" "$2" | sort -V | tail -1)" != "$2" ] && echo "    $path needs go $need"
  done < <(cd "$ROOT/$1" && go list -m -f '{{if not .Main}}{{.Path}} {{.GoMod}}{{end}}' all)
}

update_module() { # update_module dir want
  local dir=$1 want=$2 p keep have
  section "Updating Go module: $dir (go $want)"
  keep=$(mktemp -d); cp "$ROOT/$dir/go.mod" "$keep/"; [ -f "$ROOT/$dir/go.sum" ] && cp "$ROOT/$dir/go.sum" "$keep/"
  (
    cd "$ROOT/$dir" || exit 1
    go mod edit -go="$want" || exit 1
    grep -q '^require' go.mod || exit 0
    go get -u ./... && go get -u -t ./... || exit 1
    for p in $(held_modules); do
      go list -m "$p" >/dev/null 2>&1 || continue
      held_lookup "$p"
      echo "  holding $p at $HELD_VERSION: $HELD_REASON"
      go get "$p@$HELD_VERSION" || exit 1
    done
    go mod edit -go="$want" && go mod tidy
  ) || { problem "updating $dir failed"; rm -rf "$keep"; return 1; }
  have=$(go_directive "$dir")
  if [ "$have" != "$want" ]; then
    problem "$dir/go.mod would need go $have, not go $want; its original go.mod and go.sum are restored. Modules that require more than go $want:"
    go_offenders "$dir" "$want"
    echo "  Hold the offender below its latest release in HELD."
    cp "$keep/go.mod" "$ROOT/$dir/"; [ -f "$keep/go.sum" ] && cp "$keep/go.sum" "$ROOT/$dir/"
  fi
  rm -rf "$keep"
}

cmd_update() {
  local want m e sup
  sup=$(supported_go) || { echo "could not read supported Go releases from go.dev" >&2; return 1; }
  want="$(echo "$sup" | cut -d' ' -f2).0"
  for e in ${MODULE_EXCLUDE[@]+"${MODULE_EXCLUDE[@]}"}; do note "${e%%|*} excluded: ${e#*|}"; done
  for m in $(go_modules); do update_module "$m" "$want"; done

  local x
  for x in ${EXTRAS[@]+"${EXTRAS[@]}"}; do "extra_update_$x"; done

  section "GitHub Actions"
  scan_actions bump_action
  echo
  if [ "$FAILED" = 0 ]; then echo "deps-update: done. Review the diff; nothing was committed, tested or pushed."
  else echo "deps-update: finished, but some items need attention. Nothing was committed, tested or pushed."; fi
  return "$FAILED"
}

cmd_gates() {
  local changed f m before
  section "gofmt, on the Go files changed in this working tree"
  changed=$(git diff --name-only --relative HEAD -- '*.go' | while IFS= read -r f; do [ -f "$f" ] && echo "$f"; done)
  if [ -n "$changed" ]; then
    f=$(echo "$changed" | xargs gofmt -l)
    if [ -n "$f" ]; then echo "$f"; echo "gofmt: the files above need formatting" >&2; return 1; fi
  fi
  section "go mod tidy is a no-op"
  for m in $(go_modules); do
    before=$(cd "$ROOT/$m" && cat go.mod go.sum 2>/dev/null | cksum)
    (cd "$ROOT/$m" && go mod tidy) || return 1
    [ "$before" = "$(cd "$ROOT/$m" && cat go.mod go.sum 2>/dev/null | cksum)" ] || { echo "$m: go mod tidy changed go.mod or go.sum" >&2; return 1; }
  done
  section "Gates"
  if declare -F repo_gates >/dev/null; then repo_gates
  elif [ -n "${GATE_CMD:-}" ]; then bash -c "$GATE_CMD"
  else note "no gates configured"; fi
}

case "${1:-}" in
  check) cmd_check ;;
  update) cmd_update ;;
  gates) cmd_gates ;;
  all)
    cmd_update || exit 1
    FAILED=0
    cmd_check || echo "deps-check still reports items; the gates run anyway" >&2
    cmd_gates ;;
  *) echo "usage: $0 check|update|gates|all" >&2; exit 2 ;;
esac
