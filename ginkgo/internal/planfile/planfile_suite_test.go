package planfile_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestPlanfile(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Planfile Suite")
}
