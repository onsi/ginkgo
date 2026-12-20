---
name: ci
description: Configure Ginkgo for continuous integration — the recommended CLI flag set and the rationale for each flag (-r -p --randomize-all --randomize-suites --fail-on-pending --fail-on-empty --keep-going --cover --race --trace --json-report --timeout --poll-progress-after/-interval), invoking via go run to pin the CLI to go.mod, the exit-code safeguards that catch committed Focus/Pending and empty filters, collecting report and coverage artifacts with --output-dir, CI-friendly output (--github-output/--force-newlines/--no-color), the fixed per-suite cost --race adds (GORACE=atexit_sleep_ms=0), running the same invocation from a checked-in plan (ginkgo -plan=NAME, -plan-proc-scale=fit for smaller runners), and what happens when CI signals the run (SIGTERM/SIGINT, exit status 143/130, --exec and fd 3). Use when setting up or hardening a CI pipeline for a Ginkgo suite.
---

# Ginkgo in CI

A CI invocation should maximize signal — surface flakes and spec pollution, catch mistakes that pass locally, and emit machine-readable artifacts — while collecting *every* failure in one run. This builds on the CLI (`ginkgo:running`) and report formats (`ginkgo:reporting`). Full rationale: <https://onsi.github.io/ginkgo/#recommended-continuous-integration-configuration>.

## The recommended flag set

Invoke via `go run` so the CLI version always tracks the `github.com/onsi/ginkgo/v2` in your `go.mod` — no separately-installed binary to drift (→ `ginkgo:setup`).

