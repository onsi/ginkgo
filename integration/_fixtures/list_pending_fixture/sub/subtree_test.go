package sub_test

import . "github.com/onsi/ginkgo/v2"

var _ = DescribeTableSubtree("tax", func() {
	It("calculates", func() {})
	PIt("has no filing", func() {})
},
	PEntry("disabled account"),
	Entry("active account"),
)
