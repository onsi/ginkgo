//go:build !windows

package lifeline_reuse_test

import (
	"fmt"
	"os"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// TestMain closes the lifeline the CLI handed it on fd 3 and puts a pipe holding a byte that would read as a third interrupt in its place.  It fails
// the suite if Ginkgo then read that pipe, made it non-blocking or closed it.
func TestMain(m *testing.M) {
	if err := syscall.Fstat(3, &syscall.Stat_t{}); err != nil {
		fmt.Println("the CLI handed this process no lifeline on fd 3")
		os.Exit(1)
	}
	syscall.Close(3)
	p := make([]int, 2)
	if err := syscall.Pipe(p); err != nil {
		panic(err)
	}
	if p[0] != 3 {
		if err := unix.Dup2(p[0], 3); err != nil {
			panic(err)
		}
		syscall.Close(p[0])
	}
	var pipe syscall.Stat_t
	syscall.Fstat(3, &pipe)
	syscall.Write(p[1], []byte{3})

	code := m.Run()

	var now syscall.Stat_t
	if syscall.Fstat(3, &now) != nil || now.Dev != pipe.Dev || now.Ino != pipe.Ino {
		fmt.Println("fd 3 was closed")
		os.Exit(1)
	}
	if flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, 3, syscall.F_GETFL, 0); errno != 0 || flags&syscall.O_NONBLOCK != 0 {
		fmt.Println("fd 3 was made non-blocking")
		code = 1
	}
	buf := make([]byte, 1)
	if n, _ := syscall.Read(3, buf); n != 1 || buf[0] != 3 {
		fmt.Println("the byte on fd 3 was read")
		code = 1
	}
	os.Exit(code)
}

func TestLifelineReuse(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Lifeline Reuse Suite")
}

var _ = It("is not interrupted", func(ctx SpecContext) {
	select {
	case <-ctx.Done():
		Fail("interrupted")
	case <-time.After(time.Second):
	}
})
