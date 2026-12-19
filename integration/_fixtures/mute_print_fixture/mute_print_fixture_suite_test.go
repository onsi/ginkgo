package mute_print_fixture_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestMutePrintFixture(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "MutePrintFixture Suite")
}
