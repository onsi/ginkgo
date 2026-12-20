---
name: running
description: Run Ginkgo suites with the ginkgo CLI — run, -r, -p, --dry-run, watch, build (precompiled .test binaries), generate, outline, unfocus, labels, version; spec randomization (--randomize-all/--randomize-suites/--seed); running multiple suites (--keep-going/--skip-package/--compilers, batched compilation); running a checked-in plan (ginkgo -plan=NAME, .ginkgo/plans.jsonc, -plan-proc-scale); previewing (--dry-run, PreviewSpecs); and parameterizing a suite via env vars or init()-registered flags after -- plus GinkgoConfiguration() overrides. Use when running suites locally, writing or running a plan, precompiling, watching for changes, or parameterizing a run from the command line. For a CI configuration see ginkgo:ci.
---

# Running Ginkgo

How to drive the suite once it's wired up (`ginkgo:setup`). For a production CI configuration, see `ginkgo:ci`. Docs: <https://onsi.github.io/ginkgo/#ginkgo-cli-overview>.

## The CLI surface

`ginkgo` is the recommended runner — **you can run suites with `go test`, but only the CLI does parallelism and profile aggregation**, and a few `go test` flags (e.g. `-count=N`, use `--repeat=N`) are unsupported. `ginkgo` is shorthand for `ginkgo run`; it passes through nearly all `go test`/`go build` flags.

```bash
ginkgo                                  # run the suite in the current directory
ginkgo path/to/suite path/to/other      # run several named suites
ginkgo -r                               # recurse the tree, run every suite found (== ginkgo ./...)
ginkgo -p                               # run in parallel (→ ginkgo:parallelism)
ginkgo -plan=test                       # run the team's checked-in plan named "test" (see "Running a plan")
ginkgo -v --dry-run                     # build the tree and print what WOULD run, without running
ginkgo <GINKGO-FLAGS> <PACKAGES> -- <PASS-THROUGHS>   # the full grammar
```

**Ginkgo flags must come before the package list; suite-bound args go after `--`.** Subcommands:

| Command | Does |
|---|---|
| `ginkgo build path/...` | Precompile each suite to a `package.test` binary (accepts a subset of `run` flags — compile-time only) |
| `ginkgo watch -r -p` | Re-run suites when they or their dependencies change (`-depth` tunes dependency monitoring; honours `--tags` and `-tags` in `GOFLAGS`) |
| `ginkgo bootstrap` / `ginkgo generate <subject>` | Scaffold a suite / a spec file (→ `ginkgo:setup`); both take `--template`/`--template-data` |
| `ginkgo outline <file>` | Static (AST-parsed) spec outline as `csv`/`indent`/`json` — no compile needed |
| `ginkgo unfocus` | Strip all programmatic `F`-focus from the tree (→ `ginkgo:filtering`) |
| `ginkgo labels` | List the `Label`s used in a suite (naive parse) |
| `ginkgo version` | Print the CLI version |

**Precompiled binaries** run via `ginkgo package.test` or `./package.test` — but **to run a precompiled suite in parallel you must go back through the CLI**: `ginkgo -p ./package.test`. Cross-compile with the usual `GOOS`/`GOARCH`.

`--exec='sudo -E'` runs every test binary through a program, as `go test -exec` does (serial, parallel, precompiled, watch); unlike `--toolexec` it wraps only the run, not compilation. To rerun just the specs that failed in an earlier `--json-report`, use `--focus-failures=report.json` (→ `ginkgo:filtering`).

## Randomization

Ginkgo randomizes spec order to surface spec pollution. **By default it only shuffles top-level containers** (specs within a container keep file order, easing debugging).

- `--randomize-all` — shuffle *every* spec. Use it in CI (→ `ginkgo:ci`).
- `--randomize-suites` — shuffle the *order suites run* in (multi-suite runs).
- `--seed=N` — pin the seed (printed near the top of every run) to **reproduce a failing order exactly**. Specs that generate randomness should seed off `GinkgoRandomSeed()` so the seed fully determines the run.

Randomization is only sound because **Ginkgo assumes specs are independent** (→ `ginkgo:overview`); when ordering is genuinely required, use an `Ordered` container (→ `ginkgo:ordering-and-flakes`), never definition order.

## Running multiple suites

With `-r` or multiple package args, Ginkgo **compiles suites while it runs them but always runs them sequentially**. It compiles the first suite alone, so it starts running right away, then each module's other suites together in one `go test -c`, which loads the package graph once instead of once per suite (a separate one for suites whose test binaries share a name, like `a/internal` and `b/internal`). Binaries land where they always did. A suite that fails to compile in a batch is recompiled alone, so its error reads as usual.

