---
name: ci
description: Use when setting up or hardening CI for a Ginkgo suite: the recommended flag set, building the CLI from go.mod, exit-code safeguards, report artifacts, and what a CI signal (SIGTERM/SIGINT, exit 143/130) does.
---

# Ginkgo in CI

A CI invocation should maximize signal — surface flakes and spec pollution, catch local-only mistakes, emit machine-readable artifacts — and collect *every* failure in one run. This builds on the CLI (→ `ginkgo:running`) and report formats (→ `ginkgo:reporting`). Full rationale: <https://onsi.github.io/ginkgo/#recommended-continuous-integration-configuration>.

## The recommended flag set

Build the CLI at the version in your `go.mod` and run the binary, so the CLI always matches the library and signals reach it (→ "When CI signals the run"):

```bash
go build -o bin/ginkgo github.com/onsi/ginkgo/v2/ginkgo    # add bin/ to .gitignore
bin/ginkgo \
  -r -p --randomize-all --randomize-suites \
  --fail-on-pending --fail-on-empty --keep-going \
  --cover --coverprofile=cover.profile --race --trace \
  --json-report=report.json --output-dir=.ginkgo-report \
  --timeout=TIMEOUT --poll-progress-after=Xs --poll-progress-interval=Ys
```

| Flag | Why |
|---|---|
| `-r` | recursively find and run every suite |
| `-p` | run each suite in parallel (→ `ginkgo:parallelism`; set `--procs=N`/`--compilers=N` if CPU detection is wrong) |
| `--randomize-all` / `--randomize-suites` | shuffle all specs and the suite order to surface spec pollution (→ `ginkgo:running`) |
| `--fail-on-pending` | fail if any `Pending` specs were committed |
| `--fail-on-empty` | fail if no specs ran (usually a malformed filter) |
| `--keep-going` | don't stop at the first failed suite — collect all failures |
| `--cover --coverprofile=cover.profile` | compute coverage into one merged profile (→ `ginkgo:reporting`) |
| `--race` | run with the race detector; it adds ~1s per suite, which `GORACE=atexit_sleep_ms=0` removes (→ `ginkgo:parallelism`) |
| `--trace` | full stack traces on failure (worth it without a local feedback loop) |
| `--json-report=report.json` | structured results for diagnosis and downstream tools (→ `ginkgo:debugging-failures`) |
| `--timeout=TIMEOUT` | cap the whole run (default 1h — often not enough) |
| `--poll-progress-after`/`--poll-progress-interval` | emit progress reports for stuck specs (→ `ginkgo:timeouts-and-async`) |

## Running a plan in CI

If the repo has a plan (→ `ginkgo:plans`), CI and `make test` run what developers run. Put the CI-only flags from the table in a `ci` plan that `extends` the everyday plan (`"ci": {"extends": "test", "flags": ["--race", "--randomize-suites", …]}`), and run it with the same binary. Don't extend a `race` plan that sets `GORACE=atexit_sleep_ms=0`: CI would inherit its shortened race-detector exit sleep.

```bash
bin/ginkgo -plan=ci -plan-proc-scale=fit
```

- **The plan replaces `-r -p`**: it picks the packages and per-suite `procs`. Every other flag in the table still applies, in the plan's `flags` or typed (typed wins).
- **Set `--timeout` below your CI job's limit**, so Ginkgo ends the plan itself, with reports written.
- **On a runner smaller than the plan's `max-procs`, `fit` reshapes the everyday split** (on 4 cores a 16-of-24-proc suite gets 3). To keep CI's existing shape, give `ci` its own `max-procs` and `run` → `ginkgo:plans`.

## The exit-code safeguards — CI's real value

Three safeguards make CI fail on mistakes that pass silently on a developer's machine:

- **`--fail-on-pending`** — a committed `Pending`/`PIt`/`XIt` becomes a CI failure, so dev-time placeholders can't rot into the suite.
- **`--fail-on-empty`** — a typo'd `--label-filter` (or an over-aggressive `--skip`) that selects *zero* specs fails instead of falsely passing.
- **Committed programmatic focus** exits non-zero without any flag → `ginkgo:filtering`.

## Collecting artifacts

Point reports and profiles at one directory and upload it as a build artifact:

