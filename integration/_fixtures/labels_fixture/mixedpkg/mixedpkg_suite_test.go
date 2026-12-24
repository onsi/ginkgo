package mixedpkg_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestMixedpkg(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Mixedpkg Suite")
}
