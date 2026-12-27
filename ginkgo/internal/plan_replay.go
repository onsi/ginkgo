package internal

import (
	"cmp"
	"slices"
	"time"
)

const (
	// the longest suites are the only ones tried at the front, so that a plan of a thousand suites stays quick
	planAdviceCandidates  = 20
	planAdviceMinSaving   = 5 * time.Second
	planAdviceMinFraction = 20
)

// PlanReplaySuite is one suite of a plan that has run.  A Duration of 0 is a suite that never started: one that did not compile, or had no test files.
// Compiled is how far into the run the compile result for the suite's place in the queue arrived, and Wait is how long the suite then waited to start.
type PlanReplaySuite struct {
	PlanScheduleSuite
	Duration time.Duration
	Compiled time.Duration
	Wait     time.Duration
}

// ReplayPlan returns how long a plan's queue takes under PlanSchedule, with each compile result arriving at its suite's Compiled, --keep-going and no
// deadline.  Compiled must not decrease along the queue.
func ReplayPlan(maxProcs int, suites []PlanReplaySuite) time.Duration {
	scheduled := make([]PlanScheduleSuite, len(suites))
	for i, suite := range suites {
		scheduled[i] = suite.PlanScheduleSuite
	}
	schedule := NewPlanSchedule(maxProcs, true, func() bool { return false }, scheduled)

	type exit struct {
		suite int
		at    time.Duration
	}
	var now time.Duration
	running := []exit{}
	apply := func(actions []PlanAction) {
		for _, action := range actions {
			if action.Start {
				running = append(running, exit{action.Suite, now + suites[action.Suite].Duration})
			}
		}
	}

	for compiled := 0; compiled < len(suites) || len(running) > 0; {
		next := -1
		for i := range running {
			if next < 0 || running[i].at < running[next].at {
				next = i
			}
		}
		if compiled < len(suites) && (next < 0 || suites[compiled].Compiled <= running[next].at) {
			state := TestSuiteStateCompiled
			// such a suite leaves the queue at its head without waiting for procs
			if suites[compiled].Duration == 0 {
				state = TestSuiteStateSkippedDueToEmptyCompilation
			}
			now = suites[compiled].Compiled
			apply(schedule.Compiled(compiled, state))
			compiled += 1
			continue
		}
		exited := running[next]
		running = slices.Delete(running, next, next+1)
		now = exited.at
		apply(schedule.Exited(exited.suite, false))
	}
	return now
}

// PlanOrderAdvice picks the suite that, listed first, would have ended the run soonest, and how much sooner, crediting no suite with more than
// its Wait.  A tie goes to the longest suite.  ok is false when no such move saves enough to be worth saying.
func PlanOrderAdvice(maxProcs int, suites []PlanReplaySuite) (suite int, saving time.Duration, ok bool) {
	longest := make([]int, len(suites))
	for i := range longest {
		longest[i] = i
	}
	slices.SortStableFunc(longest, func(a, b int) int { return cmp.Compare(suites[b].Duration, suites[a].Duration) })

	// the saving is measured from a replay, never from the clock: the clock also holds the CLI's own work, which no order changes
	listed := ReplayPlan(maxProcs, suites)
	for _, i := range longest[:min(len(longest), planAdviceCandidates)] {
		if i == 0 || suites[i].Duration == 0 {
			continue
		}
		moved := slices.Concat(suites[i:i+1], suites[:i], suites[i+1:])
		// compile results arrive in queue order, so their times stay with the places in the queue and do not move with the suites
		for place := range moved {
			moved[place].Compiled = suites[place].Compiled
		}
		// the replay only guesses when a moved suite would have compiled, so no move is credited with more than the suite really waited
		if saved := min(listed-ReplayPlan(maxProcs, moved), suites[i].Wait); saved > saving {
			suite, saving = i, saved
		}
	}
	if saving < planAdviceMinSaving || saving*planAdviceMinFraction < listed {
		return 0, 0, false
	}
	return suite, saving, true
}
