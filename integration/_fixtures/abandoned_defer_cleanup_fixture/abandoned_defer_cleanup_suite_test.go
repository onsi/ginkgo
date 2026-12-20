package abandoned_defer_cleanup_test

import (
	"os"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestAbandonedDeferCleanup(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "AbandonedDeferCleanup Suite")
}

var release, lateCleanupRan = make(chan struct{}), make(chan struct{})

var _ = SynchronizedBeforeSuite(func() []byte {
	DeferCleanup(os.WriteFile, "early-cleanup-ran", []byte("ran"), os.FileMode(0666))
	DeferCleanup(func() {
		close(release)
		select {
		case <-lateCleanupRan:
		case <-time.After(10 * time.Second):
		}
	})
	Ω(os.WriteFile("blocking", []byte("blocking"), 0666)).Should(Succeed())
	<-release
	DeferCleanup(os.WriteFile, "late-cleanup-ran", []byte("ran"), os.FileMode(0666))
	close(lateCleanupRan)
	return nil
}, func(_ []byte) {})

var _ = It("never runs", func() {})
