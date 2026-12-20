package integration_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("Running a Plan with -plan", func() {
	BeforeEach(func() {
		fm.MountFixture("plan")
	})

	// the output of a run, without what differs between two runs of the same specs
	normalized := func(session *gexec.Session) string {
		out := regexp.MustCompile(`(?m)^Running plan .*\n`).ReplaceAllString(string(session.Out.Contents()), "")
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
		session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
		Ω(err).ShouldNot(HaveOccurred())
		return session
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
			Ω(string(session.Out.Contents())).Should(ContainSubstring(`Running plan "one" from ` + fm.AbsPathTo("plan") + ": max-procs 1\n"))
		})

		It("finds the file from a subdirectory and runs as if typed where the file lives", func() {
			session := startGinkgo(fm.PathTo("plan", "alpha"), "-plan=one")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).Should(ContainSubstring("Alpha Suite"))
			Ω(out).Should(ContainSubstring("Beta Suite"))
			Ω(out).Should(ContainSubstring("Ginkgo ran 2 suites"))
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

	Describe("running one suite at a time", func() {
		It("refuses an entry that would run several suites side by side", func() {
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=side-by-side"))
			Ω(output).Should(ContainSubstring(`plan "side-by-side": entry 1 selects 2 suites at procs 1 under max-procs 2; running suites side by side is not supported yet`))
		})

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

	Describe("a package runs once per plan", func() {
		It("refuses a package named after a /... selector that reaches it", func() {
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=overlap"))
			Ω(output).Should(ContainSubstring(`plan "overlap": entry 1 selects "./alpha", but entry 1 through "./..." already selected it: a package runs once per plan`))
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
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 1, "flags": "--no-color", "run": [{"packages": ["./alpha"], "procs": 1, "flags": "--focus=pass"}]}}}`)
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
			Ω(output).Should(ContainSubstring(`-plan-proc-scale must be a number greater than 0, or "fit"`))
		})

		It("refuses an empty scale, with or without -plan", func() {
			for _, args := range [][]string{{"-plan=one", "-plan-proc-scale="}, {"-plan-proc-scale="}} {
				output := failureOutput(startGinkgo(fm.PathTo("plan"), args...))
				Ω(output).Should(ContainSubstring(`-plan-proc-scale needs a number greater than 0, or "fit"`))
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
		)

		It("refuses package arguments", func() {
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=one", "./alpha"))
			Ω(output).Should(ContainSubstring("-plan=one chooses the packages itself, so it does not take package arguments (found ./alpha)"))
		})

		It("refuses a plan with more than one entry", func() {
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=two-entries"))
			Ω(output).Should(ContainSubstring("plans with more than one entry are not supported yet"))
		})

		It("refuses refused flags in a plan's flags, at the line and column", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", "{\"plans\": {\n  \"a\": {\"max-procs\": 2, \"flags\": \"--race --procs=2\", \"run\": [{\"packages\": [\"./alpha\"], \"procs\": 1}]}\n}}")
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring("plans.jsonc:2:"))
			Ω(output).Should(ContainSubstring("--procs cannot be used with -plan"))
		})

		It("refuses run-wide flags in an entry's flags, naming the flag", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", "{\"plans\": {\n  \"a\": {\"max-procs\": 2, \"run\": [{\"packages\": [\"./alpha\"], \"procs\": 1, \"flags\": \"--keep-going\"}]}\n}}")
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring("--keep-going applies to the whole run"))
			Ω(output).Should(ContainSubstring(`plan "a" run entry 1`))
		})

		It("refuses deprecated spellings in a plan's flags, naming the replacement", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 1, "flags": "--failFast", "run": [{"packages": ["./alpha"], "procs": 1}]}}}`)
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring("--failFast is a deprecated spelling; use --fail-fast in plans"))
			Ω(output).Should(ContainSubstring("plans.jsonc:1:"))
		})

		It("refuses removed flags in a plan's flags", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 1, "run": [{"packages": ["./alpha"], "procs": 1, "flags": "--progress"}]}}}`)
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring("--progress is a deprecated or removed flag"))
		})

		It("explains a quote that a string of flags split apart", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 1, "flags": "--exec='sudo -E'", "run": [{"packages": ["./alpha"], "procs": 1}]}}}`)
			output := failureOutput(startGinkgo(fm.PathTo("plan"), "-plan=a"))
			Ω(output).Should(ContainSubstring("(plan flags split on spaces like a shell; write --exec 'sudo -E' or use the array form)"))
		})

		It("refuses -plan inside a plan's flags", func() {
			fm.WriteFile("plan", ".ginkgo/plans.jsonc", `{"plans": {"a": {"max-procs": 2, "flags": "-plan=b", "run": [{"packages": ["./alpha"], "procs": 1}]}}}`)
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
			fm.MkEmpty("bare")
			output := failureOutput(startGinkgo(fm.PathTo("bare"), "-plan=one"))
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
			withFile := startGinkgo(fm.PathTo("plan"), "--no-color", "-r", "--skip-package=everyproc,tagged")
			Eventually(withFile).Should(gexec.Exit(0))
			Ω(string(withFile.Out.Contents())).Should(ContainSubstring("Ginkgo ran 2 suites"))
			Ω(string(withFile.Out.Contents())).ShouldNot(ContainSubstring("Running plan"))
			Ω(string(withFile.Out.Contents())).ShouldNot(ContainSubstring("environment: color=\"green\""))

			Ω(os.RemoveAll(fm.PathTo("plan", ".ginkgo"))).Should(Succeed())
			withoutFile := startGinkgo(fm.PathTo("plan"), "--no-color", "-r", "--skip-package=everyproc,tagged")
			Eventually(withoutFile).Should(gexec.Exit(0))

			Ω(normalized(withFile)).Should(Equal(normalized(withoutFile)))
			Ω(strings.Count(normalized(withFile), "Suite")).Should(BeNumerically(">", 0))
		})

		It("lists the plan flags in ginkgo help run", func() {
			session := startGinkgo(fm.PathTo("plan"), "help", "run")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("-plan-proc-scale"))
		})
	})
})
