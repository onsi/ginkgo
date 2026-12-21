package internal

import (
	"fmt"
	"sync"

	"github.com/onsi/ginkgo/v2/types"
)

type Failer struct {
	lock    *sync.Mutex
	failure types.Failure
	state   types.SpecState

	diverted             map[uint64]*divertedOutcome
	divertedWithChildren int
}

type divertedOutcome struct {
	state        types.SpecState
	failure      types.Failure
	withChildren bool
	onAbandoned  func(types.SpecState, types.Failure)
}

func NewFailer() *Failer {
	return &Failer{
		lock:  &sync.Mutex{},
		state: types.SpecStatePassed,
	}
}

func (f *Failer) GetState() types.SpecState {
	f.lock.Lock()
	defer f.lock.Unlock()
	return f.state
}

func (f *Failer) GetFailure() types.Failure {
	f.lock.Lock()
	defer f.lock.Unlock()
	return f.failure
}

func (f *Failer) Panic(location types.CodeLocation, forwardedPanic any) {
	f.record(types.SpecStatePanicked, types.Failure{
		Message:        "Test Panicked",
		Location:       location,
		ForwardedPanic: fmt.Sprintf("%v", forwardedPanic),
	})
}

func (f *Failer) Fail(message string, location types.CodeLocation) {
	f.record(types.SpecStateFailed, types.Failure{Message: message, Location: location})
}

func (f *Failer) Skip(message string, location types.CodeLocation) {
	f.record(types.SpecStateSkipped, types.Failure{Message: message, Location: location})
}

func (f *Failer) AbortSuite(message string, location types.CodeLocation) {
	f.record(types.SpecStateAborted, types.Failure{Message: message, Location: location})
}

func (f *Failer) record(state types.SpecState, failure types.Failure) {
	f.lock.Lock()
	outcome, diverted := f.divertedOutcomeOfCaller()
	if !diverted {
		if f.state == types.SpecStatePassed {
			f.state, f.failure = state, failure
		}
		f.lock.Unlock()
		return
	}
	var onAbandoned func(types.SpecState, types.Failure)
	if outcome.state == types.SpecStatePassed && (outcome.onAbandoned == nil || state != types.SpecStateSkipped) {
		outcome.state, outcome.failure = state, failure
		onAbandoned = outcome.onAbandoned
	}
	f.lock.Unlock()
	if onAbandoned != nil {
		onAbandoned(state, failure)
	}
}

func (f *Failer) Drain() (types.SpecState, types.Failure) {
	f.lock.Lock()
	defer f.lock.Unlock()

	if outcome, ok := f.divertedOutcomeOfCaller(); ok {
		state, failure := outcome.state, outcome.failure
		outcome.state, outcome.failure = types.SpecStatePassed, types.Failure{}
		return state, failure
	}

	failure := f.failure
	outcome := f.state

	f.state = types.SpecStatePassed
	f.failure = types.Failure{}

	return outcome, failure
}

func (f *Failer) drainNode() (types.SpecState, types.Failure) {
	f.lock.Lock()
	defer f.lock.Unlock()
	state, failure := f.state, f.failure
	f.state, f.failure = types.SpecStatePassed, types.Failure{}
	return state, failure
}

// Restore reinstates a state and failure previously obtained from Drain.  A passed state is a no-op.
// A non-passed state always replaces whatever has been recorded since: the restored failure is the earlier one,
// and the first failure is the one that wins.
func (f *Failer) Restore(state types.SpecState, failure types.Failure) {
	if state == types.SpecStatePassed {
		return
	}

	f.lock.Lock()
	defer f.lock.Unlock()

	if outcome, ok := f.divertedOutcomeOfCaller(); ok {
		outcome.state, outcome.failure = state, failure
		return
	}

	f.state = state
	f.failure = failure
}

func (f *Failer) abandon(goroutineID uint64, onAbandoned func(types.SpecState, types.Failure)) (types.SpecState, types.Failure) {
	f.lock.Lock()
	defer f.lock.Unlock()
	if f.diverted == nil {
		f.diverted = map[uint64]*divertedOutcome{}
	}
	f.diverted[goroutineID] = &divertedOutcome{state: types.SpecStatePassed, withChildren: true, onAbandoned: onAbandoned}
	f.divertedWithChildren += 1
	state, failure := f.state, f.failure
	f.state, f.failure = types.SpecStatePassed, types.Failure{}
	return state, failure
}

func (f *Failer) divert(goroutineID uint64, withChildren bool) (undivert func() (types.SpecState, types.Failure)) {
	f.lock.Lock()
	defer f.lock.Unlock()
	if f.diverted == nil {
		f.diverted = map[uint64]*divertedOutcome{}
	}
	enclosing, nested := f.diverted[goroutineID]
	outcome := &divertedOutcome{state: types.SpecStatePassed, withChildren: withChildren}
	f.diverted[goroutineID] = outcome
	if withChildren {
		f.divertedWithChildren += 1
	}
	return func() (types.SpecState, types.Failure) {
		f.lock.Lock()
		defer f.lock.Unlock()
		if withChildren {
			f.divertedWithChildren -= 1
		}
		if nested {
			f.diverted[goroutineID] = enclosing
		} else {
			delete(f.diverted, goroutineID)
		}
		return outcome.state, outcome.failure
	}
}

func (f *Failer) divertedOutcomeOfCaller() (*divertedOutcome, bool) {
	if len(f.diverted) == 0 {
		return nil, false
	}
	if outcome, ok := f.diverted[currentGoroutineID()]; ok {
		return outcome, true
	}
	if f.divertedWithChildren == 0 {
		return nil, false
	}
	outcome, ok := f.diverted[parentGoroutineID()]
	return outcome, ok && outcome.withChildren
}

// IsFailurePanic identifies the value that Skip, Fail, and AbortSuite panic with, by rebuilding it from its own code location
func IsFailurePanic(e any) bool {
	ginkgoError, ok := e.(types.GinkgoError)
	return ok && e == types.GinkgoErrors.UncaughtGinkgoPanic(ginkgoError.CodeLocation)
}
