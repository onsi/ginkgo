---
name: debugging-failures
description: Use when a suite failed and you need to know why, or a spec hangs: run with --json-report, read the verdict, extract failures with jq, panicked-vs-failed, vanished parallel processes, progress reports.
---

# Debugging Ginkgo failures (especially as an agent)

Ginkgo's terminal output is good for a human; for *programmatic* diagnosis, prefer a hybrid: **terminal for the verdict, JSON + `jq` for the details.** This is empirically the most reliable, lowest-token workflow. Docs: <https://onsi.github.io/ginkgo/#reporting-and-profiling-suites>.

## The workflow: one run, JSON-first diagnosis

```bash
# One invocation gives you BOTH the human verdict on the terminal AND a structured report.
# --json-report does NOT suppress console output, so you don't pay for two runs.
ginkgo -r -p --no-color --json-report=report.json --output-dir=.ginkgo-report
```

**If the repo has a plan** (`.ginkgo/plans.jsonc` here or in a parent, up to the module root → `ginkgo:plans`), run it instead of `-r -p`, so you reproduce what the team and CI run. Give `--output-dir` an absolute path: a relative one resolves in the plan's directory, not yours.

```bash
ginkgo -plan=test -plan-proc-scale=fit --no-color --json-report=report.json --output-dir="$PWD/.ginkgo-report"
```

The run ends with a table of every suite's result in place of one `FAIL!` verdict. A suite marked `NOT RUN` never started: an earlier suite failed (add `--keep-going` to run the rest), or the run was interrupted. `NOT RUN: timeout elapsed` means `--timeout` ran out first.

1. **Read the terminal tail** for the one-line verdict: `FAIL! -- 5 Passed | 6 Failed | 1 Pending | 1 Skipped`. Cheap, immediate.
2. **If there are failures, query the JSON with `jq`** (filters below) to get exactly the failing specs — stable, addressable, order-independent.
3. **Clean up** the report dir when done.

Why hybrid: **terminal-only** is brittle to parse and, **under `-p`, interleaves failures in nondeterministic order**; **JSON-only** is wasteful if you dump it (the full `report.json` is ~9× the tokens of the terminal output). The discipline is *filter, don't dump*.

## Where the JSON lands (use --output-dir deliberately)

- `--json-report=report.json` alone writes one `report.json` (merged under `-r`) to the **current directory**, where it risks getting committed.
- **Prefer `--output-dir=DIR`**, which is auto-created and, under `-r`, merges all suites into one `DIR/report.json`: one file, one set of `jq` filters. Use a **gitignored or temp** location (a repo-local `.ginkgo-report/` in `.gitignore`, or `/tmp/ginkgo-report`), never the working tree.
- `--keep-separate-reports` writes one `PACKAGE_report.json` per package instead; reach for it only to attribute failures per package.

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
jq '[.[].SpecReports[] | [(.ContainerHierarchyTexts+[.LeafNodeText])|join(" "), .RunTime/1e9]] | sort_by(.[1]) | reverse | .[0:10]' .ginkgo-report/report.json
```

## Schema facts you need

- `State`: `passed | failed | panicked | pending | skipped | timedout | interrupted | aborted`.
- Spec name = `ContainerHierarchyTexts` (array) + `LeafNodeText`.
- `Failure.Message` — the failure text (Gomega's full expected/got block for assertions).
- `Failure.Location.{FileName,LineNumber,FullStackTrace}`.
- `Failure.ForwardedPanic` — the panic value (only meaningful for `panicked`).
- `Failure.FailureNodeType` — e.g. `BeforeEach` vs `It`, so you know a *setup* node failed.
- `CapturedGinkgoWriterOutput` — `GinkgoWriter` logs (omitted if empty).
- `SpecEvents[]` — `By(...)` steps and node enter/exit (not raw GinkgoWriter text).
- `ParallelProcess` — which worker ran the spec.
- `AdditionalFailures[]` — failures beyond the primary `Failure` (e.g. a failing `AfterEach` or `DeferOnFailure` callback); an `AbortSuite` takes over as primary and the earlier failure moves here.

## The three traps that bite agents

1. **`panicked` is not `failed`.** `select(.State=="failed")` silently misses panics. Always include `"panicked"` (and `"timedout"`).
2. **A panic's `Location.FileName` points into the Go runtime**, not your code (e.g. `runtime_faststr.go`). The real line is in `Failure.ForwardedPanic` + `Failure.Location.FullStackTrace`.
3. **`--fail-fast` truncates the report** to whatever ran before the stop. Don't use it: Ginkgo keeps going within a suite by default, and `--keep-going` does the same across suites.

## Reproduce, then narrow

- Every run prints its **random seed**. Reproduce the exact order with `ginkgo --seed=N`.
- Narrow to the failing spec with `--focus="<regex over the full name>"` or `--focus-file=file:line` (the failure's own line works), or rerun only last run's failures with `--focus-failures=report.json` (→ `ginkgo:filtering`).
- Re-run the one spec with `-v` (or `-vv --trace`) for the full inline **timeline** — `By` steps, `GinkgoWriter` output, and the failure point in execution order.  Reserve it for one elusive spec.

## When teardown destroys the evidence

- **Capture it in code:** a `DeferOnFailure` callback runs before teardown, only on failure; what it records lands in the spec's JSON (`ReportEntries`, `CapturedGinkgoWriterOutput`). → `ginkgo:writing-specs`.
- **Pause for a human:** `--sleep-on-failure=30m` (serial only) holds the failed spec before teardown. Not for agents or CI.

## When a parallel process vanishes

If a process dies mid-run under `-p` (a panic in a goroutine the spec started, a `fatal error:`, an `os.Exit`, a kill), the suite fails and the reports are still written. **Read the terminal first.** After the summary, the CLI prints a block for each process that never reported back:

```
Ginkgo parallel process 3 exited before reporting its results.
  Exit: exit status 2
  Running: [It] Cluster creates a cluster  /path/to/cluster_test.go:93
  Output:
    panic: ...
