#!/usr/bin/env bash
# Dependency maintenance. Run through the Makefile: `make deps-check`, `make deps-update`, `make deps`, `make deps-audit`.
#
#   check   read-only report; exits non-zero if anything needs attention
#   update  set the go directive, update Go modules, extras and GitHub Actions; never commits, tests or pushes
#   gates   gofmt on changed files, go mod tidy is a no-op, then the gates configured below
#   all     update, then check, then gates
#   audit [BASE]  lists what differs from BASE (default origin/master), committed or not, and exits
#                 non-zero if any of it is more than dependency versions; run it after committing
#
# Ginkgo supports the Go releases Go itself supports: the two newest. The go directive is always
# 1.N.0, the first patch of the oldest supported Go minor, because consumers on an older patch than
# the directive can't use the module. The top of this file is this repository's configuration;
# everything below the marker line is the shared core, kept identical across ginkgo, gomega and
# biloba. This copy is canonical.

set -uo pipefail

# ============================== CONFIG (per repository) ==============================

# Modules held below their latest release, as "module@version  reason". deps-check reports them as
# held; deps-update pins them after `go get -u`. A dependency whose latest release needs more than
# go 1.N.0 is held rather than followed. Re-check each week: drop a hold once the latest release
# needs no more than that.
HELD=(
  "github.com/maruel/natural@v1.3.0  v1.3.1 needs go 1.27.3 (test-only, via go-snaps)"
)

# go.mod directories (relative to the root) that deps-update leaves alone, as "dir|reason".
MODULE_EXCLUDE=(
  "integration/_fixtures/version_mismatch_fixture|pins an old Ginkgo on purpose, for the version-mismatch specs"
  "integration/_fixtures/batch_nested_work_fixture|imports a module only its nested go.work provides, so go mod tidy cannot resolve it"
  "integration/_fixtures/batch_workspace_fixture/moda|imports a module only its go.work provides, so go mod tidy cannot resolve it"
  "ginkgo/performance/_fixtures/performance_fixture|broken; being fixed separately"
)

# GitHub Actions that deps-update must not move, as "owner/repo|reason".
ACTION_EXCLUDE=()

# Extra checks and updates, each backed by extra_check_<name> and extra_update_<name>.
EXTRAS=()

# Paths deps-audit always allows, as "pattern|reason": files an extra's update rewrites beyond go.mod,
# go.sum, GitHub Actions refs and CHANGELOG.md additions.
AUDIT_ALLOW=()

# package.json files an extra's update rewrites, as "path|reason"; deps-audit allows a change to them
# only if it is nothing but dependency versions.
AUDIT_PACKAGE_JSON=()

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

gomod_go() { sed -n 's/^go[[:space:]]\{1,\}\([0-9][0-9a-z.]*\).*/\1/p' "$1" | head -1; }
go_directive() { gomod_go "$ROOT/$1/go.mod"; }
# go_fits version minor: a module needing go <version> builds with go <minor>.0.
go_fits() { [ "$(printf '%s\n%s\n' "$1" "$2.0" | sort -V | tail -1)" = "$2.0" ]; }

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
supported_go() (
  dir=$(mktemp -d) || exit 1
  trap 'rm -rf "$dir"' EXIT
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
	"time"
)

func main() {
	client := http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get("https://go.dev/dl/?mode=json")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "go.dev/dl returned", resp.Status)
		os.Exit(1)
	}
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
  cd "$dir" && go run supported.go
)

