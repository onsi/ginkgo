package build

import (
	"fmt"
	"os"
	"path"

	"github.com/onsi/ginkgo/v2/ginkgo/command"
	"github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
	"github.com/onsi/ginkgo/v2/types"
)

func BuildBuildCommand() command.Command {
	var cliConfig = types.NewDefaultCLIConfig()
	var goFlagsConfig = types.NewDefaultGoFlagsConfig()

	flags, err := types.BuildBuildCommandFlagSet(&cliConfig, &goFlagsConfig)
	if err != nil {
		panic(err)
	}

	return command.Command{
		Name:     "build",
		Flags:    flags,
		Usage:    "ginkgo build <FLAGS> <PACKAGES>",
		ShortDoc: "Build the passed in <PACKAGES> (or the package in the current directory if left blank).",
		DocLink:  "precompiling-suites",
		Command: func(args []string, _ []string) {
			var errors []error
			cliConfig, goFlagsConfig, errors = types.VetAndInitializeCLIAndGoConfig(cliConfig, goFlagsConfig)
			command.AbortIfErrors("Ginkgo detected configuration issues:", errors)
			buildSpecs(args, cliConfig, goFlagsConfig)
		},
	}
}

func buildSpecs(args []string, cliConfig types.CLIConfig, goFlagsConfig types.GoFlagsConfig) {
	internal.VerifyPackagePathsExist(args)
	found := internal.FindSuites(args, cliConfig, internal.NewBuildConstraintFilter(goFlagsConfig.Tags), false)
	suites := found.WithoutState(internal.TestSuiteStateSkippedByFilter)
	internal.WarnOfUnmatchedSkipPackages(args, found, cliConfig, false)
	if len(suites) == 0 {
		command.AbortWith("Found no test suites")
	}

	interruptHandler := interrupt_handler.NewInterruptHandler(nil)
	defer interruptHandler.Stop()
	internal.AnnounceInterrupts(interruptHandler)
	internal.EndBySignalOnceInterrupted(interruptHandler)
	internal.VerifyCLIAndFrameworkVersion(suites, nil)

	opc := internal.NewOrderedParallelCompiler(cliConfig.ComputedNumCompilers())
	opc.StopOnClose(interrupted(interruptHandler))
	opc.StartCompiling(suites, goFlagsConfig, nil, true, os.Stdout)

	for {
		suiteIdx, suite := opc.Next()
		if suiteIdx >= len(suites) {
			break
		}
		suites[suiteIdx] = suite
		if suite.State.Is(internal.TestSuiteStateFailedToCompile) {
			fmt.Println(suite.CompilationError.Error())
		} else {
			var testBinPath string
			if len(goFlagsConfig.O) != 0 {
				if stat, err := os.Stat(goFlagsConfig.O); err == nil && stat.IsDir() {
					testBinPath = goFlagsConfig.O + "/" + suite.PackageName + ".test"
				} else {
					testBinPath = goFlagsConfig.O
				}
			}
			if len(testBinPath) == 0 {
				testBinPath = path.Join(suite.Path, suite.PackageName+".test")
			}
			fmt.Printf("Compiled %s\n", testBinPath)
		}
	}

	if suites.CountWithState(internal.TestSuiteStateFailedToCompile) > 0 {
		command.AbortWith("Failed to compile all tests")
	}
}

func interrupted(handler *interrupt_handler.InterruptHandler) <-chan any {
	status := handler.Status()
	if !status.Interrupted() {
		return status.Channel
	}
	closed := make(chan any)
	close(closed)
	return closed
}