- `--output-dir=.ginkgo-report` collects the JSON report (merged across all suites under `-r`) plus coverage and profiles into one place. → `ginkgo:reporting` for `--keep-separate-reports` and the other formats.
- `--junit-report=junit.xml` *additionally* if your CI renders JUnit; keep `--json-report` as the source of truth, as JUnit loses Ginkgo metadata.
- `--gocoverdir=DIR` additionally has every process write Go binary coverage data (for `go tool covdata`) to `DIR`; it implies `--cover`. Pass the flag, not `GOCOVERDIR`, which test binaries ignore. It isn't placed under `--output-dir`, so upload it separately.
- To retry only what failed, keep `report.json` and rerun with `--focus-failures=report.json` (→ `ginkgo:filtering`).
- Diagnose failures straight from `report.json` with `jq` → `ginkgo:debugging-failures`.

## CI-friendly console output

- **`--github-output`** — formats the console log for GitHub Actions readability (grouped, annotated).
- **`--force-newlines`** — flush line-by-line for CI systems that only flush on newline.
- **`--no-color`** (or `GINKGO_NO_COLOR=TRUE`) — drop ANSI codes from logs that don't render them.

## When CI signals the run

A `SIGTERM` or `SIGINT` that reaches only the `ginkgo` CLI (a CI timeout, `docker stop`, a pod shutdown, `kill <pid>`) interrupts the running suites, as `^C` does (a `^C` that reaches both counts once). If the CLI is `kill -9`'d, the suites are still interrupted once, so cleanup runs.

- **Suites** run their cleanup and reporting nodes. No more suites start (`--repeat` and `--until-it-fails` stop too), and those unstarted are reported **not run**, a placeholder in every report format. Reports are written first, then profiles; a missing profile is a warning. The last line reads `Ginkgo ran 1 of 3 suites in 1.6s (interrupted by SIGTERM)`, and **`ginkgo` exits by the signal: 130 for `SIGINT`, 143 for `SIGTERM`**, as an interrupted `ginkgo watch` does. A third interrupt kills any suite process still running 5 seconds later.
- **`go run` dies on `SIGTERM` without passing it on.** Run the built binary.
- **The signal reaches the suites' processes, not the ones your specs start.** A server or `gexec` session outlives `ginkgo` unless the spec stops it in cleanup (`DeferCleanup(func() { session.Kill().Wait() })`). `^C` reaches them, as does signalling the process group (`kill -INT -<pgid>`).
- **An `--exec` wrapper must keep file descriptor 3 open** (`sudo` closes inherited descriptors by default) and `exec` the test binary rather than run it as a child: the CLI kills only the process it started.
- **A plan holds the output of suites running side by side until the next `--plan-output-interval` tick** (10s). A `kill -9` of the CLI loses that much; a `SIGTERM`, `SIGINT` or a suite finishing flushes at once. Lower the interval if hard kills are routine (→ `ginkgo:plans`).
- **Suites built with an older Ginkgo, and bare test binaries**, hear only signals that reach them directly; the CLI still reports and exits by the signal, on Windows too.

→ `ginkgo:timeouts-and-async` for what a suite does when interrupted.

## Flakes and timeouts in CI

- **Collect, don't bail.** `--keep-going` plus Ginkgo's default keep-going *within* a suite gives the full failure picture. Avoid `--fail-fast` in CI — it truncates the report (→ `ginkgo:debugging-failures`).
- **Don't paper over flakes.** `--flake-attempts=N` exists, but treat it as explicit, temporary tech debt rather than a standing CI flag — fix the root cause (→ `ginkgo:ordering-and-flakes`).
- **Add `--poll-progress-after`/`--poll-progress-interval`** so a stuck spec emits a progress report (current node + goroutine stacks) instead of silently eating the `--timeout` budget; `120s`/`30s` suit long suites. If you precompile and run elsewhere, set `--source-root` so progress reports can show source.

## See also

- A checked-in plan, and wiring `make test` to it → `ginkgo:plans`
- The CLI surface and randomization → `ginkgo:running`
- Report formats, programmatic reporters, and profiling → `ginkgo:reporting`
- Reading the JSON report after a failed CI run → `ginkgo:debugging-failures`