# Prints "owner/repo[/path] N" for every action pinned as @vN in the workflows.
action_refs() {
  grep -rhoE 'uses:[[:space:]]*[A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+@v[0-9]+([[:space:]#]|$)' "$ROOT/.github/workflows" 2>/dev/null |
    sed -E 's/uses:[[:space:]]*//; s/@v([0-9]+).*/ \1/' | sort -u
}
# Prints every other pinned action reference (a SHA, a full semver, a quoted ref): these are not managed.
unmanaged_action_refs() {
  grep -rhoE "uses:[[:space:]]*[\"']?[A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+@[^[:space:]#]+" "$ROOT/.github/workflows" 2>/dev/null |
    sed -E 's/uses:[[:space:]]*//' | grep -vE '^[A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+@v[0-9]+$' | sort -u
}
have_gh() { command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1; }
latest_action_major() { # owner/repo; returns 1 if the lookup fails, 2 if the tag is not vN
  local tag
  tag=$(gh api "repos/$1/releases/latest" --jq .tag_name 2>/dev/null) || return 1
  [[ "$tag" =~ ^v([0-9]+)(\..*)?$ ]] || return 2
  echo "${BASH_REMATCH[1]}"
}
# Calls "handler path current latest" for every pinned action whose latest major is known. A lookup
# that fails is a problem; DEPS_SKIP_ACTIONS=1 skips the whole section on purpose.
scan_actions() {
  local ref
  while read -r ref; do [ -n "$ref" ] && note "$ref: not managed (pinned other than @vN)"; done < <(unmanaged_action_refs)
  if [ "${DEPS_SKIP_ACTIONS:-}" = 1 ]; then note "DEPS_SKIP_ACTIONS=1: skipping GitHub Actions"; return 0; fi
  have_gh || { problem "gh is missing or not authenticated, so GitHub Actions were not checked (DEPS_SKIP_ACTIONS=1 skips them on purpose)"; return 0; }
  local path cur repo lat rc
  while read -r path cur; do
    [ -z "$path" ] && continue
    repo=$(echo "$path" | cut -d/ -f1,2)
    if action_excluded "$repo"; then note "$path@v$cur excluded"; continue; fi
    lat=$(latest_action_major "$repo"); rc=$?
    case $rc in
      0) "$1" "$path" "$cur" "$lat" ;;
      2) problem "$path: the latest release tag is not vN, so it was not checked" ;;
      *) problem "$path: could not read the latest release (gh api failed; rate limit?)" ;;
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
    sed -i.bak -E "s#(uses:[[:space:]]*${p}@)v$2([[:space:]#]|\$)#\1v$3\2#" "$f"
    rm -f "${f:?}.bak"
  done
}

# The canonical shared core is Ginkgo's published scripts/deps.sh, or $DEPS_CORE_SOURCE. The core is
# everything from the marker line to the end of the file.
core_text() { sed -n '/^# ---- shared core: /,$p' "$1"; }
CANONICAL_URL=https://raw.githubusercontent.com/onsi/ginkgo/master/scripts/deps.sh
check_core_drift() {
  local canon code remote
  canon=$(mktemp) || { problem "mktemp failed"; return; }
  if [ -n "${DEPS_CORE_SOURCE:-}" ]; then
    cp "$DEPS_CORE_SOURCE" "$canon" 2>/dev/null || { problem "DEPS_CORE_SOURCE=$DEPS_CORE_SOURCE is not readable"; rm -f "${canon:?}"; return; }
  else
    remote=$(git -C "$ROOT" remote get-url origin 2>/dev/null)
    if [[ "$remote" =~ onsi/ginkgo(\.git)?$ ]]; then
      git -C "$ROOT" show origin/master:scripts/deps.sh >"$canon" 2>/dev/null || { note "no origin/master:scripts/deps.sh to compare against; skipping the drift check"; rm -f "${canon:?}"; return; }
    else
      code=$(curl -sS --max-time 20 -o "$canon" -w '%{http_code}' "$CANONICAL_URL") || { problem "could not fetch the canonical core from $CANONICAL_URL"; rm -f "${canon:?}"; return; }
      case $code in
        200) ;;
        404) note "canonical copy not published yet ($CANONICAL_URL is a 404); skipping the drift check"; rm -f "${canon:?}"; return ;;
        *) problem "fetching the canonical core returned HTTP $code"; rm -f "${canon:?}"; return ;;
      esac
    fi
  fi
  if [ -z "$(core_text "$canon")" ]; then
    note "canonical copy not published yet (it has no shared core marker); skipping the drift check"
  elif diff <(core_text "$SELF") <(core_text "$canon") >/dev/null; then echo "  matches the canonical core"
  else problem "the shared core differs from the canonical copy (Ginkgo's scripts/deps.sh); sync it from there"; fi
  rm -f "${canon:?}"
}

