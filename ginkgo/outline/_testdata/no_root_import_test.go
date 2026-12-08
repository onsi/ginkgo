package example_test

import (
	"github.com/onsi/ginkgo/v2/types"
)

var ginkgo = struct{ It func(string) bool }{}

var _ = ginkgo.It("is not a spec")

var _ = types.CodeLocation{}
