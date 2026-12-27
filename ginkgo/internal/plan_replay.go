package internal

import (
	"cmp"
	"slices"
	"time"
)

const (
	// each suite tried costs a replay of the whole queue, so the cap keeps a plan of thousands of suites quick
	planAdviceCandidates  = 200
	planAdviceMinSaving   = 5 * time.Second
	planAdviceMinFraction = 20
)

// PlanReplaySuite is one suite of a plan that has run.  A Duration of 0 is a suite that never started: one that had no test files.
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
// its Wait.  A tie goes to the longest suite, then to the one listed first.  ok is false when no such move saves enough to be worth saying.
func PlanOrderAdvice(maxProcs int, suites []PlanReplaySuite) (suite int, saving time.Duration, ok bool) {
	candidates := []int{}
	for i := 1; i < len(suites); i++ {
		if suites[i].Duration > 0 {
			candidates = append(candidates, i)
		}
	}
	slices.SortStableFunc(candidates, func(a, b int) int { return cmp.Compare(suites[b].Wait, suites[a].Wait) })

	// the saving is measured from a replay, never from the clock: the clock also holds the CLI's own work, which no order changes
	listed := ReplayPlan(maxProcs, suites)
	worthSaying := func(saving time.Duration) bool {
		return saving >= planAdviceMinSaving && saving*planAdviceMinFraction >= listed
	}
	for _, i := range candidates[:min(len(candidates), planAdviceCandidates)] {
		// a suite can save no more than its wait, and none of those left waited longer.  One that waited as long as the best saving can still tie with it.
		if !worthSaying(suites[i].Wait) || suites[i].Wait < saving {
			break
		}
		moved := slices.Concat(suites[i:i+1], suites[:i], suites[i+1:])
		// compile results arrive in queue order, so their times stay with the places in the queue and do not move with the suites
		for place := range moved {
			moved[place].Compiled = suites[place].Compiled
		}
		// the replay only guesses when a moved suite would have compiled, so no move is credited with more than the suite really waited
		saved := min(listed-ReplayPlan(maxProcs, moved), suites[i].Wait)
		tieWon := saved == saving && cmp.Or(cmp.Compare(suites[i].Duration, suites[suite].Duration), cmp.Compare(suite, i)) > 0
		if saved > saving || tieWon {
			suite, saving = i, saved
		}
	}
	if !worthSaying(saving) {
		return 0, 0, false
	}
	return suite, saving, true
}