# Every configured exclusion and hold must match something, or it has silently stopped working.
check_config() {
  local e p m found refs ok=1
  section "Configuration"
  for e in ${MODULE_EXCLUDE[@]+"${MODULE_EXCLUDE[@]}"}; do
    [ -f "$ROOT/${e%%|*}/go.mod" ] || { problem "MODULE_EXCLUDE entry ${e%%|*} matches no go.mod"; ok=0; }
  done
  for p in $(held_modules); do
    found=0
    for m in $(go_modules); do (cd "$ROOT/$m" && go list -m "$p" >/dev/null 2>&1) && found=1; done
    [ "$found" = 1 ] || { problem "HELD entry $p is in no module's build list"; ok=0; }
  done
  refs=$(action_refs | cut -d' ' -f1 | cut -d/ -f1,2)
  for e in ${ACTION_EXCLUDE[@]+"${ACTION_EXCLUDE[@]}"}; do
    echo "$refs" | grep -qxF "${e%%|*}" || { problem "ACTION_EXCLUDE entry ${e%%|*} matches no pinned action"; ok=0; }
  done
  [ "$ok" = 1 ] && echo "  every configured entry matches something"
}

# A release between the held one and the latest can fit when the latest doesn't.
# For sort -V, "-" becomes "~", which places a prerelease below its release.
check_hold_move() { # check_hold_move dir module held minor
  local dir=$1 p=$2 cur=$3 want=$4 versions v gomod need why
  versions=$(cd "$ROOT/$dir" && go list -m -versions -f '{{join .Versions " "}}' "$p" 2>/dev/null) || { problem "could not list the releases of $p"; return 0; }
  while read -r v; do
    [[ $v == *-* && $cur != *-* ]] && continue
    gomod=$(cd "$ROOT/$dir" && go list -m -f '{{.GoMod}}' "$p@$v" 2>/dev/null)
    [ -n "$gomod" ] || { problem "could not tell whether $p@$v fits go $want.0"; return 0; }
    need=$(gomod_go "$gomod")
    [ -z "$need" ] || go_fits "$need" "$want" || continue
    why="has no go line, so it"; [ -z "$need" ] || why="needs go $need, which"
    problem "can move the hold on $p from $cur to $v: $v $why fits go $want.0"
    return 0
  done < <(printf '%s\n' "$cur" $versions | sed 's/-/~/' | sort -rV | awk -v cur="$cur" '{ sub(/~/, "-") } $0 == cur { exit } 1')
}

# Reports a held module in a module's build list, direct or not, and flags a hold that is no longer needed.
check_held() { # check_held dir module minor
  local dir=$1 p=$2 want=$3 out cur lat need gomod
  held_lookup "$p" || return 0
  out=$(cd "$ROOT/$dir" && go list -m -u -f '{{.Version}} {{if .Update}}{{.Update.Version}}{{end}}' "$p" 2>/dev/null) || return 0
  read -r cur lat <<<"$out"
  if [ "$cur" != "$HELD_VERSION" ]; then problem "$dir: $p is at $cur but is held at $HELD_VERSION"; return 0; fi
  if [ -z "$lat" ]; then problem "$p is held at $cur, which is the latest release: can drop the hold"; return 0; fi
  gomod=$(cd "$ROOT/$dir" && go list -m -f '{{.GoMod}}' "$p@$lat" 2>/dev/null)
  need=""; [ -n "$gomod" ] && need=$(gomod_go "$gomod")
  if [ -z "$need" ] || [ -z "$want" ]; then problem "could not tell whether $p@$lat fits go $want.0"
  elif go_fits "$need" "$want"; then problem "can drop the hold on $p: $lat needs go $need, which fits go $want.0"
  else
    echo "  held: $p $cur (latest $lat needs go $need, above go $want.0): $HELD_REASON"
    check_hold_move "$dir" "$p" "$cur" "$want"
  fi
}

