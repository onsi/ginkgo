package test_helpers

import (
	"io"
	"sync"

	"github.com/onsi/ginkgo/v2/internal"
)

type FakeOutputInterceptor struct {
	intercepting      bool
	forwardingWriter  io.Writer
	interceptedOutput string
	limit             int
	lock              *sync.Mutex
}

func NewFakeOutputInterceptor() *FakeOutputInterceptor {
	return &FakeOutputInterceptor{
		lock:             &sync.Mutex{},
		forwardingWriter: io.Discard,
	}
}

func (interceptor *FakeOutputInterceptor) AppendInterceptedOutput(s string) {
	interceptor.lock.Lock()
	defer interceptor.lock.Unlock()
	interceptor.interceptedOutput += s
	interceptor.forwardingWriter.Write([]byte(s))
}

func (interceptor *FakeOutputInterceptor) StartInterceptingOutput() {
	interceptor.StartInterceptingOutputAndForwardTo(io.Discard)
}

func (interceptor *FakeOutputInterceptor) StartInterceptingOutputAndForwardTo(w io.Writer) {
	interceptor.lock.Lock()
	defer interceptor.lock.Unlock()
	interceptor.forwardingWriter = w
	interceptor.intercepting = true
	interceptor.interceptedOutput = ""
}

func (interceptor *FakeOutputInterceptor) PauseIntercepting() {
	interceptor.lock.Lock()
	defer interceptor.lock.Unlock()
	interceptor.intercepting = false
}

func (interceptor *FakeOutputInterceptor) ResumeIntercepting() {
	interceptor.lock.Lock()
	defer interceptor.lock.Unlock()
	interceptor.intercepting = true
}

func (interceptor *FakeOutputInterceptor) StopInterceptingAndReturnOutput() *internal.BoundedBuffer {
	interceptor.lock.Lock()
	defer interceptor.lock.Unlock()
	interceptor.intercepting = false
	output := internal.NewBoundedBuffer(interceptor.limit)
	output.WriteString(interceptor.interceptedOutput)
	return output
}

func (interceptor *FakeOutputInterceptor) SetOutputCaptureLimit(limit int) {
	interceptor.lock.Lock()
	defer interceptor.lock.Unlock()
	interceptor.limit = limit
}

func (interceptor *FakeOutputInterceptor) Shutdown() {
}
