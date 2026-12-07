#!/usr/bin/env bash
# deps.sh: the weekly dependency refresh.  Run through make:  make deps-check | deps-update | deps
#
#   check    read-only report; exits non-zero if anything needs attention
#              (a) direct dependencies with newer releases
#              (b) the go directive vs. the oldest supported Go release
#              (c) govulncheck
#              (d) GitHub Actions whose major version is behind
#   update   set the go directive, update every dependency, bump actions.  Never commits, tests or pushes.
#   gates    vet, gofmt, go mod tidy is a no-op, unit tests, and the CI run of the suite
#
# Ginkgo supports the Go releases Go itself supports: the two newest.  The go directive is the
# oldest of them, as 1.N.0.  They are the stable releases at https://go.dev/dl/?mode=json.
set -uo pipefail
cd "$(dirname "$0")/.."

# ---- CONFIG: repo-specific ----
# Modules that deliberately do not track the root module.
EXCLUDED_MODULES=(
	# pins an old Ginkgo on purpose, for the version-mismatch specs
	integration/_fixtures/version_mismatch_fixture
	# broken; being fixed separately
	ginkgo/performance/_fixtures/performance_fixture
)
# Other modules that track the root module's go directive and dependencies.
FIXTURE_MODULES=(
	integration/_fixtures/multimodule_coverage_fixture
	integration/_fixtures/multimodule_coverage_fixture/v2
)
# Dependencies held below their latest release, because the latest raises the go directive past the
# oldest supported Go.  Re-check each week: drop a hold once its latest release is compatible again.
HELD=(
	github.com/maruel/natural@v1.3.0  # v1.3.1 needs go 1.27.3 (test-only, via go-snaps)
	github.com/mfridman/tparse@v0.18.0 # v0.19.0+ needs go 1.26.7 (test-only)
)

# Extra repo-specific checks (function names) run at the end of `check`; each calls attention().
EXTRA_CHECKS=()

# The gates `deps.sh gates` runs on the updated tree; any failure fails the run.
repo_gates() {
	say "go vet"; go vet ./... || return 1
	say "gofmt"
	local bad; bad=$(gofmt -l $(git ls-files '*.go' | grep -v '/_fixtures/') 2>&1)
	[[ -z "$bad" ]] || { echo "$bad"; return 1; }
	say "go mod tidy is a no-op"
	local before; before=$(cat go.mod go.sum | cksum); go mod tidy; [[ "$before" == "$(cat go.mod go.sum | cksum)" ]] || { echo "go mod tidy changed go.mod/go.sum" >&2; return 1; }
	say "unit tests"; go test -count=1 ./internal/... ./types/... ./ginkgo/... ./reporters/... . || return 1
	say "the CI run"; go run ./ginkgo -r -randomize-all -randomize-suites -race -trace -procs=2
}


# ---- shared core: keep identical across ginkgo, gomega, biloba ----
say() { printf '\n== %s\n' "$*"; }
status=0
attention() { printf 'ATTENTION: %s\n' "$*"; status=1; }

oldest_supported_go() {
	curl -fsS 'https://go.dev/dl/?mode=json' | go run scripts/oldest_supported_go.go
}

go_directive() { awk '$1=="go"{print $2; exit}' "$1"; }

is_held() { # is_held module -> prints the held version
	local h
	for h in "${HELD[@]}"; do
		h=${h%% *}
		[[ "${h%@*}" == "$1" ]] && { echo "${h#*@}"; return 0; }
	done
	return 1
}

check_deps() {
	say "(a) direct dependencies with newer releases"
	local line mod cur new held n=0
	while read -r mod cur new; do
		[[ -z "$mod" ]] && continue
		if held=$(is_held "$mod") && [[ "$cur" == "$held" ]]; then
			echo "held:   $mod $cur (latest $new needs a newer Go; see HELD in scripts/deps.sh)"
		else
			attention "$mod $cur -> $new"; n=$((n+1))
		fi
	done < <(go list -m -u -f '{{if and (not .Indirect) (not .Main) .Update}}{{.Path}} {{.Version}} {{.Update.Version}}{{end}}' all)
	[[ $n -eq 0 ]] && echo "ok: every direct dependency is current (or held)"
}

