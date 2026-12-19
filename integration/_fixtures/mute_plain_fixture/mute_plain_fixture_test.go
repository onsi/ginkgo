package mute_plain_fixture_test

import "testing"

func TestFirst(t *testing.T) {}

func TestParallel(t *testing.T) {
	t.Parallel()
}

func TestAlsoParallel(t *testing.T) {
	t.Parallel()
}
