package internal

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/google/pprof/profile"
	"github.com/onsi/ginkgo/v2/ginkgo/command"
	"github.com/onsi/ginkgo/v2/reporters"
	"github.com/onsi/ginkgo/v2/types"
	"golang.org/x/tools/cover"
)

func AbsPathForGeneratedAsset(assetName string, suite TestSuite, cliConfig types.CLIConfig, process int) string {
	suffix := ""
	if process != 0 {
		suffix = fmt.Sprintf(".%d", process)
	}
	if cliConfig.OutputDir == "" {
		return filepath.Join(suite.AbsPath(), assetName+suffix)
	}
	outputDir, _ := filepath.Abs(cliConfig.OutputDir)
	return filepath.Join(outputDir, suite.assetPrefix()+"_"+assetName+suffix)
}

// AbsPathForGeneratedReport is where a suite writes its report.  An absolute report path bypasses --output-dir.
// With --keep-separate-reports each suite's report lands beside it, named with the suite prefix.
// Otherwise the per-suite reports wait in a scratch directory that Ginkgo owns until they are merged, so nothing transient touches the user's directory.
func AbsPathForGeneratedReport(reportName string, suite TestSuite, cliConfig types.CLIConfig) string {
	prefix := suite.reportPrefix() + "_"
	switch {
	case filepath.IsAbs(reportName) && cliConfig.KeepSeparateReports:
		return filepath.Join(filepath.Dir(reportName), prefix+filepath.Base(reportName))
	case filepath.IsAbs(reportName):
		digest := sha256.Sum256([]byte(reportName))
		return filepath.Join(reportScratchDir(), hex.EncodeToString(digest[:6])+"_"+prefix+filepath.Base(reportName))
	case cliConfig.OutputDir != "":
		outputDir, _ := filepath.Abs(cliConfig.OutputDir)
		return filepath.Join(outputDir, prefix+reportName)
	}
	path := filepath.Join(suite.AbsPath(), reportName)
	if suite.collidingReports.has(reportName) {
		return filepath.Join(filepath.Dir(path), prefix+filepath.Base(path))
	}
	return path
}

type collidingReports struct {
	names map[string]bool
}

func (c *collidingReports) has(name string) bool {
	return c != nil && c.names[name]
}

// PrefixCollidingReports has the plan's suites whose reports would land on one path, as relative paths that leave the suites' directories can,
// name theirs with their report prefix
func PrefixCollidingReports(suites TestSuites, cliConfig types.CLIConfig, reporterConfig types.ReporterConfig) {
	for _, name := range []string{reporterConfig.JSONReport, reporterConfig.GoJSONReport, reporterConfig.JUnitReport, reporterConfig.TeamcityReport} {
		if name == "" {
			continue
		}
		byPath := map[string][]int{}
		for idx, suite := range suites {
			if suite.IsGinkgo && !suite.State.Is(TestSuiteStateSkippedByFilter) {
				path := AbsPathForGeneratedReport(name, suite, cliConfig)
				byPath[path] = append(byPath[path], idx)
			}
		}
		for _, indices := range byPath {
			if len(indices) < 2 {
				continue
			}
			for _, idx := range indices {
				if suites[idx].collidingReports == nil {
					suites[idx].collidingReports = &collidingReports{names: map[string]bool{}}
				}
				suites[idx].collidingReports.names[name] = true
			}
		}
	}
}

var reportScratch struct {
	sync.Mutex
	dir string
}

func reportScratchDir() string {
	reportScratch.Lock()
	defer reportScratch.Unlock()
	if reportScratch.dir == "" {
		dir, err := os.MkdirTemp("", "ginkgo-reports-")
		command.AbortIfError("Failed to create a scratch directory for reports", err)
		reportScratch.dir = dir
	}
	return reportScratch.dir
}

func CleanupReportScratchDir() {
	reportScratch.Lock()
	defer reportScratch.Unlock()
	if reportScratch.dir != "" {
		os.RemoveAll(reportScratch.dir)
		reportScratch.dir = ""
	}
}

