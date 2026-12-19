#!/bin/bash
# usage: [LANE_B_MIN=n] scripts/test-lanes.sh BUDGET NUM/DEN "LANE_A_PACKAGES" -- GINKGO_FLAGS...
#
# Runs the suites as two concurrent ginkgo invocations, because one `ginkgo -r` runs suites one after
# another and leaves most of the cores idle during the long ones. Lane A runs LANE_A_PACKAGES (the
# long suites) with NUM/DEN of BUDGET procs; lane B runs every other suite `ginkgo -r` would find with
# the rest, at least LANE_B_MIN procs (up to half the budget). Each lane logs to its own file; the
# logs are printed one after the other once both finish. Exits non-zero if either lane failed.
#
# Both lanes are ginkgo itself, in the caller's process group. A Ctrl-C or a signal to the group
# reaches them directly (ginkgo re-enables SIGINT, which a background job starts with ignored); a TERM
# to this script alone is forwarded. Either way it waits for them, prints the logs and exits 130 or 143.
set -u
signal=
pid_a=
pid_b=
trap 'signal=INT' INT
trap 'signal=TERM; kill -TERM ${pid_a:-} ${pid_b:-} 2>/dev/null' TERM
interrupted() { case "$signal" in INT) exit 130 ;; TERM) exit 143 ;; esac; }
die() { echo "test-lanes: $*" >&2; exit 2; }

[ $# -ge 4 ] && [ "$4" = -- ] || die "usage: [LANE_B_MIN=n] test-lanes.sh BUDGET NUM/DEN \"LANE_A_PACKAGES\" -- GINKGO_FLAGS..."
budget="$1"
fraction="$2"
set -f
lane_a=($3)
set +f
shift 4
floor="${LANE_B_MIN:-1}"
[[ $budget =~ ^[1-9][0-9]*$ ]] || die "the budget must be a positive integer, not '$budget'"
[[ $fraction =~ ^([1-9][0-9]*)/([1-9][0-9]*)$ ]] && [ "${BASH_REMATCH[1]}" -le "${BASH_REMATCH[2]}" ] ||
	die "the fraction must be NUM/DEN with 0 < NUM <= DEN, not '$fraction'"
num="${BASH_REMATCH[1]}"
den="${BASH_REMATCH[2]}"
[[ $floor =~ ^(0|[1-9][0-9]*)$ ]] || die "LANE_B_MIN must be a non-negative integer, not '$floor'"
[ "${#lane_a[@]}" -gt 0 ] || die "lane A has no packages"

procs_a=$((budget * num / den))
[ "$procs_a" -ge 1 ] || procs_a=1
procs_b=$((budget - procs_a))
[ "$procs_b" -ge 1 ] || procs_b=1
[ "$floor" -le $((budget / 2)) ] || floor=$((budget / 2))
if [ "$procs_b" -lt "$floor" ]; then procs_b=$floor; procs_a=$((budget - floor)); fi

# The directories `ginkgo -r` treats as suites: those holding a _test.go file, skipping directories
# that start with . or _ and vendor.
suites="$(find . -mindepth 1 -type d \( -name '.*' -o -name '_*' -o -name vendor \) -prune -o \
	\( -type f -o -type l \) -name '*_test.go' ! -name '.*' ! -name '_*' -print | sed 's|/[^/]*$||' | sort -u)"
lane_b=()
while IFS= read -r suite; do
	skip=
	for pkg in "${lane_a[@]}"; do [ "$suite" = "$pkg" ] && skip=1; done
	[ -n "$skip" ] || lane_b+=("$suite")
done <<<"$suites"
for pkg in "${lane_a[@]}"; do
	printf '%s\n' "$suites" | grep -qxF -- "$pkg" || die "$pkg is not a suite"
done
[ "${#lane_b[@]}" -gt 0 ] || die "lane B has no suites"

# A built binary, not `go run`, so the process each lane waits on is ginkgo itself.
tmp="$(mktemp -d)" || exit 1
trap 'rm -rf "$tmp"' EXIT
go build -o "$tmp/ginkgo" "${GINKGO_PKG:-github.com/onsi/ginkgo/v2/ginkgo}" || { interrupted; exit 1; }

flags=("$@")
lane() { exec "$tmp/ginkgo" --procs="$2" ${flags[@]+"${flags[@]}"} "${@:3}" >"$tmp/$1.log" 2>&1; }

interrupted
start=$SECONDS
lane A "$procs_a" "${lane_a[@]}" &
pid_a=$!
lane B "$procs_b" "${lane_b[@]}" &
pid_b=$!
[ -z "$signal" ] || kill -TERM "$pid_a" "$pid_b" 2>/dev/null

# Each lane's wall time is when it disappears; a trapped signal would cut a plain wait short.
time_a=
time_b=
while [ -z "$time_a" ] || [ -z "$time_b" ]; do
	kill -0 "$pid_a" 2>/dev/null || time_a="${time_a:-$((SECONDS - start))}"
	kill -0 "$pid_b" 2>/dev/null || time_b="${time_b:-$((SECONDS - start))}"
	[ -n "$time_a" ] && [ -n "$time_b" ] || sleep 0.2
done
status_a=0
status_b=0
wait "$pid_a" || status_a=$?
wait "$pid_b" || status_b=$?
trap '' INT TERM

echo "=== lane A (--procs=$procs_a): ${lane_a[*]} ==="
cat "$tmp/A.log"
echo "=== lane B (--procs=$procs_b): ${#lane_b[@]} suites ==="
cat "$tmp/B.log"
echo "lanes: A procs=$procs_a exit=$status_a time=${time_a}s | B procs=$procs_b exit=$status_b time=${time_b}s"

interrupted
[ "$status_a" -eq 0 ] && [ "$status_b" -eq 0 ]