check_go_directive() {
	say "(b) go directive vs. the oldest supported Go"
	local want m have
	want=$(oldest_supported_go) || { attention "cannot determine the supported Go releases"; return; }
	echo "oldest supported Go: $want"
	for m in . "${FIXTURE_MODULES[@]}"; do
		have=$(go_directive "$m/go.mod")
		if [[ "$have" == "$want" ]]; then echo "ok:     $m/go.mod has go $have"
		else attention "$m/go.mod has go $have, want $want"; fi
	done
}

check_vulns() {
	say "(c) govulncheck"
	go run golang.org/x/vuln/cmd/govulncheck@latest ./... || attention "govulncheck reported vulnerabilities your code calls"
}

# Prints "<owner/repo> <current-major> <latest-major>" for every pinned action.
actions() {
	grep -rhoE 'uses: *[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+(/[A-Za-z0-9_./-]+)?@v[0-9]+' .github/workflows/*.yml 2>/dev/null |
		sed -E 's/uses: *//' | sort -u | while IFS=@ read -r path cur; do
		local repo latest
		repo=$(echo "$path" | cut -d/ -f1,2)
		latest=$(gh api "repos/$repo/releases/latest" --jq .tag_name 2>/dev/null) || latest="?"
		echo "$path $cur ${latest%%.*}"
	done
}

have_gh() { command -v gh >/dev/null && gh auth status >/dev/null 2>&1; }

check_actions() {
	say "(d) GitHub Actions"
	have_gh || { echo "skipped: gh is unavailable or not authenticated"; return; }
	local path cur latest
	while read -r path cur latest; do
		if [[ "$latest" == "?" ]]; then echo "skipped: could not look up $path"
		elif [[ "$cur" != "$latest" ]]; then attention "$path@$cur -> @$latest"
		else echo "ok:     $path@$cur"; fi
	done < <(actions)
}

cmd_check() {
	check_deps; check_go_directive; check_vulns; check_actions
	local f; for f in "${EXTRA_CHECKS[@]:-}"; do [[ -n "$f" ]] && "$f"; done
	if [[ $status -ne 0 ]]; then say "needs attention (see ATTENTION lines): make deps-update"; else say "all clear"; fi
	return $status
}

update_module() { # update_module dir want
	local dir=$1 want=$2
	say "updating $dir"
	(
		cd "$dir" || exit 1
		go mod edit -go="$want"
		if grep -q '^require' go.mod; then
			go get -u ./... && go get -u -t ./... || exit 1
			if [[ "$dir" == "." ]]; then
				for h in "${HELD[@]}"; do go get "${h%% *}" || exit 1; done
			fi
		fi
		go mod edit -go="$want"   # a dependency may have raised it; checked below
		go mod tidy
	) || { echo "update of $dir failed" >&2; return 1; }
	local have; have=$(go_directive "$dir/go.mod")
	if [[ "$have" != "$want" ]]; then
		echo "ERROR: $dir/go.mod needs go $have after tidy, not $want.  Modules that require more than $want:" >&2
		local path gomod
		while read -r path gomod; do
			[[ -f "$gomod" ]] || continue
			local need; need=$(go_directive "$gomod")
			[[ -n "$need" && "$(printf '%s\n%s\n' "$need" "$want" | sort -V | tail -1)" != "$want" ]] && echo "  $path needs go $need" >&2
		done < <(cd "$dir" && go list -m -f '{{.Path}} {{.GoMod}}' all)
		echo "Hold the offender below its latest release in HELD in scripts/deps.sh." >&2
		return 1
	fi
}

update_actions() {
	say "GitHub Actions"
	have_gh || { echo "skipped: gh is unavailable or not authenticated"; return 0; }
	local path cur latest
	while read -r path cur latest; do
		if [[ "$latest" == "?" || "$cur" == "$latest" ]]; then continue; fi
		echo "$path@$cur -> @$latest"
		sed -i.bak -E "s#(uses: *${path})@${cur}\$#\1@${latest}#" .github/workflows/*.yml
		rm -f .github/workflows/*.bak
	done < <(actions)
}

cmd_update() {
	local want; want=$(oldest_supported_go) || { echo "cannot determine the supported Go releases" >&2; return 1; }
	echo "oldest supported Go: $want"
	update_module . "$want" || return 1
	local m
	for m in "${FIXTURE_MODULES[@]}"; do update_module "$m" "$want" || return 1; done
	update_actions
	echo "(left alone: ${EXCLUDED_MODULES[*]})"
}

case "${1:-}" in
	check) cmd_check ;;
	update) cmd_update ;;
	gates) repo_gates ;;
	*) echo "usage: scripts/deps.sh check|update|gates" >&2; exit 2 ;;
esac
