//go:build !cgo

package plain_go_tests_cgo_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestWithoutCgo(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Without cgo Suite")
}
