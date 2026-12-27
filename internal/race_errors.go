//go:build !race

package internal

var raceErrors = func() int { return 0 }