```bash
go run github.com/onsi/ginkgo/v2/ginkgo \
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
| `--race` | run with the race detector (costs a fixed ~1s per suite — see below) |
| `--trace` | full stack traces on failure (worth it without a local feedback loop) |
| `--json-report=report.json` | structured results for diagnosis and downstream tools (→ `ginkgo:debugging-failures`) |
| `--timeout=TIMEOUT` | cap the whole run (default 1h — often not enough) |
| `--poll-progress-after`/`--poll-progress-interval` | emit progress reports for stuck specs (→ `ginkgo:timeouts-and-async`) |

## Running a plan in CI

If the repo has a plan (`.ginkgo/plans.jsonc` → `ginkgo:running`), CI and `make test` can run the same invocation as developers, so what passes locally is what CI runs. Put the CI-only flags in a plan that `extends` the everyday one:

```jsonc
// .ginkgo/plans.jsonc
{
  "plans": {
    "test": {
      "max-procs": 24,
      "flags": "--randomize-all --keep-going",
      "run": [
        {"packages": ["./integration"], "procs": 16},
        {"packages": ["./..."], "procs": 4}
      ]
    },
    "ci": {
      "extends": "test",
      "flags": "--randomize-suites --fail-on-pending --fail-on-empty --cover --coverprofile=cover.profile --race --trace --json-report=report.json --output-dir=.ginkgo-report --timeout=40m --poll-progress-after=120s --poll-progress-interval=30s"
    }
  }
}
```

```bash
go run github.com/onsi/ginkgo/v2/ginkgo -plan=ci -plan-proc-scale=fit
```

- **The plan replaces `-r -p`**: the plan picks packages and per-suite `procs`, and `-plan` refuses `-r`, `-p`, `--procs` and package arguments. Every other flag in the table above still applies, in the plan's `flags` or typed (typed wins).
- **`-plan-proc-scale` fits the plan to the runner.** Write the plan for your biggest machine. On a smaller runner, `-plan-proc-scale=fit` multiplies `max-procs` and every entry's `procs` by `min(1, cores / max-procs)` (cores = the CLI's `GOMAXPROCS`), so the plan never asks for more procs than the machine has and is never scaled up. `-plan-proc-scale=0.5` is an explicit factor. Scaled values round to the nearest whole number and never drop below 1. The first output line names the plan, its directory, `max-procs` and the scale. Don't shrink `max-procs` in a child plan to do this: an entry's `procs` can't exceed `max-procs`.
- **`--timeout` is one deadline for the whole plan**, not per suite: each suite that starts gets the time left. Once it passes, nothing more starts and the waiting suites are reported as not run for the timeout. Set it below your CI job's own limit so Ginkgo ends the run itself, with reports written, instead of CI killing it.
- **Reports merge across the plan**: `--json-report` writes one report holding every Ginkgo suite, including suites reported as not run; `--output-dir` collects it with the profiles (→ `ginkgo:reporting`).
- **Plan `env`** reaches the suites' processes and `--exec` programs, never compilation or the CLI.
- Reproduce a CI failure locally with the same plan, scaled to your machine and narrowed from the command line: `ginkgo -plan=ci -plan-proc-scale=fit --focus=…`.

## The exit-code safeguards — CI's real value

Three flags turn "looks green" into "is actually trustworthy." They make CI fail on mistakes that pass silently on a developer's machine:

- **`--fail-on-pending`** — a committed `Pending`/`PIt`/`XIt` becomes a CI failure, so dev-time placeholders can't rot into the suite.
- **`--fail-on-empty`** — a typo'd `--label-filter` (or an over-aggressive `--skip`) that selects *zero* specs fails instead of falsely passing.
- **Committed programmatic focus already fails CI for free.** A *passing* suite that contains `FIt`/`FDescribe`/`Focus` **exits non-zero** — Ginkgo's built-in guard against shipping focus. Don't suppress it; fix it with `ginkgo unfocus` (→ `ginkgo:filtering`).

## Collecting artifacts

Point reports and profiles at one directory and upload it as a build artifact:

- `--output-dir=.ginkgo-report` collects the JSON report (and, under `-r`, merges all suites into one `report.json`) plus coverage/profiles into one place. → `ginkgo:reporting` for `--keep-separate-reports` and the other formats.
- `--junit-report=junit.xml` *additionally* if your CI system renders JUnit — but keep `--json-report` as the source of truth; JUnit loses Ginkgo metadata.
- `--gocoverdir=DIR` additionally has every process write Go binary coverage data (for `go tool covdata`) to `DIR` and implies `--cover`; `GOCOVERDIR` is ignored by test binaries, so pass the flag, not the env var. It isn't placed under `--output-dir`.
- To retry only what failed, keep `report.json` and rerun with `--focus-failures=report.json` (→ `ginkgo:filtering`).
- An agent or human then diagnoses failures straight from `report.json` with `jq` → `ginkgo:debugging-failures`.

## CI-friendly console output

- **`--github-output`** — formats the console log for GitHub Actions readability (grouped, annotated).
- **`--force-newlines`** — flush output line-by-line for CI systems that only flush on newline.
- **`--no-color`** (or `GINKGO_NO_COLOR=TRUE`) — drop ANSI codes from logs that don't render them.

## The race detector's fixed per-suite cost

`--race` adds about a second to **every** suite, no matter how few specs it has. ThreadSanitizer sleeps for one second at process exit (`atexit_sleep_ms`, its default) so that races reported by goroutines still running at exit aren't lost, and Ginkgo has to wait for the processes it spawned. Under `-r -p` that lands in the gap *between* suites, where it looks exactly like compilation.

**The tell is that it's flat across package size** — a 2-spec package pays the same as a 2000-spec package. A build cost can't behave that way; a per-process cost must. If you're auditing a slow race-enabled run, measure with precompiled binaries (`ginkgo build -r`) so compilation is excluded by construction rather than by inference.

Remove it by zeroing the sleep:

```bash
GORACE=atexit_sleep_ms=0 go run github.com/onsi/ginkgo/v2/ginkgo -r -p --race ...
```

This slightly weakens detection at the very *end* of a suite — a reasonable trade for a suite whose races are found by its specs rather than at teardown, but not one to make blindly. Write the reason at the call site.

## When CI signals the run: SIGTERM, SIGINT and exit status

A `SIGTERM` or `SIGINT` that reaches only the `ginkgo` CLI (a CI timeout, `docker stop`, a Kubernetes pod shutdown, `kill <pid>`) now interrupts the suites it is running. Before, the specs ran on and passed, later suites were silently skipped, and the run printed `Test Suite Passed` and exited 0. Now:

- Interrupted suites run their cleanup and reporting nodes, suites that never started are listed as **not run** (with a placeholder in every report format, as for `--timeout`), reports are written before profiles, and a missing profile is only a warning.
- **`ginkgo` exits by the signal: 130 for `SIGINT`, 143 for `SIGTERM`.** A CI job that used to "pass" when its time ran out now fails; that is the point. A script calling `ginkgo` stops too.
- The CLI never forwards the signal. It tells each suite process how many interrupts it has received over a pipe the process inherits as **file descriptor 3** (so a `^C` that reaches everything still counts once). If the CLI is killed outright, the closed pipe interrupts the processes so their cleanup runs. A third interrupt kills a process still running 5 seconds later.
- **`go run` catches `SIGINT` but dies on `SIGTERM` without passing it on.** If CI stops the job by signalling the process it started, signal the whole process group, or build the CLI and run the binary directly: `go build -o ginkgo github.com/onsi/ginkgo/v2/ginkgo`.
- **An `--exec` wrapper must keep file descriptor 3 open** for the test binary. One that closes inherited descriptors (`sudo` does by default) leaves the suite hearing only the signals that reach it directly; the CLI still reports the unrun suites and exits by the signal. A wrapper that runs the binary as a child instead of `exec`ing it is not killed by the CLI's 5-second kill.
- Windows has no pipe (Ctrl-C reaches every attached process) but the CLI still reports the unrun suites and exits 130/143. Suites built with an older Ginkgo hear only direct signals.

→ `ginkgo:timeouts-and-async` for what a suite does when interrupted. Docs: <https://onsi.github.io/ginkgo/#interrupting-aborting-and-timing-out-suites>.

## Flakes and timeouts in CI

- **Collect, don't bail.** `--keep-going` (across suites) plus Ginkgo's default keep-going *within* a suite gives you the full failure picture in one run. Avoid `--fail-fast` in CI — it truncates the report (→ `ginkgo:debugging-failures`).
- **Don't paper over flakes.** `--flake-attempts=N` exists, but treat it as explicit, temporary tech debt rather than a standing CI flag — fix the root cause (→ `ginkgo:ordering-and-flakes`).
- **Set `--timeout` deliberately** (default 1h) and add `--poll-progress-after`/`--poll-progress-interval` so a stuck spec emits a progress report (current node + goroutine stacks) instead of silently eating the budget. For long suites, `120s`/`30s` are reasonable; skip them for fast unit suites. If you precompile and run elsewhere, set `--source-root` so progress reports can show source. Under a plan, `--timeout` bounds the whole plan.

## See also

- The CLI surface, randomization, and writing a plan → `ginkgo:running`
- Choosing a plan's `procs`, `max-procs` and `alone` → `ginkgo:parallelism`
- Report formats, programmatic reporters, and profiling → `ginkgo:reporting`
- Reading the JSON report after a failed CI run → `ginkgo:debugging-failures`
