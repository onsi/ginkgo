package watch

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

var goTestRegExp = regexp.MustCompile(`_test\.go$`)

type PackageHash struct {
	CodeModifiedTime time.Time
	TestModifiedTime time.Time
	Deleted          bool

	path        string
	codeHash    string
	testHash    string
	watchRegExp *regexp.Regexp
	lastChecked time.Time
}

func NewPackageHash(path string, watchRegExp *regexp.Regexp) *PackageHash {
	p := &PackageHash{
		path:        path,
		watchRegExp: watchRegExp,
		lastChecked: time.Now(),
	}

	p.codeHash, _, p.testHash, _, p.Deleted = p.computeHashes()

	return p
}

func (p *PackageHash) CheckForChanges() bool {
	checkedAt := time.Now()
	codeHash, codeModifiedTime, testHash, testModifiedTime, deleted := p.computeHashes()

	modified := false
	// Deleted is compared too, as --watch-regexp may leave the Go files out of the hash
	if p.codeHash != codeHash || p.Deleted != deleted {
		p.CodeModifiedTime = p.changeTime(codeModifiedTime)
		modified = true
	}
	if p.testHash != testHash {
		p.TestModifiedTime = p.changeTime(testModifiedTime)
		modified = true
	}

	p.codeHash = codeHash
	p.testHash = testHash
	p.Deleted = deleted
	p.lastChecked = checkedAt
	return modified
}

// changeTime returns the newest file's time, so that a suite which started after an edit doesn't run again for it.  A time that isn't between the
// last check and now counts as now: a file moved into place keeps an old time, and a removed file leaves none.
func (p *PackageHash) changeTime(newestFile time.Time) time.Time {
	now := time.Now()
	if newestFile.Before(p.lastChecked) || newestFile.After(now) {
		return now
	}
	return newestFile
}

// deleted is true when there is no Go code to import, even if the directory is still there
func (p *PackageHash) computeHashes() (codeHash string, codeModifiedTime time.Time, testHash string, testModifiedTime time.Time, deleted bool) {
	deleted = true
	entries, err := os.ReadDir(p.path)

	if err != nil {
		return
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			continue
		}

		if isHiddenFile(info) {
			continue
		}

		if goTestRegExp.MatchString(info.Name()) {
			testHash += p.hashForFileInfo(info)
			if info.ModTime().After(testModifiedTime) {
				testModifiedTime = info.ModTime()
			}
			continue
		}

		if strings.HasSuffix(info.Name(), ".go") {
			deleted = false
		}

		if p.watchRegExp.MatchString(info.Name()) {
			codeHash += p.hashForFileInfo(info)
			if info.ModTime().After(codeModifiedTime) {
				codeModifiedTime = info.ModTime()
			}
		}
	}

	testHash += codeHash
	if codeModifiedTime.After(testModifiedTime) {
		testModifiedTime = codeModifiedTime
	}

	return
}

func isHiddenFile(info os.FileInfo) bool {
	return strings.HasPrefix(info.Name(), ".") || strings.HasPrefix(info.Name(), "_")
}

func (p *PackageHash) hashForFileInfo(info os.FileInfo) string {
	return fmt.Sprintf("%s_%d_%d", info.Name(), info.Size(), info.ModTime().UnixNano())
}
