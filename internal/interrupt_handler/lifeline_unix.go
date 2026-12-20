//go:build unix

package interrupt_handler

import (
	"fmt"
	"os"
	"strconv"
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
func claimLifeline() int {
	fdValue, id := os.Getenv(LIFELINE_FD_ENV), os.Getenv(LIFELINE_ID_ENV)
	os.Unsetenv(LIFELINE_FD_ENV)
	os.Unsetenv(LIFELINE_ID_ENV)
	if fdValue == "" || id == "" {
		return -1
	}
	fd, err := strconv.Atoi(fdValue)
	if err != nil || fd < 3 {
		return -1
	}
	// a wrapper between the CLI and this process may have closed the CLI's descriptor and handed on another in its place
	var stat syscall.Stat_t
	if syscall.Fstat(fd, &stat) != nil || fmt.Sprintf("%d:%d", uint64(stat.Dev), uint64(stat.Ino)) != id {
		return -1
	}
	syscall.CloseOnExec(fd)
	return fd
}

func followDescriptor(fd int) *Lifeline {
	// os.NewFile registers only a non-blocking descriptor with the poller, which lets close interrupt a pending read
	syscall.SetNonblock(fd, true)
	return follow(os.NewFile(uintptr(fd), "ginkgo-lifeline"))
}
