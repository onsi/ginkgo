package fakelib

type Cleaner interface {
	Cleanup(func())
}

type Controller struct{}

// NewController registers a cleanup on t, the way gomock.NewController does.
func NewController(t Cleaner) *Controller {
	t.Cleanup(func() {})
	return &Controller{}
}