```

- `Running` names the spec, or the suite node such as `[BeforeSuite]`, that was in flight. That is your starting point.
- A `fatal error:` header and anything written before an `os.Exit` are lost; rerun with `--output-interceptor-mode=none` to see them.

The JSON report carries the same facts: `SuiteSucceeded: false`, one `SpecialSuiteFailureReasons` entry per vanished process, and a **failed spec for the one in flight** whose `CapturedStdOutErr` is everything the process printed. Find them with:

```bash
jq '.[].SpecialSuiteFailureReasons' .ginkgo-report/report.json
jq '.[].SpecReports[] | select(.State == "failed" and (.Failure.Message | startswith("Parallel process"))) | {spec: .LeafNodeText, location: .LeafNodeLocation, proc: .ParallelProcess, message: .Failure.Message, output: .CapturedStdOutErr}' .ginkgo-report/report.json
```

## When the failure is a data race

Under `--race`, a spec that races is `failed` with the message `Data race detected`, even if its assertions pass, and `FlakeAttempts` doesn't rescue it.

- **Read the stacks in the `WARNING: DATA RACE` block, not just the spec's name.** Ginkgo blames the spec that was running when the race was reported, so a goroutine left behind by an earlier spec can fail a later one.
- A race with no spec or suite node to blame fails the suite: look for `Data race detected` in `SpecialSuiteFailureReasons`.
- A race before `RunSpecs`, or reported as the process exits, fails the run but is in no report: read the terminal.

## When it's a hang, not a failure

A stuck spec emits no failure. Get a snapshot of what's running without stopping the suite: send **`SIGINFO` (`Ctrl+\` is `SIGQUIT`; macOS `Ctrl+T` = `SIGINFO`)** or **`SIGUSR1` on Linux** — Ginkgo prints a *progress report*: the current node, goroutine stacks, and the last `GinkgoWriter` lines. Make stuck specs auto-report with `--poll-progress-after=120s --poll-progress-interval=30s` (or per-node `PollProgressAfter`); progress reports also appear in the JSON.

## See also

- `--junit-report`, `--teamcity-report` and `--gojson-report` lose Ginkgo metadata; use them only to feed an external system → `ginkgo:reporting`
- Making stuck specs interrupt cleanly → `ginkgo:timeouts-and-async`
- Narrowing and rerunning failures → `ginkgo:filtering`
