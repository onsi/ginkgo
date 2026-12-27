package integration_test

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("Running a Plan with -plan", func() {
	BeforeEach(func() {
		fm.MountFixture("plan")
	})

	// the output of a run, without what differs between two runs of the same specs, and without a plan's banner and summary
	normalized := func(session *gexec.Session) string {
		out := regexp.MustCompile(`(?m)^Running plan .*\n  .*\n`).ReplaceAllString(string(session.Out.Contents()), "")
		out = regexp.MustCompile(`\nPlan ".*\n(  .*\n)+`).ReplaceAllString(out, "")
		for _, pattern := range []string{`[\d.]+ seconds`, `Random Seed: \d+`, `\[\d{10}\]`, `[\d.]+(µs|ms|s)\b`} {
			out = regexp.MustCompile(pattern).ReplaceAllString(out, "<>")
		}
		return out
	}

	// startWith runs ginkgo with extra environment, which wins over what the harness already set
	startWith := func(dir string, env []string, args ...string) *gexec.Session {
		GinkgoHelper()
		cmd := ginkgoCommand(dir, args...)
		cmd.Env = append(cmd.Env, env...)
		return startFixture(cmd)
	}

	failureOutput := func(session *gexec.Session) string {
		GinkgoHelper()
		Eventually(session).Should(gexec.Exit(1))
		return string(session.Err.Contents()) + string(session.Out.Contents())
	}

	Describe("a plan with one entry", func() {
		It("runs exactly as if its packages and flags had been typed", func() {
			planned := startGinkgo(fm.PathTo("plan"), "-plan=one")
			Eventually(planned).Should(gexec.Exit(0))
			Ω(string(planned.Out.Contents())).Should(ContainSubstring("Ginkgo ran 2 suites"))

			typed := startWith(fm.PathTo("plan"), []string{"PLAN_FIXTURE_COLOR=green"}, "--no-color", "-v", "--procs=1", "./alpha", "./beta")
			Eventually(typed).Should(gexec.Exit(0))

			Ω(normalized(planned)).Should(Equal(normalized(typed)))
		})

		It("announces the plan, where it was found and its max-procs", func() {
			session := startGinkgo(fm.PathTo("plan"), "-plan=one")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(ContainSubstring(`Running plan "one" from ` + fm.AbsPathTo("plan") + ": max-procs 1\n  ./alpha, ./beta 1\n"))
		})

		It("shortens an entry's long list of packages on the start line to its first two and a count", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 2, "run": [{"packages": ["./alpha", "./beta", "./probes/one", "./probes/two", "./probes/three", "./probes/four", "./probes/plain"], "procs": 1}, {"packages": ["./everyproc"], "procs": 2, "alone": true}]}}}`)
			session := startGinkgo(fm.PathTo("plan"), "-plan=a", "--dry-run")
			Eventually(session, time.Minute).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(ContainSubstring(": max-procs 2\n  ./alpha, ./beta, … (+5) 1 · ./everyproc 2 (alone)\n"))
		})

		It("reports a package that does not exist, where the plan names it, before it announces the plan", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", "{\"plans\": {\"a\": {\"max-procs\": 1, \"run\": [\n  {\"packages\": [\"./alpha\"], \"procs\": 1},\n  {\"packages\": [\"./nowhere\"], \"procs\": 1}\n]}}}")
			session := startGinkgo(fm.PathTo("plan"), "-plan=a")
			output := failureOutput(session)
			Ω(output).Should(MatchRegexp(`-plan=a: \S*` + regexp.QuoteMeta(filepath.Join(".ginkgo", "plans.jsonc")) + `:3:\d+: entry 2 names "\./nowhere", which doesn't exist`))
			Ω(output).ShouldNot(ContainSubstring("Could not find package"))
			Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("Running plan"))
		})

		It("warns, after the announcement, of an entry that selects nothing new, naming where it is written", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", "{\"plans\": {\"a\": {\"max-procs\": 1, \"run\": [\n  {\"packages\": [\"./alpha/...\"], \"procs\": 1},\n  {\"packages\": [\"./alpha/...\"], \"procs\": 1}\n]}}}")
			session := startGinkgo(fm.PathTo("plan"), "-plan=a", "--dry-run")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).Should(MatchRegexp(`(?s)^Running plan "a" .*\n  warning: [^\n]*` + regexp.QuoteMeta(filepath.Join(".ginkgo", "plans.jsonc")) + `:3:\d+: entry 2 selects nothing new through "\./alpha/\.\.\.", as every package it reaches was already selected\n`))
		})

		It("warns, naming where the entry is written, of an entry that --skip-package leaves with no suites", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", "{\"plans\": {\"a\": {\"max-procs\": 1, \"flags\": [\"--skip-package=beta\"], \"run\": [\n  {\"packages\": [\"./alpha\"], \"procs\": 1},\n  {\"packages\": [\"./beta\"], \"procs\": 1}\n]}}}")
			session := startGinkgo(fm.PathTo("plan"), "-plan=a", "--dry-run")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(MatchRegexp(`(?s)^Running plan "a" .*\n  warning: [^\n]*` + regexp.QuoteMeta(filepath.Join(".ginkgo", "plans.jsonc")) + `:3:\d+: entry 2 runs nothing, as skip or --skip-package leaves out every package it would run\n`))

			session = startGinkgo(fm.PathTo("plan"), "-plan=a", "--dry-run", "--skip-package=alpha,beta")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).Should(MatchRegexp(`:2:\d+: entry 1 runs nothing, as skip or --skip-package leaves out`))
			Ω(out).Should(MatchRegexp(`:3:\d+: entry 2 runs nothing, as skip or --skip-package leaves out`))
		})

		It("warns, naming where the package is written, of a package named outright that has no test files", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", "{\"plans\": {\"a\": {\"max-procs\": 1, \"run\": [\n  {\"packages\": [\"./alpha\", \"./probes\"], \"procs\": 1}\n]}}}")
			session := startGinkgo(fm.PathTo("plan"), "-plan=a", "--dry-run")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(MatchRegexp(`(?s)^Running plan "a" .*\n  warning: [^\n]*` + regexp.QuoteMeta(filepath.Join(".ginkgo", "plans.jsonc")) + `:2:\d+: entry 1 names "\./probes", which has no test files\n`))
		})

		It("finds the file from a subdirectory and runs as if typed where the file lives", func() {
			session := startGinkgo(fm.PathTo("plan", "alpha"), "-plan=one")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).Should(ContainSubstring("Alpha Suite"))
			Ω(out).Should(ContainSubstring("Beta Suite"))
			Ω(out).Should(ContainSubstring("Ginkgo ran 2 suites"))
		})

		It("does not look above the root of the Go module", func() {
			module := fm.PathTo("outside", "module")
			Ω(os.MkdirAll(filepath.Join(fm.PathTo("outside"), ".ginkgo"), 0o755)).Should(Succeed())
			Ω(os.MkdirAll(filepath.Join(module, "inner"), 0o755)).Should(Succeed())
			Ω(os.WriteFile(filepath.Join(fm.PathTo("outside"), ".ginkgo", "plans.jsonc"), []byte(`{"plans": {"x": {"run": [{"packages": ["./inner"]}]}}}`), 0o644)).Should(Succeed())
			Ω(os.WriteFile(filepath.Join(module, "go.mod"), []byte("module example.com/outside\n\ngo 1.18\n"), 0o644)).Should(Succeed())

			session := startWith(filepath.Join(module, "inner"), []string{"GOWORK=off"}, "-plan=x")
			output := failureOutput(session)
			Ω(output).Should(ContainSubstring("-plan=x: no .ginkgo/plans.jsonc found in "))
			Ω(output).Should(ContainSubstring(" or its parent directories up to the module root "))
			Ω(output).ShouldNot(ContainSubstring("Running plan"))
		})

		It("applies the plan's env to the spec process, and the entry's procs", func() {
			session := startGinkgo(fm.PathTo("plan"), "-plan=one")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(ContainSubstring(`environment: color="green" shape=""`))
			Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("Running in parallel"))
		})

		It("lets typed flags win over the plan's", func() {
			session := startGinkgo(fm.PathTo("plan"), "-plan=wide", "--focus=environment")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("Ran 1 of 3 Specs"))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("Running in parallel across 4 processes"))
		})

		It("lets a typed flag set to false override the plan's", func() {
			session := startGinkgo(fm.PathTo("plan"), "-plan=one", "-v=false", "--succinct=false")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("environment:"))
		})

		It("lets the plan's env win over the environment the CLI inherited", func() {
			session := startWith(fm.PathTo("plan"), []string{"PLAN_FIXTURE_COLOR=red"}, "-plan=one", "-v")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(ContainSubstring(`color="green"`), "the plan's env wins over the inherited environment")
		})
	})

	Describe("suites that run one at a time", func() {
		It("allows several suites when the entry's procs use all of max-procs", func() {
			session := startGinkgo(fm.PathTo("plan"), "-plan=one", "-plan-proc-scale=2")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("Ginkgo ran 2 suites"))
		})

		It("allows one suite at fewer procs than max-procs", func() {
			session := startGinkgo(fm.PathTo("plan"), "-plan=narrow")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("Running in parallel across 2 processes"))
		})

		It("is satisfied by procs and max-procs scaled together", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 4, "run": [{"packages": ["./alpha", "./beta"], "procs": 4}]}}}`)
			session := startGinkgo(fm.PathTo("plan"), "-plan=a", "-plan-proc-scale=0.5")
			Eventually(session).Should(gexec.Exit(0))

			session = startGinkgo(fm.PathTo("plan"), "-plan=a", "-plan-proc-scale=0.1")
			Eventually(session).Should(gexec.Exit(0))
		})
	})

	Describe("--dry-run", func() {
		It("previews a plan whose entry has more than one proc, running the suite in one", func() {
			session := startGinkgo(fm.PathTo("plan"), "-plan=narrow", "--dry-run", "-v")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).Should(ContainSubstring("Ran 3 of 3 Specs"))
			Ω(out).ShouldNot(ContainSubstring("environment:"), "the specs did not run")
			Ω(out).ShouldNot(ContainSubstring("Running in parallel"))
			Ω(out).ShouldNot(ContainSubstring("only performs -dryRun in serial mode"))
		})

		It("lists each entry's procs on the start line, and notes that the suites ran in one proc", func() {
			session := startGinkgo(fm.PathTo("plan"), "-plan=narrow", "--dry-run")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).Should(ContainSubstring(": max-procs 4\n  ./alpha 2\n"))
			Ω(out).Should(MatchRegexp(`(?m)^  \./alpha +1 +([\d.]+(µs|ms|s)|-) +passed\n  dry run: each suite ran in 1 proc\n`))
		})

		It("takes --dry-run from the plan's flags, and reports the procs the suite ran with", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 4, "flags": ["--dry-run"], "run": [{"packages": ["./alpha"], "procs": 2}, {"packages": ["./beta"], "procs": 1}]}}}`)
			session := startGinkgo(fm.PathTo("plan"), "-plan=a", "-v", "--no-color")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).ShouldNot(ContainSubstring("Running in parallel"))
			Ω(out).ShouldNot(ContainSubstring("environment:"))
			Ω(out).Should(MatchRegexp(`(?m)^  \./alpha +1 +([\d.]+(µs|ms|s)|-) +passed$`))
		})

		It("takes --dry-run from an entry's flags, leaving the other entries' procs alone", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 4, "run": [{"packages": ["./alpha"], "procs": 2, "flags": ["--dry-run"]}, {"packages": ["./beta"], "procs": 2}]}}}`)
			session := startGinkgo(fm.PathTo("plan"), "-plan=a", "-v", "--no-color")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).ShouldNot(ContainSubstring("environment:"), "alpha's specs did not run")
			Ω(out).Should(MatchRegexp(`(?m)^  \./alpha +--dry-run +1 +([\d.]+(µs|ms|s)|-) +passed$`))
			Ω(out).Should(MatchRegexp(`(?m)^  \./beta +2 +([\d.]+(µs|ms|s)|-) +passed$`))
		})

		It("compiles a package without Ginkgo specs, and runs none of its tests", func() {
			marker := fm.AbsPathTo("plan", "marker", "ran")
			fm.MkEmpty(filepath.Join("plan", "marker"))
			fm.WriteFile("plan", "marker/marker_test.go", "package marker_test\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestMarker(t *testing.T) {\n\tos.WriteFile(os.Getenv(\"MARKER\"), nil, 0o644)\n}\n")
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", fmt.Sprintf(`{"plans": {"a": {"max-procs": 2, "env": {"MARKER": %q}, "run": [{"packages": ["./alpha", "./marker"], "procs": 2}]}}}`, marker))

			session := startGinkgo(fm.PathTo("plan"), "-plan=a", "--dry-run", "--no-color")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(MatchRegexp(`(?m)^  \./marker +1 +([\d.]+(µs|ms|s)|-) +passed$`))
			Ω(marker).ShouldNot(BeAnExistingFile())

			Eventually(startGinkgo(fm.PathTo("plan"), "-plan=a", "--no-color")).Should(gexec.Exit(0))
			Ω(marker).Should(BeAnExistingFile())
		})

		It("still refuses an entry whose procs exceed max-procs", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 1, "run": [{"packages": ["./alpha"], "procs": 2}]}}}`)
			session := startGinkgo(fm.PathTo("plan"), "-plan=a", "--dry-run")
			Ω(failureOutput(session)).Should(ContainSubstring("procs must be at most plan"))
		})
	})

	Describe("a plan with several entries", func() {
		// writePlan writes the plan "p".  Its probes log to probe.log, and it runs with --no-color unless it sets flags of its own.
		writePlan := func(plan map[string]any) {
			GinkgoHelper()
			env, _ := plan["env"].(map[string]string)
			if env == nil {
				env = map[string]string{}
			}
			env["PROBE_LOG"] = fm.AbsPathTo("plan", "probe.log")
			plan["env"] = env
			if _, ok := plan["flags"]; !ok {
				plan["flags"] = []string{"--no-color"}
			}
			content, err := json.Marshal(map[string]any{"plans": map[string]any{"p": plan}})
			Ω(err).ShouldNot(HaveOccurred())
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", string(content))
		}
		entry := func(procs int, packages ...string) map[string]any {
			return map[string]any{"packages": packages, "procs": procs}
		}
		alone := func(procs int, packages ...string) map[string]any {
			e := entry(procs, packages...)
			e["alone"] = true
			return e
		}
		probe := func(name string) string { return "./probes/" + name }
		probeLog := func() []string {
			content, err := os.ReadFile(fm.PathTo("plan", "probe.log"))
			if err != nil || strings.TrimSpace(string(content)) == "" {
				return []string{}
			}
			return strings.Split(strings.TrimSpace(string(content)), "\n")
		}
		sentinel := func(name string) string { return fm.AbsPathTo("plan", name+".sentinel") }
		release := func(name string) { fm.WriteFile("plan", name+".sentinel", "") }
		// the binary a probe compiles to: once it exists, the probe is ready to start as soon as the plan lets it
		compiled := func(name string) string { return fm.PathTo("plan", "probes", name, name+".test") }
		stdout := func(session *gexec.Session) func() string {
			return func() string { return string(session.Out.Contents()) }
		}
		summaryRow := func(suite string, procs int, result string) string {
			return fmt.Sprintf(`(?m)^  %s +(\S.*\S +)?%d +([\d.]+(µs|ms|s)|-) +%s$`, regexp.QuoteMeta(suite), procs, regexp.QuoteMeta(result))
		}

		Describe("scheduling", func() {
			It("runs suites side by side when their procs fit under max-procs", func() {
				writePlan(map[string]any{"max-procs": 2, "env": map[string]string{"PROBE_ONE_AWAIT": "start two", "PROBE_TWO_AWAIT": "start one"},
					"run": []any{entry(1, probe("one"), probe("two"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p")
				Eventually(session, time.Minute).Should(gexec.Exit(0), "each probe waits for the other to start")
				Ω(probeLog()).Should(ConsistOf("start one", "start two", "end one", "end two"))
			})

			It("starts nothing behind the head before the head starts, even a suite that would fit", func() {
				writePlan(map[string]any{"max-procs": 2, "env": map[string]string{"PROBE_ONE_HOLD": sentinel("one")},
					"run": []any{entry(1, probe("one")), entry(2, probe("two")), entry(1, probe("three"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p")
				Eventually(probeLog, time.Minute).Should(Equal([]string{"start one"}))
				Eventually(compiled("three"), time.Minute).Should(BeAnExistingFile())
				Consistently(probeLog, time.Second).Should(Equal([]string{"start one"}), "three fits beside one, but two is ahead of it and does not")
				release("one")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				Ω(probeLog()).Should(Equal([]string{"start one", "end one", "start two", "end two", "start three", "end three"}))
			})

			It("starts an alone entry once nothing is running, and nothing beside it", func() {
				writePlan(map[string]any{"max-procs": 2, "env": map[string]string{"PROBE_ONE_HOLD": sentinel("one"), "PROBE_TWO_HOLD": sentinel("two")},
					"run": []any{entry(1, probe("one")), alone(1, probe("two")), entry(1, probe("three"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p")
				Eventually(probeLog, time.Minute).Should(Equal([]string{"start one"}))
				Eventually(compiled("three"), time.Minute).Should(BeAnExistingFile())
				Consistently(probeLog, time.Second).Should(Equal([]string{"start one"}), "two fits beside one, but is alone")
				release("one")
				Eventually(probeLog, time.Minute).Should(Equal([]string{"start one", "end one", "start two"}))
				Consistently(probeLog, time.Second).Should(Equal([]string{"start one", "end one", "start two"}), "three fits beside two, but two is alone")
				release("two")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				Ω(probeLog()).Should(Equal([]string{"start one", "end one", "start two", "end two", "start three", "end three"}))
			})

			It("runs the suites of an alone entry one after another", func() {
				writePlan(map[string]any{"max-procs": 2, "env": map[string]string{"PROBE_ONE_HOLD": sentinel("one")},
					"run": []any{alone(1, probe("one"), probe("two"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p")
				Eventually(probeLog, time.Minute).Should(Equal([]string{"start one"}))
				Eventually(compiled("two"), time.Minute).Should(BeAnExistingFile())
				Consistently(probeLog, time.Second).Should(Equal([]string{"start one"}))
				release("one")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				Ω(probeLog()).Should(Equal([]string{"start one", "end one", "start two", "end two"}))
			})

			It("repeats the whole queue with --repeat", func() {
				writePlan(map[string]any{"max-procs": 1, "run": []any{entry(1, probe("one")), entry(1, probe("two"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--repeat=1")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				Ω(probeLog()).Should(Equal([]string{"start one", "end one", "start two", "end two", "start one", "end one", "start two", "end two"}))
				Ω(string(session.Out.Contents())).Should(ContainSubstring("This was attempt 1 of 2."))
			})

			It("shuffles suites only within their entries with --randomize-suites", func() {
				writePlan(map[string]any{"max-procs": 1, "run": []any{entry(1, "./alpha", "./beta"), entry(1, probe("one"), probe("two"))}})
				// the seed that swaps a pair
				seed := int64(1)
				for rand.New(rand.NewSource(seed)).Perm(2)[0] != 1 {
					seed++
				}
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--randomize-suites", fmt.Sprintf("--seed=%d", seed))
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				Ω(string(session.Out.Contents())).Should(MatchRegexp(`(?s)\n  \./beta .*\n  \./alpha .*\n  \./probes/two .*\n  \./probes/one `))
			})
		})

		Describe("output", func() {
			chunksOf := func(out string) map[string]string {
				rebuilt := map[string]string{}
				current := ""
				for _, line := range strings.SplitAfter(out, "\n") {
					if header, ok := strings.CutPrefix(line, "[plan] "); ok {
						current, _, _ = strings.Cut(header, " · ")
						current = strings.TrimSuffix(current, " (cont.)")
						if strings.Contains(line, " (cont.) · ") {
							rebuilt[current] = strings.TrimSuffix(rebuilt[current], "\n")
						}
						continue
					}
					rebuilt[current] += line
				}
				return rebuilt
			}
			numbered := func(name string, count int) string {
				lines := ""
				for i := 1; i <= count; i++ {
					lines += fmt.Sprintf("%s: line %d\n", name, i)
				}
				return lines
			}

			It("prints what each suite has printed at every --plan-output-interval while suites run side by side, under a [plan] line that names it, with CLAUDECODE set", func() {
				writePlan(map[string]any{"max-procs": 3, "env": map[string]string{
					"PROBE_ONE_AWAIT": "start three", "PROBE_TWO_AWAIT": "start three", "PROBE_THREE_AWAIT": "start two",
					"PROBE_ONE_LINES": "20", "PROBE_TWO_LINES": "20", "PROBE_THREE_LINES": "20",
				}, "run": []any{entry(1, probe("one"), probe("two"), probe("three"))}})
				session := startWith(fm.PathTo("plan"), []string{"CLAUDECODE=1"}, "-plan=p", "--plan-output-interval=200ms")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				out := string(session.Out.Contents())
				Ω(out).Should(MatchRegexp(`(?m)^\[plan\] \./probes/one · One Suite( \(cont\.\))? · (\d+\.\ds|\d+:\d\d)\n`))
				for _, name := range []string{"one", "two", "three"} {
					path := "./probes/" + name
					Ω(regexp.MustCompile(`(?m)^\[plan\] `+regexp.QuoteMeta(path)+` · `).FindAllString(out, -1)).Should(HaveLen(BeNumerically(">=", 3)), "%s prints its 1s of lines in several chunks", name)
					Ω(out).Should(MatchRegexp(`(?m)^\[plan\] %s · [A-Z][a-z]+ Suite( \(cont\.\))? · done · (\d+\.\ds|\d+:\d\d) · passed$`, regexp.QuoteMeta(path)), "each suite ends with a done line, whether it ended in a chunk or streaming")
					rebuilt := chunksOf(out)[path]
					Ω(rebuilt).Should(ContainSubstring(numbered(name, 20)), "the chunks of %s, put back together, hold its lines in order and nothing else between them", name)
					for _, other := range []string{"one", "two", "three"} {
						if other != name {
							Ω(rebuilt).ShouldNot(ContainSubstring(other + ": line"))
						}
					}
				}
			})

			It("heads every suite's output with a [plan] line from its first byte, and ends each suite with a done line, in a plan whose suites can run side by side", func() {
				writePlan(map[string]any{"max-procs": 2, "env": map[string]string{"PROBE_ONE_AWAIT": "start two"},
					"run": []any{entry(1, probe("one"), probe("two"))}})
				session := startWith(fm.PathTo("plan"), []string{"CLAUDECODE=1"}, "-plan=p", "--plan-output-interval=1h")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				out := string(session.Out.Contents())
				first := strings.Index(out, "[plan] ")
				Ω(first).Should(BeNumerically(">=", 0))
				Ω(out[:first]).ShouldNot(ContainSubstring("Suite - 1/1 specs"), "no suite prints before its first [plan] line")
				Ω(out[:first]).ShouldNot(ContainSubstring("one: "))
				Ω(regexp.MustCompile(`(?m)^\[plan\] \./probes/(one|two) · \S+ Suite( \(cont\.\))? · done · (\d+\.\ds|\d+:\d\d) · passed$`).FindAllString(out, -1)).Should(HaveLen(2), "grepping for done finds every suite")
				Ω(out).Should(MatchRegexp(`(?m)^\[plan\] \./probes/(one|two) · \S+ Suite( \(cont\.\))? · done · \d+\.\ds · passed$`), "a suite that took under a minute shows tenths of a second")
				Ω(out).ShouldNot(MatchRegexp(`(?m)^\[plan\] \./probes/(one|two)( \(cont\.\))? · (streaming · )?(\d+\.\ds|\d+:\d\d)\n\[plan\]`), "no line is left without a body")
				for _, name := range []string{"one", "two"} {
					rebuilt := chunksOf(out)["./probes/"+name]
					Ω(rebuilt).Should(ContainSubstring(name + ": started\n"))
					Ω(rebuilt).Should(ContainSubstring(name + ": finished\n"))
				}
			})

			It("ends every suite's output with its done line, and the last suite's with a plain [plan] summary line before the summary", func() {
				writePlan(map[string]any{"max-procs": 2, "env": map[string]string{"PROBE_ONE_AWAIT": "start two"},
					"run": []any{entry(1, probe("one"), probe("two"))}})
				cmd := ginkgoCommand(fm.PathTo("plan"), "-plan=p", "--plan-output-interval=1h")
				cmd.Env = append(slices.DeleteFunc(cmd.Env, func(kv string) bool { return strings.HasPrefix(kv, "GINKGO_NO_COLOR=") }), "CLAUDECODE=1")
				session := startFixture(cmd)
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				out := string(session.Out.Contents())
				for _, name := range []string{"one", "two"} {
					finished := strings.Index(out, name+": finished\n")
					done := regexp.MustCompile(`(?m)^\[plan\] \./probes/` + name + `( \(cont\.\))? · \S+ Suite( \(cont\.\))? · done · `).FindStringIndex(out)
					Ω(finished).Should(BeNumerically(">=", 0))
					Ω(done).ShouldNot(BeNil())
					Ω(done[0]).Should(BeNumerically(">", finished), "the done line follows the suite's output")
				}
				Ω(out).Should(MatchRegexp(`(?m)^\[plan\] summary\n\n(\x1b\[[0-9;]*m)*Plan "p"`), "the line is plain, though the summary under it is coloured")
				Ω(out[strings.LastIndex(out, "[plan] "):]).Should(HavePrefix("[plan] summary\n"), "no [plan] line follows it")
			})

			It("heads a suite the same way in every iteration of --repeat, and starts a suite's output with a [plan] line after the CLI's own lines", func() {
				writePlan(map[string]any{"max-procs": 2, "env": map[string]string{"PROBE_ONE_AWAIT": "start two"},
					"run": []any{entry(1, probe("one"), probe("two"))}})
				session := startWith(fm.PathTo("plan"), []string{"CLAUDECODE=1"}, "-plan=p", "--plan-output-interval=1h", "--repeat=1")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				out := string(session.Out.Contents())
				Ω(out).Should(ContainSubstring("This was attempt 1 of 2."))
				Ω(out).ShouldNot(MatchRegexp(`(?m)^\[plan\] \./probes/\w+( \(cont\.\))? · (streaming · )?(\d+\.\ds|\d+:\d\d)$`), "every [plan] line names its suite")
				Ω(out).Should(MatchRegexp(`(?s)This was attempt 1 of 2\.\n\n?(.*\n)*?\[plan\] \./probes/`))
				Ω(regexp.MustCompile(`(?m)^\[plan\] \./probes/one · One Suite( \(cont\.\))? · done · `).FindAllString(out, -1)).Should(HaveLen(2), "one done line a suite in each iteration")
			})

			It("prints a suite's remainder as soon as it finishes, and then streams the suite left running alone, under a streaming line", func() {
				writePlan(map[string]any{"max-procs": 2, "env": map[string]string{"PROBE_ONE_HOLD": sentinel("one"), "PROBE_TWO_AWAIT": "start one"},
					"run": []any{entry(1, probe("one"), probe("two"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--plan-output-interval=1h")
				Eventually(probeLog, time.Minute).Should(ContainElement("end two"))
				Eventually(stdout(session), time.Minute).Should(MatchRegexp(`(?m)^\[plan\] \./probes/two · Two Suite · (\d+\.\ds|\d+:\d\d)\n\[\d+\] Two Suite - 1/1 specs two: started\ntwo: finished\n(.*\n)*\[plan\] \./probes/two · Two Suite( \(cont\.\))? · done · (\d+\.\ds|\d+:\d\d) · passed\n`))
				Eventually(stdout(session)).Should(MatchRegexp(`(?m)^\[plan\] \./probes/one · One Suite( \(cont\.\))? · streaming · (\d+\.\ds|\d+:\d\d)\n`))
				Ω(stdout(session)()).ShouldNot(ContainSubstring("one: finished"))
				release("one")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				out := string(session.Out.Contents())
				Ω(out).Should(MatchRegexp(`(?s)\[plan\] \./probes/one · [^\n]*streaming[^\n]*\n[^\[]*one: finished\n`), "one streams what it prints once it runs alone")
				Ω(out).ShouldNot(MatchRegexp(`(?m)^\[plan\] \./probes/one( \(cont\.\))? · (One Suite( \(cont\.\))? · )?(\d+\.\ds|\d+:\d\d)$`), "one prints streaming and done lines, and no chunk of its own, once it runs alone")
			})

			It("holds what a parallel suite's processes print around the suite, as well as in it", func() {
				writePlan(map[string]any{"max-procs": 4, "env": map[string]string{"PROBE_ONE_HOLD": sentinel("one"), "PROBE_TWO_HOLD": sentinel("two")},
					"run": []any{entry(2, probe("one"), probe("two"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--plan-output-interval=1h")
				Eventually(probeLog, time.Minute).Should(ConsistOf("start one", "start two"))
				Consistently(stdout(session), time.Second).ShouldNot(ContainSubstring("two: started"), "two prints in its SynchronizedBeforeSuite, and runs beside one")
				release("one")
				Eventually(stdout(session), time.Minute).Should(ContainSubstring("two: started"))
				release("two")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
			})

			It("prints no [plan] line in a plan whose suites never run at once", func() {
				writePlan(map[string]any{"max-procs": 1, "env": map[string]string{"PROBE_ONE_LINES": "5", "PROBE_TWO_LINES": "5"},
					"run": []any{entry(1, probe("one"), probe("two"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--plan-output-interval=50ms")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				out := string(session.Out.Contents())
				Ω(out).ShouldNot(ContainSubstring("[plan]"), "and no [plan] summary line")
				Ω(out).Should(ContainSubstring(numbered("one", 5)))
				Ω(out).Should(ContainSubstring(numbered("two", 5)))
			})

			It("gives suites the terminal itself when no two of them can run at once, and a pipe otherwise", func() {
				// stdoutOfProbes runs the plan with ginkgo's stdout a file, and returns what the probes found their stdout to be
				stdoutOfProbes := func(maxProcs int, probes ...string) string {
					writePlan(map[string]any{"max-procs": maxProcs, "env": map[string]string{"PROBE_ONE_STDOUT": "1", "PROBE_TWO_STDOUT": "1"},
						"run": []any{entry(1, probes...)}})
					out, err := os.Create(fm.PathTo("plan", "stdout.txt"))
					Ω(err).ShouldNot(HaveOccurred())
					cmd := ginkgoCommand(fm.PathTo("plan"), "-plan=p")
					cmd.Stdout, cmd.Stderr = out, GinkgoWriter
					Ω(cmd.Run()).Should(Succeed())
					Ω(out.Close()).Should(Succeed())
					return fm.ContentOf("plan", "stdout.txt")
				}
				out := stdoutOfProbes(1, probe("one"), probe("two"))
				Ω(out).Should(ContainSubstring("one: stdout is a file: true"))
				Ω(out).Should(ContainSubstring("two: stdout is a file: true"))

				Ω(stdoutOfProbes(2, probe("one"))).Should(ContainSubstring("one: stdout is a file: true"), "a single suite has nothing to run beside")

				out = stdoutOfProbes(2, probe("one"), probe("two"))
				Ω(out).Should(ContainSubstring("one: stdout is a file: false"))
				Ω(out).Should(ContainSubstring("two: stdout is a file: false"))
			})

			It("closes with a summary of every suite: its flags, procs, time and result", func() {
				writePlan(map[string]any{"max-procs": 2, "run": []any{
					map[string]any{"packages": []string{"./alpha"}, "procs": 2, "flags": []string{"--focus=pass"}},
					entry(1, "./beta"),
				}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--randomize-all", "--label-filter=!x")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				out := string(session.Out.Contents())
				Ω(out).Should(MatchRegexp(`\n\nPlan "p" · plan flags: --no-color · typed: --compilers=\d+ --randomize-all --label-filter=!x\n  Suite +Flags +Procs +Time +Result\n`))
				Ω(out).Should(MatchRegexp(`(?m)^  \./alpha +--focus=pass +2 +[\d.]+(µs|ms|s) +passed$`))
				Ω(out).Should(MatchRegexp(summaryRow("./beta", 1, "passed")))
				Ω(out).Should(MatchRegexp(`\n\nGinkgo ran 2 suites in .*\nTest Suite Passed\n$`))
			})

			It("shows each flag of the summary once, at the value that wins through extends, with a value that holds a space in quotes", func() {
				fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {
					"base": {"max-procs": 2, "flags": ["--no-color", "--timeout=8m", "--json-report=a.json", "--label-filter=!a && !b"], "run": [{"packages": ["./alpha"], "procs": 1, "flags": ["--focus=pass pass"]}]},
					"child": {"extends": "base", "flags": ["--timeout=15m", "--json-report=b.json"]}
				}}`)
				session := startGinkgo(fm.PathTo("plan"), "-plan=child", "--dry-run", "--seed=1")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				out := string(session.Out.Contents())
				Ω(out).Should(MatchRegexp(`\nPlan "child" · plan flags: --no-color --label-filter="!a && !b" --timeout=15m --json-report=b.json · typed: --compilers=\d+ --dry-run --seed=1\n`))
				Ω(out).ShouldNot(ContainSubstring("timeout=8m"))
				Ω(out).ShouldNot(ContainSubstring("a.json"))
				Ω(out).Should(MatchRegexp(`(?m)^  \./alpha +--focus="pass pass" +1 +`))
			})

			It("shows only the winning value of a plan flag that a typed flag replaces, and each plan flag as the file spelled it, in the file's order", func() {
				fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {
					"p": {"max-procs": 2, "flags": ["--timeout=15m", "--output-dir=a", "--no-color", "--grace-period=45s"], "run": [{"packages": ["./alpha"], "procs": 1}]}
				}}`)
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--seed=1", "--output-dir=b", "--dry-run")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				out := string(session.Out.Contents())
				Ω(out).Should(MatchRegexp(`\nPlan "p" · plan flags: --timeout=15m --no-color --grace-period=45s · typed: --compilers=\d+ --seed=1 --output-dir=b --dry-run\n`))
				Ω(out).ShouldNot(ContainSubstring("--output-dir=a"))
			})

			Describe("the panel", func() {
				var script string
				BeforeEach(func() {
					var err error
					script, err = exec.LookPath("script")
					if err != nil || (runtime.GOOS != "darwin" && runtime.GOOS != "linux") {
						Skip("running ginkgo under a pty needs script(1) on darwin or linux")
					}
				})

				// run starts the plan with stdout a pty when it is asked for one, and with the environment of a person at a terminal
				run := func(pty bool, args []string, env ...string) *gexec.Session {
					GinkgoHelper()
					cmd := ginkgoCommand(fm.PathTo("plan"), append([]string{"-plan=p"}, args...)...)
					environment := cmd.Env
					if pty {
						args := cmd.Args
						if runtime.GOOS == "darwin" {
							cmd = exec.Command(script, append([]string{"-q", "/dev/null"}, args...)...)
						} else {
							cmd = exec.Command(script, "-qec", strings.Join(args, " "), "/dev/null")
						}
						cmd.Dir = fm.PathTo("plan")
					}
					cmd.Env = slices.DeleteFunc(environment, func(kv string) bool {
						return slices.ContainsFunc([]string{"CI=", "CLAUDECODE=", "GINKGO_NO_COLOR=", "GINKGO_NO_PANEL=", "TERM="}, func(prefix string) bool { return strings.HasPrefix(kv, prefix) })
					})
					cmd.Env = append(cmd.Env, append([]string{"TERM=xterm-256color"}, env...)...)
					session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
					Ω(err).ShouldNot(HaveOccurred())
					return session
				}
				withoutColor := func(session *gexec.Session) func() string {
					return func() string {
						return regexp.MustCompile(`\x1b\[[\d;]*m`).ReplaceAllString(string(session.Out.Contents()), "")
					}
				}
				// drawsNoPanel runs a plan of two suites, which would draw a panel at a terminal, and checks that it draws none
				drawsNoPanel := func(plan map[string]any, pty bool, args []string, env ...string) {
					GinkgoHelper()
					plan["max-procs"], plan["flags"], plan["run"] = 2, []string{"--keep-going"}, []any{entry(1, probe("one"), probe("two"))}
					writePlan(plan)
					session := run(pty, args, env...)
					Eventually(session, time.Minute).Should(gexec.Exit(0))
					Ω(string(session.Out.Contents())).Should(ContainSubstring("Two Suite"))
					Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("●"))
					Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("\x1b[J"))
				}

				It("is drawn on an interactive terminal, with each running suite's progress, and is cleared before the summary", func() {
					writePlan(map[string]any{"max-procs": 2, "flags": []string{"--keep-going"}, "env": map[string]string{"PROBE_ONE_HOLD": sentinel("one")},
						"run": []any{entry(1, probe("one"), probe("two"))}})
					panelLine := regexp.MustCompile(`● \./probes/one +1 proc +\d:\d\d +\(0 of 1\)`)
					session := run(true, nil)
					out := withoutColor(session)

					Eventually(out, time.Minute).Should(ContainSubstring("Two Suite"), "two finishes while one holds")
					Eventually(out).Should(MatchRegexp(panelLine.String()))
					Eventually(out).Should(MatchRegexp(`plan p   1 running · 0 queued · 1 done · 0 failed · 1/2 procs`))
					release("one")
					Eventually(session, time.Minute).Should(gexec.Exit(0))
					summary := strings.Index(out(), `Plan "p"`)
					Ω(summary).Should(BeNumerically(">", 0))
					cleared := strings.LastIndex(out()[:summary], "\x1b[J")
					Ω(cleared).Should(BeNumerically(">", 0))
					Ω(out()[cleared:summary]).ShouldNot(ContainSubstring("●"), "the panel is cleared before the summary")
					Ω(out()[cleared:summary]).ShouldNot(ContainSubstring("running ·"), "the panel is cleared before the summary")
					Ω(panelLine.MatchString(out()[summary:])).Should(BeFalse())
				})

				It("is drawn with -v, following serial and parallel suites", func() {
					writePlan(map[string]any{"max-procs": 3, "flags": []string{"--keep-going"}, "env": map[string]string{"PROBE_ONE_HOLD": sentinel("one"), "PROBE_TWO_HOLD": sentinel("two")},
						"run": []any{entry(1, probe("one")), entry(2, probe("two"))}})
					session := run(true, []string{"-v"})
					out := withoutColor(session)
					Eventually(out, time.Minute).Should(MatchRegexp(`● \./probes/one +1 proc +\d:\d\d +\(0 of 1\)`))
					Eventually(out, time.Minute).Should(MatchRegexp(`● \./probes/two +2 procs +\d:\d\d +\(0 of 1\)`))
					release("one")
					release("two")
					Eventually(session, time.Minute).Should(gexec.Exit(0))
					Ω(out()).Should(ContainSubstring("Running Suite: One Suite"))
				})

				It("is not drawn when stdout is not a terminal", func() {
					drawsNoPanel(map[string]any{}, false, nil)
				})

				It("is not drawn in CI", func() {
					drawsNoPanel(map[string]any{}, true, nil, "CI=true")
				})

				It("is not drawn with GINKGO_NO_PANEL", func() {
					drawsNoPanel(map[string]any{}, true, nil, "GINKGO_NO_PANEL=1")
				})

				It(`is not drawn when the plan sets "panel": false`, func() {
					drawsNoPanel(map[string]any{"panel": false}, true, nil)
				})
			})

			It("heads the summary with just the typed flags when the plan sets none", func() {
				session := startGinkgo(fm.PathTo("plan"), "-plan=two-entries")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				Ω(string(session.Out.Contents())).Should(MatchRegexp(`\n\n(\x1b\[1m)?Plan "two-entries"(\x1b\[0m)? · typed: --compilers=\d+\n  Suite +Flags +Procs`), "the harness types --compilers")
			})

			It("merges every suite's report into one", func() {
				writePlan(map[string]any{"max-procs": 2, "run": []any{entry(1, "./alpha"), entry(1, "./beta")}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--json-report=out.json", "--output-dir=reports")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				Ω(fm.ListDir("plan", "reports")).Should(Equal([]string{"out.json"}))
				reports := fm.LoadJSONReports("plan", "reports/out.json")
				Ω(reports).Should(HaveLen(2))
				Ω([]string{reports[0].SuiteDescription, reports[1].SuiteDescription}).Should(Equal([]string{"Alpha Suite", "Beta Suite"}))
			})
		})

		Describe("failure", func() {
			// one fails once two is running.  two holds until the plan has seen one exit, which is when two streams what it printed.
			var failingPlan map[string]any
			BeforeEach(func() {
				failingPlan = map[string]any{"max-procs": 2,
					"env": map[string]string{"PROBE_ONE_AWAIT": "start two", "PROBE_ONE_FAIL": "1", "PROBE_TWO_HOLD": sentinel("two")},
					"run": []any{entry(1, probe("one"), probe("two")), entry(1, probe("three"))}}
			})
			releaseTwoOnceOneFails := func(session *gexec.Session) {
				GinkgoHelper()
				Eventually(stdout(session), time.Minute).Should(ContainSubstring("two: started"))
				release("two")
			}

			It("stops starting suites at the first failure, lets running suites finish, and reports the rest as not run", func() {
				writePlan(failingPlan)
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--json-report=out.json")
				releaseTwoOnceOneFails(session)
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				Ω(probeLog()).Should(ConsistOf("start one", "start two", "end one", "end two"))
				out := string(session.Out.Contents())
				Ω(out).Should(MatchRegexp(summaryRow("./probes/one", 1, "FAILED")))
				Ω(out).Should(MatchRegexp(summaryRow("./probes/two", 1, "passed")))
				Ω(out).Should(MatchRegexp(summaryRow("./probes/three", 1, "NOT RUN")))
				Ω(out).Should(ContainSubstring("\nGinkgo ran 2 of 3 suites in "))
				Ω(out).Should(HaveSuffix("Test Suite Failed\n"))

				reports := fm.LoadJSONReports("plan", "out.json")
				Ω(reports).Should(HaveLen(3))
				Ω(reports[2].SpecialSuiteFailureReasons).Should(ContainElement(ContainSubstring("prior suites failed")))
			})

			It("runs everything with --keep-going", func() {
				writePlan(failingPlan)
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--keep-going")
				releaseTwoOnceOneFails(session)
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				Ω(probeLog()).Should(ContainElements("start three", "end three"))
				out := string(session.Out.Contents())
				Ω(out).Should(MatchRegexp(summaryRow("./probes/one", 1, "FAILED")))
				Ω(out).Should(MatchRegexp(summaryRow("./probes/three", 1, "passed")))
				Ω(out).Should(ContainSubstring("\nGinkgo ran 3 suites in "))
			})

			It("counts a compile failure as a failure", func() {
				fm.WriteFile("plan", "probes/one/broken_test.go", "package one_test\n\nthis does not compile\n")
				writePlan(map[string]any{"max-procs": 1, "run": []any{entry(1, probe("one")), entry(1, probe("two"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				out := string(session.Out.Contents())
				Ω(out).Should(ContainSubstring("Failed to compile one"))
				Ω(out).Should(MatchRegexp(summaryRow("./probes/one", 1, "FAILED TO COMPILE")))
				Ω(out).Should(MatchRegexp(summaryRow("./probes/two", 1, "NOT RUN")))
				Ω(out).Should(ContainSubstring("\nGinkgo ran 1 of 2 suites in "))
				Ω(probeLog()).Should(BeEmpty())

				session = startGinkgo(fm.PathTo("plan"), "-plan=p", "--keep-going")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				Ω(string(session.Out.Contents())).Should(MatchRegexp(summaryRow("./probes/two", 1, "passed")))
			})

			It("gives the reports it writes for suites that did not run their entry's configuration", func() {
				fm.WriteFile("plan", "probes/one/broken_test.go", "package one_test\n\nthis does not compile\n")
				writePlan(map[string]any{"max-procs": 1, "run": []any{
					map[string]any{"packages": []string{probe("one")}, "procs": 1, "flags": []string{"--no-color", "--label-filter=one", "--seed=11"}},
					map[string]any{"packages": []string{probe("two")}, "procs": 1, "flags": []string{"--no-color", "--label-filter=two", "--seed=17"}},
				}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--json-report=out.json")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				reports := fm.LoadJSONReports("plan", "out.json")
				Ω(reports).Should(HaveLen(2))
				Ω(reports[0].SpecialSuiteFailureReasons).Should(ContainElement(ContainSubstring("Failed to compile one")))
				Ω(reports[0].SuiteConfig.LabelFilter).Should(Equal("one"))
				Ω(reports[0].SuiteConfig.RandomSeed).Should(Equal(int64(11)))
				Ω(reports[1].SpecialSuiteFailureReasons).Should(ContainElement(ContainSubstring("prior suites failed")))
				Ω(reports[1].SuiteConfig.LabelFilter).Should(Equal("two"))
				Ω(reports[1].SuiteConfig.RandomSeed).Should(Equal(int64(17)))
			})

			It("fails just the suite that cannot start, and reports why", func() {
				writePlan(map[string]any{"max-procs": 2, "run": []any{
					map[string]any{"packages": []string{probe("one")}, "procs": 2, "flags": []string{"--exec=" + fm.AbsPathTo("plan", "no-such-program")}},
					entry(1, probe("two")),
				}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--keep-going", "--json-report=out.json")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				Ω(string(session.Err.Contents())).Should(ContainSubstring("Ginkgo could not run ./probes/one:"))
				Ω(string(session.Err.Contents())).Should(ContainSubstring("Failed to start test suite through --exec program"))
				out := string(session.Out.Contents())
				Ω(out).Should(MatchRegexp(`(?m)^  \./probes/one +--exec=\S+ +2 +[\d.]+(µs|ms|s) +FAILED$`))
				Ω(out).Should(MatchRegexp(summaryRow("./probes/two", 1, "passed")))

				reports := fm.LoadJSONReports("plan", "out.json")
				Ω(reports).Should(HaveLen(2))
				Ω(reports[0].SpecialSuiteFailureReasons).Should(ContainElement(ContainSubstring("Failed to start test suite")))
			})

			It("leaves files that were there before a launch that fails", func() {
				fm.MkEmpty("plan/probes/one/cpu.1")
				fm.WriteFile("plan", "probes/one/cpu.1/keep.txt", "keep")
				writePlan(map[string]any{"max-procs": 2, "run": []any{
					map[string]any{"packages": []string{probe("one")}, "procs": 2, "flags": []string{"--exec=" + fm.AbsPathTo("plan", "no-such-program")}},
				}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--cpuprofile=cpu")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				Ω(string(session.Err.Contents())).Should(ContainSubstring("Failed to start test suite"))
				Ω(fm.ContentOf("plan", "probes/one/cpu.1/keep.txt")).Should(Equal("keep"))
			})

			It("reports why a suite could not run, over a report it left earlier", func() {
				wrapper := fm.AbsPathTo("plan", "wrapper.sh")
				fm.WriteFile("plan", "wrapper.sh", "#!/bin/sh\nrm -f \"$0\"\nexec \"$@\"\n")
				Ω(os.Chmod(wrapper, 0o755)).Should(Succeed())
				writePlan(map[string]any{"max-procs": 1, "run": []any{
					map[string]any{"packages": []string{probe("one")}, "procs": 1, "flags": []string{"--exec=" + wrapper}},
				}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--repeat=1", "--json-report=out.json")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				Ω(string(session.Out.Contents())).Should(ContainSubstring("This was attempt 1 of 2."), "the wrapper runs the first attempt, and removes itself")
				reports := fm.LoadJSONReports("plan", "out.json")
				Ω(reports).Should(HaveLen(1))
				Ω(reports[0].SuiteSucceeded).Should(BeFalse())
				Ω(reports[0].SpecialSuiteFailureReasons).Should(ContainElement(ContainSubstring("Failed to start test suite")))
			})

			It("focuses the failures of the report that it is about to replace", func() {
				fm.WriteFile("plan", "root_suite_test.go", "package root_test\n\nimport (\n\t\"testing\"\n\n\t. \"github.com/onsi/ginkgo/v2\"\n\t. \"github.com/onsi/gomega\"\n)\n\nfunc TestRoot(t *testing.T) {\n\tRegisterFailHandler(Fail)\n\tRunSpecs(t, \"Root Suite\")\n}\n\nvar _ = It(\"passes\", func() {})\n\nvar _ = It(\"fails\", func() { Fail(\"always\") })\n")
				writePlan(map[string]any{"max-procs": 1, "run": []any{entry(1, ".")}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--json-report=report.json")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				Ω(string(session.Out.Contents())).Should(ContainSubstring("Ran 2 of 2 Specs"))

				session = startGinkgo(fm.PathTo("plan"), "-plan=p", "--focus-failures=report.json", "--json-report=report.json")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				Ω(string(session.Out.Contents())).Should(ContainSubstring("Ran 1 of 2 Specs"))
				reports := fm.LoadJSONReports("plan", "report.json")
				Ω(reports).Should(HaveLen(1))
				ran := reports[0].SpecReports.WithState(types.SpecStateFailed)
				Ω(ran).Should(HaveLen(1))
				Ω(ran[0].LeafNodeText).Should(Equal("fails"))
			})

			It("focuses a later suite's failures after an earlier suite has replaced the report that recorded them", func() {
				fm.WriteFile("plan", "root_suite_test.go", "package root_test\n\nimport (\n\t\"testing\"\n\n\t. \"github.com/onsi/ginkgo/v2\"\n\t. \"github.com/onsi/gomega\"\n)\n\nfunc TestRoot(t *testing.T) {\n\tRegisterFailHandler(Fail)\n\tRunSpecs(t, \"Root Suite\")\n}\n\nvar _ = It(\"passes\", func() {})\n")
				fm.WriteFile("plan", "alpha/fails_test.go", "package alpha_test\n\nimport . \"github.com/onsi/ginkgo/v2\"\n\nvar _ = It(\"fails\", func() { Fail(\"always\") })\n")
				writePlan(map[string]any{"max-procs": 1, "run": []any{entry(1, ".", "./alpha")}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--keep-going", "--json-report=report.json")
				Eventually(session, time.Minute).Should(gexec.Exit(1))

				session = startGinkgo(fm.PathTo("plan"), "-plan=p", "--keep-going", "--focus-failures=report.json", "--json-report=report.json")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				Ω(string(session.Out.Contents())).Should(MatchRegexp(summaryRow("./alpha", 1, "FAILED")))
				reports := fm.LoadJSONReports("plan", "report.json")
				Ω(reports).Should(HaveLen(2))
				Ω(reports[1].SuiteDescription).Should(Equal("Alpha Suite"))
				ran := reports[1].SpecReports.WithState(types.SpecStateFailed | types.SpecStatePassed)
				Ω(ran).Should(HaveLen(1))
				Ω(ran[0].LeafNodeText).Should(Equal("fails"))
				Ω(ran[0].State).Should(Equal(types.SpecStateFailed))
			})

			It("lists the failed specs under the summary table, by suite, and a suite that did not compile without any, and leaves no report behind", func() {
				fm.WriteFile("plan", "alpha/fails_test.go", "package alpha_test\n\nimport . \"github.com/onsi/ginkgo/v2\"\n\nvar _ = It(\"fails\", func() { Fail(\"always\") })\n\nvar _ = It(\"panics\", func() { panic(\"boom\") })\n")
				fm.WriteFile("plan", "beta/broken_test.go", "package beta_test\n\nthis does not compile\n")
				writePlan(map[string]any{"max-procs": 1, "run": []any{entry(1, "./alpha", "./beta", "./probes/two")}})
				scratch := GinkgoT().TempDir()
				session := startWith(fm.PathTo("plan"), []string{"TMPDIR=" + scratch}, "-plan=p", "--keep-going", "--no-color")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				out := string(session.Out.Contents())
				Ω(out).Should(MatchRegexp(`(?m)^Summarizing 3 Failures in 2 suites:\n  \./alpha · Alpha Suite\n`))
				Ω(out).Should(MatchRegexp(`(?m)^    \[FAIL\] \[It\] fails\n      \S*alpha/fails_test\.go:\d+\n`))
				Ω(out).Should(MatchRegexp(`(?m)^    \[PANICKED!\] \[It\] panics\n      \S*alpha/fails_test\.go:\d+\n`))
				Ω(out).Should(MatchRegexp(`(?m)^  \./beta · FAILED TO COMPILE\n`))
				Ω(out).ShouldNot(ContainSubstring("./probes/two ·"), "a suite that passed is not listed")
				Ω(fm.ListDir("plan", "alpha")).ShouldNot(ContainElement(HaveSuffix(".json")), "the report the suites wrote for the CLI is not left in their directory")
				Ω(planLeftovers(scratch)).Should(BeEmpty())
			})

			It("shows nothing of the report that the suites write for the CLI, at -v, and names the node that writes the user's reports for the flags the user passed", func() {
				writePlan(map[string]any{"max-procs": 1, "run": []any{entry(1, "./alpha")}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "-v")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("ReportAfterSuite"))

				session = startGinkgo(fm.PathTo("plan"), "-plan=p", "-v", "--no-color", "--junit-report=junit.xml")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				out := string(session.Out.Contents())
				Ω(out).Should(ContainSubstring("Autogenerated ReportAfterSuite for --junit-report"))
				Ω(out).ShouldNot(ContainSubstring("--json-report"))
				Ω(out).ShouldNot(ContainSubstring("for the ginkgo CLI"))
				junit, err := os.ReadFile(fm.PathTo("plan", "junit.xml"))
				Ω(err).ShouldNot(HaveOccurred())
				Ω(string(junit)).ShouldNot(ContainSubstring("for the ginkgo CLI"))
			})

			It("lists the failed specs from the reports the user asked for, and leaves what they hold alone", func() {
				fm.WriteFile("plan", "alpha/fails_test.go", "package alpha_test\n\nimport . \"github.com/onsi/ginkgo/v2\"\n\nvar _ = It(\"fails\", func() { Fail(\"always\") })\n")
				writePlan(map[string]any{"max-procs": 1, "run": []any{entry(1, "./alpha", "./beta")}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--keep-going", "--no-color", "--json-report=out.json", "--junit-report=junit.xml")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				Ω(string(session.Out.Contents())).Should(MatchRegexp(`(?m)^Summarizing 1 Failure in 1 suite:\n  \./alpha · Alpha Suite\n    \[FAIL\] \[It\] fails\n`))
				reports := fm.LoadJSONReports("plan", "out.json")
				Ω(reports).Should(HaveLen(2))
				Ω(fm.PathTo("plan", "junit.xml")).Should(BeAnExistingFile())
				Ω(fm.ListDir("plan", "alpha")).ShouldNot(ContainElement("out.json"))

				session = startGinkgo(fm.PathTo("plan"), "-plan=p", "--keep-going", "--no-color", "--json-report=sep.json", "--keep-separate-reports")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				Ω(string(session.Out.Contents())).Should(ContainSubstring("Summarizing 1 Failure in 1 suite:"))
				Ω(fm.ListDir("plan", "alpha")).Should(ContainElement("sep.json"), "the reports the user asked to keep are kept")
			})

			It("gives suites whose relative report paths would land on the same file distinct names, and leaves the others' alone", func() {
				writePlan(map[string]any{"max-procs": 2, "run": []any{entry(1, "./alpha", "./beta")}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--json-report=../reports/result.json", "--junit-report=junit.xml", "--keep-separate-reports")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				Ω(fm.ListDir("plan", "reports")).Should(ConsistOf("alpha_result.json", "beta_result.json"))
				Ω(fm.LoadJSONReports("plan", "reports/alpha_result.json")[0].SuiteDescription).Should(Equal("Alpha Suite"))
				Ω(fm.LoadJSONReports("plan", "reports/beta_result.json")[0].SuiteDescription).Should(Equal("Beta Suite"))
				Ω(fm.PathTo("plan", "alpha", "junit.xml")).Should(BeAnExistingFile())
				Ω(fm.PathTo("plan", "beta", "junit.xml")).Should(BeAnExistingFile())

				session = startGinkgo(fm.PathTo("plan"), "-plan=p", "--json-report=../reports/merged.json")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				reports := fm.LoadJSONReports("reports", "merged.json")
				Ω(reports).Should(HaveLen(2))
				Ω([]string{reports[0].SuiteDescription, reports[1].SuiteDescription}).Should(ConsistOf("Alpha Suite", "Beta Suite"))
				Ω(fm.ListDir("plan", "reports")).Should(ConsistOf("alpha_result.json", "beta_result.json"), "the merge removes the suites' own reports")
			})
		})

		Describe("plain go test packages", func() {
			It("runs them beside Ginkgo suites", func() {
				writePlan(map[string]any{"max-procs": 2, "run": []any{entry(1, probe("plain"), "./alpha")}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				out := string(session.Out.Contents())
				Ω(out).Should(ContainSubstring("plain: finished"))
				Ω(out).Should(MatchRegexp(summaryRow("./probes/plain", 1, "passed")))
				Ω(out).Should(MatchRegexp(summaryRow("./alpha", 1, "passed")))
			})

			It("heads their chunks with [plan] lines that name the package, and streams one that runs alone under a streaming line", func() {
				writePlan(map[string]any{"max-procs": 2, "env": map[string]string{"PROBE_ONE_HOLD": sentinel("one"), "PROBE_PLAIN_HOLD": sentinel("plain")},
					"run": []any{entry(1, probe("one"), probe("plain"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--plan-output-interval=200ms")
				Eventually(stdout(session), time.Minute).Should(MatchRegexp(`(?m)^\[plan\] \./probes/plain · (\d+\.\ds|\d+:\d\d)\n=== RUN +TestPlain\n`))
				release("one")
				Eventually(stdout(session), time.Minute).Should(MatchRegexp(`(?m)^\[plan\] \./probes/one · One Suite( \(cont\.\))? · done · (\d+\.\ds|\d+:\d\d) · passed\n`))
				release("plain")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				Ω(string(session.Out.Contents())).Should(MatchRegexp(`(?m)^\[plan\] \./probes/plain · streaming · (\d+\.\ds|\d+:\d\d)\n(.*\n)*plain: finished\n`))
			})

			It("prints nothing of its own where no two suites can run at once", func() {
				writePlan(map[string]any{"max-procs": 1, "run": []any{entry(1, probe("plain"), "./alpha")}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("[plan]"))
				Ω(string(session.Out.Contents())).Should(ContainSubstring("=== RUN   TestPlain\nplain: finished\n"))
			})

			It("leaves their files alone when they share a name with a report", func() {
				fm.WriteFile("plan", "probes/plain/results.json", "fixture")
				writePlan(map[string]any{"max-procs": 2, "run": []any{entry(1, probe("plain"), "./alpha")}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--json-report=results.json")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				Ω(fm.ContentOf("plan", "probes/plain/results.json")).Should(Equal("fixture"))
				Ω(fm.LoadJSONReports("plan", "results.json")).Should(HaveLen(1))
			})

			It("gives them the time left before the deadline", func() {
				writePlan(map[string]any{"max-procs": 1, "env": map[string]string{"PROBE_PLAIN_HOLD": sentinel("never")}, "run": []any{entry(1, probe("plain"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--timeout=15s")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				out := string(session.Out.Contents())
				Ω(out).Should(ContainSubstring("panic: test timed out after"))
				Ω(out).Should(MatchRegexp(summaryRow("./probes/plain", 1, "FAILED")))
			})
		})

		Describe("profiles", func() {
			It("merges the reports and prints the summary when a failed suite left no coverprofile", func() {
				wrapper := fm.AbsPathTo("plan", "fails.sh")
				fm.WriteFile("plan", "fails.sh", "#!/bin/sh\nexit 1\n")
				Ω(os.Chmod(wrapper, 0o755)).Should(Succeed())
				writePlan(map[string]any{"max-procs": 2, "run": []any{
					map[string]any{"packages": []string{probe("one")}, "procs": 1, "flags": []string{"--exec=" + wrapper}},
					entry(1, "./alpha"),
				}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--cover", "--keep-going", "--json-report=out.json")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				out := string(session.Out.Contents())
				Ω(out).Should(ContainSubstring("composite coverage"))
				Ω(out).Should(MatchRegexp(`(?m)^  \./probes/one +--exec=\S+ +1 +[\d.]+(µs|ms|s) +FAILED$`))
				Ω(out).Should(MatchRegexp(summaryRow("./alpha", 1, "passed")))
				reports := fm.LoadJSONReports("plan", "out.json")
				Ω(reports).Should(HaveLen(1))
				Ω(reports[0].SuiteDescription).Should(Equal("Alpha Suite"))
			})

			It("never merges a coverprofile that a failed suite's earlier run left", func() {
				wrapper := fm.AbsPathTo("plan", "fails.sh")
				fm.WriteFile("plan", "fails.sh", "#!/bin/sh\nexit 1\n")
				Ω(os.Chmod(wrapper, 0o755)).Should(Succeed())
				fm.WriteFile("plan", "probes/one/coverprofile.out", "mode: set\ngithub.com/onsi/ginkgo/v2/integration/_fixtures/plan_fixture/probes/one/stale.go:1.1,2.2 1 1\n")
				writePlan(map[string]any{"max-procs": 2, "run": []any{
					map[string]any{"packages": []string{probe("one")}, "procs": 1, "flags": []string{"--exec=" + wrapper}},
					entry(1, "./alpha"),
				}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--cover", "--keep-going")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				Ω(string(session.Out.Contents())).Should(ContainSubstring("composite coverage"))
				Ω(fm.ContentOf("plan", "coverprofile.out")).ShouldNot(ContainSubstring("stale.go"))
				Ω(fm.PathTo("plan", "probes/one/coverprofile.out")).ShouldNot(BeAnExistingFile())
			})

			It("gives suites whose profiles would share a name in --output-dir distinct names", func() {
				for _, pkg := range []string{"clash/x", "clash_x"} {
					fm.MkEmpty(filepath.Join("plan", pkg))
					fm.WriteFile("plan", filepath.Join(pkg, "suite_test.go"), "package clash_test\n\nimport (\n\t\"testing\"\n\n\t. \"github.com/onsi/ginkgo/v2\"\n\t. \"github.com/onsi/gomega\"\n)\n\nfunc TestClash(t *testing.T) {\n\tRegisterFailHandler(Fail)\n\tRunSpecs(t, \"Clash Suite\")\n}\n\nvar _ = It(\"passes\", func() {})\n")
				}
				writePlan(map[string]any{"max-procs": 2, "run": []any{entry(1, "./clash/x", "./clash_x"), entry(1, "./alpha")}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--cover", "--output-dir=out", "--keep-separate-coverprofiles")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				Ω(fm.ListDir("plan", "out")).Should(ConsistOf("clash_x_coverprofile.out", "clash_x_2_coverprofile.out", "alpha_coverprofile.out"))
			})
		})

		Describe("an interrupt", func() {
			It("never passes, ends by the signal, and reports the suites it never started as not run", func() {
				goBinary := fm.AbsPathTo("plan", "go.sh")
				fm.WriteFile("plan", "go.sh", "#!/bin/sh\ntouch \"$PROBE_GO_COMPILING\"\nwhile [ ! -f \"$PROBE_GO_RELEASE\" ]; do sleep 0.05; done\nexec go \"$@\"\n")
				Ω(os.Chmod(goBinary, 0o755)).Should(Succeed())
				writePlan(map[string]any{"max-procs": 1, "run": []any{entry(1, "./alpha")}})
				session := startWith(fm.PathTo("plan"), []string{"GINKGO_GOBINARY=" + goBinary, "PROBE_GO_COMPILING=" + sentinel("compiling"), "PROBE_GO_RELEASE=" + sentinel("release")},
					"-plan=p", "--json-report=out.json")
				Eventually(sentinel("compiling"), time.Minute).Should(BeAnExistingFile())
				session.Interrupt()
				// the CLI handles the signal on a goroutine of its own, and has nothing to show for it until the compile returns
				time.Sleep(time.Second)
				release("release")
				Eventually(session, time.Minute).Should(gexec.Exit(130), "gexec reports death by SIGINT as 130")
				out := string(session.Out.Contents())
				Ω(out).ShouldNot(ContainSubstring("Test Suite Passed"))
				Ω(out).Should(MatchRegexp(summaryRow("./alpha", 1, "NOT RUN")))
				Ω(out).Should(ContainSubstring("Ginkgo ran 0 of 1 suite in"))
				reports := fm.LoadJSONReports("plan", "out.json")
				Ω(reports).Should(HaveLen(1))
				Ω(reports[0].SpecialSuiteFailureReasons).Should(ConsistOf("Suite did not run because the run was interrupted"))
			})
		})

		Describe("scaling a plan down", func() {
			// concurrentCompiles runs a plan of six suites, each compiled by a go test -c of its own, on a CLI that has four cores to compile with unless told otherwise, and returns the most go test -c processes that were running at once
			concurrentCompiles := func(args ...string) int {
				GinkgoHelper()
				realGo, err := exec.LookPath("go")
				Ω(err).ShouldNot(HaveOccurred())
				bin := fm.AbsPathTo("plan", "bin")
				log := fm.AbsPathTo("plan", "compiles.log")
				Ω(os.MkdirAll(bin, 0o755)).Should(Succeed())
				fm.WriteFile("plan", "bin/go", "#!/bin/sh\nif [ \"$1 $2\" = \"test -c\" ]; then\n  echo \"start $$\" >> \"$COMPILES_LOG\"\n  sleep 1\n  \"$REAL_GO\" \"$@\"; rc=$?\n  echo \"end $$\" >> \"$COMPILES_LOG\"\n  exit $rc\nfi\nexec \"$REAL_GO\" \"$@\"\n")
				Ω(os.Chmod(filepath.Join(bin, "go"), 0o755)).Should(Succeed())
				writePlan(map[string]any{"max-procs": 4, "run": []any{entry(1, "./alpha", "./beta", probe("one"), probe("two"), probe("three"), probe("four"))}})
				cmd := ginkgoCommand(fm.PathTo("plan"), append([]string{"-plan=p", "--dry-run"}, args...)...)
				Ω(cmd.Args[1]).Should(HavePrefix("--compilers="), "the harness bounds the compilers of every run, which would be a --compilers typed here")
				cmd.Args = slices.Delete(cmd.Args, 1, 2)
				cmd.Env = append(cmd.Env, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "REAL_GO="+realGo, "COMPILES_LOG="+log, "GINKGO_COMPILE_BATCH=0", "GOMAXPROCS=4")
				session := startFixture(cmd)
				Eventually(session, 2*time.Minute).Should(gexec.Exit(0))
				running, most := 0, 0
				for _, line := range strings.Fields(fm.ContentOf("plan", "compiles.log")) {
					switch line {
					case "start":
						running++
						most = max(most, running)
					case "end":
						running--
					}
				}
				return most
			}

			It("compiles with as many compilers as the scaled plan has max-procs", func() {
				Ω(concurrentCompiles("-plan-proc-scale=max-procs:2")).Should(Equal(2))
			})

			It("lets an explicit --compilers win", func() {
				Ω(concurrentCompiles("-plan-proc-scale=max-procs:2", "--compilers=4")).Should(BeNumerically(">", 2))
			})
		})

		Describe("an interrupt while suites run", func() {
			It("shows INTERRUPTED for the suites it found running, and FAILED for one that had failed on its own", func() {
				writePlan(map[string]any{"max-procs": 2, "env": map[string]string{"PROBE_ONE_AWAIT": "start two", "PROBE_ONE_FAIL": "1", "PROBE_TWO_HOLD": sentinel("two")},
					"run": []any{entry(1, probe("one"), probe("two"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p")
				Eventually(probeLog, time.Minute).Should(ConsistOf("start one", "start two", "end one"))
				Eventually(stdout(session), time.Minute).Should(ContainSubstring("two: started"))
				session.Interrupt()
				Eventually(session, time.Minute).Should(gexec.Exit(130), "gexec reports death by SIGINT as 130")
				out := string(session.Out.Contents())
				Ω(out).Should(MatchRegexp(summaryRow("./probes/one", 1, "FAILED")))
				Ω(out).Should(MatchRegexp(summaryRow("./probes/two", 1, "INTERRUPTED")))
				Ω(out).Should(MatchRegexp(`(?m)^Summarizing 1 Failure and 1 Interrupted Spec in 2 suites:\n  \./probes/one · One Suite\n    \[FAIL\] \[It\] probes\n.*\n  \./probes/two · Two Suite\n    \[INTERRUPTED\] \[It\] probes\n`))
			})

			It("names a suite that the interrupt found before it ran a spec, and counts it as no failure", func() {
				writePlan(map[string]any{"max-procs": 2, "flags": []string{"--no-color", "--keep-going"}, "env": map[string]string{"PROBE_ONE_FAIL": "1", "PROBE_TWO_TREEHOLD": sentinel("two")},
					"run": []any{entry(1, probe("one"), probe("two"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p")
				Eventually(probeLog, time.Minute).Should(ConsistOf("start one", "end one"))
				Eventually(stdout(session), time.Minute).Should(ContainSubstring("two: building"))
				session.Interrupt()
				// the CLI hands the interrupt to the suite's process on a goroutine of its own, and the suite must have it before it goes on to run its specs
				time.Sleep(time.Second)
				release("two")
				Eventually(session, time.Minute).Should(gexec.Exit(130), "gexec reports death by SIGINT as 130")
				out := string(session.Out.Contents())
				Ω(out).Should(MatchRegexp(summaryRow("./probes/two", 1, "INTERRUPTED")))
				Ω(out).Should(MatchRegexp(`(?m)^Summarizing 1 Failure in 2 suites:\n  \./probes/one · One Suite\n    \[FAIL\] \[It\] probes\n.*\n  \./probes/two · Two Suite · INTERRUPTED \(outside a spec\)\n`))
			})
		})

		Describe("an interrupt while suites compile one by one", func() {
			It("kills the compile, and ends by the signal", func() {
				goBinary := fm.AbsPathTo("plan", "go.sh")
				fm.WriteFile("plan", "go.sh", "#!/bin/sh\ntouch \"$PROBE_GO_COMPILING\"\nwhile true; do sleep 0.05; done\n")
				Ω(os.Chmod(goBinary, 0o755)).Should(Succeed())
				writePlan(map[string]any{"max-procs": 1, "run": []any{entry(1, "./alpha", "./beta")}})
				session := startWith(fm.PathTo("plan"), []string{"GINKGO_GOBINARY=" + goBinary, "PROBE_GO_COMPILING=" + sentinel("compiling")}, "-plan=p")
				Eventually(sentinel("compiling"), time.Minute).Should(BeAnExistingFile())
				session.Interrupt()
				Eventually(session, 20*time.Second).Should(gexec.Exit(130), "gexec reports death by SIGINT as 130")
				out := string(session.Out.Contents())
				Ω(out).Should(MatchRegexp(summaryRow("./alpha", 1, "NOT RUN")))
				Ω(out).Should(MatchRegexp(summaryRow("./beta", 1, "NOT RUN")))
			})
		})

		Describe("the deadline", func() {
			It("fails the suites still queued once the --timeout deadline passes", func() {
				writePlan(map[string]any{"max-procs": 1, "run": []any{entry(1, probe("one")), entry(1, probe("two"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--timeout=1ns", "--keep-going")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				out := string(session.Out.Contents())
				Ω(out).Should(MatchRegexp(summaryRow("./probes/one", 1, "NOT RUN: timeout elapsed")))
				Ω(out).Should(MatchRegexp(summaryRow("./probes/two", 1, "NOT RUN: timeout elapsed")))

				session = startGinkgo(fm.PathTo("plan"), "-plan=p", "--timeout=1ns")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				out = string(session.Out.Contents())
				Ω(out).Should(MatchRegexp(summaryRow("./probes/one", 1, "NOT RUN: timeout elapsed")))
				Ω(out).Should(MatchRegexp(summaryRow("./probes/two", 1, "NOT RUN")), "the first suite to time out is a failure, which stops the rest")
				Ω(probeLog()).Should(BeEmpty())
			})

			It("gives each suite that starts the time left", func() {
				writePlan(map[string]any{"max-procs": 1, "env": map[string]string{"PROBE_ONE_TIMEOUT": "1", "PROBE_TWO_TIMEOUT": "1"},
					"run": []any{entry(1, probe("one")), entry(1, probe("two"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--timeout=1h")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				timeouts := []time.Duration{}
				for _, match := range regexp.MustCompile(`(one|two): timeout (\S+)`).FindAllStringSubmatch(string(session.Out.Contents()), -1) {
					timeout, err := time.ParseDuration(match[2])
					Ω(err).ShouldNot(HaveOccurred())
					timeouts = append(timeouts, timeout)
				}
				Ω(timeouts).Should(HaveLen(2))
				Ω(timeouts[0]).Should(BeNumerically("<", time.Hour))
				Ω(timeouts[0]).Should(BeNumerically(">", 50*time.Minute))
				Ω(timeouts[1]).Should(BeNumerically("<", timeouts[0]), "two starts after one has run, with less time left")
			})
		})

		Describe("entries", func() {
			It("runs each suite with its entry's env and flags, over the plan's", func() {
				writePlan(map[string]any{"max-procs": 2, "flags": []string{"--no-color", "-v"}, "env": map[string]string{"PLAN_FIXTURE_SHAPE": "circle"}, "run": []any{
					map[string]any{"packages": []string{"./alpha"}, "procs": 1, "flags": []string{"--focus=environment"}, "env": map[string]string{"PLAN_FIXTURE_COLOR": "red"}},
					entry(1, "./beta"),
				}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				out := string(session.Out.Contents())
				Ω(out).Should(ContainSubstring(`environment: color="red" shape="circle"`))
				Ω(out).Should(MatchRegexp(`(?s)Alpha Suite.*Ran 1 of 3 Specs`))
				Ω(out).Should(MatchRegexp(`(?s)Beta Suite.*Ran 3 of 3 Specs`))
			})

			It("lists every entry's packages and procs on the start line, naming the alone ones", func() {
				writePlan(map[string]any{"max-procs": 3, "run": []any{entry(3, "./alpha", "./beta"), entry(1, probe("two")), alone(2, probe("one"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--dry-run")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				Ω(string(session.Out.Contents())).Should(ContainSubstring(": max-procs 3\n  ./alpha, ./beta 3 · ./probes/two 1 · ./probes/one 2 (alone)\n"))
			})

			It("runs a package once, at the first entry that selects it", func() {
				writePlan(map[string]any{"max-procs": 1, "flags": []string{"--no-color", "--skip-package=everyproc,tagged,probes"}, "run": []any{entry(1, "./beta"), entry(1, "./...")}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				out := string(session.Out.Contents())
				Ω(out).Should(ContainSubstring("Ginkgo ran 2 suites"))
				Ω(out).Should(MatchRegexp(`\n  \./beta .*\n  \./alpha `))
			})

			It("refuses a package that a later entry names again", func() {
				writePlan(map[string]any{"max-procs": 1, "run": []any{entry(1, "./alpha"), entry(1, "./alpha")}})
				output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=p"))
				Ω(output).Should(ContainSubstring(`entry 2 selects "./alpha", but entry 1 through "./alpha" already selected it: a package runs once per plan`))
			})

			It("scales every entry to fit the machine, keeping suites side by side", func() {
				writePlan(map[string]any{"max-procs": 4, "env": map[string]string{"PROBE_ONE_AWAIT": "start two", "PROBE_TWO_AWAIT": "start one"},
					"run": []any{entry(2, probe("one"), probe("two"))}})
				session := startWith(fm.PathTo("plan"), []string{"GOMAXPROCS=2"}, "-plan=p", "-plan-proc-scale=fit")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
				out := string(session.Out.Contents())
				Ω(out).Should(ContainSubstring("max-procs 2, scaled by 0.5 to fit this machine"))
				Ω(out).Should(MatchRegexp(summaryRow("./probes/one", 1, "passed")))
				Ω(out).Should(MatchRegexp(summaryRow("./probes/two", 1, "passed")))
			})
		})

		Describe("the exit code", func() {
			It("is 197 when a suite is programmatically focused, unless GINKGO_EDITOR_INTEGRATION is set", func() {
				writePlan(map[string]any{"max-procs": 2, "run": []any{entry(1, "./alpha", probe("focused"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p")
				Eventually(session, time.Minute).Should(gexec.Exit(197))
				Ω(string(session.Out.Contents())).Should(MatchRegexp(summaryRow("./probes/focused", 1, "passed, programmatically focused")))

				session = startWith(fm.PathTo("plan"), []string{"GINKGO_EDITOR_INTEGRATION=true"}, "-plan=p")
				Eventually(session, time.Minute).Should(gexec.Exit(0))
			})

			It("is 1 when any suite fails, whatever else is focused", func() {
				writePlan(map[string]any{"max-procs": 2, "env": map[string]string{"PROBE_ONE_FAIL": "1"}, "run": []any{entry(1, probe("focused")), entry(1, probe("one"))}})
				session := startGinkgo(fm.PathTo("plan"), "-plan=p", "--keep-going")
				Eventually(session, time.Minute).Should(gexec.Exit(1))
				out := string(session.Out.Contents())
				Ω(out).Should(MatchRegexp(summaryRow("./probes/focused", 1, "passed, programmatically focused")))
				Ω(out).Should(MatchRegexp(summaryRow("./probes/one", 1, "FAILED")))
				Ω(out).ShouldNot(ContainSubstring("Detected Programmatic Focus"))
			})
		})
	})

	Describe("a package runs once per plan", func() {
		It("refuses a package named after a /... selector that reaches it", func() {
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=overlap"))
			Ω(output).Should(ContainSubstring(`entry 1 selects "./alpha", but entry 1 through "./..." already selected it: a package runs once per plan`))
		})

		It("names the line and column of the package, and refuses before the run starts", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", "{\n  \"plans\": {\"a\": {\"max-procs\": 1, \"run\": [\n    {\"packages\": [\"./...\"], \"procs\": 1},\n    {\"packages\": [\"./alpha\"], \"procs\": 1}\n  ]}}\n}")
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring(filepath.Join(".ginkgo", "plans.jsonc") + `:4:19: entry 2 selects "./alpha", but entry 1 through "./..." already selected it`))
			Ω(output).ShouldNot(ContainSubstring("Running plan"))
		})

		It("skips the root of a later /... selector that an earlier entry selected", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 1, "flags": ["--no-color"], "run": [
				{"packages": ["./alpha"], "procs": 1},
				{"packages": ["./alpha/...", "./beta"], "procs": 1}
			]}}}`)
			session := startGinkgo(fm.PathTo("plan"), "-plan=a")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).Should(ContainSubstring("Ginkgo ran 2 suites"))
			Ω(out).Should(MatchRegexp(`\n  \./alpha .*\n  \./beta `))
		})

		It("runs a package named first once, skipping it where a later /... selector reaches it", func() {
			session := startGinkgo(fm.PathTo("plan"), "-plan=explicit-first", "-v")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).Should(ContainSubstring("Ginkgo ran 2 suites"))
			Ω(strings.Count(out, "Running Suite: Alpha Suite")).Should(Equal(1))
			Ω(strings.Count(out, "Running Suite: Beta Suite")).Should(Equal(1))
		})
	})

	Describe("an entry's skip", func() {
		writePlan := func(entries string) {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", "{\"plans\": {\"a\": {\"max-procs\": 1, \"flags\": [\"--no-color\"], \"run\": [\n"+entries+"\n]}}}")
		}
		dryRun := func(args ...string) string {
			GinkgoHelper()
			session := startGinkgo(fm.PathTo("plan"), append([]string{"-plan=a", "--dry-run"}, args...)...)
			Eventually(session, time.Minute).Should(gexec.Exit(0))
			return string(session.Out.Contents())
		}
		plansFile := func() string { return regexp.QuoteMeta(filepath.Join(".ginkgo", "plans.jsonc")) }

		It("leaves packages out of the entry, listing them under Will skip:", func() {
			writePlan(`{"packages": ["./alpha", "./beta", "./probes/..."], "skip": ["./beta", "./probes/..."], "procs": 1}`)
			out := dryRun()
			Ω(out).Should(MatchRegexp(`\nWill skip:\n  \./beta\n(  \./probes/\w+\n)+`))
			Ω(out).Should(ContainSubstring("Alpha Suite"))
			Ω(out).ShouldNot(ContainSubstring("Beta Suite"))
			Ω(out).Should(ContainSubstring("Ginkgo ran 1 suite in"))
			Ω(out).ShouldNot(ContainSubstring("warning"))
		})

		It("applies beside --skip-package, which does not undo it", func() {
			writePlan(`{"packages": ["./alpha", "./beta", "./probes/one"], "skip": ["./beta"], "procs": 1}`)
			out := dryRun("--skip-package=alpha")
			Ω(out).Should(ContainSubstring("\nWill skip:\n  ./alpha\n  ./beta\n"))
			Ω(out).Should(ContainSubstring("Ginkgo ran 1 suite in"))
		})

		It("warns of an entry that runs nothing", func() {
			writePlan(`{"packages": ["./alpha"], "skip": ["./alpha"], "procs": 1},
{"packages": ["./beta", "./probes/one"], "skip": ["./beta"], "procs": 1}`)
			out := dryRun("--skip-package=probes")
			Ω(out).Should(MatchRegexp(`\n  warning: [^\n]*` + plansFile() + `:2:1: entry 1 runs nothing, as skip or --skip-package leaves out every package it would run\n`))
			Ω(out).Should(MatchRegexp(`\n  warning: [^\n]*` + plansFile() + `:3:1: entry 2 runs nothing, as skip or --skip-package leaves out every package it would run\n`))
		})

		It("accepts a package whose tests the build constraints leave out", func() {
			fm.MkEmpty("plan/elsewhere")
			fm.WriteFile("plan", "elsewhere/elsewhere_test.go", "//go:build nosuchtag\n\npackage elsewhere_test\n")
			writePlan(`{"packages": ["./elsewhere/...", "./alpha"], "skip": ["./elsewhere"], "procs": 1}`)
			out := dryRun()
			Ω(out).Should(ContainSubstring("Ginkgo ran 1 suite in"))
			Ω(out).ShouldNot(ContainSubstring("Will skip:"))
		})

		DescribeTable("reports a mistake where it is written, before it announces the plan",
			func(skip string, message string) {
				writePlan("{\"packages\": [\"./alpha\"], \"procs\": 1},\n{\"packages\": [\"./beta\"], \"procs\": 1,\n \"skip\": [" + skip + "]}")
				session := startGinkgo(fm.PathTo("plan"), "-plan=a")
				output := failureOutput(session)
				Ω(output).Should(MatchRegexp(plansFile() + `:4:11: ` + regexp.QuoteMeta(message)))
				Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("Running plan"))
			},
			Entry("a package that does not exist", `"./nowhere"`, `entry 2 skips "./nowhere", which doesn't exist`),
			Entry("a package the entry does not reach", `"./alpha"`, `entry 2 skips "./alpha", but its packages reach no tests there`),
			Entry("a path that is not a package path", `""`, `skip must be an array of package paths`),
		)
	})

	Describe("a package that an entry skips", func() {
		BeforeEach(func() {
			for _, pkg := range []string{"dsl", "other"} {
				dir := "plan/internal/" + pkg
				fm.MkEmpty(dir)
				fm.WriteFile("plan", "internal/"+pkg+"/"+pkg+"_suite_test.go", "package "+pkg+"_test\n\nimport (\n\t\"testing\"\n\n\t. \"github.com/onsi/ginkgo/v2\"\n\t. \"github.com/onsi/gomega\"\n)\n\nfunc TestSuite(t *testing.T) {\n\tRegisterFailHandler(Fail)\n\tRunSpecs(t, \""+pkg+" suite\")\n}\n\nvar _ = It(\"is concurrent\", Label(\"concurrent\"), func() {})\n\nvar _ = It(\"is not\", func() {})\n")
			}
		})

		run := func(entries string, args ...string) string {
			GinkgoHelper()
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 4, "flags": ["--no-color", "-v"], "run": [`+entries+`]}}}`)
			session := startGinkgo(fm.PathTo("plan"), append([]string{"-plan=a"}, args...)...)
			Eventually(session, time.Minute).Should(gexec.Exit(0))
			return string(session.Out.Contents())
		}

		It("runs once, in the later entry that selects it, with that entry's flags", func() {
			out := run(`{"packages": ["./internal/..."], "skip": ["./internal/dsl"], "procs": 4},
				{"packages": ["./internal/dsl"], "flags": ["--label-filter=concurrent"], "procs": 1}`)
			Ω(out).ShouldNot(ContainSubstring("Will skip:"))
			Ω(out).Should(ContainSubstring("Ginkgo ran 2 suites"))
			Ω(strings.Count(out, "Running Suite: dsl suite")).Should(Equal(1))
			Ω(out).Should(MatchRegexp(`(?s)Running Suite: dsl suite.*Ran 1 of 2 Specs`))
		})

		It("runs in a later /... when an entry's own --skip-package left it out", func() {
			out := run(`{"packages": ["./internal/..."], "flags": ["--skip-package=dsl"], "procs": 1},
				{"packages": ["./internal/...", "./alpha"], "procs": 1}`, "--dry-run")
			Ω(out).ShouldNot(ContainSubstring("Will skip:"))
			Ω(out).Should(ContainSubstring("Ginkgo ran 3 suites"))
			Ω(out).ShouldNot(ContainSubstring("warning"))
		})

		It("is listed once under Will skip: when the plan's --skip-package makes every entry skip it", func() {
			out := run(`{"packages": ["./internal/..."], "procs": 1},
				{"packages": ["./internal/...", "./alpha"], "procs": 1},
				{"packages": ["./internal/dsl"], "procs": 1}`, "--dry-run", "--skip-package=dsl")
			Ω(out).Should(ContainSubstring("\nWill skip:\n  ./internal/dsl\n"))
			Ω(strings.Count(out, "  ./internal/dsl\n")).Should(Equal(1))
			Ω(out).Should(ContainSubstring("Ginkgo ran 2 suites"))
			Ω(out).Should(MatchRegexp(`\n  warning: [^\n]*: entry 3 runs nothing, as skip or --skip-package leaves out every package it would run\n`))
		})
	})

	Describe("a --skip-package name that matches no package", func() {
		const hint = " (it is matched as plain text, not as a regular expression)"
		writePlan := func(planFlags string, first string, second string) {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 1, "flags": ["--no-color"`+planFlags+`], "run": [
				{"packages": ["./alpha"], "procs": 1, "flags": [`+first+`]},
				{"packages": ["./beta"], "procs": 1, "flags": [`+second+`]}
			]}}}`)
		}
		warnings := func(args ...string) []string {
			GinkgoHelper()
			session := startGinkgo(fm.PathTo("plan"), append([]string{"-plan=a", "--dry-run"}, args...)...)
			Eventually(session, time.Minute).Should(gexec.Exit(0))
			return regexp.MustCompile(`(?m)^.*matches no package.*$`).FindAllString(string(session.Out.Contents()), -1)
		}

		It("draws one warning under the banner", func() {
			writePlan(`, "--skip-package=nosuch,(beta|gamma)"`, "", "")
			Ω(warnings()).Should(Equal([]string{
				`  warning: --skip-package: "nosuch" matches no package`,
				`  warning: --skip-package: "(beta|gamma)" matches no package` + hint,
			}))
		})

		It("draws no warning when it matches in one entry only, typed or in the plan's flags", func() {
			writePlan(`, "--skip-package=beta"`, "", "")
			Ω(warnings()).Should(BeEmpty())
			writePlan("", "", "")
			Ω(warnings("--skip-package=alpha")).Should(BeEmpty())
		})

		It("is judged on the entry whose flags hold it", func() {
			writePlan("", `"--skip-package=beta"`, "")
			Ω(warnings()).Should(Equal([]string{`  warning: --skip-package: "beta" matches no package`}))
		})
	})

	Describe("env", func() {
		It("never reaches compilation", func() {
			session := startGinkgo(fm.PathTo("plan"), "-plan=tagged")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).Should(ContainSubstring(`GOFLAGS="-tags=envtag"`), "the spec process has the plan's env")
			Ω(out).Should(ContainSubstring("Ran 2 of 2 Specs"), "but the tagged file was not compiled")
			Ω(out).ShouldNot(ContainSubstring("only exists when compiled"))
		})

		It("leaves PWD matching the suite's working directory", func() {
			session := startGinkgo(fm.PathTo("plan", "alpha"), "-plan=tagged")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("pwd-is-working-directory=true"))
		})

		It("reaches every process of a parallel suite", func() {
			session := startGinkgo(fm.PathTo("plan"), "-plan=everyproc")
			Eventually(session).Should(gexec.Exit(0))
			for proc := 1; proc <= 3; proc++ {
				Ω(fm.ContentOf("plan", filepath.Join("everyproc", fmt.Sprintf("proc-%d.txt", proc)))).Should(Equal("blue"), "process %d", proc)
			}
		})

		It("reaches the --exec wrapper of every process", func() {
			wrapperLog := fm.AbsPathTo("plan", "wrapper.log")
			wrapper := "sh -c 'echo wrapper=$PLAN_FIXTURE_COLOR >> " + wrapperLog + `; exec "$@"' sh`
			plans, err := json.Marshal(map[string]any{"plans": map[string]any{"a": map[string]any{
				"max-procs": 2,
				"env":       map[string]string{"PLAN_FIXTURE_COLOR": "teal"},
				"run":       []any{map[string]any{"packages": []string{"./alpha"}, "procs": 2, "flags": []string{"--exec=" + wrapper}}},
			}}})
			Ω(err).ShouldNot(HaveOccurred())
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", string(plans))

			session := startGinkgo(fm.PathTo("plan"), "-plan=a", "-v", "--no-color")
			Eventually(session).Should(gexec.Exit(0))
			Ω(strings.Split(strings.TrimSpace(fm.ContentOf("plan", "wrapper.log")), "\n")).Should(Equal([]string{"wrapper=teal", "wrapper=teal"}))
			Ω(string(session.Out.Contents())).Should(ContainSubstring(`color="teal"`))
		})
	})

	Describe("build-env", Label("build"), func() {
		writePlan := func(pkg string, plan map[string]any) {
			GinkgoHelper()
			plans, err := json.Marshal(map[string]any{"plans": map[string]any{"a": plan}})
			Ω(err).ShouldNot(HaveOccurred())
			Ω(os.MkdirAll(fm.PathTo(pkg, ".ginkgo"), 0777)).Should(Succeed())
			fm.WriteFile(pkg, ".ginkgo/plans.jsonc", string(plans))
		}

		DescribeTable("reaches every go command that finds, describes and compiles the suites, and nothing that runs them", func(batch string) {
			Ω(os.MkdirAll(fm.PathTo("plan", "guarded"), 0777)).Should(Succeed())
			fm.WriteFile("plan", "guarded/guarded_suite_test.go", "//go:build buildenvtag\n\npackage guarded_test\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"testing\"\n\n\t. \"github.com/onsi/ginkgo/v2\"\n\t. \"github.com/onsi/gomega\"\n)\n\nfunc TestGuarded(t *testing.T) {\n\tRegisterFailHandler(Fail)\n\tRunSpecs(t, \"Guarded Suite\")\n}\n\nvar _ = It(\"reports its environment\", func() {\n\tfmt.Fprintf(GinkgoWriter, \"spec: GOFLAGS=%q probe=%q\\n\", os.Getenv(\"GOFLAGS\"), os.Getenv(\"BUILD_ENV_PROBE\"))\n})\n")
			writePlan("plan", map[string]any{
				"max-procs": 1,
				"flags":     []string{"--no-color", "-v", "--skip-package=everyproc,probes,tagged", "--cpuprofile=cpu.out", "--after-run-hook=sh hook.sh"},
				"build-env": map[string]string{"GOFLAGS": "-tags=buildenvtag -p=1", "BUILD_ENV_PROBE": "yes"},
				"run":       []any{map[string]any{"packages": []string{"./..."}, "procs": 1, "flags": []string{`--exec=sh -c 'echo "exec: probe=[$BUILD_ENV_PROBE] flags=[$GOFLAGS]"; exec "$@"' sh`}}},
			})
			fm.WriteFile("plan", "hook.sh", `echo "hook: probe=[$BUILD_ENV_PROBE] flags=[$GOFLAGS]"`)
			invocations := useGoOnPath("plan")

			session := startWith(fm.PathTo("plan"), []string{"GINKGO_COMPILE_BATCH=" + batch, "GOFLAGS=-p=1", "CUSTOM_GO_TRACE_ENV=BUILD_ENV_PROBE"}, "-plan=a")
			Eventually(session).WithTimeout(2 * time.Minute).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).Should(ContainSubstring("Ginkgo ran 3 suites"))
			Ω(out).Should(ContainSubstring(`spec: GOFLAGS="-p=1" probe=""`))
			Ω(strings.Count(out, "exec: probe=[] flags=[-p=1]")).Should(Equal(3))
			Ω(strings.Count(out, "hook: probe=[] flags=[-p=1]")).Should(Equal(3))

			trace, err := os.ReadFile(invocations)
			Ω(err).ShouldNot(HaveOccurred())
			// the harness runs go itself, without the variable that is traced
			commands := regexp.MustCompile(`(?m)^.* BUILD_ENV_PROBE=.*$`).FindAllString(string(trace), -1)
			Ω(commands[0]).Should(Equal("env GOMOD GOWORK BUILD_ENV_PROBE="), "the plan is not read yet")
			Ω(commands[1:]).Should(HaveEach(HaveSuffix(" BUILD_ENV_PROBE=yes")))
			Ω(commands[1:]).Should(ContainElements(HavePrefix("list -find -f {{with context}}"), HavePrefix("list -m "), HavePrefix("list -find -f {{range"), HavePrefix("env GOFLAGS "), HavePrefix("test -c ")))
			if batch == "0" {
				Ω(compilations(invocations)).Should(HaveLen(3))
			} else {
				Ω(commands).Should(ContainElements(HavePrefix("env -json GOFLAGS"), HavePrefix("list -find -e ")))
				Ω(compilations(invocations)).Should(HaveLen(2))
				Ω(compilations(invocations)[1]).Should(ContainSubstring("/guarded"))
			}
		},
			Entry("compiling in batches", ""),
			Entry("compiling each suite alone, with GINKGO_COMPILE_BATCH=0", "0"),
		)

		It("finds a package that only its GOEXPERIMENT lets go build", Label("slow"), func() {
			Ω(os.MkdirAll(fm.PathTo("plan", "experiment", "guarded"), 0777)).Should(Succeed())
			fm.WriteFile("plan", "experiment/guarded/guarded_test.go", "//go:build goexperiment.arenas\n\npackage guarded\n\nimport \"testing\"\n\nfunc TestExperiment(t *testing.T) {}\n")
			run := []any{map[string]any{"packages": []string{"./experiment/..."}, "procs": 1}}
			writePlan("plan", map[string]any{"max-procs": 1, "build-env": map[string]string{"GOEXPERIMENT": "arenas"}, "run": run})
			// go builds the packages of its standard library that the test needs again for a new GOEXPERIMENT
			session := startGinkgo(fm.PathTo("plan"), "-plan=a", "--no-color")
			Eventually(session).WithTimeout(4 * time.Minute).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(And(ContainSubstring("--- PASS: TestExperiment"), ContainSubstring("Ginkgo ran 1 suite ")))

			writePlan("plan", map[string]any{"max-procs": 1, "run": run})
			Ω(failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))).Should(ContainSubstring("Found no test suites"))
		})

		It("ends in a compile error that says what go refuses, for a package named outright and for one found through /...", func() {
			writePlan("plan", map[string]any{
				"max-procs": 1,
				"flags":     []string{"--no-color", "--keep-going"},
				"build-env": map[string]string{"GOEXPERIMENT": "bogus"},
				"run":       []any{map[string]any{"packages": []string{"./alpha", "./beta/..."}, "procs": 1}},
			})
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring("Running plan"))
			for _, pkg := range []string{"alpha", "beta"} {
				Ω(output).Should(ContainSubstring("Failed to compile " + pkg + ":\n\ngo: unknown GOEXPERIMENT bogus\n"))
			}
		})

		It("asks go for its build context only to filter what /... finds", func() {
			invocations := useGoOnPath("plan")
			contexts := func(packages ...string) int {
				GinkgoHelper()
				writePlan("plan", map[string]any{"max-procs": 1, "build-env": map[string]string{"X": "1"}, "run": []any{map[string]any{"packages": packages, "procs": 1}}})
				Eventually(startGinkgo(fm.PathTo("plan"), "-plan=a")).WithTimeout(2 * time.Minute).Should(gexec.Exit(0))
				trace, err := os.ReadFile(invocations)
				Ω(err).ShouldNot(HaveOccurred())
				Ω(os.Remove(invocations)).Should(Succeed())
				return strings.Count(string(trace), "{{with context}}")
			}
			Ω(contexts("./alpha", "./beta")).Should(Equal(0))
			Ω(contexts("./alpha/...", "./beta/...")).Should(Equal(1))
		})

		Describe("where the plan's directory needs the same help as its suites to be a module", func() {
			var root string
			write := func(name string, content string) {
				GinkgoHelper()
				path := filepath.Join(root, name)
				Ω(os.MkdirAll(filepath.Dir(path), 0777)).Should(Succeed())
				Ω(os.WriteFile(path, []byte(content), 0666)).Should(Succeed())
			}
			runs := func(packages string, buildEnv map[string]string, flags ...string) {
				GinkgoHelper()
				plans, err := json.Marshal(map[string]any{"plans": map[string]any{"a": map[string]any{
					"max-procs": 1, "flags": append([]string{"--no-color"}, flags...), "build-env": buildEnv, "run": []any{map[string]any{"packages": []string{packages}, "procs": 1}},
				}}})
				Ω(err).ShouldNot(HaveOccurred())
				write(".ginkgo/plans.jsonc", string(plans))
				session := startGinkgo(root, "-plan=a")
				Eventually(session).WithTimeout(2 * time.Minute).Should(gexec.Exit(0))
				Ω(string(session.Out.Contents())).Should(And(ContainSubstring("--- PASS: TestA"), ContainSubstring("Ginkgo ran 1 suite ")))
			}
			BeforeEach(func() {
				root = GinkgoT().TempDir()
			})

			It("runs a vendored module whose --modfile matches the vendor directory", func() {
				write("go.mod", "module example.com/m\n\ngo 1.26\n")
				write("vend.mod", "module example.com/m\n\ngo 1.26\n\nrequire example.com/dep v1.0.0\n")
				write("vendor/modules.txt", "# example.com/dep v1.0.0\n## explicit; go 1.26\nexample.com/dep\n")
				write("vendor/example.com/dep/dep.go", "package dep\n\nconst Answer = 42\n")
				write("a/a_test.go", "package a\n\nimport (\n\t\"testing\"\n\n\t\"example.com/dep\"\n)\n\nfunc TestA(t *testing.T) { _ = dep.Answer }\n")
				write("guarded/guarded_test.go", "//go:build never\n\npackage guarded\n")
				for _, packages := range []string{"./a", "./..."} {
					runs(packages, map[string]string{"X": "1"}, "--modfile="+filepath.Join(root, "vend.mod"))
				}
			})

			It("runs a module below a directory that is in none, with a -modfile in GOFLAGS", func() {
				write("alt.mod", "module example.com/m\n\ngo 1.26\n")
				write("m/go.mod", "module example.com/m\n\ngo 1.26\n")
				write("m/a/a_test.go", "package a\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {}\n")
				write("m/guarded/guarded_test.go", "//go:build never\n\npackage guarded\n")
				for _, packages := range []string{"./m/a", "./m/..."} {
					runs(packages, map[string]string{"GOWORK": "off", "GOFLAGS": "-modfile=" + filepath.Join(root, "alt.mod")})
				}
			})
		})

		It("decides which suites to batch by its GOWORK, over the one the CLI inherited", func() {
			fm.MountFixture("batch_nested_work")
			writePlan("batch_nested_work", map[string]any{"max-procs": 1, "build-env": map[string]string{"GOWORK": "auto"}, "run": []any{map[string]any{"packages": []string{"./..."}, "procs": 1}}})
			invocations := useGoOnPath("batch_nested_work")
			session := startWith(fm.PathTo("batch_nested_work"), []string{"GOWORK=off"}, "-plan=a")
			Eventually(session).WithTimeout(2 * time.Minute).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("Ginkgo ran 5 suites"))
			Ω(compilations(invocations)).Should(And(HaveLen(4), ContainElement(HaveSuffix(" ./b ./c"))))
		})

		It("is refused on a run entry, at its line and column", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", "{\"plans\": {\"a\": {\"max-procs\": 1, \"run\": [\n  {\"packages\": [\"./alpha\"], \"procs\": 1, \"build-env\": {\"X\": \"1\"}}\n]}}}")
			Ω(failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))).Should(MatchRegexp(`plans\.jsonc:2:41: build-env belongs on the plan, not on a run entry: a plan's suites are compiled together`))
		})
	})

	Describe("typed relative paths", func() {
		It("resolve relative to the directory that holds .ginkgo, whichever directory ginkgo ran in", func() {
			session := startGinkgo(fm.PathTo("plan", "alpha"), "-plan=one", "--json-report=out.json", "--output-dir=reports")
			Eventually(session).Should(gexec.Exit(0))
			Ω(fm.PathTo("plan", "reports", "out.json")).Should(BeAnExistingFile())
			Ω(fm.PathTo("plan", "alpha", "reports")).ShouldNot(BeADirectory())
			Ω(fm.PathTo("plan", "alpha", "out.json")).ShouldNot(BeAnExistingFile())
		})

		It("puts a typed relative report there when there is no --output-dir", func() {
			session := startGinkgo(fm.PathTo("plan", "alpha"), "-plan=one", "--json-report=out.json")
			Eventually(session).Should(gexec.Exit(0))
			Ω(fm.PathTo("plan", "out.json")).Should(BeAnExistingFile())
			Ω(fm.PathTo("plan", "alpha", "out.json")).ShouldNot(BeAnExistingFile())
		})
	})

	Describe("colour", func() {
		It("honours a typed --no-color in the errors it prints before it reads the file", func() {
			colored := startGinkgoWithColor(fm.PathTo("plan"), "-plan=nope")
			Eventually(colored).Should(gexec.Exit(1))
			Ω(string(colored.Err.Contents())).Should(ContainSubstring("\x1b["))

			plain := startGinkgoWithColor(fm.PathTo("plan"), "--no-color", "-plan=nope")
			Eventually(plain).Should(gexec.Exit(1))
			Ω(string(plain.Err.Contents()) + string(plain.Out.Contents())).ShouldNot(ContainSubstring("\x1b["))
		})

		It("honours a --no-color that the plan sets", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 1, "flags": ["--no-color"], "run": [{"packages": ["./alpha"], "procs": 1, "flags": ["--focus=pass"]}]}}}`)
			session := startGinkgoWithColor(fm.PathTo("plan"), "-plan=a")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("\x1b["))
		})
	})

	Describe("extends", func() {
		It("inherits the parent's run, layers flags and merges env with the child winning", func() {
			session := startGinkgo(fm.PathTo("plan"), "-plan=derived")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).Should(ContainSubstring(`Running plan "derived"`))
			Ω(out).Should(ContainSubstring("max-procs 6"))
			Ω(out).Should(ContainSubstring("Running in parallel across 4 processes"), "the parent's entry")
			Ω(out).Should(ContainSubstring("Ran 1 of 3 Specs"), "the child's --focus replaces the parent's")
			Ω(out).Should(ContainSubstring(`environment: color="blue" shape="square"`))
		})

		It("reports a cycle with the line and column of the extends that closes it", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", "{\"plans\": {\n  \"a\": {\"extends\": \"b\"},\n  \"b\": {\"extends\": \"a\"}\n}}")
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring("plans.jsonc:3:"))
			Ω(output).Should(ContainSubstring("a -> b -> a"))
		})
	})

	Describe("scaling", func() {
		It("scales procs and max-procs with -plan-proc-scale", func() {
			session := startGinkgo(fm.PathTo("plan"), "-plan=wide", "-plan-proc-scale=0.5")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).Should(ContainSubstring("Running in parallel across 2 processes"))
			Ω(out).Should(ContainSubstring("max-procs 2, scaled by 0.5\n"))
		})

		It("lists each entry's procs after scaling on the start line", func() {
			session := startGinkgo(fm.PathTo("plan"), "-plan=wide", "-plan-proc-scale=0.5")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("max-procs 2, scaled by 0.5\n  ./alpha 2\n"))
		})

		It("does not say it scaled by 1, however it got there", func() {
			for _, args := range [][]string{{"-plan-proc-scale=1"}, {"-plan-proc-scale=fit"}} {
				session := startWith(fm.PathTo("plan"), []string{"GOMAXPROCS=64"}, append([]string{"-plan=wide"}, args...)...)
				Eventually(session).Should(gexec.Exit(0))
				out := string(session.Out.Contents())
				Ω(out).Should(ContainSubstring(": max-procs 4\n  ./alpha 4\n"))
				Ω(out).ShouldNot(ContainSubstring("scaled by"))
			}
		})

		It("sets max-procs to N with max-procs:N, scaling every entry by N over the plan's max-procs", func() {
			session := startGinkgo(fm.PathTo("plan"), "-plan=wide", "-plan-proc-scale=max-procs:2")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).Should(ContainSubstring("Running in parallel across 2 processes"))
			Ω(out).Should(ContainSubstring("max-procs 2 (max-procs:2 scaled the plan's 4 by 0.5)\n  ./alpha 2\n"))
		})

		It("scales up when max-procs:N asks for more than the plan has", func() {
			session := startGinkgo(fm.PathTo("plan"), "-plan=wide", "-plan-proc-scale=max-procs:8")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).Should(ContainSubstring("Running in parallel across 8 processes"))
			Ω(out).Should(ContainSubstring("max-procs 8 (max-procs:8 scaled the plan's 4 by 2)\n  ./alpha 8\n"))
		})

		It("refuses a max-procs:N whose N is not a positive whole number", func() {
			for _, text := range []string{"max-procs:0", "max-procs:2.5", "max-procs:"} {
				output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=wide", "-plan-proc-scale="+text))
				Ω(output).Should(ContainSubstring("-plan-proc-scale=max-procs:N needs N to be a whole number from 1 to 1048576"))
			}
		})

		It("keeps at least one proc", func() {
			session := startGinkgo(fm.PathTo("plan"), "-plan=wide", "-plan-proc-scale=0.01")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("Running in parallel"))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("max-procs 1, scaled by 0.01"))
		})

		It("fits the machine, reading the CLI's GOMAXPROCS", func() {
			session := startWith(fm.PathTo("plan"), []string{"GOMAXPROCS=2"}, "-plan=wide", "-plan-proc-scale=fit")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).Should(ContainSubstring("Running in parallel across 2 processes"))
			Ω(out).Should(ContainSubstring("max-procs 2, scaled by 0.5 to fit this machine"))
		})

		It("never scales up to fit", func() {
			session := startWith(fm.PathTo("plan"), []string{"GOMAXPROCS=64"}, "-plan=wide", "-plan-proc-scale=fit")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("Running in parallel across 4 processes"))
		})

		It("refuses a scale that is not a positive number or fit", func() {
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=wide", "-plan-proc-scale=0"))
			Ω(output).Should(ContainSubstring(`-plan-proc-scale must be a number greater than 0, "fit", or max-procs:N for a whole number N, but was "0"`))
		})

		It("refuses an empty scale, with or without -plan", func() {
			for _, args := range [][]string{{"-plan=one", "-plan-proc-scale="}, {"-plan-proc-scale="}} {
				output := failureOutput(startGinkgo(fm.PathTo("plan"), args...))
				Ω(output).Should(ContainSubstring(`-plan-proc-scale needs a number greater than 0, "fit", or max-procs:N`))
			}
		})

		It("refuses a scale without a plan", func() {
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan-proc-scale=2", "./alpha"))
			Ω(output).Should(ContainSubstring("-plan-proc-scale needs -plan"))
		})
	})

	Describe("refusals", func() {
		DescribeTable("name the plan and the flag that cannot be used with it",
			func(typed string, named string) {
				output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=one", typed))
				Ω(output).Should(ContainSubstring(`-plan=one: ` + named + ` cannot be used with -plan`))
			},
			Entry("-r", "-r", "-r"),
			Entry("-p", "-p", "-p"),
			Entry("--procs", "--procs=3", "--procs"),
			Entry("--nodes", "--nodes=3", "--nodes"),
			Entry("--fd", "--fd", "--fd"),
			Entry("--execution-trace", "--execution-trace=trace.out", "--execution-trace"),
		)

		It("points -p at -plan-proc-scale", func() {
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=one", "-p"))
			Ω(output).Should(ContainSubstring("-p cannot be used with -plan; the plan sets each suite's procs: scale them with -plan-proc-scale"))
		})

		It("refuses package arguments", func() {
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=one", "./alpha"))
			Ω(output).Should(ContainSubstring("-plan=one chooses the packages itself, so it does not take package arguments (found ./alpha)"))
		})

		It("refuses refused flags in a plan's flags, at the line and column", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", "{\"plans\": {\n  \"a\": {\"max-procs\": 2, \"flags\": [\"--race\", \"--procs=2\"], \"run\": [{\"packages\": [\"./alpha\"], \"procs\": 1}]}\n}}")
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring("plans.jsonc:2:"))
			Ω(output).Should(ContainSubstring("--procs cannot be used with -plan"))
		})

		It("refuses run-wide flags in an entry's flags, naming the flag", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", "{\"plans\": {\n  \"a\": {\"max-procs\": 2, \"run\": [{\"packages\": [\"./alpha\"], \"procs\": 1, \"flags\": [\"--keep-going\"]}]}\n}}")
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring("--keep-going applies to the whole run"))
			Ω(output).Should(ContainSubstring(`plan "a" run entry 1`))
		})

		It("refuses --plan-output-interval in an entry's flags, at 0 or less, and without -plan", func() {
			Ω(failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=one", "--plan-output-interval=0"))).Should(ContainSubstring("--plan-output-interval must be greater than 0, but is 0s"))
			Ω(failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=one", "--plan-output-interval=-1s"))).Should(ContainSubstring("--plan-output-interval must be greater than 0, but is -1s"))

			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 2, "run": [{"packages": ["./alpha"], "procs": 1, "flags": ["--plan-output-interval=1s"]}]}}}`)
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring("--plan-output-interval applies to the whole run"))
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 2, "flags": ["--plan-output-interval=0s"], "run": [{"packages": ["./alpha"], "procs": 1}]}}}`)
			Ω(failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))).Should(ContainSubstring("--plan-output-interval must be greater than 0"))
			Ω(failureOutput(startGinkgo(fm.PathTo("plan", "alpha"), "--plan-output-interval=1s"))).Should(ContainSubstring("--plan-output-interval needs -plan"))
		})

		It("refuses deprecated spellings in a plan's flags, naming the replacement", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 1, "flags": ["--failFast"], "run": [{"packages": ["./alpha"], "procs": 1}]}}}`)
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring("--failFast is a deprecated spelling; use --fail-fast in plans"))
			Ω(output).Should(ContainSubstring("plans.jsonc:1:"))
		})

		It("refuses removed flags in a plan's flags", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 1, "run": [{"packages": ["./alpha"], "procs": 1, "flags": ["--progress"]}]}}}`)
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring("--progress is a deprecated or removed flag"))
		})

		It("refuses a string of flags, at its line and column, and shows the list it would have meant", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", "{\"plans\": {\n  \"a\": {\"max-procs\": 1, \"flags\": \"--race --trace\", \"run\": [{\"packages\": [\"./alpha\"], \"procs\": 1}]}\n}}")
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring(filepath.Join(".ginkgo", "plans.jsonc") + `:2:34: plan "a": flags must be a list of strings, one argument each, but found a string; write "flags": ["--race", "--trace"]`))
			Ω(output).ShouldNot(ContainSubstring("one element"))

			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 1, "run": [{"packages": ["./alpha"], "procs": 1, "flags": "--exec 'sudo -E'"}]}}}`)
			output = failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring(`write "flags": ["--exec", "sudo -E"] (a value with spaces is one element: "--exec=sudo -E")`))
		})

		It("reports every string of flags in the file at once, saying that the file's other plans are fine", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", "{\"plans\": {\n"+
				"  \"ci\": {\"max-procs\": 1, \"flags\": \"--race --trace\", \"run\": [{\"packages\": [\"./alpha\"], \"procs\": 1}]},\n"+
				"  \"good\": {\"max-procs\": 1, \"run\": [{\"packages\": [\"./alpha\"], \"procs\": 1}]},\n"+
				"  \"test\": {\"max-procs\": 1, \"run\": [\n"+
				"    {\"packages\": [\"./alpha\"], \"procs\": 1},\n"+
				"    {\"packages\": [\"./beta\"], \"procs\": 1, \"flags\": \"-v\"}\n"+
				"  ]}\n}}")
			plansFile := regexp.QuoteMeta(filepath.Join(".ginkgo", "plans.jsonc"))
			for _, name := range []string{"good", "ci"} {
				output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan="+name))
				Ω(output).Should(MatchRegexp(plansFile + `:2:\d+: plan "ci": flags must be a list of strings`))
				Ω(output).Should(MatchRegexp(plansFile + `:6:\d+: plan "test" run entry 2: flags must be a list of strings.*write "flags": \["-v"\]`))
				Ω(output).Should(ContainSubstring("The file's other plans are fine, but no plan can run until this is fixed."))
				Ω(strings.Count(output, "other plans are fine")).Should(Equal(1))
				Ω(output).ShouldNot(ContainSubstring("Running plan"))
			}
		})

		It("says no plan can run, without calling any other plan fine, when every plan in the file has a string of flags", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", "{\"plans\": {\n"+
				"  \"ci\": {\"max-procs\": 1, \"flags\": \"--race --trace\", \"run\": [{\"packages\": [\"./alpha\"], \"procs\": 1}]},\n"+
				"  \"test\": {\"max-procs\": 1, \"flags\": \"-v\", \"run\": [{\"packages\": [\"./alpha\"], \"procs\": 1}]}\n}}")
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=ci"))
			Ω(output).Should(ContainSubstring(`plan "ci": flags must be a list of strings`))
			Ω(output).Should(ContainSubstring(`plan "test": flags must be a list of strings`))
			Ω(output).Should(ContainSubstring("No plan can run until this is fixed."))
			Ω(output).ShouldNot(ContainSubstring("other plans are fine"))
		})

		It("takes each element of a list of flags as one argument, however many words it holds", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 1, "flags": ["--no-color", "--label-filter=!a && !b", "--repeat", "1"], "run": [{"packages": ["./alpha"], "procs": 1}]}}}`)
			session := startGinkgo(fm.PathTo("plan"), "-plan=a")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).Should(ContainSubstring("Ran 3 of 3 Specs"))
			Ω(out).Should(ContainSubstring("This was attempt 1 of 2."))
		})

		It("refuses -plan inside a plan's flags", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 2, "flags": ["-plan=b"], "run": [{"packages": ["./alpha"], "procs": 1}]}}}`)
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring("-plan can only be typed"))
		})

		It("refuses -plan on ginkgo watch and ginkgo build", func() {
			for _, command := range []string{"watch", "build"} {
				session := startGinkgo(fm.PathTo("plan"), command, "-plan=one")
				Eventually(session).Should(gexec.Exit(1))
				Ω(string(session.Err.Contents())).Should(ContainSubstring("flag provided but not defined: -plan"), command)
			}
		})
	})

	Describe("errors", func() {
		It("lists the available plans when the name is unknown", func() {
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=nope"))
			Ω(output).Should(ContainSubstring(`no plan named "nope"`))
			Ω(output).Should(ContainSubstring("Available plans: derived, everyproc, explicit-first, narrow, one, overlap, side-by-side, tagged, two-entries, wide"))
		})

		It("says so when there is no file", func() {
			// outside the repo, whose own .ginkgo/plans.jsonc a fixture under integration/ would find
			output := failureOutput(startGinkgo(GinkgoT().TempDir(), "-plan=one"))
			Ω(output).Should(ContainSubstring(filepath.Join(".ginkgo", "plans.jsonc") + " found in"))
		})

		It("needs a name", func() {
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan="))
			Ω(output).Should(ContainSubstring("-plan needs the name of a plan"))
		})

		It("reports a syntax error at its line and column", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", "{\n  \"plans\": {\n    \"a\": {\"max-procs\": }\n  }\n}")
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring(filepath.Join(".ginkgo", "plans.jsonc") + ":3:24: "))
		})

		It("reports an unknown key at its line and column", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", "{\n  \"plans\": {\n    // note\n    \"a\": {\"lanes\": 3}\n  }\n}")
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring(filepath.Join(".ginkgo", "plans.jsonc") + `:4:11: unknown key "lanes"`))
		})

		It("reports a .test package in the file", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 1, "run": [{"packages": ["./alpha.test"], "procs": 1}]}}}`)
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring("precompiled test binary"))
		})
	})

	Describe("without -plan", func() {
		It("ignores a .ginkgo/plans.jsonc, running exactly as it would without one", func() {
			withFile := startGinkgo(fm.PathTo("plan"), "--no-color", "-r", "--skip-package=everyproc,tagged,probes")
			Eventually(withFile).Should(gexec.Exit(0))
			Ω(string(withFile.Out.Contents())).Should(ContainSubstring("Ginkgo ran 2 suites"))
			Ω(string(withFile.Out.Contents())).ShouldNot(ContainSubstring("Running plan"))
			Ω(string(withFile.Out.Contents())).ShouldNot(ContainSubstring("environment: color=\"green\""))

			Ω(os.RemoveAll(fm.PathTo("plan", ".ginkgo"))).Should(Succeed())
			withoutFile := startGinkgo(fm.PathTo("plan"), "--no-color", "-r", "--skip-package=everyproc,tagged,probes")
			Eventually(withoutFile).Should(gexec.Exit(0))

			Ω(normalized(withFile)).Should(Equal(normalized(withoutFile)))
			Ω(strings.Count(normalized(withFile), "Suite")).Should(BeNumerically(">", 0))
		})

		It("lists the plan flags in ginkgo help run", func() {
			session := startGinkgo(fm.PathTo("plan"), "help", "run")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("-plan-proc-scale"))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("-plan-output-interval"))
			Ω(strings.Join(strings.Fields(string(session.Out.Contents())), " ")).Should(ContainSubstring("(beta) Run the named plan"))
			Ω(strings.Join(strings.Fields(string(session.Out.Contents())), " ")).Should(ContainSubstring("searching no higher than the root of the Go module"))
			Ω(strings.Join(strings.Fields(string(session.Out.Contents())), " ")).Should(ContainSubstring("so -plan refuses package arguments, -r, -p, --procs, --nodes, --fd and --execution-trace."))
		})
	})
})

// planLeftovers are what a run of a plan left in a temporary directory that its report files were made in
func planLeftovers(tmp string) []string {
	GinkgoHelper()
	left := []string{}
	for _, pattern := range []string{"ginkgo-plan-*", "ginkgo-reports-*"} {
		matches, err := filepath.Glob(filepath.Join(tmp, pattern))
		Ω(err).ShouldNot(HaveOccurred())
		left = append(left, matches...)
	}
	return left
}