// dropStaleOutputs removes the reports and coverprofile a failed suite did not write since it last started, so they count as missing.  They are
// judged by age rather than removed before the suite starts because its --focus-failures report may be one of them.
func dropStaleOutputs(suites TestSuites, cliConfig types.CLIConfig, reporterConfig types.ReporterConfig, goFlagsConfig types.GoFlagsConfig, interrupted bool) {
	for _, suite := range suites.WithState(TestSuiteStateFailed) {
		if suite.started.IsZero() || !interrupted && !suite.inPlan {
			continue
		}
		if suite.IsGinkgo {
			for _, report := range []string{reporterConfig.JSONReport, reporterConfig.GoJSONReport, reporterConfig.JUnitReport, reporterConfig.TeamcityReport} {
				if report != "" {
					suite.removeIfStale(AbsPathForGeneratedReport(report, suite, cliConfig))
				}
			}
		}
		if goFlagsConfig.Cover {
			suite.removeIfStale(AbsPathForGeneratedAsset(goFlagsConfig.CoverProfile, suite, cliConfig, 0))
		}
	}
}

func (ts TestSuite) removeIfStale(path string) {
	if info, err := os.Stat(path); err == nil && info.ModTime().Before(ts.started) {
		os.Remove(path)
	}
}

// WroteCoverProfile reports whether a suite that ran wrote the coverprofile --cover asks it for since it last started
func (ts TestSuite) WroteCoverProfile(cliConfig types.CLIConfig, goFlagsConfig types.GoFlagsConfig) bool {
	if !goFlagsConfig.Cover {
		return true
	}
	info, err := os.Stat(AbsPathForGeneratedAsset(goFlagsConfig.CoverProfile, ts, cliConfig, 0))
	return err == nil && !info.ModTime().Before(ts.started)
}

func PathForMergedReport(reportName string, cliConfig types.CLIConfig) string {
	if cliConfig.OutputDir != "" && !filepath.IsAbs(reportName) {
		return filepath.Join(cliConfig.OutputDir, reportName)
	}
	return reportName
}

func FinalizeProfilesAndReportsForSuites(suites TestSuites, cliConfig types.CLIConfig, suiteConfig types.SuiteConfig, reporterConfig types.ReporterConfig, goFlagsConfig types.GoFlagsConfig) ([]string, error) {
	defer CleanupReportScratchDir()
	dropStaleOutputs(suites, cliConfig, reporterConfig, goFlagsConfig, false)
	messages, err := finalizeProfiles(suites, cliConfig, goFlagsConfig, nil)
	if err != nil {
		return messages, err
	}
	reportMessages, err := finalizeReports(suites, cliConfig, suiteConfig, reporterConfig, nil)
	return append(messages, reportMessages...), err
}

// FinalizeProfilesAndReportsForInterruptedSuites finalizes an interrupted run's reports and then its profiles.  Any error is a warning among the
// messages: an interrupted process may have left its profiles missing or unmergeable.
func FinalizeProfilesAndReportsForInterruptedSuites(suites TestSuites, cliConfig types.CLIConfig, suiteConfig types.SuiteConfig, reporterConfig types.ReporterConfig, goFlagsConfig types.GoFlagsConfig) []string {
	defer CleanupReportScratchDir()
	dropStaleOutputs(suites, cliConfig, reporterConfig, goFlagsConfig, true)
	messages := []string{}
	warn := func(err error) error {
		messages = append(messages, "after the interrupt: "+err.Error())
		return nil
	}
	reportMessages, _ := finalizeReports(suites, cliConfig, suiteConfig, reporterConfig, warn)
	messages = append(messages, reportMessages...)
	for idx := range suites {
		if suites[idx].deferredProfiles != nil {
			out := &strings.Builder{}
			suites[idx].deferredProfiles.merge(&suites[idx], out)
			if text := strings.Trim(out.String(), "\n"); text != "" {
				messages = append(messages, text)
			}
		}
	}
	profileMessages, _ := finalizeProfiles(suites, cliConfig, goFlagsConfig, warn)
	return append(messages, profileMessages...)
}

