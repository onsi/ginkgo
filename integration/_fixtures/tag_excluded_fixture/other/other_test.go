//go:build other_tag

package other_test

import (
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("Other", func() {
	It("runs", Label("excluded"), func() {})
})
