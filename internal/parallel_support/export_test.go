package parallel_support

import "github.com/onsi/ginkgo/v2/types"

var NewServerHandler = newServerHandler

func HandlerForServer(server Server) *ServerHandler {
	switch server := server.(type) {
	case *RPCServer:
		return server.handler
	case *httpServer:
		return server.handler
	}
	return nil
}

// RunningOn is what the server believes proc is in the middle of
func (handler *ServerHandler) RunningOn(proc int) *SpecWillRun {
	handler.lock.Lock()
	defer handler.lock.Unlock()
	return handler.procs[proc-1].inFlight
}

func DidRunReport(proc int) types.SpecReport {
	return types.SpecReport{ParallelProcess: proc}
}
