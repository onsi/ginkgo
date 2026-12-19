package mute_print_fixture_test

import (
	"fmt"

	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("MutePrintFixture", func() {
	It("prints lines that look like the testing package's", func() {
		fmt.Println("a spec writes to stdout")
		fmt.Println("=== RUN   not a test name")
		fmt.Println("  --- PASS: TestIndented (0.00s)")
		fmt.Println("coverage: whatever")
		fmt.Print("a partial line, then ")
		fmt.Println("the rest of it")
	})
})
