package example_test

import (
	. "github.com/onsi/ginkgo/v2"
)

type G[T any] struct{}
type H[A, B any] struct{}
type holder struct {
	It      func(string)
	Pending string
}

func (r G[It]) receiverTypeParameter() {
	It("a receiver type parameter is not a spec")
}

func (r *H[A, Describe]) receiverTypeParameters() {
	Describe("a receiver type parameter of a pointer receiver is not a container")
}

func (Context holder) receiver() {
	Context("a receiver is not a container")
}

func namedResult() (It func(string)) {
	It("a named result is not a spec")
	return
}

func typeParameter[Describe any]() {
	Describe("a function type parameter is not a container")
}

var _ = Describe("ScopeKinds", func() {
	It("starts with a real spec", func() {})

	if It := namedResult; It != nil {
		It()
	} else {
		It()
	}
	It("an if initializer ends with the if", func() {})

	switch Describe := namedResult; {
	case Describe != nil:
		Describe()
	}
	Describe("a switch initializer ends with the switch", func() {})

	var value any
	switch It := value.(type) {
	case func(string):
		It("a type switch binding is not a spec")
	}
	It("a type switch binding ends with the switch", func() {})

	var channel chan func(string)
	select {
	case It := <-channel:
		It("a select binding is not a spec")
	default:
		It("a select default clause sees the real spec", func() {})
	}

	Context("a label is not a declaration", func() {
	Describe:
		for {
			break Describe
		}
		It("is a real spec after the label", func() {})
	})

	Context("struct fields and composite literal keys are not declarations", func() {
		h := holder{It: nil, Pending: "x"}
		_ = h.It
		type local struct{ Describe int }
		_ = local{Describe: 1}
		It("is a real spec after them", func() {})
		DescribeTable("table", func(s string) {},
			Entry("pending decorator", Pending),
		)
	})

	Context("closures", func() {
		func(Context func(string)) {
			Context("a closure parameter is not a container")
		}(nil)
		func() {
			It := namedResult
			It()
		}()
		It("is a real spec after the closures", func() {})
	})
})
