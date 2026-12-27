package internal

import (
	"context"
	"go/build"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/onsi/ginkgo/v2/types"
)

// BuildContextForTags applies the CLI's build tags, which override any tags in GOFLAGS.
func BuildContextForTags(tags string) build.Context {
	if tags == "" {
		tags = tagsFromGOFLAGS()
	}
	ctx := build.Default
	ctx.BuildTags = append(slices.Clone(ctx.BuildTags), strings.FieldsFunc(tags, func(r rune) bool {
		return strings.ContainsRune(", \t", r)
	})...)
	return ctx
}

// buildContextForBuildEnv asks the go command, in dir, for the build context that a plan's build-env gives it.  It reports false when go refuses.
// build.Default cannot say: it took GOOS, GOARCH, CGO_ENABLED and the goexperiment tags from the CLI's own environment when the CLI started.
func buildContextForBuildEnv(dir string, goFlagsConfig types.GoFlagsConfig, buildEnv BuildEnv) (build.Context, bool) {
	// a plan without build-env does not find packages guarded by the race, msan and asan tags, so one with it does not either
	goFlagsConfig.Race, goFlagsConfig.MSan, goFlagsConfig.ASan = false, false, false
	selectionFlags, err := fileSelectionFlags(goFlagsConfig)
	if err != nil {
		return build.Context{}, false
	}
	const format = `{{with context}}{{println .GOOS .GOARCH .CgoEnabled}}{{println (join .BuildTags " ")}}{{println (join .ToolTags " ")}}{{println (join .ReleaseTags " ")}}{{end}}`
	args := append(append([]string{"list"}, selectionFlags...), "-find", "-f", format, "unsafe")
	output, err := childOutput(buildEnv.command(context.Background(), dir, "go", args...), false)
	lines := strings.Split(string(output), "\n")
	platform := strings.Fields(lines[0])
	if err != nil || len(lines) < 4 || len(platform) != 3 {
		return build.Context{}, false
	}
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = platform[0], platform[1], platform[2] == "true"
	ctx.BuildTags, ctx.ToolTags, ctx.ReleaseTags = strings.Fields(lines[1]), strings.Fields(lines[2]), strings.Fields(lines[3])
	return ctx, true
}

// tagsFromGOFLAGS returns the build tags GOFLAGS sets, which go/build does not look at.
func tagsFromGOFLAGS() string {
	goflags, err := exec.Command("go", "env", "GOFLAGS").Output()
	if err != nil {
		goflags = []byte(os.Getenv("GOFLAGS"))
	}
	var tags string
	for flag := range strings.FieldsSeq(string(goflags)) {
		for _, prefix := range []string{"-tags=", "--tags="} {
			if value, ok := strings.CutPrefix(flag, prefix); ok {
				tags = value
			}
		}
	}
	return tags
}
