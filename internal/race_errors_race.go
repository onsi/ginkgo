//go:build race

package internal

import "runtime"

// raceErrors counts the data races reported so far in this process
var raceErrors = runtime.RaceErrors
