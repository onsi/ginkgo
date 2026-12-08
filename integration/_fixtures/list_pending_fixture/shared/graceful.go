package shared

import . "github.com/onsi/ginkgo/v2"

func Graceful() {
	Describe("graceful shutdown", func() {
		PIt("drains connections")
		DescribeTable("signals", func(signal string) {},
			Entry("SIGTERM", "TERM"),
			PEntry("SIGUSR1", "USR1"),
		)
	})
}