Two things differ from compiling one at a time: a batched binary's build info (`go version -m`) records a placeholder `-ldflags` setting, and without `--keep-going`, once a suite fails, suites whose batch hadn't finished are reported as *not run because of the prior failure* rather than with their own compile errors (add `--keep-going` to see every compile error). Ginkgo compiles one suite at a time for `ginkgo build -o`, `ginkgo watch`, `GINKGO_GOBINARY`, `GO111MODULE=off`, and when you pass a go flag that depends on the directory `go test -c` runs in: `-x`, `-n`, `-work`, `-toolexec`, `-overlay`, a relative `-modfile`/`-pkgdir`/`-coverpkg`, relative paths in flag values, and the like (the full list is in the docs, under "Running Multiple Suites").

- `--compilers=N` — most `go test -c` processes at once (default: one per core).
- `--skip-package=a,b,c` — comma-separated; skips any suite whose **path** contains a listed substring (not compiled, not run).
- `-r`/`./...` **skip packages whose Go files are all excluded by build tags** (e.g. `//go:build e2e` without `--tags=e2e`; tags may also come from `GOFLAGS`), as `go test ./...` does; a package you name explicitly still fails to compile, and `ginkgo labels` doesn't skip them.
- `--keep-going` — run *all* suites even after one fails (default stops after the first failed suite), to collect every failure. (`--fail-fast` controls stopping *within* a suite.)

You can also run several suites **within one process** by calling `RunSpecs` more than once, resetting Ginkgo's global state between calls with `extensions/globals.Reset()` (a niche orchestration escape hatch — your package-level state is *not* reset, only Ginkgo's).

## Running a plan

`ginkgo -r -p` is the quick way to run a whole repo. When a team runs the same packages with the same flags every day, write that down once, in a **plan**, check it in, and run it by name. Docs: <https://onsi.github.io/ginkgo/#running-plans>. `-plan`, batched compilation and the CLI-only signal handling need Ginkgo v2.40.0 or later; an older CLI says `flag provided but not defined: -plan`.

```bash
ginkgo -plan=test                            # run the plan named "test"
ginkgo -plan=test --focus=billing -v         # narrow it from the command line
ginkgo -plan=test -plan-proc-scale=fit       # shrink it to fit this machine (→ ginkgo:parallelism)
```

Plans live in `.ginkgo/plans.jsonc`: JSON with `//` and `/* */` comments and trailing commas (a JSON Schema is at `docs/schema/plans.v1.json`; Ginkgo never writes the file). Ginkgo looks in the current directory, then each parent, **up to the root of the Go module (or `go.work` workspace)**, and runs as if you'd typed the command in the directory that holds `.ginkgo`, so you can run `-plan` from any subdirectory *of that module*. A nested module stops the search at its own root (or its `go.work` root), so it needs its own `.ginkgo/plans.jsonc`.

```jsonc
// .ginkgo/plans.jsonc
{
  "$schema": "https://raw.githubusercontent.com/onsi/ginkgo/master/docs/schema/plans.v1.json",
  "plans": {
    "test": {
      "max-procs": 24,                          // the most procs the plan uses at once
      "flags": "--randomize-all --keep-going",  // string or array of strings
      "env": {"GOMAXPROCS": "2"},               // reaches the suites' processes, never compilation
      "run": [                                  // one queue, in this order
        {"packages": ["./integration"], "procs": 16},
        {"packages": ["./db"], "procs": 1, "alone": true},
        {"packages": ["./..."], "procs": 4}
      ]
    },
    "race": {"extends": "test", "flags": "--race"}
  }
}
```

- **Entries** (`run`): `packages` (as on the command line, `./...` included, relative to the directory holding `.ginkgo`), `procs` (per **suite**, like `--procs`; at most `max-procs`), and optionally `flags`, `env`, `alone`. Choosing procs and `alone` → `ginkgo:parallelism`.
- **`extends`** names one parent: the child inherits `max-procs` and `run` unless it sets its own, its `flags` layer after the parent's, and `env` merges with the child winning.
- **Flags layer**: parent plan, plan, entry, then what you type. The last layer to set a flag wins, whatever the value (`--race=false` turns `--race` off), and a list flag like `--focus` is **replaced whole**, not added to. Flags that apply to the whole run (report flags, `--output-dir`, `--keep-going`, `--timeout`, `--repeat`, `--until-it-fails`, `--randomize-suites`, `--compilers`, build/profile flags like `--race`, `--cover`, `--tags`) go in the plan's `flags` or on the command line, **not an entry's**.
- **A package runs once per plan**, at its first selection. `["./alpha", "./..."]` runs `alpha` first and skips it later; `["./...", "./alpha"]` is an error.
- **What `-plan` refuses**: package arguments, `-r`, `-p`, `--procs`/`--nodes`, `--fd` and `--execution-trace` (typed or in the file; the plan picks packages and procs). A plan's `flags` also reject deprecated and removed spellings (`--failFast`, `--progress`), though those still work typed. `-plan` and `-plan-proc-scale` can only be typed, and `ginkgo watch`/`ginkgo build` don't take them.
- **How it runs**: suites start in queue order as soon as they've compiled and their procs fit under `max-procs`; nothing jumps ahead of a suite that doesn't fit yet. A package without Ginkgo specs still runs, with `go test`, and is given the time left before the plan's deadline as its `-test.timeout`. Without `--keep-going` the first failure (a compile failure included) stops new starts, running suites finish and the rest are reported **NOT RUN**; `--timeout` is one deadline for the whole plan. The earliest-listed running suite streams its output, the others print theirs whole when they finish, so output is never interleaved.
- **The summary**: the run ends with a table of each suite's entry flags, procs, time and result, then one exit code: 1 if any suite failed, else the usual code for programmatic focus, else 0.

