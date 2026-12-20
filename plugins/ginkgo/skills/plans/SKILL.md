---
name: plans
description: Use when a repo has or should have a checked-in plan, or to add, edit, run or size one: .ginkgo/plans.jsonc, ginkgo -plan=NAME, procs, max-procs, alone, -plan-proc-scale, make test wiring.
---

# Plans: a checked-in `ginkgo -r -p`

`ginkgo -r -p` runs suites one after another, each in parallel. A **plan** runs the same packages and flags by name under one proc budget: small suites run side by side, heavy ones get the machine. Docs: <https://onsi.github.io/ginkgo/#running-plans>.

## The file

`.ginkgo/plans.jsonc` is JSON with `//` comments and trailing commas (schema: `docs/schema/plans.v1.json`). Ginkgo looks in the current directory, then each parent, **up to the module (or `go.work`) root**; a nested module needs its own file unless a `go.work` makes the workspace root the limit of the search. It runs as if you'd typed the command in the directory holding `.ginkgo`, so **relative paths you type (`--output-dir`, report names) resolve there**. `ginkgo -plan=unknown` lists `Available plans`.

The minimum is `max-procs` plus, for each entry in `run`, `packages` and `procs`:

```jsonc
{"plans": {"test": {"max-procs": 8, "run": [{"packages": ["./..."], "procs": 2}]}}}
```

A realistic plan, with a CI child (the child shows only some of the CI flags; the full set is in `ginkgo:ci`'s table):

```jsonc
// .ginkgo/plans.jsonc
{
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
    "ci": {"extends": "test", "flags": ["--race", "--randomize-suites", "--fail-on-pending", "--fail-on-empty", "--json-report=report.json", "--timeout=40m"]}
  }
}
```

**To turn `ginkgo -r -p --randomize-all --keep-going` into a plan**: drop `-r -p`, move the other flags into `flags`, and end `run` with a `./...` entry, preceded by entries for the heavy suites: `./...` skips them, so nothing runs twice.

## Writing it

- **Entries**: `packages` (relative to the plan's directory), `procs` (per suite, like `--procs`; at most `max-procs`), and optionally `flags`, `env`, `alone`. **A package runs once, at its first selection**: `["./db", "./..."]` is fine (a `/...` skips everything already selected, its own root too), `["./...", "./db"]` is an error.
- **`extends`** names one parent: the child inherits `max-procs` and `run` unless it sets its own, its `flags` layer after the parent's, and `env` merges, child winning.
- **`flags` is a list of strings, one argument each** (`["--label-filter=!slow && !flaky"]`; a flag and its value may be two elements). A string is an error that shows the list it means.
- **Flags layer**: parent, plan, entry, then what you type. The last to set a flag wins, whatever the value (`--race=false`), and a list flag like `--focus` is replaced whole, so `ginkgo -plan=test --focus=billing -v` narrows a plan. Run-wide flags (report flags, `--output-dir`, `--keep-going`, `--timeout`, `--repeat`, `--randomize-suites`, `--compilers`, build flags like `--race`, `--cover`, `--tags`) go in a plan's `flags` or on the command line, **not an entry's**.
- **`-plan` refuses** package arguments, `-r`, `-p`, `--procs`/`--nodes`, `--fd` and `--execution-trace`. `-plan` and `-plan-proc-scale` can only be typed; `watch` and `build` don't take them.
- **`env`** reaches the suites' processes and `--exec` programs, never compilation or the CLI.
- **A structural error anywhere in the file makes every `-plan=` fail**: invalid JSONC, an unknown key, a wrong type, a bad plan name. **An unknown parent or a bad flag in one plan surfaces only when you run that plan or a plan that extends it.**

## Sizing it

- **`procs`**: 1 for a suite that isn't parallel-safe (above 1 → `ginkgo:parallelism`), most of the budget for a heavy integration suite, 2-4 for the tail. Then read the summary table's Time column: widen the suite that dominates, narrow one that gains nothing.
- **`max-procs`** is the core count of the **largest machine** that runs the plan. Elsewhere use `-plan-proc-scale=fit`, which scales `max-procs` and every `procs` by `min(1, cores / max-procs)`, rounded, never below 1 (`=0.5` is an explicit factor, and `=max-procs:8` sets the total: it scales by `8 / max-procs`, so the plan's `max-procs` becomes 8 and it may be more than the plan's own). Don't shrink `max-procs` in a child plan: an entry's `procs` can't exceed it.
- **`fit` reads the `GOMAXPROCS` the CLI sees**: one exported in `make` or CI lowers it, one in the plan's `env` doesn't. Ginkgo never sets `GOMAXPROCS` for the suites, so a plan running many procs at once should set it in `env`.
- **`alone`** runs the entry's suites with nothing else running: fixed ports or other unsharded global state, a shared database, benchmarks. (`Serial` is the in-suite counterpart → `ginkgo:ordering-and-flakes`.)
- **The queue is strictly ordered**: the head starts once it has compiled and fits under `max-procs`, and nothing behind it jumps ahead. List `alone` and big entries first.

## Running it

- **Without `--keep-going`** the first failure (a compile failure too) stops new starts; running suites finish and the rest are reported **NOT RUN**.
- **`--timeout` is one deadline for the whole plan**; each suite gets the time left. Once it passes nothing starts: with `--keep-going` every waiting suite fails for the timeout, without it the first does and the rest are NOT RUN.
- **Packages without Ginkgo specs** run with `go test`.
- **`--randomize-suites`** shuffles the suites within each entry, never across entries.
- **`--dry-run` previews a plan**: each suite runs in one proc.
- **Output** is never interleaved. On an interactive terminal a live panel shows each running suite's progress, and every suite's output prints whole when it finishes. When `CLAUDECODE` or `CI` is set, or output isn't a terminal (the usual case for agents), the earliest-listed running suite streams and the others print whole. `GINKGO_NO_PANEL=1` or `"panel": false` on a plan turns the panel off. A summary table and one exit code end the run: 1 if any suite failed, else 0 (or the programmatic-focus code).
- **Reports**: report flags are run-wide. One report merges every Ginkgo suite, with placeholders for those NOT RUN → `ginkgo:reporting`.
- **Reproduce a CI failure** with the everyday plan, not `ci`, scaled and narrowed: `ginkgo -plan=test -plan-proc-scale=fit --focus=…` (the `ci` plan's `--fail-on-empty` fails every suite the focus empties).

## Wiring `make test`

Build the CLI from `go.mod` and run the binary → `ginkgo:ci`.

```make
.PHONY: test
test:
	@tmp=$$(mktemp -d) && trap 'rm -rf "$$tmp"' EXIT && go build -o "$$tmp/ginkgo" github.com/onsi/ginkgo/v2/ginkgo && "$$tmp/ginkgo" -plan=test -plan-proc-scale=fit
```

To let `make test TEST_PROCS=8` set the total, use `-plan-proc-scale=max-procs:$(TEST_PROCS)` when `TEST_PROCS` is set and `fit` otherwise: `$(if $(TEST_PROCS),max-procs:$(TEST_PROCS),fit)`.

## See also

- A plan in CI, signals and exit status → `ginkgo:ci`
- Making a suite safe at `procs` above 1 → `ginkgo:parallelism`
- Report flags, merged reports, profiles → `ginkgo:reporting`
- The CLI surface → `ginkgo:running`
