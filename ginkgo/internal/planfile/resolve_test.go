package planfile_test

import (
	"strconv"

	"github.com/onsi/ginkgo/v2/ginkgo/internal/planfile"
	"github.com/onsi/ginkgo/v2/internal/planlayers"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Resolve", func() {
	const path = "/proj/.ginkgo/plans.jsonc"

	resolve := func(name string, src string) (*planfile.Resolved, error) {
		GinkgoHelper()
		file, err := planfile.Parse(path, []byte(src))
		Ω(err).ShouldNot(HaveOccurred())
		return file.Resolve(name)
	}

	mustResolve := func(name string, src string) *planfile.Resolved {
		GinkgoHelper()
		resolved, err := resolve(name, src)
		Ω(err).ShouldNot(HaveOccurred())
		return resolved
	}

	It("resolves a plan with no parent", func() {
		resolved := mustResolve("a", `{"plans": {"a": {
			"max-procs": 4, "flags": ["--randomize-all"], "env": {"B": "2", "A": "1"},
			"run": [{"packages": ["./x", "./y/..."], "procs": 3, "alone": true, "flags": ["--focus=f"], "env": {"A": "override", "C": "3"}}]
		}}}`)
		Ω(resolved.Name).Should(Equal("a"))
		Ω(resolved.MaxProcs).Should(Equal(4))
		Ω(resolved.Layers).Should(Equal([]planlayers.Layer{{Name: `plan "a"`, Args: []string{"--randomize-all"}}}))
		Ω(resolved.Entries).Should(HaveLen(1))
		entry := resolved.Entries[0]
		Ω(entry.Packages).Should(Equal([]string{"./x", "./y/..."}))
		Ω(entry.Procs).Should(Equal(3))
		Ω(entry.Alone).Should(BeTrue())
		Ω(entry.Layer).Should(Equal(&planlayers.Layer{Name: `plan "a" run entry 1`, Args: []string{"--focus=f"}, Entry: true}))
		Ω(entry.Env).Should(Equal([]string{"A=override", "B=2", "C=3"}))
	})

	It("reports where each package is written, as file:line:col", func() {
		resolved := mustResolve("a", "{\"plans\": {\"a\": {\"max-procs\": 1, \"run\": [\n  {\"packages\": [\"./x\",\n    \"./y/...\"], \"procs\": 1}\n]}}}")
		Ω(resolved.Entries[0].PackagesPos).Should(Equal([]string{path + ":2:17", path + ":3:5"}))
	})

	It("reads an entry's skip and where each of its packages is written, and lets it be empty or left out", func() {
		resolved := mustResolve("a", "{\"plans\": {\"a\": {\"max-procs\": 1, \"run\": [\n  {\"packages\": [\"./...\"], \"skip\": [\"./x\",\n    \"./y/...\"], \"procs\": 1},\n  {\"packages\": [\"./x\"], \"skip\": [], \"procs\": 1},\n  {\"packages\": [\"./y\"], \"procs\": 1}\n]}}}")
		Ω(resolved.Entries[0].Skip).Should(Equal([]string{"./x", "./y/..."}))
		Ω(resolved.Entries[0].SkipPos).Should(Equal([]string{path + ":2:36", path + ":3:5"}))
		Ω(resolved.Entries[1].Skip).Should(BeEmpty())
		Ω(resolved.Entries[2].Skip).Should(BeEmpty())
	})

	Describe("panel", func() {
		const src = `{"plans": {
			"base": {"max-procs": 1, "run": [{"packages": ["./one"], "procs": 1}]},
			"quiet": {"extends": "base", "panel": false},
			"inherits": {"extends": "quiet"},
			"loud": {"extends": "quiet", "panel": true}
		}}`

		It("is drawn unless the plan, or the nearest plan it extends that says, sets panel to false", func() {
			Ω(mustResolve("base", src).NoPanel).Should(BeFalse())
			Ω(mustResolve("quiet", src).NoPanel).Should(BeTrue())
			Ω(mustResolve("inherits", src).NoPanel).Should(BeTrue())
			Ω(mustResolve("loud", src).NoPanel).Should(BeFalse())
		})
	})

	It("merges build-env through extends with the child winning, and keeps it apart from env", func() {
		const src = `{"plans": {
			"base": {"max-procs": 1, "env": {"E": "1"}, "build-env": {"Y": "base", "X": "base"}, "run": [{"packages": ["./one"], "procs": 1}]},
			"child": {"extends": "base", "build-env": {"Y": "child", "Z": ""}},
			"grandchild": {"extends": "child"},
			"none": {"max-procs": 1, "run": [{"packages": ["./one"], "procs": 1}]}
		}}`
		Ω(mustResolve("base", src).BuildEnv).Should(Equal([]string{"X=base", "Y=base"}))
		Ω(mustResolve("child", src).BuildEnv).Should(Equal([]string{"X=base", "Y=child", "Z="}))
		Ω(mustResolve("grandchild", src).BuildEnv).Should(Equal([]string{"X=base", "Y=child", "Z="}))
		Ω(mustResolve("grandchild", src).Entries[0].Env).Should(Equal([]string{"E=1"}))
		Ω(mustResolve("none", src).BuildEnv).Should(BeEmpty())
	})

	Describe("extends", func() {
		const src = `{"plans": {
			"base": {"max-procs": 8, "flags": ["--randomize-all", "--focus=a"], "env": {"X": "base", "Y": "base"},
				"run": [{"packages": ["./one"], "procs": 8}]},
			"child": {"extends": "base", "flags": ["--focus=b"], "env": {"Y": "child", "Z": "child"}},
			"grandchild": {"extends": "child", "max-procs": 4, "run": [{"packages": ["./two"], "procs": 2}]}
		}}`

		It("inherits max-procs and run whole, layers flags parent first, and merges env with the child winning", func() {
			resolved := mustResolve("child", src)
			Ω(resolved.MaxProcs).Should(Equal(8))
			Ω(resolved.Entries[0].Packages).Should(Equal([]string{"./one"}))
			Ω(resolved.Layers).Should(Equal([]planlayers.Layer{
				{Name: `plan "base"`, Args: []string{"--randomize-all", "--focus=a"}},
				{Name: `plan "child"`, Args: []string{"--focus=b"}},
			}))
			Ω(resolved.Entries[0].Env).Should(Equal([]string{"X=base", "Y=child", "Z=child"}))
		})

		It("lets a child replace max-procs and run, through a chain", func() {
			resolved := mustResolve("grandchild", src)
			Ω(resolved.MaxProcs).Should(Equal(4))
			Ω(resolved.Entries).Should(HaveLen(1))
			Ω(resolved.Entries[0].Packages).Should(Equal([]string{"./two"}))
			Ω(resolved.Layers).Should(HaveLen(2))
			Ω(resolved.Entries[0].Env).Should(Equal([]string{"X=base", "Y=child", "Z=child"}))
		})

		It("errors on a cycle, at the extends line", func() {
			_, err := resolve("a", `{"plans": {
  "a": {"extends": "b"},
  "b": {"extends": "c"},
  "c": {"extends": "a"}
}}`)
			Ω(err).Should(MatchError(And(ContainSubstring("a -> b -> c -> a"), ContainSubstring("cycle"), ContainSubstring(path+":4:"))))
		})

		It("errors when a plan extends itself", func() {
			_, err := resolve("a", `{"plans": {"a": {"extends": "a"}}}`)
			Ω(err).Should(MatchError(ContainSubstring("a -> a")))
		})

		It("errors on an unknown parent, listing what exists", func() {
			_, err := resolve("a", `{"plans": {"a": {"extends": "nope"}, "b": {}}}`)
			Ω(err).Should(MatchError(And(ContainSubstring(`extends "nope"`), ContainSubstring("Available plans: a, b"))))
		})
	})

	It("errors on an unknown plan, listing the available names in order", func() {
		_, err := resolve("nope", `{"plans": {"zed": {}, "alpha": {}, "mid": {}}}`)
		Ω(err).Should(MatchError(And(ContainSubstring(`no plan named "nope"`), ContainSubstring("Available plans: alpha, mid, zed"))))
	})

	It("errors when the file defines no plans", func() {
		_, err := resolve("a", `{"plans": {}}`)
		Ω(err).Should(MatchError(ContainSubstring("defines no plans")))
	})

	It("errors when max-procs or run are missing after extends", func() {
		_, err := resolve("a", `{"plans": {"a": {"run": [{"packages": ["./x"], "procs": 1}]}}}`)
		Ω(err).Should(MatchError(ContainSubstring("has no max-procs")))
		_, err = resolve("a", `{"plans": {"a": {"max-procs": 2}}}`)
		Ω(err).Should(MatchError(ContainSubstring("has no run entries")))
	})

	It("errors when an entry's procs exceed the max-procs after extends, at the entry's procs", func() {
		src := `{"plans": {
  "base": {"max-procs": 8, "run": [{"packages": ["./x"], "procs": 6}]},
  "small": {"extends": "base", "max-procs": 4}
}}`
		_, err := resolve("base", src)
		Ω(err).Should(Succeed())
		_, err = resolve("small", src)
		Ω(err).Should(MatchError(And(ContainSubstring(path+":2:"), ContainSubstring("6 procs"), ContainSubstring("max-procs of 4"))))
	})

	DescribeTable("validates flags where the file holds them",
		func(plan string, message string) {
			_, err := resolve("a", `{"plans": {"a": `+plan+`}}`)
			Ω(err).Should(MatchError(And(HavePrefix(path+":1:"), ContainSubstring(message))))
		},
		Entry("a positional word in a plan's flags",
			`{"max-procs": 2, "flags": ["--race", "./pkg"], "run": [{"packages": ["./x"], "procs": 1}]}`, `"./pkg"`),
		Entry("a positional word in an entry's flags",
			`{"max-procs": 2, "run": [{"packages": ["./x"], "procs": 1, "flags": ["./pkg"]}]}`, `"./pkg"`),
		Entry("a refused flag in a plan's flags",
			`{"max-procs": 2, "flags": ["--procs=2"], "run": [{"packages": ["./x"], "procs": 1}]}`, "--procs cannot be used with -plan"),
		Entry("-r in an entry's flags",
			`{"max-procs": 2, "run": [{"packages": ["./x"], "procs": 1, "flags": ["-r"]}]}`, "-r cannot be used with -plan"),
		Entry("a run-wide flag in an entry's flags",
			`{"max-procs": 2, "run": [{"packages": ["./x"], "procs": 1, "flags": ["--race"]}]}`, "--race applies to the whole run"),
		Entry("-plan in a plan's flags",
			`{"max-procs": 2, "flags": ["-plan=b"], "run": [{"packages": ["./x"], "procs": 1}]}`, "-plan can only be typed"),
		Entry("an unknown flag",
			`{"max-procs": 2, "flags": ["--nonsense"], "run": [{"packages": ["./x"], "procs": 1}]}`, "nonsense"),
	)

	It("allows a run-wide flag in a plan's own flags", func() {
		mustResolve("a", `{"plans": {"a": {"max-procs": 2, "flags": ["--race", "--json-report=r.json"], "run": [{"packages": ["./x"], "procs": 1}]}}}`)
	})

	It("only checks the plans in the chain of the plan it resolves", func() {
		mustResolve("a", `{"plans": {"a": {"max-procs": 2, "run": [{"packages": ["./x"], "procs": 1}]}, "b": {"flags": ["--procs=2"]}}}`)
	})
})

