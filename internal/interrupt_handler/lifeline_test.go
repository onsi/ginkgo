//go:build unix

package interrupt_handler_test

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
	. "github.com/onsi/gomega"
	"golang.org/x/sys/unix"
)

var _ = Describe("Lifeline", func() {
	var r, w *os.File

	BeforeEach(func() {
		var err error
		r, w, err = os.Pipe()
		Ω(err).ShouldNot(HaveOccurred())
		DeferCleanup(func() { r.Close(); w.Close() })
	})

	// announce hands the lifeline a descriptor of its own for the read end of the pipe, as exec does
	announce := func(id string) int {
		fd, err := syscall.Dup(int(r.Fd()))
		Ω(err).ShouldNot(HaveOccurred())
		DeferCleanup(os.Unsetenv, interrupt_handler.LIFELINE_FD_ENV)
		DeferCleanup(os.Unsetenv, interrupt_handler.LIFELINE_ID_ENV)
		os.Setenv(interrupt_handler.LIFELINE_FD_ENV, strconv.Itoa(fd))
		os.Setenv(interrupt_handler.LIFELINE_ID_ENV, id)
		return fd
	}

	Describe("telling that the CLI has exited", func() {
		It("is true once the CLI's end of the pipe closes, and not after an interrupt it announced or after the lifeline is closed by this process", func() {
			lifeline := interrupt_handler.FollowLifeline(r)
			interrupt_handler.SetTakenLifeline(lifeline)
			DeferCleanup(func() { interrupt_handler.SetTakenLifeline(nil) })
			Ω(interrupt_handler.CLIHasExited()).Should(BeFalse())

			w.Write([]byte{1})
			Eventually(lifeline.Count).Should(Equal(1))
			Ω(interrupt_handler.CLIHasExited()).Should(BeFalse(), "the CLI announced an interrupt, so it is there")

			w.Close()
			Eventually(interrupt_handler.CLIHasExited).Should(BeTrue())
		})

		It("is false when the CLI gave this process no lifeline", func() {
			interrupt_handler.SetTakenLifeline(nil)
			Ω(interrupt_handler.CLIHasExited()).Should(BeFalse())
		})
	})

	Describe("claiming the lifeline the CLI announced", func() {
		It("claims a descriptor whose device and inode match the announced ID, and hides it from the process's children", func() {
			id, err := interrupt_handler.LifelineID(r)
			Ω(err).ShouldNot(HaveOccurred())
			fd := announce(id)

			Ω(interrupt_handler.ClaimLifeline()).Should(Equal(fd))
			_, found := os.LookupEnv(interrupt_handler.LIFELINE_FD_ENV)
			Ω(found).Should(BeFalse())
			_, found = os.LookupEnv(interrupt_handler.LIFELINE_ID_ENV)
			Ω(found).Should(BeFalse())
			flags, err := fcntlGetFD(fd)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(flags & syscall.FD_CLOEXEC).Should(Equal(syscall.FD_CLOEXEC))

			lifeline := interrupt_handler.FollowDescriptor(fd, id)
			w.Write([]byte{1})
			Eventually(lifeline.Count).Should(Equal(1))
		})

		It("notes whether the announced ID says that only the CLI reads the process's stdout and stderr", func() {
			id, err := interrupt_handler.LifelineID(r)
			Ω(err).ShouldNot(HaveOccurred())
			fd := announce(id + interrupt_handler.LIFELINE_PIPES)
			claimed, pipes := interrupt_handler.ClaimLifelinePipes()
			Ω(claimed).Should(Equal(fd))
			Ω(pipes).Should(BeTrue())
			syscall.Close(fd)

			fd = announce(id)
			claimed, pipes = interrupt_handler.ClaimLifelinePipes()
			Ω(claimed).Should(Equal(fd))
			Ω(pipes).Should(BeFalse())
			syscall.Close(fd)
		})

		It("leaves alone a claimed descriptor that names another file by the time it is followed", func() {
			id, err := interrupt_handler.LifelineID(r)
			Ω(err).ShouldNot(HaveOccurred())
			fd := announce(id)
			Ω(interrupt_handler.ClaimLifeline()).Should(Equal(fd))

			other := make([]int, 2)
			Ω(syscall.Pipe(other)).Should(Succeed())
			defer syscall.Close(other[0])
			defer syscall.Close(other[1])
			Ω(unix.Dup2(other[0], fd)).Should(Succeed(), "the claimed descriptor is closed, and its number reused")
			defer syscall.Close(fd)
			syscall.Write(other[1], []byte{3})

			Ω(interrupt_handler.FollowDescriptor(fd, id)).Should(BeNil())
			Ω(syscall.Fstat(fd, &syscall.Stat_t{})).Should(Succeed(), "the descriptor is still open")
			flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFL, 0)
			Ω(errno).Should(BeZero())
			Ω(int(flags)&syscall.O_NONBLOCK).Should(BeZero(), "the descriptor still blocks")
			buf := make([]byte, 1)
			n, err := syscall.Read(fd, buf)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(buf[:n]).Should(Equal([]byte{3}), "the byte is still in the pipe: nothing else read it")
		})

		It("never reads a descriptor whose device and inode don't match", func() {
			other, otherW, err := os.Pipe()
			Ω(err).ShouldNot(HaveOccurred())
			defer other.Close()
			defer otherW.Close()
			id, err := interrupt_handler.LifelineID(other)
			Ω(err).ShouldNot(HaveOccurred())
			fd := announce(id)
			defer syscall.Close(fd)

			Ω(interrupt_handler.ClaimLifeline()).Should(Equal(-1))
			_, found := os.LookupEnv(interrupt_handler.LIFELINE_FD_ENV)
			Ω(found).Should(BeFalse())

			w.Write([]byte{2})
			buf := make([]byte, 1)
			r.SetReadDeadline(time.Now().Add(5 * time.Second))
			n, err := r.Read(buf)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(buf[:n]).Should(Equal([]byte{2}), "the byte is still in the pipe: nothing else read it")
		})

		It("ignores a malformed announcement", func() {
			announce("")
			os.Setenv(interrupt_handler.LIFELINE_FD_ENV, "not a number")
			os.Setenv(interrupt_handler.LIFELINE_ID_ENV, "1:2")
			Ω(interrupt_handler.ClaimLifeline()).Should(Equal(-1))
			Ω(interrupt_handler.ClaimLifeline()).Should(Equal(-1), "with no announcement at all")
		})
	})

	Describe("the count", func() {
		var lifeline *interrupt_handler.Lifeline
		BeforeEach(func() {
			lifeline = interrupt_handler.FollowLifeline(r)
		})

		It("is the largest count the CLI wrote, and never goes down", func() {
			Consistently(lifeline.Count, 100*time.Millisecond).Should(Equal(0))
			w.Write([]byte{2})
			Eventually(lifeline.Count).Should(Equal(2))
			w.Write([]byte{1})
			Consistently(lifeline.Count, 100*time.Millisecond).Should(Equal(2))
			w.Write([]byte{9})
			Eventually(lifeline.Count).Should(Equal(3), "three is the most there is")
			w.Close()
			Consistently(lifeline.Count, 100*time.Millisecond).Should(Equal(3))
		})

		It("counts the end of the pipe as one interrupt", func() {
			w.Close()
			Eventually(lifeline.Count).Should(Equal(1))
			Ω(lifeline.SIGTERM()).Should(BeFalse())
		})

		It("reads the high bit of the byte that first raises the count as whether the CLI's first interrupt was a SIGTERM", func() {
			w.Write([]byte{0x81})
			Eventually(lifeline.Count).Should(Equal(1))
			Ω(lifeline.SIGTERM()).Should(BeTrue())
			w.Write([]byte{0x02})
			Eventually(lifeline.Count).Should(Equal(2))
			Ω(lifeline.SIGTERM()).Should(BeTrue(), "the first interrupt names the signal")
			w.Write([]byte{0x89})
			Eventually(lifeline.Count).Should(Equal(3))
		})

		It("reads a byte without the high bit as a first interrupt that was no SIGTERM", func() {
			w.Write([]byte{0x01})
			Eventually(lifeline.Count).Should(Equal(1))
			w.Write([]byte{0x82})
			Eventually(lifeline.Count).Should(Equal(2))
			Ω(lifeline.SIGTERM()).Should(BeFalse())
		})
	})

	Describe("the CLI's announcement", func() {
		It("is the level, with the high bit set when the first interrupt was a SIGTERM", func() {
			Ω(interrupt_handler.LifelineAnnouncement(interrupt_handler.InterruptLevelCleanupAndReport, syscall.SIGTERM)).Should(Equal(byte(0x81)))
			Ω(interrupt_handler.LifelineAnnouncement(interrupt_handler.InterruptLevelBailOut, syscall.SIGTERM)).Should(Equal(byte(0x83)))
			Ω(interrupt_handler.LifelineAnnouncement(interrupt_handler.InterruptLevelCleanupAndReport, os.Interrupt)).Should(Equal(byte(0x01)))
			Ω(interrupt_handler.LifelineAnnouncement(interrupt_handler.InterruptLevelReportOnly, nil)).Should(Equal(byte(0x02)))
		})
	})

	Describe("the goroutine that reads the lifeline", func() {
		It("is created by interrupt_handler.follow, the creator that Gomega's gleak standard filters match", func() {
			creators := func() []string {
				buf := make([]byte, 1<<20)
				var found []string
				for _, goroutine := range strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
					if !strings.Contains(goroutine, "(*Lifeline).follow(") {
						continue
					}
					for _, line := range strings.Split(goroutine, "\n") {
						if creator, ok := strings.CutPrefix(line, "created by "); ok {
							creator, _, _ = strings.Cut(creator, " in goroutine ")
							found = append(found, creator)
						}
					}
				}
				return found
			}
			interrupt_handler.FollowLifeline(r)
			Eventually(creators).Should(ContainElement("github.com/onsi/ginkgo/v2/internal/interrupt_handler.follow"))
			Ω(creators()).Should(HaveEach("github.com/onsi/ginkgo/v2/internal/interrupt_handler.follow"))
		})
	})

	Describe("stopping the handler", func() {
		It("closes the lifeline once stopped, which is no interrupt, and stops reading it", func() {
			fd, err := syscall.Dup(int(r.Fd()))
			Ω(err).ShouldNot(HaveOccurred())
			id, err := interrupt_handler.LifelineID(r)
			Ω(err).ShouldNot(HaveOccurred())
			followers := func() int {
				buf := make([]byte, 1<<20)
				return strings.Count(string(buf[:runtime.Stack(buf, true)]), "(*Lifeline).follow(")
			}
			// other specs' lifelines may still be followed, so this counts against what was there before
			before := followers()
			own := interrupt_handler.FollowDescriptor(fd, id)
			Eventually(followers).Should(BeNumerically(">", 0))
			stopped := interrupt_handler.NewInterruptHandlerWithLifeline(nil, own, syscall.SIGUSR2)
			stopped.Stop()
			Eventually(func() error { return syscall.Fstat(fd, &syscall.Stat_t{}) }).Should(MatchError(syscall.EBADF))
			Eventually(followers).Should(BeNumerically("<=", before))
			Ω(own.Count()).Should(Equal(0))
		})
	})

	Describe("an interrupt handler that follows a lifeline", func() {
		var handler *interrupt_handler.InterruptHandler
		var lifeline *interrupt_handler.Lifeline
		signal := func() { syscall.Kill(syscall.Getpid(), syscall.SIGUSR2) }
		BeforeEach(func() {
			lifeline = interrupt_handler.FollowLifeline(r)
			handler = interrupt_handler.NewInterruptHandlerWithLifeline(nil, lifeline, syscall.SIGUSR2)
			DeferCleanup(handler.Stop)
		})

		level := func() interrupt_handler.InterruptLevel { return handler.Status().Level }

		It("is interrupted by the CLI's count", func() {
			status := handler.Status()
			w.Write([]byte{1})
			Eventually(status.Channel).Should(BeClosed())
			status = handler.Status()
			Ω(status.Level).Should(Equal(interrupt_handler.InterruptLevelCleanupAndReport))
			Ω(status.Cause).Should(Equal(interrupt_handler.InterruptCauseSignal))
			Ω(status.Message()).Should(Equal("Interrupted by User"))
			Ω(handler.FirstSignal()).Should(BeNil(), "the handler received no signal of its own")
		})

		It("says it was interrupted by SIGTERM when the CLI's first interrupt was a SIGTERM", func() {
			status := handler.Status()
			w.Write([]byte{interrupt_handler.LifelineAnnouncement(interrupt_handler.InterruptLevelCleanupAndReport, syscall.SIGTERM)})
			Eventually(status.Channel).Should(BeClosed())
			status = handler.Status()
			Ω(status.Level).Should(Equal(interrupt_handler.InterruptLevelCleanupAndReport))
			Ω(status.Cause).Should(Equal(interrupt_handler.InterruptCauseSignal))
			Ω(status.Message()).Should(Equal("Interrupted by SIGTERM"))

			w.Write([]byte{interrupt_handler.LifelineAnnouncement(interrupt_handler.InterruptLevelReportOnly, syscall.SIGTERM)})
			Eventually(status.Channel).Should(BeClosed())
			Ω(handler.Status().Message()).Should(Equal("Interrupted by SIGTERM"))

			status = handler.Status()
			signal()
			Consistently(status.Channel, 200*time.Millisecond).ShouldNot(BeClosed())
			Ω(handler.Status().Message()).Should(Equal("Interrupted by SIGTERM"), "a later signal of its own doesn't rename the first interrupt")
			w.Write([]byte{0x03})
			Eventually(status.Channel).Should(BeClosed())
			Ω(level()).Should(Equal(interrupt_handler.InterruptLevelBailOut))
			Ω(handler.Status().Message()).Should(Equal("Interrupted by SIGTERM"))
		})

		It("says it was interrupted by the user when the CLI's first interrupt was a SIGINT", func() {
			status := handler.Status()
			w.Write([]byte{interrupt_handler.LifelineAnnouncement(interrupt_handler.InterruptLevelCleanupAndReport, os.Interrupt)})
			Eventually(status.Channel).Should(BeClosed())
			status = handler.Status()
			Ω(status.Level).Should(Equal(interrupt_handler.InterruptLevelCleanupAndReport))
			Ω(status.Message()).Should(Equal("Interrupted by User"))
		})

		It("names its own first signal when that came before the CLI's SIGTERM, so that one ^C that reaches both counts once and keeps its name", func() {
			signal()
			Eventually(level).Should(Equal(interrupt_handler.InterruptLevelCleanupAndReport))
			status := handler.Status()
			w.Write([]byte{interrupt_handler.LifelineAnnouncement(interrupt_handler.InterruptLevelCleanupAndReport, syscall.SIGTERM)})
			Consistently(status.Channel, 200*time.Millisecond).ShouldNot(BeClosed())
			Ω(handler.Status().Message()).Should(Equal("Interrupted by User"))
		})

		It("takes the larger of its own signals and the CLI's count, so that one ^C that reaches both counts once", func() {
			signal()
			Eventually(level).Should(Equal(interrupt_handler.InterruptLevelCleanupAndReport))
			Ω(handler.FirstSignal()).Should(Equal(syscall.SIGUSR2))
			status := handler.Status()
			w.Write([]byte{1})
			Consistently(status.Channel, 200*time.Millisecond).ShouldNot(BeClosed())

			w.Write([]byte{2})
			Eventually(status.Channel).Should(BeClosed())
			Ω(level()).Should(Equal(interrupt_handler.InterruptLevelReportOnly))

			status = handler.Status()
			signal()
			Consistently(status.Channel, 200*time.Millisecond).ShouldNot(BeClosed(), "its second signal is the CLI's second interrupt")
			signal()
			Eventually(status.Channel).Should(BeClosed())
			Ω(level()).Should(Equal(interrupt_handler.InterruptLevelBailOut))
		})

		It("counts the end of the pipe as one interrupt", func() {
			w.Close()
			Eventually(level).Should(Equal(interrupt_handler.InterruptLevelCleanupAndReport))
			Ω(handler.Status().Message()).Should(Equal("Interrupted by User"))
			signal()
			Eventually(level).Should(Equal(interrupt_handler.InterruptLevelCleanupAndReport))
			Consistently(level, 200*time.Millisecond).Should(Equal(interrupt_handler.InterruptLevelCleanupAndReport))
		})

		It("starts at the CLI's count", func() {
			w.Write([]byte{2})
			Eventually(lifeline.Count).Should(Equal(2))
			fresh := interrupt_handler.NewInterruptHandlerWithLifeline(nil, lifeline, syscall.SIGUSR2)
			defer fresh.Stop()
			Ω(fresh.Status().Level).Should(Equal(interrupt_handler.InterruptLevelReportOnly))
			Ω(fresh.Status().Message()).Should(Equal("Interrupted by User"))
		})

		It("starts with the name of the CLI's first interrupt", func() {
			w.Write([]byte{interrupt_handler.LifelineAnnouncement(interrupt_handler.InterruptLevelCleanupAndReport, syscall.SIGTERM)})
			Eventually(lifeline.Count).Should(Equal(1))
			fresh := interrupt_handler.NewInterruptHandlerWithLifeline(nil, lifeline, syscall.SIGUSR2)
			defer fresh.Stop()
			Ω(fresh.Status().Message()).Should(Equal("Interrupted by SIGTERM"))
		})

		It("never lowers its level", func() {
			w.Write([]byte{2})
			Eventually(level).Should(Equal(interrupt_handler.InterruptLevelReportOnly))
			w.Write([]byte{1})
			w.Close()
			Consistently(level, 200*time.Millisecond).Should(Equal(interrupt_handler.InterruptLevelReportOnly))
		})
	})
})

func fcntlGetFD(fd int) (int, error) {
	flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0)
	if errno != 0 {
		return 0, fmt.Errorf("fcntl: %w", errno)
	}
	return int(flags), nil
}
