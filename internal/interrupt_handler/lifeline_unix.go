//go:build unix

package interrupt_handler

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// LifelineID names the pipe end f by its device and inode, so that the process it is handed to can tell it from any other descriptor
func LifelineID(f *os.File) (string, error) {
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", fmt.Errorf("no device and inode for %s", f.Name())
	}
	return fmt.Sprintf("%d:%d", uint64(stat.Dev), uint64(stat.Ino)), nil
}

// claimLifeline finds the descriptor the CLI announced, makes sure it is the CLI's, and hides it from the processes this one starts
func claimLifeline() (int, string, bool) {
	fdValue, id := os.Getenv(LIFELINE_FD_ENV), os.Getenv(LIFELINE_ID_ENV)
	os.Unsetenv(LIFELINE_FD_ENV)
	os.Unsetenv(LIFELINE_ID_ENV)
	id, pipes := strings.CutSuffix(id, LIFELINE_PIPES)
	if fdValue == "" || id == "" {
		return -1, "", false
	}
	fd, err := strconv.Atoi(fdValue)
	if err != nil || fd < 3 {
		return -1, "", false
	}
	// a wrapper between the CLI and this process may have closed the CLI's descriptor and handed on another in its place
	if !descriptorIs(fd, id) {
		return -1, "", false
	}
	syscall.CloseOnExec(fd)
	return fd, id, pipes
}

func descriptorIs(fd int, id string) bool {
	var stat syscall.Stat_t
	return syscall.Fstat(fd, &stat) == nil && fmt.Sprintf("%d:%d", uint64(stat.Dev), uint64(stat.Ino)) == id
}

func followDescriptor(fd int, id string) *Lifeline {
	// code that runs before RunSpecs, such as a TestMain, may have closed the lifeline and opened another file that took its number
	if !descriptorIs(fd, id) {
		return nil
	}
	// os.NewFile registers only a non-blocking descriptor with the poller, which lets close interrupt a pending read
	syscall.SetNonblock(fd, true)
	return follow(os.NewFile(uintptr(fd), "ginkgo-lifeline"))
}