cmd_check() {
  local want m e sup rc
  section "Go directive"
  if sup=$(supported_go); then
    want=$(echo "$sup" | cut -d' ' -f2)
    echo "  supported Go: $sup (newest, oldest); directive should be go $want.0"
  else
    problem "could not read supported Go releases from go.dev"; want=""
  fi
  for e in ${MODULE_EXCLUDE[@]+"${MODULE_EXCLUDE[@]}"}; do note "${e%%|*} excluded: ${e#*|}"; done
  for m in $(go_modules); do
    local have; have=$(go_directive "$m")
    if [ -n "$want" ] && [ "$have" != "$want.0" ]; then problem "$m/go.mod has go $have, want go $want.0"; else echo "  $m: go $have"; fi
  done

  section "Go module dependencies"
  for m in $(go_modules); do
    echo "-- $m"
    local rows any=0 path cur lat p
    if ! rows=$(cd "$ROOT/$m" && go list -m -u -f '{{if and (not .Main) (not .Indirect) .Update}}{{.Path}} {{.Version}} {{.Update.Version}}{{end}}' all); then
      problem "go list failed in $m"; continue
    fi
    while read -r path cur lat; do
      [ -z "$path" ] && continue
      held_lookup "$path" && continue
      echo "  $path $cur -> $lat"; any=1
    done <<<"$rows"
    if [ "$any" = 1 ]; then problem "$m has direct dependencies with newer versions"; else echo "  all current"; fi
    for p in $(held_modules); do check_held "$m" "$p" "$want"; done
  done

  section "govulncheck"
  # Installed and run as a binary: `go run` replaces the program's exit code with 1, losing govulncheck's exit 3.
  local vulndir
  if ! vulndir=$(mktemp -d); then
    problem "govulncheck could not run: mktemp failed, so no module was checked"
  elif ! GOBIN="$vulndir" go install golang.org/x/vuln/cmd/govulncheck@latest; then
    problem "govulncheck could not run: it failed to install, so no module was checked"
  else
    for m in $(go_modules); do
      echo "-- $m"
      (cd "$ROOT/$m" && "$vulndir/govulncheck" ./...); rc=$?
      case $rc in
        0) ;;
        3) problem "govulncheck reports vulnerabilities in $m" ;;
        *) problem "govulncheck could not run in $m (exit $rc): it failed to run, so $m was not checked" ;;
      esac
    done
  fi
  [ -z "${vulndir:-}" ] || rm -rf "${vulndir:?}"

  section "GitHub Actions"
  scan_actions report_action

  local x
  for x in ${EXTRAS[@]+"${EXTRAS[@]}"}; do "extra_check_$x"; done

  check_config

  section "Shared core"
  check_core_drift

  echo
  if [ "$FAILED" = 0 ]; then echo "deps-check: nothing needs attention"; else echo "deps-check: some items need attention"; fi
  return "$FAILED"
}

# Lists the modules whose own go directive needs more than go $2.0, which is what moved $1's
# directive past it.
go_offenders() {
  local path gomod need
  while read -r path gomod; do
    [ -f "$gomod" ] || continue
    need=$(gomod_go "$gomod")
    [ -n "$need" ] && ! go_fits "$need" "$2" && echo "    $path needs go $need"
  done < <(cd "$ROOT/$1" && go list -m -f '{{if not .Main}}{{.Path}} {{.GoMod}}{{end}}' all)
}

restore_module() { # restore_module dir savedir
  cp "$2/go.mod" "$ROOT/$1/"
  if [ -f "$2/go.sum" ]; then cp "$2/go.sum" "$ROOT/$1/"; else rm -f "${ROOT:?}/$1/go.sum"; fi
}

# Updates from go <minor>.0. A dependency that needs more raises the directive, which restores go.mod
# and go.sum: it is held rather than followed. The update does not leave behind a toolchain line that
# go.mod did not have.
update_module() { # update_module dir minor
  local dir=$1 want=$2 p keep have
  section "Updating Go module: $dir (go $want.0)"
  keep=$(mktemp -d) || { problem "mktemp failed"; return 1; }
  cp "$ROOT/$dir/go.mod" "$keep/"; [ -f "$ROOT/$dir/go.sum" ] && cp "$ROOT/$dir/go.sum" "$keep/"
  (
    cd "$ROOT/$dir" || exit 1
    tc=""; grep -q '^toolchain[[:space:]]' go.mod || tc="-toolchain=none"
    go mod edit -go="$want.0" || exit 1
    grep -q '^require' go.mod || exit 0
    go get -u ./... && go get -u -t ./... || exit 1
    for p in $(held_modules); do
      go list -m "$p" >/dev/null 2>&1 || continue
      held_lookup "$p"
      echo "  holding $p at $HELD_VERSION: $HELD_REASON"
      go get "$p@$HELD_VERSION" || exit 1
    done
    go mod edit -go="$want.0" $tc && go mod tidy || exit 1
    [ -z "$tc" ] || go mod edit $tc
  ) || { restore_module "$dir" "$keep"; rm -rf "${keep:?}"; problem "updating $dir failed; its go.mod and go.sum are restored"; return 1; }
  have=$(go_directive "$dir")
  if [ "$have" = "$want.0" ]; then
    echo "  go $have"
  else
    problem "$dir/go.mod would need go $have, not go $want.0; its original go.mod and go.sum are restored. Modules that require a Go newer than $want.0:"
    go_offenders "$dir" "$want"
    echo "  Hold the offender below its latest release in HELD."
    restore_module "$dir" "$keep"
  fi
  rm -rf "${keep:?}"
}

