---
name: plans
description: Use when a repo has or should have a checked-in plan, or to add, edit, run or size one: .ginkgo/plans.jsonc, ginkgo -plan=NAME, procs, max-procs, alone, -plan-proc-scale, make test wiring.
---

# Plans: a checked-in `ginkgo -r -p`

Plans are in beta: the file format, flags and output may still change in a minor release.

`ginkgo -r -p` runs suites one after another, each in parallel. A **plan** runs the same packages and flags by name under one proc budget: small suites run side by side, heavy ones get the machine. Docs: <https://onsi.github.io/ginkgo/#running-plans-shared-configuration-and-concurrent-suites>.

## The file

`.ginkgo/plans.jsonc` is JSON with `//` comments and trailing commas. Ginkgo looks in the current directory, then each parent, **up to the module (or `go.work`) root**, so a nested module needs its own file unless a `go.work` covers it. It runs as if typed in the directory holding `.ginkgo`, so **relative paths you type (`--output-dir`, report names) resolve there**. `ginkgo -plan=unknown` lists `Available plans`.

The minimum is `max-procs` plus, for each entry in `run`, `packages` and `procs`:

```jsonc
{"plans": {"test": {"max-procs": 8, "run": [{"packages": ["./..."], "procs": 2}]}}}
```

A realistic plan (`ci` shows some of `ginkgo:ci`'s flags):

```jsonc
// .ginkgo/plans.jsonc
{
  "$schema": "https://raw.githubusercontent.com/onsi/ginkgo/master/docs/schema/plans.v1.json",
  "plans": {
    "test": {
      "max-procs": 24,
      "flags": ["--randomize-all", "--keep-going"],
      "env": {"GOMAXPROCS": "2"},
      "run": [
        {"packages": ["./db"], "procs": 1, "alone": true},
        {"packages": ["./integration"], "procs": 16},
        {"packages": ["./..."], "procs": 4}
      ]
    },
    // skip the race detector's 1s sleep at each process exit: our specs find our races
    "race": {"extends": "test", "flags": ["--race"], "env": {"GORACE": "atexit_sleep_ms=0"}},
    // extends test, not race: CI keeps the race detector's full exit sleep
    "ci": {"extends": "test", "flags": ["--race", "--randomize-suites", "--fail-on-empty", "--json-report=report.json", "--timeout=40m"]}
  }
}
```

**To turn `ginkgo -r -p --randomize-all --keep-going` into a plan**: drop `-r -p` and any `--procs`, move the other flags (`--skip-package` too) into `flags`, and end `run` with `./...` after entries for the `alone` and heavy suites. These stay outside the plan:

- **Env your Makefile computes**: suites inherit the CLI's environment; `env` adds or overrides, never removes. Fixed go settings (`GOEXPERIMENT`, `GOFLAGS`) belong in `build-env`.
- **A lane that picks packages at run time**: a plan's packages are static.
- **A trailing `go test ./...`**, if you also run suites under `go test`.

## Writing it

- **Entries**: `packages` (relative to the plan's directory), `procs` (per suite, like `--procs`; at most `max-procs`), and optionally `skip`, `flags`, `env`, `alone`. **A package runs once, in the first entry that selects it and doesn't skip it** (through `skip` or `--skip-package`), so a later entry can run what an earlier one skips; a `--skip-package` in the plan's own `flags` covers every entry, unless an entry sets its own, which replaces it. `["./db", "./..."]` is fine (a `/...` skips everything already selected, its own root too), `["./...", "./db"]` is an error.
- **`skip`** leaves packages out of one entry, written as `packages` are: `"skip": ["./internal/docs", "./vault/..."]` (`/...` takes everything under it too). A path that doesn't exist, holds no tests, or isn't reached by the entry's `packages` is an error. When a later entry names the package, use `skip`, not `--skip-package`: one you type replaces the entry's, and the plan is then refused. `--skip-package` also differs in matching plain text against paths.
- **`extends`** names one parent: the child inherits `max-procs` and `run` unless it sets its own, its `flags` layer after the parent's, and `env` and `build-env` merge, child winning.
- **`flags` is a list of strings, one argument each** (`["--label-filter=!slow && !flaky"]`; a flag and its value may be two elements). A string is a structural error that shows the list it means.
- **Flags layer**: parent, plan, entry, then what you type. The last to set a flag wins, whatever the value (`--race=false`), and a list flag like `--focus` or `--gcflags` is replaced whole (`--gcflags=` clears it), so `ginkgo -plan=test --focus=billing -v` narrows a plan. **A typed `--label-filter` replaces a guard** like the plan's `!flaky`: narrow with `--focus`, or repeat the guard. Run-wide flags (report flags, `--output-dir`, `--keep-going`, `--timeout`, `--repeat`, `--randomize-suites`, `--compilers`, build flags like `--race`, `--cover`, `--tags`) go in a plan's `flags` or on the command line, **not an entry's**.
- **`-plan` refuses** package arguments, `-r`, `-p`, `--procs`/`--nodes`, `--fd` and `--execution-trace`. `-plan` and `-plan-proc-scale` can only be typed; `watch` and `build` don't take them.
- **`env`** reaches the suites' processes and `--exec` programs, never compilation or the CLI.
- **`build-env`** (on a plan, never an entry) reaches the `go` commands that find, describe and compile the suites, never the suites, `--exec` or `--after-run-hook`: `"build-env": {"CGO_ENABLED": "0", "GOFLAGS": "-tags=e2e"}`. Each variable replaces an inherited one whole, `GOFLAGS` included. Set linker flags with `--ldflags`: `go` ignores a `-ldflags` in `GOFLAGS` when Ginkgo runs suites. `PATH` in it doesn't choose which `go` runs: use `GOTOOLCHAIN`, or `PATH` in the shell. Don't export these around `ginkgo`: the specs, and any `go build` they run, would inherit them. `GINKGO_COMPILE_BATCH` and `GINKGO_GOBINARY` have no effect in it.
- **A structural error anywhere fails every `-plan=`**: invalid JSONC, an unknown key, a wrong type, a bad plan name. **An unknown parent or a bad flag surfaces only when you run that plan or one that extends it.**
- **Every error in a plan's packages comes before the run's first line**, a package that doesn't exist included.
- **A warning after the start line** names an entry whose `/...` finds suites but none that are new, an entry that `skip` or `--skip-package` leaves with no suites, a package named outright that has no test files, and a `--skip-package` name that matches no package.

## Sizing it

- **`procs`**: 1 for a suite that isn't parallel-safe (above 1 → `ginkgo:parallelism`), most of the budget for a heavy integration suite, 2-4 for the tail. Then read the summary's Time column: widen the suite that dominates, narrow one that gains nothing. Re-read it after scaling, which can leave an entry at 1 proc, in series.
- **`max-procs`** is the core count of the **largest machine** that runs the plan, or less when that machine is shared or the repo already chose a cap. Elsewhere use `-plan-proc-scale=fit`, which scales `max-procs` and every `procs` by `min(1, cores / max-procs)`, rounded, never below 1 (`=0.5` is a factor; `=max-procs:8` makes the total 8, even above the plan's own). Don't shrink `max-procs` in a child plan unless the child also sets its own `run`: an entry's `procs` can't exceed it.
- **`fit` reads the `GOMAXPROCS` the CLI sees**: one exported in `make` or CI lowers it, one in the plan's `env` doesn't. Ginkgo never sets `GOMAXPROCS` for the suites. For a plan running many procs at once, consider setting it in `env`, then measure: it isn't scaled with the plan, and programs a suite starts (`go build`, gexec sessions) inherit it.
- **`alone`** runs the entry's suites with nothing else running: fixed ports or other unsharded global state, a shared database, a suite that reads or walks the source tree while another writes into it, benchmarks (`Serial` is the in-suite counterpart → `ginkgo:ordering-and-flakes`). A plan is the first time your suites overlap: run a new one a few times with `--randomize-suites` before trusting it.
- **The queue is strictly ordered**: the head starts once it has compiled and fits under `max-procs`, and nothing behind it jumps ahead. List `alone` and big entries first.
- **A line under the summary table names a suite to list first**: `./internal/vault waited 84s for its turn: listed first, it could have ended this run about 64s sooner`. The saving is an estimate (a suite's time changes with what runs beside it). To act on it, name that package in an entry before the `/...` that reaches it.

## Running it

- **Without `--keep-going`** the first failure (a compile failure too) stops new starts; running suites finish and the rest are reported **NOT RUN**, more of the queue the further the plan is scaled down. Hence `--keep-going` in the everyday plan.
- **A package that fails to compile, or has no test files, leaves the queue when it reaches the head**, so the suites listed before it still start; from then on a compile failure counts as a failure.
- **A suite Ginkgo cannot run** (its `--exec` program is missing, say) fails on its own with the reason in its report, and counts as any other failure.
- **`--timeout` is one deadline for the whole plan**; each suite gets the time left. Once it passes nothing starts: with `--keep-going` every waiting suite fails for the timeout, without it the first does and the rest are NOT RUN.
- **`--randomize-suites`** shuffles the suites within each entry, never across entries.
- **`--dry-run` previews a plan**: each suite runs in one proc, and packages without Ginkgo specs run no tests.
- **Packages without Ginkgo specs run with `go test`**, ignoring `--focus`, `--label-filter` and `--fail-on-empty`.
- **To compare a plan's timing with `ginkgo -r -p`**, use the same CLI: multi-suite runs compile in batches.
- **Output** is never interleaved. Without the panel (output not a terminal, or `CLAUDECODE` or `CI` set, as for agents; or `GINKGO_NO_PANEL=1`), in a plan whose suites can run side by side every suite's output sits under a `[plan] ./pkg · Suite Name · …` line from its first byte: `streaming · 0.0s` while it runs alone (the elapsed time shows tenths of a second under a minute, then `1:05`). Suites running side by side hold their output and print what is new every `--plan-output-interval` (10s; run-wide, so in a plan's `flags` or typed; a `kill -9` of the CLI loses what is held since the last tick, so lower it if that matters, as in CI with hard kills, while `SIGTERM`, `SIGINT` and a suite finishing flush at once), one chunk per suite under `[plan] ./pkg · Suite Name · 20.1s`; a finishing suite prints the rest at once under a `[plan] … · 14.2s` line, and every suite ends with a footer, `[plan] … · done · 14.2s · passed` (with no body when its output was already printed, so `· done ·` finds every suite), and a suite left alone prints `[plan] … · streaming · 21.3s` and streams. An interrupt prints what every suite holds at once, and the chunks go on every interval. Ginkgo's own lines, like a compile warning or `--repeat`'s `This was attempt 1 of 2.`, print between chunks under no `[plan]` line. A plan whose suites can never run at once prints no `[plan]` line. A `[plan] summary` line, with no colour, precedes the summary table. **To read one suite's output**: (1) take what follows each `[plan]` line that names its package, up to the next `[plan]` line (the `done` line and `[plan] summary` end it), leaving out Ginkgo's own lines; (2) where the suite's next `[plan]` line reads `Suite Name (cont.)`, drop the last newline of the chunk before it, which Ginkgo added because that chunk was cut mid-line. Then join the chunks:

  ```
  Running plan "sample" from /src/shop: max-procs 4
    ./integration 2 · ./alpha, ./billing 1
  [plan] ./integration · Integration Suite · streaming · 0.0s
  [1797808916] Integration Suite - 12/12 specs - 2 procs ••
  [plan] ./integration · Integration Suite (cont.) · 0.0s
  ••
  [plan] ./alpha · Alpha Suite · 0.0s
  [1797808916] Alpha Suite - 6/6 specs •
  [plan] ./billing · Billing Suite · 0.0s
  [1797808916] Billing Suite - 8/8 specs •
  [plan] ./integration · Integration Suite (cont.) · 1.0s
  •••••••• SUCCESS! 1.513907s 
  [plan] ./integration · Integration Suite · done · 1.0s · passed
  [plan] ./alpha · Alpha Suite (cont.) · 1.0s
  •••
  [plan] ./billing · Billing Suite (cont.) · 1.0s
  •••
  [plan] ./alpha · Alpha Suite (cont.) · 1.0s
  •• SUCCESS! 1.8133205s PASS
  [plan] ./alpha · Alpha Suite · done · 1.0s · passed
  [plan] ./billing · Billing Suite (cont.) · streaming · 1.0s
  •••• SUCCESS! 2.417042333s PASS
  [plan] ./billing · Billing Suite · done · 2.0s · passed
  [plan] summary
  ```

  At a terminal a live panel shows each running suite's progress instead (`"panel": false` turns it off). A summary table, headed by the plan's and the typed flags, then each failed spec by suite with its state, full text and `file:line` (interrupted specs are counted apart from failures, as in `Summarizing 2 Failures and 6 Interrupted Specs in 3 suites:`; a plain `go test` package or a suite that didn't compile is listed with no specs, and counts as a failure; an interrupted suite with no specs counts as nothing, and reads `INTERRUPTED (outside a spec)` when its report held no spec, as when the interrupt came before it ran any; the first 20 specs are shown and `… and N more` counts the rest), and one exit code end the run: 1 if any suite failed, else 0 (or the programmatic-focus code).
- **Reports**: report flags are run-wide. One report merges every Ginkgo suite, with placeholders for those NOT RUN → `ginkgo:reporting`.
- **Suites never overwrite each other's files**: two whose profiles would share a name in `--output-dir` get the `_2` suffix their reports get; two whose reports would land on one file (`--json-report=../reports/report.json` for `./alpha` and `./beta`) get their suite prefix (`reports/alpha_report.json`); and every suite reads the `--focus-failures` report as it was when the plan started.
- **Reproduce a CI failure** with the everyday plan, not `ci`, scaled and narrowed: `ginkgo -plan=test -plan-proc-scale=fit --focus=…` (the `ci` plan's `--fail-on-empty` fails every suite the focus empties).

## Wiring `make test`

Keep the repo's wrappers and replace only the `ginkgo` line, with the CLI built from `go.mod` into a gitignored `bin/` (→ `ginkgo:ci`):

```make
PLAN_SCALE = $(if $(TEST_PROCS),max-procs:$(TEST_PROCS),fit)

.PHONY: test
test:
	go build -o bin/ginkgo github.com/onsi/ginkgo/v2/ginkgo
	bin/ginkgo -plan=test -plan-proc-scale=$(PLAN_SCALE) $(GINKGO_FLAGS)
```

`make test TEST_PROCS=8` sets the total; `GINKGO_FLAGS='--focus=billing'` narrows.

## See also

- A plan in CI, signals and exit status → `ginkgo:ci`
- Making a suite safe at `procs` above 1 → `ginkgo:parallelism`
- Report flags, merged reports, profiles → `ginkgo:reporting`
- The CLI surface → `ginkgo:running`