// finalizeProfiles merges the suites' profiles and copies their binaries.  With a warn func, it is told each error and carries on when warn
// returns nil, leaving out a coverprofile that is missing; without one, the first error ends it.
func finalizeProfiles(suites TestSuites, cliConfig types.CLIConfig, goFlagsConfig types.GoFlagsConfig, warn func(error) error) ([]string, error) {
	lenient := warn != nil
	if warn == nil {
		warn = func(err error) error { return err }
	}
	messages := []string{}
	suitesWithProfiles := suites.WithState(TestSuiteStatePassed, TestSuiteStateFailed).withProfiles() //anything else won't have actually run and generated a profile

	// merge cover profiles if need be
	if goFlagsConfig.Cover && !cliConfig.KeepSeparateCoverprofiles {
		coverMessage, err := mergeCoverProfiles(suitesWithProfiles, cliConfig, goFlagsConfig, warn, lenient)
		if err != nil {
			return messages, err
		}
		if coverMessage != "" {
			messages = append(messages, coverMessage)
		}
	}

	// copy binaries if need be
	for _, suite := range suitesWithProfiles {
		if goFlagsConfig.BinaryMustBePreserved() && cliConfig.OutputDir != "" {
			src := suite.PathToCompiledTest
			dst := filepath.Join(cliConfig.OutputDir, suite.assetPrefix()+".test")
			if suite.Precompiled {
				if err := CopyFile(src, dst); err != nil {
					if err = warn(err); err != nil {
						return messages, err
					}
				}
			} else {
				if err := moveBinary(src, dst); err != nil {
					if err = warn(err); err != nil {
						return messages, err
					}
				}
			}
		}
	}
	return messages, nil
}

func mergeCoverProfiles(suitesWithProfiles TestSuites, cliConfig types.CLIConfig, goFlagsConfig types.GoFlagsConfig, warn func(error) error, lenient bool) (string, error) {
	coverProfiles := []string{}
	missing := 0
	for _, suite := range suitesWithProfiles {
		if !suite.HasProgrammaticFocus {
			coverProfile := AbsPathForGeneratedAsset(goFlagsConfig.CoverProfile, suite, cliConfig, 0)
			if _, err := os.Stat(coverProfile); err != nil && warn(err) == nil {
				missing += 1
				continue
			}
			coverProfiles = append(coverProfiles, coverProfile)
		}
	}

	if len(coverProfiles) == 0 {
		// after an interrupt, suites may have left no profiles without being programmatically focused
		if missing > 0 || lenient && !suitesWithProfiles.AnyHaveProgrammaticFocus() {
			return "", nil
		}
		return "no composite coverage computed: all suites included programatically focused specs", nil
	}
	dst := goFlagsConfig.CoverProfile
	if cliConfig.OutputDir != "" {
		dst = filepath.Join(cliConfig.OutputDir, goFlagsConfig.CoverProfile)
	}
	err := MergeAndCleanupCoverProfiles(coverProfiles, dst)
	if err != nil {
		return "", warn(err)
	}
	coverage, err := GetCoverageFromCoverProfile(dst)
	if err != nil {
		return "", warn(err)
	}
	if coverage == 0 {
		return "composite coverage: [no statements]", nil
	} else if suitesWithProfiles.AnyHaveProgrammaticFocus() {
		return fmt.Sprintf("composite coverage: %.1f%% of statements however some suites did not contribute because they included programatically focused specs", coverage), nil
	}
	return fmt.Sprintf("composite coverage: %.1f%% of statements", coverage), nil
}