cmd_update() {
  local want m e sup
  sup=$(supported_go) || { echo "could not read supported Go releases from go.dev" >&2; return 1; }
  want=$(echo "$sup" | cut -d' ' -f2)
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

# One exit-code contract: 0 only if update, check and gates all passed. A failed update stops the run;
# otherwise check and the gates both run, so their results are always visible.
cmd_all() {
  local rc=0
  cmd_update || { echo "deps: update failed; not running check or gates" >&2; return 1; }
  FAILED=0
  cmd_check || { echo "deps: check needs attention" >&2; rc=1; }
  cmd_gates || { echo "deps: gates failed" >&2; rc=1; }
  [ "$rc" = 0 ] && echo "deps: update, check and gates all passed"
  return "$rc"
}

# A push without the owner is safe only when nothing but dependency versions changed.

# One file's changed lines against $1, without the diff headers; $3 is 1 for an untracked file.
audit_lines() { # audit_lines base file untracked
  if [ "$3" = 1 ]; then git diff --no-index --no-renames -U0 -- /dev/null "$2"
  else git diff --no-renames -U0 "$1" -- "$2"; fi | awk '/^@@/{h=1;next} h && !/^\\/'
}

# Sets AUDIT_REASON to the reason of the first AUDIT_ALLOW glob that matches $1.
audit_allowed() {
  local e
  for e in ${AUDIT_ALLOW[@]+"${AUDIT_ALLOW[@]}"}; do
    # shellcheck disable=SC2053
    [[ $1 == ${e%%|*} ]] && { AUDIT_REASON=${e#*|}; return 0; }
  done
  return 1
}

# A workflow may change only the ref of a `uses: owner/repo[/path]@ref` line: every removed line pairs
# with the added line that follows it in order, for the same action and indentation, with a new ref.
audit_workflow() { # audit_workflow base file untracked
  local re='^([[:space:]]*(-[[:space:]]+)?)uses:[[:space:]]*([A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+)@([^[:space:]#]+)[[:space:]]*(#.*)?$'
  local line old=() new=() i pre act ref
  while IFS= read -r line; do
    case ${line:0:1} in
      -) old+=("${line:1}") ;;
      +) new+=("${line:1}") ;;
    esac
  done < <(audit_lines "$@")
  if [ ${#old[@]} -eq 0 ] && [ ${#new[@]} -eq 0 ]; then AUDIT_REASON="changed, but no line changed"; return 1; fi
  if [ ${#old[@]} -ne ${#new[@]} ]; then AUDIT_REASON="${#old[@]} lines removed and ${#new[@]} added, so they do not pair up"; return 1; fi
  for ((i = 0; i < ${#old[@]}; i++)); do
    [[ ${old[i]} =~ $re ]] || { AUDIT_REASON="changes a line that is not a uses: line: ${old[i]# }"; return 1; }
    pre=${BASH_REMATCH[1]} act=${BASH_REMATCH[3]} ref=${BASH_REMATCH[4]}
    [[ ${new[i]} =~ $re ]] || { AUDIT_REASON="changes a line that is not a uses: line: ${new[i]# }"; return 1; }
    [ "$pre" = "${BASH_REMATCH[1]}" ] && [ "$act" = "${BASH_REMATCH[3]}" ] || { AUDIT_REASON="changes more than the ref of $act"; return 1; }
    [ "$ref" != "${BASH_REMATCH[4]}" ] || { AUDIT_REASON="$act: the ref is unchanged"; return 1; }
  done
  AUDIT_REASON="only the ref of ${#old[@]} pinned action(s) changed"
}

# A listed package.json may change only the version of a dependency: every removed line pairs with the
# added line that follows it in order, a `"name": "version"` line with the same name and indentation and
# a different version. Its own "version" field and anything that is not a version number do not count.
audit_package_json() { # audit_package_json base file untracked
  local re='^([[:space:]]*)"([^"]+)":[[:space:]]*"([~^]?[0-9][0-9A-Za-z.+-]*)",?[[:space:]]*$'
  local line old=() new=() i ind name ver
  while IFS= read -r line; do
    case ${line:0:1} in
      -) old+=("${line:1}") ;;
      +) new+=("${line:1}") ;;
    esac
  done < <(audit_lines "$@")
  if [ ${#old[@]} -eq 0 ] && [ ${#new[@]} -eq 0 ]; then AUDIT_REASON="changed, but no line changed"; return 1; fi
  if [ ${#old[@]} -ne ${#new[@]} ]; then AUDIT_REASON="${#old[@]} lines removed and ${#new[@]} added, so they do not pair up"; return 1; fi
  for ((i = 0; i < ${#old[@]}; i++)); do
    [[ ${old[i]} =~ $re ]] && [ "${BASH_REMATCH[2]}" != version ] || { AUDIT_REASON="changes a line that is not a dependency version: ${old[i]# }"; return 1; }
    ind=${BASH_REMATCH[1]} name=${BASH_REMATCH[2]} ver=${BASH_REMATCH[3]}
    [[ ${new[i]} =~ $re ]] || { AUDIT_REASON="changes a line that is not a dependency version: ${new[i]# }"; return 1; }
    [ "$ind" = "${BASH_REMATCH[1]}" ] && [ "$name" = "${BASH_REMATCH[2]}" ] || { AUDIT_REASON="changes more than the version of $name"; return 1; }
    [ "$ver" != "${BASH_REMATCH[3]}" ] || { AUDIT_REASON="$name: the version is unchanged"; return 1; }
  done
  AUDIT_REASON="only the version of ${#old[@]} dependency(ies) changed"
}

audit_changelog() { # audit_changelog base file untracked
  local removed
  removed=$(audit_lines "$@" | grep -c '^-')
  if [ "$removed" -gt 0 ]; then AUDIT_REASON="removes $removed line(s)"; return 1; fi
  AUDIT_REASON="only adds lines"
}

# Sets AUDIT_REASON; succeeds if the change to the file is nothing but dependency versions.
audit_file() { # audit_file base file untracked
  case $2 in
    go.mod|go.sum|*/go.mod|*/go.sum) AUDIT_REASON="module file"; return 0 ;;
    .github/workflows/*.yml|.github/workflows/*.yaml) audit_workflow "$@"; return ;;
    CHANGELOG.md) audit_changelog "$@"; return ;;
  esac
  if listed "$2" ${AUDIT_PACKAGE_JSON[@]+"${AUDIT_PACKAGE_JSON[@]}"}; then audit_package_json "$@"; return; fi
  audit_allowed "$2" && return 0
  AUDIT_REASON="not a dependency file"
  return 1
}

cmd_audit() {
  local base=${1:-origin/master} untracked files f u bad=0
  section "Audit: changes from $base, committed or not"
  git rev-parse --verify --quiet "$base^{commit}" >/dev/null || { problem "$base is not a commit"; return 1; }
  untracked=$(git ls-files --others --exclude-standard)
  files=$({ git diff --no-renames --name-only "$base"; echo "$untracked"; } | sed '/^$/d' | sort -u)
  if [ -z "$files" ]; then echo "  no changes"; echo; echo "deps-audit: nothing to push"; return 0; fi
  while IFS= read -r f; do
    u=0; echo "$untracked" | grep -qxF -- "$f" && u=1
    if audit_file "$base" "$f" "$u"; then printf '  ok           %s: %s\n' "$f" "$AUDIT_REASON"
    else printf '  NOT ALLOWED  %s: %s\n' "$f" "$AUDIT_REASON"; bad=$((bad + 1)); FAILED=1; fi
  done <<<"$files"
  echo
  if [ "$FAILED" = 0 ]; then echo "deps-audit: only dependency versions changed; safe to push"
  else echo "deps-audit: $bad file(s) NOT ALLOWED; do not push without the owner"; fi
  return "$FAILED"
}

case "${1:-}" in
  check) cmd_check ;;
  update) cmd_update ;;
  gates) cmd_gates ;;
  all) cmd_all ;;
  audit) cmd_audit "${2:-origin/master}" ;;
  *) echo "usage: $0 check|update|gates|all|audit [BASE]" >&2; exit 2 ;;
esac
