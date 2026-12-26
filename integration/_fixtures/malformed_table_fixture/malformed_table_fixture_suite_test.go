package malformed_table_fixture_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestMalformedTableFixture(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "MalformedTableFixture Suite")
}

var _ = DescribeTable("Malformed table...",
	Entry("one", 1),
	Entry("two", 2),
)