// finalizeReports writes the reports of the suites that could not write their own, and merges every suite's.  With a warn func, it is told
// each error and carries on when warn returns nil; without one, the first error ends it.
func finalizeReports(suites TestSuites, cliConfig types.CLIConfig, suiteConfig types.SuiteConfig, reporterConfig types.ReporterConfig, warn func(error) error) ([]string, error) {
	lenient := warn != nil
	if warn == nil {
		warn = func(err error) error { return err }
	}
	messages := []string{}
	type reportFormat struct {
		ReportName   string
		GenerateFunc func(types.Report, string) error
		MergeFunc    func([]string, string) ([]string, error)
	}
	reportFormats := []reportFormat{}
	if reporterConfig.JSONReport != "" {
		reportFormats = append(reportFormats, reportFormat{ReportName: reporterConfig.JSONReport, GenerateFunc: reporters.GenerateJSONReport, MergeFunc: reporters.MergeAndCleanupJSONReports})
	}
	if reporterConfig.GoJSONReport != "" {
		reportFormats = append(reportFormats, reportFormat{ReportName: reporterConfig.GoJSONReport, GenerateFunc: reporters.GenerateGoTestJSONReport, MergeFunc: reporters.MergeAndCleanupGoTestJSONReports})
	}
	if reporterConfig.JUnitReport != "" {
		reportFormats = append(reportFormats, reportFormat{ReportName: reporterConfig.JUnitReport, GenerateFunc: reporters.GenerateJUnitReport, MergeFunc: reporters.MergeAndCleanupJUnitReports})
	}
	if reporterConfig.TeamcityReport != "" {
		reportFormats = append(reportFormats, reportFormat{ReportName: reporterConfig.TeamcityReport, GenerateFunc: reporters.GenerateTeamcityReport, MergeFunc: reporters.MergeAndCleanupTeamcityReports})
	}

	// Generate reports for suites that failed to run
	reportableSuites := suites.ThatAreGinkgoSuites()
	for _, suite := range reportableSuites.WithState(TestSuiteStateFailedToCompile, TestSuiteStateFailedDueToTimeout, TestSuiteStateSkippedDueToPriorFailures, TestSuiteStateSkippedDueToEmptyCompilation, TestSuiteStateSkippedDueToInterrupt) {
		report := types.Report{
			SuitePath:      suite.AbsPath(),
			SuiteConfig:    suite.suiteConfigOr(suiteConfig),
			SuiteSucceeded: false,
		}
		switch suite.State {
		case TestSuiteStateFailedToCompile:
			report.SpecialSuiteFailureReasons = append(report.SpecialSuiteFailureReasons, suite.CompilationError.Error())
		case TestSuiteStateFailedDueToTimeout:
			report.SpecialSuiteFailureReasons = append(report.SpecialSuiteFailureReasons, TIMEOUT_ELAPSED_FAILURE_REASON)
		case TestSuiteStateSkippedDueToPriorFailures:
			report.SpecialSuiteFailureReasons = append(report.SpecialSuiteFailureReasons, PRIOR_FAILURES_FAILURE_REASON)
		case TestSuiteStateSkippedDueToInterrupt:
			report.SpecialSuiteFailureReasons = append(report.SpecialSuiteFailureReasons, INTERRUPTED_FAILURE_REASON)
		case TestSuiteStateSkippedDueToEmptyCompilation:
			report.SpecialSuiteFailureReasons = append(report.SpecialSuiteFailureReasons, EMPTY_SKIP_FAILURE_REASON)
			report.SuiteSucceeded = true
		}

		for _, format := range reportFormats {
			format.GenerateFunc(report, AbsPathForGeneratedReport(format.ReportName, suite, cliConfig))
		}
	}

	// A suite that could not run to the end may have written no report, or one that does not say why it failed
	for _, suite := range reportableSuites.WithState(TestSuiteStateFailed) {
		if suite.RunError == nil {
			continue
		}
		report := types.Report{
			SuitePath:                  suite.AbsPath(),
			SuiteConfig:                suite.suiteConfigOr(suiteConfig),
			SpecialSuiteFailureReasons: []string{suite.RunError.Error()},
		}
		for _, format := range reportFormats {
			format.GenerateFunc(report, AbsPathForGeneratedReport(format.ReportName, suite, cliConfig))
		}
	}

	// Process 1 is the only process that writes a suite's report files, so when it vanishes the CLI writes them
	for _, suite := range reportableSuites.WithState(TestSuiteStateFailed) {
		if suite.ReportOfVanishedPrimaryProc == nil {
			continue
		}
		for _, format := range reportFormats {
			format.GenerateFunc(*suite.ReportOfVanishedPrimaryProc, AbsPathForGeneratedReport(format.ReportName, suite, cliConfig))
		}
	}

	// After an interrupt the CLI may have killed a suite's process before it wrote its report
	if lenient {
		for _, suite := range reportableSuites.WithState(TestSuiteStateFailed) {
			if suite.started.IsZero() || suite.RunError != nil || suite.ReportOfVanishedPrimaryProc != nil {
				continue
			}
			report := types.Report{
				SuitePath:                  suite.AbsPath(),
				SuiteConfig:                suite.suiteConfigOr(suiteConfig),
				SpecialSuiteFailureReasons: []string{INTERRUPTED_FAILURE_REASON},
			}
			for _, format := range reportFormats {
				path := AbsPathForGeneratedReport(format.ReportName, suite, cliConfig)
				if !FileExists(path) {
					format.GenerateFunc(report, path)
				}
			}
		}
	}

	// Merge reports unless we've been asked to keep them separate
	if !cliConfig.KeepSeparateReports {
		for _, format := range reportFormats {
			reports := []string{}
			for _, suite := range reportableSuites {
				reports = append(reports, AbsPathForGeneratedReport(format.ReportName, suite, cliConfig))
			}
			mergeMessages, err := format.MergeFunc(reports, PathForMergedReport(format.ReportName, cliConfig))
			messages = append(messages, mergeMessages...)
			if err != nil {
				if err = warn(err); err != nil {
					return messages, err
				}
			}
		}
	}

	return messages, nil
}

