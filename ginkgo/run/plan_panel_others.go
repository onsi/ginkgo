//go:build !(freebsd || openbsd || netbsd || dragonfly || darwin || linux || solaris)

package run

import "os"

// terminalSize never finds a terminal here, so plans never draw a panel: the Windows console needs its own way to move the cursor.
func terminalSize(f *os.File) (int, int, bool) {
	return 0, 0, false
}
