package data_race_fixture_test

import (
	"fmt"
	"os"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestDataRaceFixture(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "DataRaceFixture Suite")
}

func race() {
	x := 0
	done := make(chan struct{})
	go func() {
		x++
		close(done)
	}()
	x++
	<-done
}

var _ = Describe("data races", func() {
	if os.Getenv("RACE_IN_TREE") != "" {
		race()
		It("runs after a race in its container", func() {})
		return
	}

	if os.Getenv("PRINT_WARNING") != "" {
		It("prints the race detector's warning", func() {
			fmt.Println("WARNING: DATA RACE")
			Expect(os.Getenv("PRINT_WARNING")).NotTo(Equal("and fail"))
		})
		return
	}

	It("races", func() { race() })
	It("does not race", func() {})
})
