package unfocus_fixture_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"testing"
)

func TestUnfocus_fixture(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Unfocus_fixture Suite")
}
