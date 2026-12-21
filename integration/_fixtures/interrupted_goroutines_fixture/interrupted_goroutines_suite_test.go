package interrupted_goroutines_test

import (
	"os"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestInterruptedGoroutines(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "InterruptedGoroutines Suite")
}

var _ = It("starts a goroutine of its own and waits to be interrupted", func(ctx SpecContext) {
	go waitForever()
	Ω(os.WriteFile("blocking", []byte("blocking"), 0666)).Should(Succeed())
	<-ctx.Done()
})

func waitForever() {
	<-make(chan struct{})
}