// loads each profile, merges them, deletes them, stores them in destination
func MergeAndCleanupCoverProfiles(profiles []string, destination string) error {
	var merged []*cover.Profile
	for _, file := range profiles {
		parsedProfiles, err := cover.ParseProfiles(file)
		if err != nil {
			return err
		}
		os.Remove(file)
		for _, p := range parsedProfiles {
			merged = AddCoverProfile(merged, p)
		}
	}
	dst, err := os.OpenFile(destination, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0666)
	if err != nil {
		return err
	}
	defer dst.Close()
	err = DumpCoverProfiles(merged, dst)
	if err != nil {
		return err
	}
	return nil
}

func GetCoverageFromCoverProfile(profile string) (float64, error) {
	output, err := childOutput(exec.Command("go", "tool", "cover", "-func", profile), true)
	if err != nil {
		if coverage, parseErr := recordedStatementCoverage(profile); parseErr == nil {
			return coverage, nil
		}
		return 0, fmt.Errorf("Could not process Coverprofile %s: %s - %s", profile, err.Error(), string(output))
	}
	re := regexp.MustCompile(`total:\s*\(statements\)\s*(\d*\.\d*)\%`)
	matches := re.FindStringSubmatch(string(output))
	if matches == nil {
		return 0, fmt.Errorf("Could not parse Coverprofile to compute coverage percentage")
	}
	coverageString := matches[1]
	coverage, err := strconv.ParseFloat(coverageString, 64)
	if err != nil {
		return 0, fmt.Errorf("Could not parse Coverprofile to compute coverage percentage: %s", err.Error())
	}

	return coverage, nil
}

func recordedStatementCoverage(profile string) (float64, error) {
	profiles, err := cover.ParseProfiles(profile)
	if err != nil {
		return 0, err
	}
	var covered, total int64
	for _, file := range profiles {
		for _, block := range file.Blocks {
			total += int64(block.NumStmt)
			if block.Count > 0 {
				covered += int64(block.NumStmt)
			}
		}
	}
	if total == 0 {
		return 0, nil
	}
	return 100 * float64(covered) / float64(total), nil
}

func MergeProfiles(profilePaths []string, destination string) error {
	profiles := []*profile.Profile{}
	for _, profilePath := range profilePaths {
		proFile, err := os.Open(profilePath)
		if err != nil {
			return fmt.Errorf("Could not open profile: %s\n%s", profilePath, err.Error())
		}
		prof, err := profile.Parse(proFile)
		_ = proFile.Close()
		if err != nil {
			return fmt.Errorf("Could not parse profile: %s\n%s", profilePath, err.Error())
		}
		profiles = append(profiles, prof)
		os.Remove(profilePath)
	}

	mergedProfile, err := profile.Merge(profiles)
	if err != nil {
		return fmt.Errorf("Could not merge profiles:\n%s", err.Error())
	}

	outFile, err := os.Create(destination)
	if err != nil {
		return fmt.Errorf("Could not create merged profile %s:\n%s", destination, err.Error())
	}
	err = mergedProfile.Write(outFile)
	if err != nil {
		return fmt.Errorf("Could not write merged profile %s:\n%s", destination, err.Error())
	}
	err = outFile.Close()
	if err != nil {
		return fmt.Errorf("Could not close merged profile %s:\n%s", destination, err.Error())
	}

	return nil
}
