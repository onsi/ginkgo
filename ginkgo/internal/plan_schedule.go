package internal

// PlanSchedule decides when each suite of a plan starts.  The queue is every suite, in entry order.  The suite at its head starts once it has compiled and
//   - it isn't alone, nothing alone is running, and the procs running plus its own fit under max-procs, or
//   - it is alone and nothing is running.
//
// Nothing behind the head starts before the head does.  The head is checked again whenever a compile result arrives and whenever a suite exits.
// A schedule holds no clock and starts no processes: it returns what to do, and its caller does it.
type PlanSchedule struct {
	maxProcs  int
	keepGoing bool
	expired   func() bool

	suites []scheduledSuite
	head   int

	running      int
	runningProcs int
	aloneRunning bool

	failed      bool
	timedOut    bool
	interrupted bool
}

type PlanScheduleSuite struct {
	Procs int
	Alone bool
}

type scheduledSuiteStatus int

const (
	scheduledSuiteQueued scheduledSuiteStatus = iota
	scheduledSuiteRunning
	scheduledSuiteDone
)

type scheduledSuite struct {
	PlanScheduleSuite
	// compiled is the state the suite's compilation left it in, and TestSuiteStateInvalid until its compile result arrives
	compiled TestSuiteState
	status   scheduledSuiteStatus
}

// PlanAction is something the schedule decided about one suite: start it, or settle it in a State it ends the run in without running
type PlanAction struct {
	Suite int
	Start bool
	State TestSuiteState
}

// NewPlanSchedule schedules suites under maxProcs.  expired reports whether the run's deadline has passed.
func NewPlanSchedule(maxProcs int, keepGoing bool, expired func() bool, suites []PlanScheduleSuite) *PlanSchedule {
	s := &PlanSchedule{maxProcs: maxProcs, keepGoing: keepGoing, expired: expired}
	for _, suite := range suites {
		s.suites = append(s.suites, scheduledSuite{PlanScheduleSuite: suite})
	}
	return s
}

// Compiled records a suite's compile result.  A suite that failed to compile, or had no test files, leaves the queue when it reaches the head,
// and a compile failure counts as a failure from then on.
func (s *PlanSchedule) Compiled(idx int, state TestSuiteState) []PlanAction {
	s.suites[idx].compiled = state
	return s.advance()
}

// Failing records that a running suite has failed, before it exits and gives back its procs
func (s *PlanSchedule) Failing(idx int) []PlanAction {
	s.failed = true
	return s.advance()
}

// Exited records that a running suite exited, and gives back its procs
func (s *PlanSchedule) Exited(idx int, failed bool) []PlanAction {
	suite := &s.suites[idx]
	suite.status = scheduledSuiteDone
	s.running -= 1
	s.runningProcs -= suite.Procs
	if suite.Alone {
		s.aloneRunning = false
	}
	s.failed = s.failed || failed
	return s.advance()
}

// Interrupt stops the schedule: nothing more starts or settles, and the suites still queued are left as they are
func (s *PlanSchedule) Interrupt() {
	s.interrupted = true
}

// Stopped reports whether no more suites will start, so that compilations still outstanding need not run
func (s *PlanSchedule) Stopped() bool {
	return s.interrupted || s.timedOut || (s.failed && !s.keepGoing)
}

// Running is the number of suites that have started and not yet exited
func (s *PlanSchedule) Running() int {
	return s.running
}

// IsRunning reports whether the suite has started and not yet exited
func (s *PlanSchedule) IsRunning(idx int) bool {
	return s.suites[idx].status == scheduledSuiteRunning
}

// advance settles or starts the head, for as long as it can.  The checks come in the order the default run loop makes them for each suite.
func (s *PlanSchedule) advance() []PlanAction {
	var actions []PlanAction
	for !s.interrupted && s.head < len(s.suites) {
		head := &s.suites[s.head]
		if head.status != scheduledSuiteQueued {
			s.head += 1
			continue
		}
		if head.compiled == TestSuiteStateInvalid {
			break
		}
		switch {
		case head.compiled.Is(TestSuiteStateFailedToCompile, TestSuiteStateSkippedDueToEmptyCompilation):
			head.status = scheduledSuiteDone
			s.failed = s.failed || head.compiled == TestSuiteStateFailedToCompile
			actions = append(actions, PlanAction{Suite: s.head, State: head.compiled})
		case s.failed && !s.keepGoing:
			head.status = scheduledSuiteDone
			actions = append(actions, PlanAction{Suite: s.head, State: TestSuiteStateSkippedDueToPriorFailures})
		case s.expired():
			head.status = scheduledSuiteDone
			s.failed, s.timedOut = true, true
			actions = append(actions, PlanAction{Suite: s.head, State: TestSuiteStateFailedDueToTimeout})
		case s.fits(head):
			head.status = scheduledSuiteRunning
			s.running += 1
			s.runningProcs += head.Procs
			s.aloneRunning = head.Alone
			actions = append(actions, PlanAction{Suite: s.head, Start: true})
		default:
			return actions
		}
		s.head += 1
	}
	return actions
}

func (s *PlanSchedule) fits(suite *scheduledSuite) bool {
	// with nothing running any suite fits, even one that asks for more than max-procs, so that the queue cannot stall
	if suite.Alone || s.running == 0 {
		return s.running == 0
	}
	return !s.aloneRunning && s.runningProcs+suite.Procs <= s.maxProcs
}

// PlanSuitesCanOverlap reports whether two of the suites could ever run at once: two that are not alone, and whose procs fit together under maxProcs
func PlanSuitesCanOverlap(maxProcs int, suites []PlanScheduleSuite) bool {
	smallest, next := 0, 0
	for _, suite := range suites {
		switch {
		case suite.Alone:
		case smallest == 0 || suite.Procs < smallest:
			smallest, next = suite.Procs, smallest
		case next == 0 || suite.Procs < next:
			next = suite.Procs
		}
	}
	return next > 0 && smallest+next <= maxProcs
}
