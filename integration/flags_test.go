package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("Flags Specs", func() {
	BeforeEach(func() {
		fm.MountFixture("flags")
	})

	getRandomOrders := func(output string) []int {
		return []int{strings.Index(output, "RANDOM_A"), strings.Index(output, "RANDOM_B"), strings.Index(output, "RANDOM_C")}
	}

	It("normally passes, prints out noisy pendings, does not randomize tests, and honors the programmatic focus", func() {
		session := startGinkgo(fm.PathTo("flags"), "--no-color")
		Eventually(session).Should(gexec.Exit(1))
		output := string(session.Out.Contents())

		Ω(output).Should(ContainSubstring("9 Passed"))
		Ω(output).Should(ContainSubstring("2 Failed"))
		Ω(output).Should(ContainSubstring("1 Pending"))
		Ω(output).Should(ContainSubstring("0 Skipped"))
		Ω(output).Should(ContainSubstring("[PENDING]"))
		Ω(output).Should(ContainSubstring("marshmallow"))
		Ω(output).Should(ContainSubstring("chocolate"))
		Ω(output).Should(ContainSubstring("CUSTOM_FLAG: default"))
		Ω(output).ShouldNot(ContainSubstring("SLOW TEST"))
		Ω(output).ShouldNot(ContainSubstring("should honor -slow-spec-threshold"))
		Ω(output).ShouldNot(ContainSubstring("Full Stack Trace"))

		orders := getRandomOrders(output)
		Ω(orders[0]).Should(BeNumerically("<", orders[1]))
		Ω(orders[1]).Should(BeNumerically("<", orders[2]))
	})

	It("should fail when there are pending tests and it is passed --fail-on-pending", func() {
		session := startGinkgo(fm.PathTo("flags"), "--no-color", "--fail-on-pending")
		Eventually(session).Should(gexec.Exit(1))
		output := string(session.Out.Contents())
		Ω(output).Should(ContainSubstring("Detected pending specs and --fail-on-pending is set"))
	})

	It("should run the race detector when told to", Label("slow"), NodeTimeout(2*time.Minute), func(ctx SpecContext) {
		if !raceDetectorSupported() {
			Skip("race detection is not supported")
		}
		session := startGinkgo(fm.PathTo("flags"), "--no-color", "--race")
		Eventually(session).Should(gexec.Exit(1))
		output := string(session.Out.Contents())

		Ω(output).Should(ContainSubstring("WARNING: DATA RACE"))
	})

	It("should randomize tests when told to", func() {
		session := startGinkgo(fm.PathTo("flags"), "--no-color", "--randomize-all", "--seed=120")
		Eventually(session).Should(gexec.Exit(1))
		output := string(session.Out.Contents())

		orders := getRandomOrders(output)
		Ω(orders[0]).ShouldNot(BeNumerically("<", orders[1]))
	})

	It("should consistently pass in a zero seed when asked to", func() {
		fm.MountFixture("seed")
		session := startGinkgo(fm.PathTo("seed"), "--no-color", "--seed=0", "--nodes=2")
		Eventually(session).Should(gexec.Exit(0))
	})

	It("should pass additional arguments in", func() {
		session := startGinkgo(fm.PathTo("flags"), "--", "--customFlag=madagascar")
		Eventually(session).Should(gexec.Exit(1))
		output := string(session.Out.Contents())

		Ω(output).Should(ContainSubstring("CUSTOM_FLAG: madagascar"))
	})

	It("should print out full stack traces for failures when told to", func() {
		session := startGinkgo(fm.PathTo("flags"), "--trace")
		Eventually(session).Should(gexec.Exit(1))
		output := string(session.Out.Contents())

		Ω(output).Should(ContainSubstring("Full Stack Trace"))
	})

	Describe("--fail-fast", func() {
		BeforeEach(func() {
			fm.MountFixture("fail_then_hang")
		})

		Context("when running in series", func() {
			It("should fail fast when told to", func() {
				session := startGinkgo(fm.PathTo("fail_then_hang"), "--fail-fast")
				Eventually(session).Should(gexec.Exit(1))
				output := string(session.Out.Contents())

				Ω(output).Should(ContainSubstring("1 Failed"))
				Ω(output).Should(ContainSubstring("2 Skipped"))
			})
		})

		Context("when running in parallel", func() {
			It("should fail fast when told to", func() {
				session := startGinkgo(fm.PathTo("fail_then_hang"), "--fail-fast", "--procs=2")
				Eventually(session).Should(gexec.Exit(1))
				output := string(session.Out.Contents())

				Ω(output).Should(ContainSubstring("2 Failed")) //one fails, the other is interrupted
				Ω(output).Should(ContainSubstring("1 Skipped"))
			})
		})
	})

	Describe("honoring go test's -failfast", func() {
		BeforeEach(func() {
			fm.MountFixture("fail_fast")
		})

		ran := func(session *gexec.Session, n int) {
			Eventually(session).Should(gexec.Exit(1))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("Ran %d of 3 Specs", n))
		}

		It("stops after the first failure when the test binary is run with -test.failfast", func() {
			session := startGinkgo(fm.PathTo("fail_fast"), "--no-color", "--", "-test.failfast")
			ran(session, 1)
			Ω(string(session.Out.Contents())).Should(ContainSubstring("2 Skipped"))
		})

		It("stops after the first failure when running in parallel", func() {
			session := startGinkgo(fm.PathTo("fail_fast"), "--no-color", "--procs=2", "--", "-test.failfast")
			ran(session, 1)
		})

		It("stops after the first failure under go test -failfast", func() {
			cmd := exec.Command("go", "test", "-failfast", "-v", ".")
			cmd.Dir = fm.PathTo("fail_fast")
			cmd.Env = append(os.Environ(), "GINKGO_NO_COLOR=1")
			session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
			Ω(err).ShouldNot(HaveOccurred())
			ran(session, 1)
		})

		It("reports FailFast from GinkgoConfiguration before RunSpecs, and in the run despite a programmatic SuiteConfig", func() {
			session := startGinkgo(fm.PathTo("fail_fast"), "--no-color", "--", "-test.failfast")
			Eventually(session).Should(gexec.Exit(1))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("FAILFAST-BEFORE-RUNSPECS: true"))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("FAILFAST-CONFIG: true"))
		})

		It("reports FailFast=false from GinkgoConfiguration with -test.failfast=false", func() {
			session := startGinkgo(fm.PathTo("fail_fast"), "--no-color", "--", "-test.failfast=false")
			Eventually(session).Should(gexec.Exit(1))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("FAILFAST-BEFORE-RUNSPECS: false"))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("FAILFAST-IN-SPEC: false"))
		})

		It("does not fail fast with -test.failfast=false", func() {
			session := startGinkgo(fm.PathTo("fail_fast"), "--no-color", "--", "-test.failfast=false")
			ran(session, 3)
			Ω(string(session.Out.Contents())).Should(ContainSubstring("FAILFAST-CONFIG: false"))
		})

		for _, flag := range []string{"-test.failfast", "--test.failfast", "-test.failfast=true"} {
			It("accepts "+flag+" on the ginkgo CLI as a synonym for --fail-fast", func() {
				session := startGinkgo(fm.PathTo("fail_fast"), "--no-color", flag)
				ran(session, 1)
				Ω(string(session.Err.Contents())).ShouldNot(ContainSubstring("deprecated"))
				Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("deprecated"))
			})
		}

		It("passes -test.failfast on the ginkgo CLI through to parallel processes", func() {
			session := startGinkgo(fm.PathTo("fail_fast"), "--no-color", "--procs=2", "-test.failfast")
			ran(session, 1)
		})

		It("leaves fail-fast off with -test.failfast=false on the ginkgo CLI", func() {
			session := startGinkgo(fm.PathTo("fail_fast"), "--no-color", "-test.failfast=false")
			ran(session, 3)
		})

		It("does not list -test.failfast separately in the help, but mentions it under --fail-fast", func() {
			session := startGinkgo(fm.PathTo("fail_fast"), "help", "run")
			Eventually(session).Should(gexec.Exit(0))
			out := string(session.Out.Contents())
			Ω(out).Should(ContainSubstring("-test.failfast"))
			Ω(strings.Count(out, "test.failfast")).Should(Equal(1))
		})

		It("still rejects other go test flags on the ginkgo CLI", func() {
			session := startGinkgo(fm.PathTo("fail_fast"), "--no-color", "-test.count=2")
			Eventually(session).Should(gexec.Exit())
			Ω(session.ExitCode()).ShouldNot(Equal(0))
			Ω(string(session.Err.Contents())).Should(ContainSubstring("flag provided but not defined"))
		})
	})

	Context("with a flaky test", func() {
		It("should normally fail", func() {
			session := startGinkgo(fm.PathTo("flags"), "--focus=flaky")
			Eventually(session).Should(gexec.Exit(1))
		})

		It("should pass if retries are requested", func() {
			session := startGinkgo(fm.PathTo("flags"), "--focus=flaky --flake-attempts=2")
			Eventually(session).Should(gexec.Exit(0))
		})
	})

	It("should perform a dry run when told to", func() {
		fm.MountFixture("fail")
		session := startGinkgo(fm.PathTo("fail"), "--dry-run", "-v")
		Eventually(session).Should(gexec.Exit(0))
		output := string(session.Out.Contents())

		Ω(output).Should(ContainSubstring("synchronous failures"))
		Ω(output).Should(ContainSubstring("16 Specs"))
		Ω(output).Should(ContainSubstring("16 Passed"))
		Ω(output).Should(ContainSubstring("0 Failed"))
	})

	It("compiles a package without Ginkgo specs under --dry-run, and runs none of its tests", func() {
		fm.MountFixture("passing_ginkgo_tests")
		marker := fm.AbsPathTo("passing_ginkgo_tests", "marker", "ran")
		fm.MkEmpty(filepath.Join("passing_ginkgo_tests", "marker"))
		fm.WriteFile("passing_ginkgo_tests", "marker/marker_test.go", "package marker_test\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestMarker(t *testing.T) {\n\tos.WriteFile(os.Getenv(\"MARKER\"), nil, 0o644)\n}\n")
		GinkgoT().Setenv("MARKER", marker)

		session := startGinkgo(fm.PathTo("passing_ginkgo_tests"), "-r", "--dry-run", "--no-color")
		Eventually(session).Should(gexec.Exit(0))
		Ω(session.Out.Contents()).Should(ContainSubstring("Test Suite Passed"))
		Ω(marker).ShouldNot(BeAnExistingFile())

		Eventually(startGinkgo(fm.PathTo("passing_ginkgo_tests"), "-r", "--no-color")).Should(gexec.Exit(0))
		Ω(marker).Should(BeAnExistingFile())
	})

	It("should allow configuration overrides", func() {
		fm.MountFixture("config_override_label_filter")
		session := startGinkgo(fm.PathTo("config_override_label_filter"), "--label-filter=NORUN", "--no-color")
		Eventually(session).Should(gexec.Exit(0), "Succeeds because --label-filter is overridden by the test suite itself.")
		output := string(session.Out.Contents())
		Ω(output).Should(ContainSubstring("2 Specs"))
		Ω(output).Should(ContainSubstring("1 Skipped"))
		Ω(output).Should(ContainSubstring("1 Passed"))
	})

	It("should emit node start/end events when running with --show-node-events", func() {
		session := startGinkgo(fm.PathTo("flags"), "--no-color", "-v", "--show-node-events")
		Eventually(session).Should(gexec.Exit(1))
		output := string(session.Out.Contents())

		Eventually(output).Should(ContainSubstring("> Enter [It] should honor -cover"))
		Eventually(output).Should(ContainSubstring("< Exit [It] should honor -cover"))

		fm.MountFixture("fail")
		session = startGinkgo(fm.PathTo("fail"), "--no-color", "--show-node-events")
		Eventually(session).Should(gexec.Exit(1))
		output = string(session.Out.Contents())
		Ω(output).Should(ContainSubstring("> Enter [It] a top level specify"))
		Ω(output).Should(ContainSubstring("< Exit [It] a top level specify"))

		session = startGinkgo(fm.PathTo("fail"), "--no-color")
		Eventually(session).Should(gexec.Exit(1))
		output = string(session.Out.Contents())
		Ω(output).ShouldNot(ContainSubstring("> Enter [It] a top level specify"))
		Ω(output).ShouldNot(ContainSubstring("< Exit [It] a top level specify"))
	})
})
