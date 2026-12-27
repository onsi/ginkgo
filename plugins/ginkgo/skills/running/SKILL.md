---
name: running
description: Use when running suites locally, precompiling, watching, previewing, or parameterizing a run: the ginkgo CLI, -r, build, watch, randomization, --keep-going, --dry-run/PreviewSpecs, flags after --.
---

# Running Ginkgo

How to drive the suite once it's wired up (→ `ginkgo:setup`). Docs: <https://onsi.github.io/ginkgo/#ginkgo-cli-overview>.

## The CLI surface

`ginkgo` is the recommended runner — **you can run suites with `go test`, but only the CLI does parallelism and profile aggregation**, and a few `go test` flags (e.g. `-count=N`; use `--repeat=N`) are unsupported. `ginkgo` is shorthand for `ginkgo run`; it passes through nearly all `go test`/`go build` flags.

```bash
ginkgo                                  # run the suite in the current directory
ginkgo path/to/suite path/to/other      # run several named suites
ginkgo -r                               # recurse the tree, run every suite found (== ginkgo ./...)
ginkgo -p                               # run in parallel (→ ginkgo:parallelism)
ginkgo -plan=test                       # run a checked-in plan (→ ginkgo:plans)
ginkgo -v --dry-run                     # build the tree and print what WOULD run, without running
ginkgo <GINKGO-FLAGS> <PACKAGES> -- <PASS-THROUGHS>   # the full grammar
```

**Ginkgo flags must come before the package list; suite-bound args go after `--`.** Subcommands:

| Command | Does |
|---|---|
| `ginkgo build path/...` | Precompile each suite to a `package.test` binary (accepts a subset of `run` flags — compile-time only) |
| `ginkgo watch -r -p` | Re-run suites when they or their dependencies change |
| `ginkgo bootstrap` / `ginkgo generate <subject>` | Scaffold a suite / a spec file (→ `ginkgo:setup`); both take `--template`/`--template-data` |
| `ginkgo outline <file>` | Static (AST-parsed) spec outline as `csv`/`indent`/`json` — no compile needed |
| `ginkgo unfocus` | Strip all programmatic `F`-focus from the tree (→ `ginkgo:filtering`) |
| `ginkgo labels` | List the `Label`s used in a suite (naive parse) |
| `ginkgo version` | Print the CLI version |

**Precompiled binaries** run via `ginkgo package.test` or `./package.test` — but **to run a precompiled suite in parallel you must go back through the CLI**: `ginkgo -p ./package.test`. Cross-compile with the usual `GOOS`/`GOARCH`.

`--exec='sudo -E'` runs every test binary through a program, as `go test -exec` does; unlike `--toolexec` it wraps only the run, not compilation. To rerun just the specs that failed in an earlier `--json-report`, use `--focus-failures=report.json` (→ `ginkgo:filtering`).

## Randomization

Ginkgo randomizes spec order to surface spec pollution. **By default it only shuffles top-level containers** (specs within a container keep file order, easing debugging).

- `--randomize-all` — shuffle *every* spec. Use it in CI (→ `ginkgo:ci`).
- `--randomize-suites` — shuffle the *order suites run* in (multi-suite runs).
- `--seed=N` — pin the seed (printed near the top of every run) to **reproduce a failing order exactly**. Specs that generate randomness should seed off `GinkgoRandomSeed()` so the seed fully determines the run.

Randomization is only sound because **Ginkgo assumes specs are independent** (→ `ginkgo:overview`); when ordering is genuinely required, use an `Ordered` container (→ `ginkgo:ordering-and-flakes`), never definition order.

## Running multiple suites

With `-r` or multiple package args, Ginkgo **compiles suites while it runs them but always runs them sequentially** (a plan runs them side by side → `ginkgo:plans`): it compiles the first suite alone, so it starts running right away, then each module's other suites together in batched `go test -c` calls (suites whose test binaries share a name, like `a/internal` and `b/internal`, go to separate calls). A suite that fails to compile in a batch is recompiled alone, so its error reads as usual. Without `--keep-going`, suites whose batch hadn't finished show as not run instead of with their compile errors; add `--keep-going` to see every compile error.

- `--compilers=N` — most `go test -c` processes at once (default: one per core).
- `--skip-package=a,b,c` — comma-separated; skips any suite whose **path** contains a listed substring (not compiled, not run). Plain text, not a regular expression; `run`, `build`, `watch` (at its start) and plans warn of a name that matches no package.
- `-r`/`./...` **skip packages whose Go files are all excluded by build tags** (e.g. `//go:build e2e` without `--tags=e2e`; tags may also come from `GOFLAGS`), as `go test ./...` does; a package you name explicitly still fails to compile, and `ginkgo labels` doesn't skip them.
- **One suite at a time, with no batching,** for:
  - `ginkgo build -o` and `ginkgo watch`
  - `GINKGO_GOBINARY` set, `GO111MODULE=off`, or `GINKGO_COMPILE_BATCH=0`
  - a suite outside a module, or whose `go.work` differs from its module root's
  - go flags, typed or in `GOFLAGS` (a plan's `build-env` included), that depend on the directory `go test -c` runs in: `-x`, `-n`, `-work`, `-toolexec`, `-overlay`, a relative `-modfile`, `-pkgdir`, `-pgo` or `-coverpkg`; any `-gcflags`/`-asmflags`/`-gccgoflags` value without a package pattern (these flags repeat: for each package the last match wins, and an empty value drops the ones before it); a relative package pattern such as `./...=` in any of these or `-ldflags`; relative paths in their values or in `CGO_*FLAGS`
- `--keep-going` — run *all* suites even after one fails (default stops after the first failed suite), to collect every failure. (`--fail-fast` controls stopping *within* a suite.)

You can also run several suites **within one process** by calling `RunSpecs` more than once, resetting Ginkgo's global state between calls with `extensions/globals.Reset()` (a niche escape hatch: only Ginkgo's state is reset, not your package-level state).

## Previewing specs

- **`ginkgo --dry-run -v`** compiles, builds the tree, and walks it honoring filters and dynamically generated specs — the most complete preview; packages without Ginkgo specs compile but run no tests. **`--dry-run` can't combine with `-p`/`--procs`; it runs in series** (it previews a plan too → `ginkgo:plans`). (`ginkgo outline` is faster but static, so it misses dynamic specs and filter/order effects.)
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

**Gotcha: parsed flags are available in `BeforeSuite`, in setup/subject closures, and in container bodies — but NOT at the suite's top level.** A top-level `var name = fmt.Sprintf("...%s", smokeEnv)` runs before flags are parsed and sees the zero value. To read config there, use an env var.

To translate user-facing config into Ginkgo's own filtering, **grab and mutate the config before `RunSpecs`** via `GinkgoConfiguration()`:

```go
suiteConfig, _ := GinkgoConfiguration()
suiteConfig.LabelFilter = smokeEnv            // e.g. drive label filtering from --environment
RunSpecs(t, "Smoketest Suite", suiteConfig)
```

This keeps a clean user contract while leaning on Ginkgo's label filtering (→ `ginkgo:filtering`) instead of `if`-guarding specs out of the tree.

## See also

- A hardened CI invocation (the recommended flag set, and why) → `ginkgo:ci`
- A checked-in plan (`ginkgo -plan=NAME`) → `ginkgo:plans`
- Report formats, profiling, and attaching data → `ginkgo:reporting`
- Diagnosing a failing run → `ginkgo:debugging-failures`
