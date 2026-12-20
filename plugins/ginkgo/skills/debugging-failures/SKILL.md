---
name: debugging-failures
description: Diagnose a failing Ginkgo suite as an agent — always run with --json-report into a predictable temp/gitignored location, read the terminal verdict line, then use jq to extract structured failure details (name, message, file:line, panic value, captured logs). Covers the panicked-vs-failed trap, panic locations pointing into the Go runtime, parallel output interleaving, reproducing with --seed, and progress reports for hangs. Use when a suite failed and you need to know why. Also invokable as /ginkgo:debugging-failures.
---

# Debugging Ginkgo failures (especially as an agent)

Ginkgo's terminal output is good for a human; for *programmatic* diagnosis, prefer a hybrid: **terminal for the verdict, JSON + `jq` for the details.** This is empirically the most reliable, lowest-token workflow. Docs: <https://onsi.github.io/ginkgo/#reporting-and-profiling-suites>.

## The workflow: one run, JSON-first diagnosis

```bash
# One invocation gives you BOTH the human verdict on the terminal AND a structured report.
# --json-report does NOT suppress console output, so you don't pay for two runs.
ginkgo -r -p --no-color --json-report=report.json --output-dir=.ginkgo-report
```

**If the repo has a plan** (`ls .ginkgo/plans.jsonc`; → `ginkgo:running`), run the team's plan instead of `-r -p`, so you reproduce what they and CI run:

```bash
ginkgo -plan=test --no-color --json-report=report.json --output-dir=.ginkgo-report
```

- `-plan` refuses `-r` and `-p`; the report flags still work and merge every suite into one report. Narrow a plan with `--focus` or `--label-filter` as usual.
- Output from different suites is never interleaved: all but the earliest running suite print whole when they finish.
- The run ends with a table of every suite's result in place of one `FAIL!` verdict. A suite marked `NOT RUN` never started: an earlier suite failed (add `--keep-going` to run the rest), or the run was interrupted. `NOT RUN: timeout elapsed` means `--timeout` ran out first.

1. **Read the terminal tail** for the one-line verdict: `FAIL! -- 5 Passed | 6 Failed | 1 Pending | 1 Skipped`. Cheap, immediate.
2. **If there are failures, query the JSON with `jq`** (filters below) to get exactly the failing specs — stable, addressable, order-independent.
3. **Clean up** the report dir when done.

Why hybrid and not one or the other:
- **Terminal-only** is brittle to parse (free-form text) and, **under `-p`, interleaves failures in nondeterministic order**.
- **JSON-only** is wasteful if you dump it: the full `report.json` is ~9× the tokens of the terminal output. A `jq` failures-only extraction is a fraction of either. The discipline is *filter, don't dump*.

## Where the JSON lands (use --output-dir deliberately)

- `--json-report=report.json` alone writes `report.json` to the **current directory** — which scatters into package dirs under `-r` and risks getting committed.
- **Prefer `--output-dir=DIR`** to collect everything in one known place (auto-created). With `-r`, all suites **merge into one `DIR/report.json`** — ideal: one file, one set of `jq` filters.
- Use a **gitignored or temp** location: a repo-local `.ginkgo-report/` (add it to `.gitignore`) or an absolute temp path (`--output-dir=/tmp/ginkgo-report`). Don't leave `report.json` in the working tree.
- `--keep-separate-reports` (with `-r`) writes one `PACKAGE_report.json` per package instead of merging — only reach for it when you must attribute failures per package.

## The jq filters (tested against the real schema)

The report is an **array of suite reports**, each with a `.SpecReports[]` array.

**Verdict / counts per suite:**
```bash
jq -r '.[] | "\(.SuiteDescription): \([.SpecReports[].State]|group_by(.)|map("\(length) \(.[0])")|join(", "))"' .ginkgo-report/report.json
```

**All failures — name, location, message** (the workhorse). **Select `failed` *and* `panicked` *and* `timedout`** — see the trap below:
```bash
jq -r '.[].SpecReports[]
  | select(.State=="failed" or .State=="panicked" or .State=="timedout")
  | "[\(.State|ascii_upcase)] \((.ContainerHierarchyTexts+[.LeafNodeText])|join(" > "))\n  \(.Failure.Location.FileName):\(.Failure.Location.LineNumber)\n  \(.Failure.Message)"' .ginkgo-report/report.json
```

**Panics — the real user-code line** (the headline location lies; see below):
```bash
jq -r '.[].SpecReports[] | select(.State=="panicked")
  | "PANIC: \(.Failure.ForwardedPanic)\n\(.Failure.Location.FullStackTrace)"' .ginkgo-report/report.json
```

**Drill into one spec by name, with its captured logs:**
```bash
jq -r '.[].SpecReports[] | select(.LeafNodeText|test("SUBSTRING"))
  | "STATE: \(.State)\n\(.Failure.Message)\n--- GinkgoWriter ---\n\(.CapturedGinkgoWriterOutput // "(none)")"' .ginkgo-report/report.json
```

**Slowest specs:**
```bash
jq '.[0].SpecReports | map([(.ContainerHierarchyTexts+[.LeafNodeText])|join(" "), .RunTime/1e9]) | sort_by(.[1]) | reverse | .[0:10]' .ginkgo-report/report.json
```

