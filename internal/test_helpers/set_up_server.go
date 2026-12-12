package test_helpers

import (
	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/internal/parallel_support"
	"github.com/onsi/ginkgo/v2/reporters"
	. "github.com/onsi/gomega"
)

func SetUpServerAndClient(numProcs int) (parallel_support.Server, parallel_support.Client) {
	server, err := parallel_support.NewServer(numProcs, reporters.NoopReporter{})
	Ω(err).ShouldNot(HaveOccurred())
	server.Start()
	client := parallel_support.NewClient(server.Address())
	Eventually(client.Connect).Should(BeTrue())

	DeferCleanup(server.Close)
	DeferCleanup(client.Close)

	return server, client
}
