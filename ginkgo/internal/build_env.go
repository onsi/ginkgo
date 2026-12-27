package internal

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// BuildEnv holds what a plan's build-env adds, as KEY=VALUE pairs, to the environment of the go commands that find, describe and compile the plan's suites
type BuildEnv []string

func (env BuildEnv) command(ctx context.Context, dir string, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if len(env) > 0 {
		// cmd.Environ keeps PWD in step with cmd.Dir
		cmd.Env = append(cmd.Environ(), env...)
	}
	return cmd
}

// getenv is os.Getenv as those go commands see it
func (env BuildEnv) getenv(name string) string {
	for _, pair := range env {
		key, value, _ := strings.Cut(pair, "=")
		if key == name || runtime.GOOS == "windows" && strings.EqualFold(key, name) {
			return value
		}
	}
	return os.Getenv(name)
}