`--dry-run` is serial, so a plan whose entries ask for more than 1 proc fails under it. Scale the procs down for the preview: `ginkgo -plan=test -plan-proc-scale=0.01 --dry-run` (procs never go below 1). Reports and profiles → `ginkgo:reporting`; a plan in CI → `ginkgo:ci`.

**Wire `make test` to the plan.** Build the CLI at the version in your `go.mod` and run the binary, rather than `go run`: the CLI matches the library, and a signal sent to `make` or the job reaches `ginkgo` itself (`go run` dies on `SIGTERM` without passing it on → `ginkgo:ci`).

```make
.PHONY: test
test:
	@tmp=$$(mktemp -d) && trap 'rm -rf "$$tmp"' EXIT && go build -o "$$tmp/ginkgo" github.com/onsi/ginkgo/v2/ginkgo && "$$tmp/ginkgo" -plan=test -plan-proc-scale=fit
```

`fit` reads the `GOMAXPROCS` the CLI itself sees, so a `GOMAXPROCS` exported in the environment (in `make` or CI) lowers what `fit` sees; a plan's own `env` entry never does.

## Previewing specs

- **`ginkgo --dry-run -v`** compiles, builds the tree, and walks it honoring filters and dynamically generated specs — the most complete preview. **`--dry-run` can't combine with `-p`/`--procs`; it runs in series.** (`ginkgo outline` is faster but static, so it misses dynamic specs and filter/order effects.)
- **`PreviewSpecs`** in place of `RunSpecs` returns a full `Report` (run specs → `SpecStatePassed`, skipped → `SpecStateSkipped`) for programmatic inspection. Pass it the *same* description+decorators you'd give `RunSpecs`:
  ```go
  func TestMySuite(t *testing.T) {
  	if config, _ := GinkgoConfiguration(); config.DryRun {
  		report := PreviewSpecs("My Suite", Label("suite-label"))
  		_ = report // e.g. reporters.GenerateJUnitReport(report, "./preview.xml")
  	} else {
  		RunSpecs(t, "My Suite", Label("suite-label"))
  	}
  }
  ```

## Custom suite configuration

Two ways to parameterize a suite from the command line.

**Environment variables** — simplest, readable anywhere (Run *and* Tree-Construction phases):

```bash
SMOKETEST_SERVER_ADDR="127.0.0.1:3000" SMOKETEST_ENV="STAGING" ginkgo
```

**Custom flags** — register in `init()` (so they exist before `go test` calls `flag.Parse()`), then pass them **after `--`**:

```go
var serverAddr string
func init() { flag.StringVar(&serverAddr, "server-addr", "", "server to smoke-check") }
```
```bash
ginkgo -p -- --server-addr="127.0.0.1:3000" --environment="STAGING"
```

**Gotcha: parsed flags are available in `BeforeSuite`, in setup/subject closures, and in container bodies (Tree-Construction) — but NOT at the suite's top level.** A top-level `var name = fmt.Sprintf("...%s", smokeEnv)` runs while `init()`s are merely being *defined*, before flags are parsed, so it sees the zero value. If you must read config at the top level, use an env var instead.

To translate user-facing config into Ginkgo's own filtering, **grab and mutate the config before `RunSpecs`** via `GinkgoConfiguration()`:

```go
suiteConfig, _ := GinkgoConfiguration()
suiteConfig.LabelFilter = smokeEnv            // e.g. drive label filtering from --environment
RunSpecs(t, "Smoketest Suite", suiteConfig)
```

This keeps a clean user contract while leaning on Ginkgo's label filtering (→ `ginkgo:filtering`) instead of `if`-guarding specs out of the tree.

## Where to go next

- A hardened CI invocation (the recommended flag set + rationale), or a plan in CI → `ginkgo:ci`
- Sizing a plan's `procs`, `max-procs` and `alone` → `ginkgo:parallelism`
- Report formats, profiling, and attaching data → `ginkgo:reporting`
- Diagnosing a failing run → `ginkgo:debugging-failures`
