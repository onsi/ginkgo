package internal

import (
	"os"
	"path/filepath"
	"strconv"

	"github.com/onsi/ginkgo/v2/internal/focusfailures"
	"github.com/onsi/ginkgo/v2/types"
)

// ResolveFocusFailures makes the --focus-failures path absolute, since each suite runs in its own directory, and checks that the report can be read.
func ResolveFocusFailures(suiteConfig *types.SuiteConfig) error {
	if suiteConfig.FocusFailures == "" {
		return nil
	}
	path, err := filepath.Abs(suiteConfig.FocusFailures)
	if err != nil {
		return err
	}
	suiteConfig.FocusFailures = path
	_, err = focusfailures.ReadReport(path)
	return err
}

// SnapshotFocusFailures points the configs at copies of their resolved --focus-failures reports, which a plan's earlier suites may overwrite
// before its later suites read them.  remove deletes the copies.
func SnapshotFocusFailures(suiteConfigs ...*types.SuiteConfig) (remove func(), err error) {
	dir := ""
	remove = func() {
		if dir != "" {
			os.RemoveAll(dir)
		}
	}
	snapshots := map[string]string{}
	for _, suiteConfig := range suiteConfigs {
		path := suiteConfig.FocusFailures
		if path == "" {
			continue
		}
		if snapshot, ok := snapshots[path]; ok {
			suiteConfig.FocusFailures = snapshot
			continue
		}
		if dir == "" {
			if dir, err = os.MkdirTemp("", "ginkgo-focus-failures-"); err != nil {
				return remove, err
			}
		}
		snapshot := filepath.Join(dir, strconv.Itoa(len(snapshots)), filepath.Base(path))
		if err = os.Mkdir(filepath.Dir(snapshot), 0o700); err != nil {
			return remove, err
		}
		if err = CopyFile(path, snapshot); err != nil {
			return remove, err
		}
		snapshots[path] = snapshot
		suiteConfig.FocusFailures = snapshot
	}
	return remove, nil
}
