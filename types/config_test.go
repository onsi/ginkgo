package types_test

import (
	"flag"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/ghttp"
)

var _ = Describe("Config", func() {
	It("has valid deprecation doc links", func() {
		flags := types.SuiteConfigFlags
		flags = flags.CopyAppend(types.ParallelConfigFlags...)
		flags = flags.CopyAppend(types.ReporterConfigFlags...)
		flags = flags.CopyAppend(types.GinkgoCLISharedFlags...)
		flags = flags.CopyAppend(types.GinkgoCLIRunAndWatchFlags...)
		flags = flags.CopyAppend(types.GinkgoCLIRunFlags...)
		flags = flags.CopyAppend(types.GinkgoCLIWatchFlags...)
		flags = flags.CopyAppend(types.GoBuildFlags...)
		flags = flags.CopyAppend(types.GoRunFlags...)
		for _, flag := range flags {
			if flag.DeprecatedDocLink != "" {
				Ω(anchors.DocAnchors["MIGRATING_TO_V2.md"]).Should(ContainElement(flag.DeprecatedDocLink))
			}
		}
	})

	Describe("the -test.failfast alias on the ginkgo CLI", func() {
		for name, build := range map[string]func(*types.SuiteConfig) (types.GinkgoFlagSet, error){
			"run": func(s *types.SuiteConfig) (types.GinkgoFlagSet, error) {
				r, c, g := types.NewDefaultReporterConfig(), types.NewDefaultCLIConfig(), types.NewDefaultGoFlagsConfig()
				return types.BuildRunCommandFlagSet(s, &r, &c, &g)
			},
			"watch": func(s *types.SuiteConfig) (types.GinkgoFlagSet, error) {
				r, c, g := types.NewDefaultReporterConfig(), types.NewDefaultCLIConfig(), types.NewDefaultGoFlagsConfig()
				return types.BuildWatchCommandFlagSet(s, &r, &c, &g)
			},
		} {
			DescribeTable("for ginkgo "+name, func(args []string, expected bool) {
				suiteConfig := types.NewDefaultSuiteConfig()
				flagSet, err := build(&suiteConfig)
				Ω(err).ShouldNot(HaveOccurred())
				_, err = flagSet.Parse(args)
				Ω(err).ShouldNot(HaveOccurred())
				Ω(suiteConfig.FailFast).Should(Equal(expected))
			},
				Entry("--fail-fast", []string{"--fail-fast"}, true),
				Entry("-test.failfast", []string{"-test.failfast"}, true),
				Entry("--test.failfast", []string{"--test.failfast"}, true),
				Entry("-test.failfast=true", []string{"-test.failfast=true"}, true),
				Entry("-test.failfast=false", []string{"-test.failfast=false"}, false),
				Entry("nothing", []string{}, false),
			)
		}

		It("is not offered by shell completion", func() {
			suiteConfig := types.NewDefaultSuiteConfig()
			r, c, g := types.NewDefaultReporterConfig(), types.NewDefaultCLIConfig(), types.NewDefaultGoFlagsConfig()
			flagSet, err := types.BuildRunCommandFlagSet(&suiteConfig, &r, &c, &g)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(flagSet.Completion("--te")).ShouldNot(HaveKey("--test.failfast"))
			Ω(flagSet.Completion("--fail-f")).Should(HaveKey("--fail-fast"))
		})

		It("is not advertised in usage as its own flag, nor deprecated, nor passed along to the suite", func() {
			suiteConfig := types.NewDefaultSuiteConfig()
			r, c, g := types.NewDefaultReporterConfig(), types.NewDefaultCLIConfig(), types.NewDefaultGoFlagsConfig()
			flagSet, err := types.BuildRunCommandFlagSet(&suiteConfig, &r, &c, &g)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(flagSet.Usage()).Should(ContainSubstring("-test.failfast"))
			Ω(strings.Count(flagSet.Usage(), "test.failfast")).Should(Equal(1))

			suiteConfig.FailFast = true
			args, err := types.GenerateGinkgoTestRunArgs(suiteConfig, r, g)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(args).Should(ContainElement("--ginkgo.fail-fast"))
			Ω(strings.Join(args, " ")).ShouldNot(ContainSubstring("failfast"))
		})
	})

	Describe("--focus-failures", func() {
		for name, build := range map[string]func(*types.SuiteConfig) (types.GinkgoFlagSet, error){
			"run": func(s *types.SuiteConfig) (types.GinkgoFlagSet, error) {
				r, c, g := types.NewDefaultReporterConfig(), types.NewDefaultCLIConfig(), types.NewDefaultGoFlagsConfig()
				return types.BuildRunCommandFlagSet(s, &r, &c, &g)
			},
			"watch": func(s *types.SuiteConfig) (types.GinkgoFlagSet, error) {
				r, c, g := types.NewDefaultReporterConfig(), types.NewDefaultCLIConfig(), types.NewDefaultGoFlagsConfig()
				return types.BuildWatchCommandFlagSet(s, &r, &c, &g)
			},
		} {
			It("is parsed by ginkgo "+name, func() {
				suiteConfig := types.NewDefaultSuiteConfig()
				flagSet, err := build(&suiteConfig)
				Ω(err).ShouldNot(HaveOccurred())
				_, err = flagSet.Parse([]string{"--focus-failures=report.json"})
				Ω(err).ShouldNot(HaveOccurred())
				Ω(suiteConfig.FocusFailures).Should(Equal("report.json"))
			})
		}

		It("is parsed by the test binary as -ginkgo.focus-failures", func() {
			suiteConfig := types.NewDefaultSuiteConfig()
			suiteFlags := types.GinkgoFlags{}
			for _, f := range types.SuiteConfigFlags {
				if f.Name != "" {
					suiteFlags = append(suiteFlags, f)
				}
			}
			goFlagSet := flag.NewFlagSet("test", flag.ContinueOnError)
			flagSet, err := types.NewAttachedGinkgoFlagSet(goFlagSet, suiteFlags.WithPrefix("ginkgo"), map[string]any{"S": &suiteConfig}, types.FlagSections, types.GinkgoFlagSection{})
			Ω(err).ShouldNot(HaveOccurred())
			_, err = flagSet.Parse([]string{"-ginkgo.focus-failures=report.json"})
			Ω(err).ShouldNot(HaveOccurred())
			Ω(suiteConfig.FocusFailures).Should(Equal("report.json"))
		})

		It("is passed along to every test process", func() {
			suiteConfig := types.NewDefaultSuiteConfig()
			suiteConfig.FocusFailures = "/path/to/report.json"
			args, err := types.GenerateGinkgoTestRunArgs(suiteConfig, types.NewDefaultReporterConfig(), types.NewDefaultGoFlagsConfig())
			Ω(err).ShouldNot(HaveOccurred())
			Ω(args).Should(ContainElement("--ginkgo.focus-failures=/path/to/report.json"))
		})

		It("is listed with the other filters", func() {
			suiteConfig := types.NewDefaultSuiteConfig()
			r, c, g := types.NewDefaultReporterConfig(), types.NewDefaultCLIConfig(), types.NewDefaultGoFlagsConfig()
			flagSet, err := types.BuildRunCommandFlagSet(&suiteConfig, &r, &c, &g)
			Ω(err).ShouldNot(HaveOccurred())
			usage := flagSet.Usage()
			Ω(usage).Should(ContainSubstring("--focus-failures"))
			Ω(strings.Index(usage, "--focus-failures")).Should(BeNumerically(">", strings.Index(usage, "--skip-file")))
		})
	})

	Describe("ReporterConfig", func() {
		Describe("WillGenerateReport", func() {
			It("returns true if it will generate a report", func() {
				repConf := types.ReporterConfig{}
				Ω(repConf.WillGenerateReport()).Should(BeFalse())

				repConf = types.ReporterConfig{JSONReport: "foo"}
				Ω(repConf.WillGenerateReport()).Should(BeTrue())

				repConf = types.ReporterConfig{GoJSONReport: "foo"}
				Ω(repConf.WillGenerateReport()).Should(BeTrue())

				repConf = types.ReporterConfig{JUnitReport: "foo"}
				Ω(repConf.WillGenerateReport()).Should(BeTrue())

				repConf = types.ReporterConfig{TeamcityReport: "foo"}
				Ω(repConf.WillGenerateReport()).Should(BeTrue())
			})
		})

		Describe("Verbosity", func() {
			It("returns the appropriate verbosity level", func() {
				repConf := types.ReporterConfig{}
				Ω(repConf.Verbosity()).Should(Equal(types.VerbosityLevelNormal))

				repConf = types.ReporterConfig{Succinct: true}
				Ω(repConf.Verbosity()).Should(Equal(types.VerbosityLevelSuccinct))

				repConf = types.ReporterConfig{Verbose: true}
				Ω(repConf.Verbosity()).Should(Equal(types.VerbosityLevelVerbose))

				repConf = types.ReporterConfig{VeryVerbose: true}
				Ω(repConf.Verbosity()).Should(Equal(types.VerbosityLevelVeryVerbose))
			})

			It("can do verbosity math", func() {
				Ω(types.VerbosityLevelNormal.LT(types.VerbosityLevelVeryVerbose)).Should(BeTrue())
				Ω(types.VerbosityLevelNormal.LT(types.VerbosityLevelVerbose)).Should(BeTrue())
				Ω(types.VerbosityLevelNormal.LT(types.VerbosityLevelNormal)).Should(BeFalse())
				Ω(types.VerbosityLevelNormal.LT(types.VerbosityLevelSuccinct)).Should(BeFalse())

				Ω(types.VerbosityLevelNormal.LTE(types.VerbosityLevelVeryVerbose)).Should(BeTrue())
				Ω(types.VerbosityLevelNormal.LTE(types.VerbosityLevelVerbose)).Should(BeTrue())
				Ω(types.VerbosityLevelNormal.LTE(types.VerbosityLevelNormal)).Should(BeTrue())
				Ω(types.VerbosityLevelNormal.LTE(types.VerbosityLevelSuccinct)).Should(BeFalse())

				Ω(types.VerbosityLevelNormal.GT(types.VerbosityLevelVeryVerbose)).Should(BeFalse())
				Ω(types.VerbosityLevelNormal.GT(types.VerbosityLevelVerbose)).Should(BeFalse())
				Ω(types.VerbosityLevelNormal.GT(types.VerbosityLevelNormal)).Should(BeFalse())
				Ω(types.VerbosityLevelNormal.GT(types.VerbosityLevelSuccinct)).Should(BeTrue())

				Ω(types.VerbosityLevelNormal.GTE(types.VerbosityLevelVeryVerbose)).Should(BeFalse())
				Ω(types.VerbosityLevelNormal.GTE(types.VerbosityLevelVerbose)).Should(BeFalse())
				Ω(types.VerbosityLevelNormal.GTE(types.VerbosityLevelNormal)).Should(BeTrue())
				Ω(types.VerbosityLevelNormal.GTE(types.VerbosityLevelSuccinct)).Should(BeTrue())

				Ω(types.VerbosityLevelNormal.Is(types.VerbosityLevelVeryVerbose)).Should(BeFalse())
				Ω(types.VerbosityLevelNormal.Is(types.VerbosityLevelVerbose)).Should(BeFalse())
				Ω(types.VerbosityLevelNormal.Is(types.VerbosityLevelNormal)).Should(BeTrue())
				Ω(types.VerbosityLevelNormal.Is(types.VerbosityLevelSuccinct)).Should(BeFalse())
			})
		})
	})

	Describe("ParseOutputCaptureLimit", func() {
		DescribeTable("converts a size into bytes",
			func(limit string, expected int) {
				Ω(types.ParseOutputCaptureLimit(limit)).Should(Equal(expected))
			},
			Entry("the default", "", 10*1024*1024),
			Entry("no limit", "0", 0),
			Entry("bytes", "512", 512),
			Entry("bytes, with a unit", "512B", 512),
			Entry("kilobytes", "64KB", 64*1024),
			Entry("megabytes", "10MB", 10*1024*1024),
			Entry("gigabytes, in lower case and with spaces", " 1 gb ", 1024*1024*1024),
		)
	})

	Describe("VetConfig", func() {
		var suiteConf types.SuiteConfig
		var repConf types.ReporterConfig
		var flagSet types.GinkgoFlagSet
		var goFlagSet *flag.FlagSet

		BeforeEach(func() {
			var err error
			goFlagSet = flag.NewFlagSet("test", flag.ContinueOnError)
			goFlagSet.Int("count", 1, "")
			goFlagSet.Int("parallel", 0, "")
			flagSet, err = types.NewAttachedGinkgoFlagSet(goFlagSet, types.GinkgoFlags{}, nil, types.GinkgoFlagSections{}, types.GinkgoFlagSection{})
			Ω(err).ShouldNot(HaveOccurred())

			suiteConf = types.NewDefaultSuiteConfig()
			repConf = types.NewDefaultReporterConfig()
		})

		Context("when all is well", func() {
			It("returns no errors", func() {
				errors := types.VetConfig(flagSet, suiteConf, repConf)
				Ω(errors).Should(BeEmpty())
			})
		})

		Context("when unsupported go flags are parsed", func() {
			BeforeEach(func() {
				goFlagSet.Parse([]string{"-count=2", "-parallel=2"})
			})

			It("returns errors when unsupported go flags are set", func() {
				errors := types.VetConfig(flagSet, suiteConf, repConf)
				Ω(errors).Should(ConsistOf(types.GinkgoErrors.InvalidGoFlagCount(), types.GinkgoErrors.InvalidGoFlagParallel()))
			})
		})

		Describe("errors related to parallelism", func() {
			Context("when parallel total is less than one", func() {
				BeforeEach(func() {
					suiteConf.ParallelTotal = 0
				})

				It("errors", func() {
					errors := types.VetConfig(flagSet, suiteConf, repConf)
					Ω(errors).Should(ContainElement(types.GinkgoErrors.InvalidParallelTotalConfiguration()))
				})
			})

			Context("when parallel node is less than one", func() {
				BeforeEach(func() {
					suiteConf.ParallelProcess = 0
				})

				It("errors", func() {
					errors := types.VetConfig(flagSet, suiteConf, repConf)
					Ω(errors).Should(ConsistOf(types.GinkgoErrors.InvalidParallelProcessConfiguration()))
				})
			})

			Context("when parallel node is greater than parallel total", func() {
				BeforeEach(func() {
					suiteConf.ParallelProcess = suiteConf.ParallelTotal + 1
				})

				It("errors", func() {
					errors := types.VetConfig(flagSet, suiteConf, repConf)
					Ω(errors).Should(ConsistOf(types.GinkgoErrors.InvalidParallelProcessConfiguration()))
				})
			})

			Context("when running in parallel", func() {
				var server *ghttp.Server
				BeforeEach(func() {
					server = ghttp.NewServer()
					server.SetAllowUnhandledRequests(true)
					server.SetUnhandledRequestStatusCode(http.StatusOK)

					suiteConf.ParallelTotal = 2
					suiteConf.ParallelHost = server.URL()
				})

				AfterEach(func() {
					server.Close()
				})

				Context("and parallel host is not set", func() {
					BeforeEach(func() {
						suiteConf.ParallelHost = ""
					})
					It("errors", func() {
						errors := types.VetConfig(flagSet, suiteConf, repConf)
						Ω(errors).Should(ConsistOf(types.GinkgoErrors.MissingParallelHostConfiguration()))
					})
				})

				Context("when trying to dry run in parallel", func() {
					BeforeEach(func() {
						suiteConf.DryRun = true
					})
					It("errors", func() {
						errors := types.VetConfig(flagSet, suiteConf, repConf)
						Ω(errors).Should(ConsistOf(types.GinkgoErrors.DryRunInParallelConfiguration()))
					})
				})
			})
		})

		Describe("text filter errors", func() {
			compileError := func(pattern string) error {
				_, err := regexp.Compile(pattern)
				return err
			}

			DescribeTable("should reject invalid text filter regexps", func(focus, skip []string, expected ...error) {
				suiteConf.FocusStrings = focus
				suiteConf.SkipStrings = skip
				errors := types.VetConfig(flagSet, suiteConf, repConf)
				Ω(errors).Should(Equal(expected))
			},
				Entry("with an invalid focus regexp", []string{"["}, []string{}, types.GinkgoErrors.InvalidTextFilterRegularExpression("--focus", compileError("["))),
				Entry("with a Perl lookahead focus regexp", []string{"(?=foo)"}, []string{}, types.GinkgoErrors.InvalidTextFilterRegularExpression("--focus", compileError("(?=foo)"))),
				Entry("with an invalid skip regexp", []string{}, []string{"(a"}, types.GinkgoErrors.InvalidTextFilterRegularExpression("--skip", compileError("(a"))),
				Entry("with invalid focus and skip regexps", []string{"["}, []string{"("},
					types.GinkgoErrors.InvalidTextFilterRegularExpression("--focus", compileError("[")),
					types.GinkgoErrors.InvalidTextFilterRegularExpression("--skip", compileError("(")),
				),
			)

			It("explains the error, mentions RE2 and links to the docs", func() {
				suiteConf.FocusStrings = []string{"(?=foo)"}
				errors := types.VetConfig(flagSet, suiteConf, repConf)
				Ω(errors).Should(HaveLen(1))
				Ω(errors[0].Error()).Should(And(
					ContainSubstring("Invalid Focus/Skip Regular Expression"),
					ContainSubstring("--focus"),
					ContainSubstring("invalid or unsupported Perl syntax"),
					ContainSubstring("RE2"),
					ContainSubstring("lookaheads"),
					ContainSubstring("#description-based-filtering"),
				))
			})

			It("should accept text filters that form valid regexps when ORed together", func() {
				suiteConf.FocusStrings = []string{"(dog", "fish)"}
				suiteConf.SkipStrings = []string{"(cat", "purple)"}
				Ω(types.VetConfig(flagSet, suiteConf, repConf)).Should(BeEmpty())
			})
		})

		Describe("file filter errors", func() {
			Context("with an invalid --focus-file and/or --skip-file", func() {
				BeforeEach(func() {
					suiteConf.FocusFiles = append(suiteConf.FocusFiles, "bloop:123a")
					suiteConf.SkipFiles = append(suiteConf.SkipFiles, "bloop:123b")
				})

				It("errors", func() {
					errors := types.VetConfig(flagSet, suiteConf, repConf)
					Ω(errors).Should(ConsistOf(types.GinkgoErrors.InvalidFileFilter("bloop:123a"), types.GinkgoErrors.InvalidFileFilter("bloop:123b")))
				})
			})

			Context("with an invalid regular expression in --focus-file and/or --skip-file", func() {
				BeforeEach(func() {
					suiteConf.FocusFiles = append(suiteConf.FocusFiles, "[")
					suiteConf.SkipFiles = append(suiteConf.SkipFiles, "(?=foo):12")
				})

				It("errors", func() {
					_, focusErr := regexp.Compile("[")
					_, skipErr := regexp.Compile("(?=foo)")
					errors := types.VetConfig(flagSet, suiteConf, repConf)
					Ω(errors).Should(Equal([]error{
						types.GinkgoErrors.InvalidFileFilterRegularExpression("[", focusErr),
						types.GinkgoErrors.InvalidFileFilterRegularExpression("(?=foo):12", skipErr),
					}))
					Ω(errors[0].Error()).Should(And(ContainSubstring("RE2"), ContainSubstring("#location-based-filtering")))
				})
			})
		})

		Describe("validating --output-interceptor-mode", func() {
			It("errors if an invalid output interceptor mode is specified", func() {
				suiteConf.OutputInterceptorMode = "DURP"
				errors := types.VetConfig(flagSet, suiteConf, repConf)
				Ω(errors).Should(ConsistOf(types.GinkgoErrors.InvalidOutputInterceptorModeConfiguration("DURP")))

				for _, value := range []string{"", "dup", "DUP", "swap", "SWAP", "none", "NONE"} {
					suiteConf.OutputInterceptorMode = value
					errors = types.VetConfig(flagSet, suiteConf, repConf)
					Ω(errors).Should(BeEmpty())
				}
			})
		})

		Describe("validating --output-capture-limit", func() {
			It("errors if the limit is not a size", func() {
				for _, value := range []string{"lots", "-1", "10TB", "1.5MB", "MB", "99999999999999999999GB"} {
					suiteConf.OutputCaptureLimit = value
					errors := types.VetConfig(flagSet, suiteConf, repConf)
					Ω(errors).Should(ConsistOf(types.GinkgoErrors.InvalidOutputCaptureLimitConfiguration(value)), value)
				}

				for _, value := range []string{"", "0", "512", "64B", "64KB", "10mb", " 2 GB "} {
					suiteConf.OutputCaptureLimit = value
					Ω(types.VetConfig(flagSet, suiteConf, repConf)).Should(BeEmpty(), value)
				}
			})
		})

		Context("when more than one verbosity flag is set", func() {
			It("errors", func() {
				repConf.Succinct, repConf.Verbose, repConf.VeryVerbose = true, true, false
				errors := types.VetConfig(flagSet, suiteConf, repConf)
				Ω(errors).Should(ConsistOf(types.GinkgoErrors.ConflictingVerbosityConfiguration()))

				repConf.Succinct, repConf.Verbose, repConf.VeryVerbose = true, false, true
				errors = types.VetConfig(flagSet, suiteConf, repConf)
				Ω(errors).Should(ConsistOf(types.GinkgoErrors.ConflictingVerbosityConfiguration()))

				repConf.Succinct, repConf.Verbose, repConf.VeryVerbose = false, true, true
				errors = types.VetConfig(flagSet, suiteConf, repConf)
				Ω(errors).Should(ConsistOf(types.GinkgoErrors.ConflictingVerbosityConfiguration()))

				repConf.Succinct, repConf.Verbose, repConf.VeryVerbose = true, true, true
				errors = types.VetConfig(flagSet, suiteConf, repConf)
				Ω(errors).Should(ConsistOf(types.GinkgoErrors.ConflictingVerbosityConfiguration()))
			})
		})
	})

	Describe("--gocoverdir", func() {
		var invocationDir string
		var suiteConfig types.SuiteConfig
		var reporterConfig types.ReporterConfig
		var cliConfig types.CLIConfig
		var goFlagsConfig types.GoFlagsConfig

		BeforeEach(func() {
			originalDir, err := os.Getwd()
			Ω(err).ShouldNot(HaveOccurred())
			DeferCleanup(os.Chdir, originalDir)
			Ω(os.Chdir(GinkgoT().TempDir())).Should(Succeed())
			invocationDir, err = os.Getwd()
			Ω(err).ShouldNot(HaveOccurred())

			suiteConfig = types.NewDefaultSuiteConfig()
			reporterConfig = types.NewDefaultReporterConfig()
			cliConfig = types.NewDefaultCLIConfig()
			goFlagsConfig = types.NewDefaultGoFlagsConfig()
		})

		parseAndVet := func(args ...string) []error {
			GinkgoHelper()
			flagSet, err := types.BuildRunCommandFlagSet(&suiteConfig, &reporterConfig, &cliConfig, &goFlagsConfig)
			Ω(err).ShouldNot(HaveOccurred())
			_, err = flagSet.Parse(args)
			Ω(err).ShouldNot(HaveOccurred())
			var errs []error
			cliConfig, goFlagsConfig, errs = types.VetAndInitializeCLIAndGoConfig(cliConfig, goFlagsConfig)
			return errs
		}

		It("implies --cover and still writes a cover profile", func() {
			Ω(parseAndVet("--gocoverdir=covdata")).Should(BeEmpty())
			Ω(goFlagsConfig.Cover).Should(BeTrue())
			Ω(goFlagsConfig.CoverProfile).Should(Equal("coverprofile.out"))
		})

		It("resolves a relative directory against the directory ginkgo is run in and creates it", func() {
			Ω(parseAndVet("--gocoverdir=./nested/covdata")).Should(BeEmpty())
			expected := filepath.Join(invocationDir, "nested", "covdata")
			Ω(expected).Should(BeADirectory())

			args, err := types.GenerateGinkgoTestRunArgs(suiteConfig, reporterConfig, goFlagsConfig)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(args).Should(ContainElement("--test.gocoverdir=" + expected))

			args, err = types.GenerateGoTestRunArgs(goFlagsConfig)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(args).Should(ContainElement("--test.gocoverdir=" + expected))
		})

		It("uses an absolute directory as given", func() {
			absoluteDir := filepath.Join(GinkgoT().TempDir(), "covdata")
			Ω(parseAndVet("--gocoverdir=" + absoluteDir)).Should(BeEmpty())
			Ω(absoluteDir).Should(BeADirectory())

			args, err := types.GenerateGinkgoTestRunArgs(suiteConfig, reporterConfig, goFlagsConfig)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(args).Should(ContainElement("--test.gocoverdir=" + absoluteDir))
		})

		It("reports an error when the directory cannot be created", func() {
			Ω(os.WriteFile("a-file", []byte("x"), 0600)).Should(Succeed())
			Ω(parseAndVet("--gocoverdir=a-file/covdata")).Should(HaveLen(1))
		})

		It("builds the test binary with coverage but does not pass the directory to the compiler", func() {
			Ω(parseAndVet("--gocoverdir=covdata")).Should(BeEmpty())
			args, err := types.GenerateGoTestCompileArgs(goFlagsConfig, "./", "..", false)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(args).Should(ContainElement("--cover"))
			Ω(strings.Join(args, " ")).ShouldNot(ContainSubstring("gocoverdir"))
		})
	})

	Describe("the per-package go flags, which may be given more than once", func() {
		var goFlagsConfig types.GoFlagsConfig
		BeforeEach(func() {
			goFlagsConfig = types.NewDefaultGoFlagsConfig()
		})
		compileArgs := func(flag string) []string {
			GinkgoHelper()
			args, err := types.GenerateGoTestCompileArgs(goFlagsConfig, "./", ".", false)
			Ω(err).ShouldNot(HaveOccurred())
			return slices.DeleteFunc(args, func(arg string) bool { return !strings.HasPrefix(arg, "--"+flag) })
		}

		for name, build := range map[string]func() (types.GinkgoFlagSet, error){
			"run": func() (types.GinkgoFlagSet, error) {
				s, r, c := types.NewDefaultSuiteConfig(), types.NewDefaultReporterConfig(), types.NewDefaultCLIConfig()
				return types.BuildRunCommandFlagSet(&s, &r, &c, &goFlagsConfig)
			},
			"watch": func() (types.GinkgoFlagSet, error) {
				s, r, c := types.NewDefaultSuiteConfig(), types.NewDefaultReporterConfig(), types.NewDefaultCLIConfig()
				return types.BuildWatchCommandFlagSet(&s, &r, &c, &goFlagsConfig)
			},
			"build": func() (types.GinkgoFlagSet, error) {
				c := types.NewDefaultCLIConfig()
				return types.BuildBuildCommandFlagSet(&c, &goFlagsConfig)
			},
		} {
			DescribeTable("reach go in the order given, and never empty, from ginkgo "+name,
				func(flag string) {
					parse := func(values ...string) []string {
						GinkgoHelper()
						goFlagsConfig = types.NewDefaultGoFlagsConfig()
						flagSet, err := build()
						Ω(err).ShouldNot(HaveOccurred())
						for i := range values {
							values[i] = "--" + flag + "=" + values[i]
						}
						_, err = flagSet.Parse(values)
						Ω(err).ShouldNot(HaveOccurred())
						return compileArgs(flag)
					}
					Ω(parse("z/...=-a -b", "a=-c", "m=")).Should(Equal([]string{"--" + flag + "=z/...=-a -b", "--" + flag + "=a=-c", "--" + flag + "=m="}))
					Ω(parse("")).Should(BeEmpty())
					Ω(parse("a=-c", "")).Should(BeEmpty())
					Ω(parse("a=-c", "", "b=-d")).Should(Equal([]string{"--" + flag + "=b=-d"}))
				},
				Entry(nil, "gcflags"),
				Entry(nil, "asmflags"),
				Entry(nil, "gccgoflags"),
			)
		}

		It("leaves out an empty value that Go code sets", func() {
			goFlagsConfig.GCFlags = []string{"", "all=-N"}
			Ω(compileArgs("gcflags")).Should(Equal([]string{"--gcflags=all=-N"}))
		})
	})

	DescribeTable("--coverpkg paths relative to where ginkgo was invoked",
		func(coverPkg string, expected string) {
			goFlagsConfig := types.NewDefaultGoFlagsConfig()
			goFlagsConfig.CoverPkg = coverPkg
			args, err := types.GenerateGoTestCompileArgs(goFlagsConfig, "./", "../..", false)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(filepath.ToSlash(strings.Join(args, "|") + "|")).Should(ContainSubstring("--coverpkg=" + expected + "|"))
		},
		Entry("the current directory", ".", "./../.."),
		Entry("the parent directory", "..", "./../../.."),
		Entry("a child", "./a", "./../../a"),
		Entry("a sibling", "../b", "./../../../b"),
		Entry("recursively", "./...", "./../../..."),
		Entry("recursively from the parent", "../...", "./../../../..."),
		Entry("next to an import path", "example.com/m, ../b", "example.com/m,./../../../b"),
	)

	Describe("--exec", func() {
		var invocationDir string

		vetExec := func(value string) ([]string, []error) {
			GinkgoHelper()
			cliConfig := types.NewDefaultCLIConfig()
			cliConfig.Exec = value
			cliConfig, _, errs := types.VetAndInitializeCLIAndGoConfig(cliConfig, types.NewDefaultGoFlagsConfig())
			return cliConfig.ExecPrefix(), errs
		}

		BeforeEach(func() {
			originalDir, err := os.Getwd()
			Ω(err).ShouldNot(HaveOccurred())
			DeferCleanup(os.Chdir, originalDir)
			Ω(os.Chdir(GinkgoT().TempDir())).Should(Succeed())
			invocationDir, err = os.Getwd()
			Ω(err).ShouldNot(HaveOccurred())
		})

		DescribeTable("splitting the value into words",
			func(value string, expected []string) {
				prefix, errs := vetExec(value)
				Ω(errs).Should(BeEmpty())
				Ω(prefix).Should(Equal(expected))
			},
			Entry("a single word", "sudo", []string{"sudo"}),
			Entry("plain words", "sudo -E -u root", []string{"sudo", "-E", "-u", "root"}),
			Entry("any run of whitespace between words", "  sudo \t -E\n-u   root  ", []string{"sudo", "-E", "-u", "root"}),
			Entry("a double-quoted argument with spaces", `ssh "my host" -t`, []string{"ssh", "my host", "-t"}),
			Entry("a single-quoted argument with spaces", `ssh 'my host' -t`, []string{"ssh", "my host", "-t"}),
			Entry("the program in quotes", `"/path with spaces/wrapper" --flag`, []string{"/path with spaces/wrapper", "--flag"}),
			Entry("the other kind of quote inside quotes", `sh -c "echo 'hi there'"`, []string{"sh", "-c", "echo 'hi there'"}),
			Entry("backslashes inside quotes, untouched", `sudo 'C:\Program Files\wrap.exe' -x`, []string{"sudo", `C:\Program Files\wrap.exe`, "-x"}),
			Entry("an empty quoted argument", `wrapper "" x`, []string{"wrapper", "", "x"}),
			Entry("a quote in the middle of a word, kept as a character", `a"b c"d`, []string{`a"b`, `c"d`}),
			Entry("empty input", "", []string(nil)),
			Entry("only whitespace", " \t\n", []string(nil)),
		)

		DescribeTable("unbalanced quotes",
			func(value string, message string) {
				prefix, errs := vetExec(value)
				Ω(errs).Should(HaveLen(1))
				Ω(errs[0]).Should(MatchError(message))
				Ω(prefix).Should(BeEmpty())
			},
			Entry("an unterminated double quote", `sudo "-E`, `--exec: unterminated " quote`),
			Entry("an unterminated single quote", `sudo -E 'a b`, "--exec: unterminated ' quote"),
			Entry("a lone quote", `'`, "--exec: unterminated ' quote"),
			Entry("a quote closed by the other kind", `"abc'`, `--exec: unterminated " quote`),
		)

		It("resolves a relative path to the program against the directory ginkgo is run in", func() {
			prefix, errs := vetExec("./wrap.sh -E 'a b'")
			Ω(errs).Should(BeEmpty())
			Ω(prefix).Should(Equal([]string{filepath.Join(invocationDir, "wrap.sh"), "-E", "a b"}))

			prefix, errs = vetExec("../tools/wrap -E")
			Ω(errs).Should(BeEmpty())
			Ω(prefix).Should(Equal([]string{filepath.Join(filepath.Dir(invocationDir), "tools", "wrap"), "-E"}))
		})

		It("leaves an absolute path and a bare name alone, and does not touch the arguments", func() {
			absolute := filepath.Join(invocationDir, "wrap")
			prefix, errs := vetExec(absolute + " ./arg")
			Ω(errs).Should(BeEmpty())
			Ω(prefix).Should(Equal([]string{absolute, "./arg"}))

			prefix, errs = vetExec("sudo ./arg")
			Ω(errs).Should(BeEmpty())
			Ω(prefix).Should(Equal([]string{"sudo", "./arg"}))
		})
	})
})