var _ = Describe("Scale", func() {
	build := func(maxProcs int, procs ...int) *planfile.Resolved {
		GinkgoHelper()
		src := `{"plans": {"a": {"max-procs": ` + strconv.Itoa(maxProcs) + `, "run": [`
		for i, p := range procs {
			if i > 0 {
				src += ","
			}
			src += `{"packages": ["./p` + strconv.Itoa(i) + `"], "procs": ` + strconv.Itoa(p) + `}`
		}
		src += `]}}}`
		file, err := planfile.Parse("/p/.ginkgo/plans.jsonc", []byte(src))
		Ω(err).ShouldNot(HaveOccurred())
		resolved, err := file.Resolve("a")
		Ω(err).ShouldNot(HaveOccurred())
		return resolved
	}

	procsOf := func(resolved *planfile.Resolved) []int {
		out := []int{}
		for _, entry := range resolved.Entries {
			out = append(out, entry.Procs)
		}
		return out
	}

	parse := func(text string) planfile.Scale {
		GinkgoHelper()
		scale, err := planfile.ParseScale(text)
		Ω(err).ShouldNot(HaveOccurred())
		return scale
	}

	Describe("ParseScale", func() {
		It("is not given when empty", func() {
			Ω(parse("").Given).Should(BeFalse())
		})

		It("reads a number or fit", func() {
			Ω(parse("0.5")).Should(And(HaveField("Given", true), HaveField("Fit", false), HaveField("Factor", 0.5)))
			Ω(parse("2")).Should(And(HaveField("Given", true), HaveField("Factor", 2.0)))
			Ω(parse("fit")).Should(And(HaveField("Given", true), HaveField("Fit", true)))
		})

		It("reads max-procs:N", func() {
			Ω(parse("max-procs:8")).Should(And(HaveField("Given", true), HaveField("Fit", false), HaveField("MaxProcs", 8)))
		})

		DescribeTable("rejects a max-procs:N whose N is not a positive whole number",
			func(text string) {
				_, err := planfile.ParseScale(text)
				Ω(err).Should(MatchError(ContainSubstring("max-procs:N needs N to be a whole number from 1 to 1048576")))
			},
			Entry("zero", "max-procs:0"), Entry("negative", "max-procs:-2"), Entry("a fraction", "max-procs:2.5"), Entry("nothing", "max-procs:"),
			Entry("words", "max-procs:many"), Entry("a sign", "max-procs:+4"), Entry("padding", "max-procs:08"), Entry("past the limit", "max-procs:1048577"),
		)

		It("names max-procs:N when it rejects anything else", func() {
			_, err := planfile.ParseScale("half")
			Ω(err).Should(MatchError(`-plan-proc-scale must be a number greater than 0, "fit", or max-procs:N for a whole number N, but was "half"`))
		})

		DescribeTable("rejects anything else",
			func(text string) {
				_, err := planfile.ParseScale(text)
				Ω(err).Should(MatchError(ContainSubstring("must be a number greater than 0")))
			},
			Entry("zero", "0"), Entry("negative", "-1"), Entry("words", "half"), Entry("NaN", "NaN"), Entry("Inf", "Inf"), Entry("fit with a number", "fit0.5"),
		)
	})

	Describe("merging env layers", func() {
		parent := map[string]string{"Path": "parent", "KEEP": "1"}
		child := map[string]string{"PATH": "child"}
		entry := map[string]string{"path": "entry", "Other": "2"}

		It("keeps names that differ in case apart where names are case sensitive", func() {
			Ω(planfile.Overlay(false, parent, child)).Should(Equal(map[string]string{"Path": "parent", "PATH": "child", "KEEP": "1"}))
		})

		It("lets a later layer replace a name that differs only in case, keeping its spelling", func() {
			Ω(planfile.Overlay(true, parent, child)).Should(Equal(map[string]string{"PATH": "child", "KEEP": "1"}))
			Ω(planfile.Overlay(true, parent, child, entry)).Should(Equal(map[string]string{"path": "entry", "KEEP": "1", "Other": "2"}))
		})
	})

	It("does nothing when no scale was given", func() {
		resolved := build(10, 4, 10)
		Ω(resolved.Apply(planfile.Scale{}, 2)).Should(Equal(1.0))
		Ω(resolved.MaxProcs).Should(Equal(10))
		Ω(resolved.UnscaledMaxProcs).Should(Equal(10))
		Ω(procsOf(resolved)).Should(Equal([]int{4, 10}))
	})

	It("scales max-procs and every entry, rounding halves up and never going below 1", func() {
		resolved := build(10, 1, 3, 5, 10)
		Ω(resolved.Apply(parse("0.5"), 99)).Should(Equal(0.5))
		Ω(resolved.MaxProcs).Should(Equal(5))
		Ω(resolved.UnscaledMaxProcs).Should(Equal(10))
		Ω(procsOf(resolved)).Should(Equal([]int{1, 2, 3, 5}))
	})

	It("scales up when given a number above 1", func() {
		resolved := build(4, 1, 4)
		resolved.Apply(parse("2.5"), 1)
		Ω(resolved.MaxProcs).Should(Equal(10))
		Ω(procsOf(resolved)).Should(Equal([]int{3, 10}))
	})

	It("never lets a scaled entry exceed the scaled max-procs", func() {
		for _, factor := range []string{"0.1", "0.33", "0.5", "0.7", "1.5", "3"} {
			resolved := build(7, 1, 2, 3, 5, 6, 7)
			resolved.Apply(parse(factor), 1)
			for _, procs := range procsOf(resolved) {
				Ω(procs).Should(BeNumerically("<=", resolved.MaxProcs), "factor %s", factor)
				Ω(procs).Should(BeNumerically(">=", 1))
			}
		}
	})

	It("caps scaled values at the limit the file allows, without overflowing", func() {
		resolved := build(4, 1, 4)
		resolved.Apply(parse("1e19"), 1)
		Ω(resolved.MaxProcs).Should(Equal(planfile.MaxProcsLimit))
		Ω(procsOf(resolved)).Should(Equal([]int{planfile.MaxProcsLimit, planfile.MaxProcsLimit}))
	})

	It("rounds halves up even where the decimal is not exact in floating point", func() {
		resolved := build(100, 50)
		resolved.Apply(parse("0.29"), 1)
		Ω(procsOf(resolved)).Should(Equal([]int{15}))

		resolved = build(100, 5, 15, 25)
		resolved.Apply(parse("0.1"), 1)
		Ω(procsOf(resolved)).Should(Equal([]int{1, 2, 3}))
	})

	Describe("max-procs:N", func() {
		It("scales by N over the plan's max-procs, and makes N the plan's max-procs", func() {
			resolved := build(20, 16, 4, 1)
			Ω(resolved.Apply(parse("max-procs:8"), 99)).Should(Equal(0.4))
			Ω(resolved.MaxProcs).Should(Equal(8))
			Ω(procsOf(resolved)).Should(Equal([]int{6, 2, 1}))
		})

		It("scales up when N is more than max-procs", func() {
			resolved := build(4, 1, 4)
			Ω(resolved.Apply(parse("max-procs:10"), 1)).Should(Equal(2.5))
			Ω(resolved.MaxProcs).Should(Equal(10))
			Ω(procsOf(resolved)).Should(Equal([]int{3, 10}))
		})

		It("does nothing when N is max-procs", func() {
			resolved := build(7, 3, 7)
			Ω(resolved.Apply(parse("max-procs:7"), 1)).Should(Equal(1.0))
			Ω(resolved.MaxProcs).Should(Equal(7))
			Ω(procsOf(resolved)).Should(Equal([]int{3, 7}))
		})

		It("keeps at least one proc, and rounds halves up", func() {
			resolved := build(10, 1, 5, 10)
			resolved.Apply(parse("max-procs:1"), 1)
			Ω(procsOf(resolved)).Should(Equal([]int{1, 1, 1}))

			resolved = build(10, 3, 5, 10)
			resolved.Apply(parse("max-procs:5"), 1)
			Ω(procsOf(resolved)).Should(Equal([]int{2, 3, 5}))
		})

		It("leaves max-procs exactly N whatever N and the plan's max-procs are", func() {
			resolved := build(7, 7)
			resolved.Apply(parse("max-procs:1048576"), 1)
			Ω(resolved.MaxProcs).Should(Equal(1048576))
			Ω(procsOf(resolved)).Should(Equal([]int{1048576}))
		})
	})

	Describe("fit", func() {
		It("rounds halves up exactly", func() {
			resolved := build(22, 11)
			resolved.Apply(parse("fit"), 15)
			Ω(procsOf(resolved)).Should(Equal([]int{8}))
			Ω(resolved.MaxProcs).Should(Equal(15))
		})

		It("scales by GOMAXPROCS over max-procs", func() {
			resolved := build(40, 36, 4)
			Ω(resolved.Apply(parse("fit"), 10)).Should(Equal(0.25))
			Ω(resolved.MaxProcs).Should(Equal(10))
			Ω(procsOf(resolved)).Should(Equal([]int{9, 1}))
		})

		It("does not overflow 32-bit arithmetic", func() {
			resolved := build(1048576, 1048576)
			resolved.Apply(parse("fit"), 1024)
			Ω(resolved.MaxProcs).Should(Equal(1024))
			Ω(procsOf(resolved)).Should(Equal([]int{1024}))
		})

		It("never scales up", func() {
			resolved := build(4, 2, 4)
			Ω(resolved.Apply(parse("fit"), 64)).Should(Equal(1.0))
			Ω(resolved.MaxProcs).Should(Equal(4))
			Ω(procsOf(resolved)).Should(Equal([]int{2, 4}))
		})

		It("keeps one proc on a one-core machine", func() {
			resolved := build(24, 16, 8)
			resolved.Apply(parse("fit"), 1)
			Ω(resolved.MaxProcs).Should(Equal(1))
			Ω(procsOf(resolved)).Should(Equal([]int{1, 1}))
		})
	})
})
