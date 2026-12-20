//go:build freebsd || openbsd || netbsd || dragonfly || darwin || linux || solaris

package run

import (
	"os"

	"golang.org/x/sys/unix"
)

// terminalSize is the width and height of the terminal f is, and whether f is a terminal at all
func terminalSize(f *os.File) (int, int, bool) {
	size, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return 0, 0, false
	}
	return int(size.Col), int(size.Row), true
}