## Schema facts you need

- `State`: `passed | failed | panicked | pending | skipped | timedout | interrupted | aborted`.
- Spec name = `ContainerHierarchyTexts` (array) + `LeafNodeText`.
- `Failure.Message` — the failure text (Gomega's full expected/got block for assertions).
- `Failure.Location.{FileName,LineNumber,FullStackTrace}`.
- `Failure.ForwardedPanic` — the panic value (only meaningful for `panicked`).
- `Failure.FailureNodeType` — e.g. `BeforeEach` vs `It`, so you know a *setup* node failed.
- `CapturedGinkgoWriterOutput` — `GinkgoWriter` logs (omitted if empty).
- `SpecEvents[]` — `By(...)` steps and node enter/exit (does **not** include raw GinkgoWriter text).
- `ParallelProcess` — which worker ran the spec (`-p`).
- `AdditionalFailures[]` — failures beyond the primary `Failure` (e.g. a failing `AfterEach` or `DeferOnFailure` callback). Usually the primary is the first failure; an `AbortSuite` takes over as primary and the earlier failure moves here.

## The three traps that bite agents

1. **`panicked` is not `failed`.** `select(.State=="failed")` silently misses panics. Always include `"panicked"` (and `"timedout"`).
2. **A panic's `Location.FileName` points into the Go runtime**, not your code (e.g. `runtime_faststr.go`). The real line is in `Failure.ForwardedPanic` + `Failure.Location.FullStackTrace`.
3. **`--fail-fast` truncates the report** to whatever ran before the stop. For a full failure picture, *don't* use it — Ginkgo keeps going within a suite by default; use `--keep-going` with `-r` so one failing package doesn't stop the others.

## Reproduce, then narrow

- Every run prints its **random seed**. Reproduce the exact order with `ginkgo --seed=N`.
- Narrow to the failing spec with `--focus="<regex over the full name>"` or `--focus-file=file:line` (the failure's own line works), or rerun only last run's failures with `--focus-failures=report.json` (→ `ginkgo:filtering`). Avoid committing `FIt`.
- Re-run the one spec with `-v` (or `-vv --trace`) for the full inline **timeline** — `By` steps, `GinkgoWriter` output, and the failure point in execution order. Reserve this verbosity for a specific elusive spec; it's noise across a whole suite.

## When teardown destroys the evidence

- **Capture it in code:** a `DeferOnFailure` callback runs before teardown, only on failure; what it records lands in the spec's JSON (`ReportEntries`, `CapturedGinkgoWriterOutput`). → `ginkgo:writing-specs`.
- **Pause for a human:** `--sleep-on-failure=30m` (serial only) holds the failed spec before teardown until the timer or `^C`. Not for agents or CI.

## When a parallel process vanishes

If a process dies mid-run under `-p` (a panic in a goroutine the spec started, a runtime `fatal error:`, an `os.Exit` in library code, a kill), the suite fails and the reports are still written. **Read the terminal first.** After the summary, the CLI prints a block for each process that never reported back:

```
Ginkgo parallel process 3 exited before reporting its results.
  Exit: exit status 2
  Running: [It] Cluster creates a cluster  /path/to/cluster_test.go:93
  Output:
    panic: ...
```

- `Running` names the spec, or the suite node such as `[BeforeSuite]`, that was in flight. That is your starting point.
- `Output` includes the runtime's panic text and stack under the default interceptor.
- Two things are still lost: the one-line header of a `fatal error:` (the stack still shows), and anything the process wrote before an `os.Exit`. For those, rerun with `--output-interceptor-mode=none`.

The JSON report carries the same facts. The suite has `SuiteSucceeded: false`, one entry in `SpecialSuiteFailureReasons` per vanished process (naming its exit and the spec it was running), the specs the process finished (with their outcome and failure message, but not their captured output or report entries), and a **failed spec for the one that was in flight** whose `CapturedStdOutErr` is everything the process printed. Find them with:

```bash
jq '.[].SpecialSuiteFailureReasons' report.json
jq '.[].SpecReports[] | select(.State == "failed" and (.Failure.Message | startswith("Parallel process"))) | {spec: .LeafNodeText, location: .LeafNodeLocation, proc: .ParallelProcess, message: .Failure.Message, output: .CapturedStdOutErr}' report.json
```

A `ReportAfterSuite` node still runs on process 1 with this partial report; if process 1 is the one that vanished, the CLI writes the report files itself.

## When it's a hang, not a failure

A stuck spec emits no failure. Get a snapshot of what's running without stopping the suite: send **`SIGINFO` (`Ctrl+\` is `SIGQUIT`; macOS `Ctrl+T` = `SIGINFO`)** or **`SIGUSR1` on Linux** — Ginkgo prints the current node, goroutine stacks, and the last `GinkgoWriter` lines (a *progress report*). Make stuck specs auto-report with `--poll-progress-after=120s --poll-progress-interval=30s` (or per-node `PollProgressAfter`). Progress reports also appear in the JSON. → `ginkgo:timeouts-and-async` for making specs interrupt cleanly.

## Other formats

`--junit-report` / `--teamcity-report` / `--gojson-report` exist but lose Ginkgo metadata — use them only to feed an external CI system. For diagnosis, the native `--json-report` is richer. → `ginkgo:reporting`.
