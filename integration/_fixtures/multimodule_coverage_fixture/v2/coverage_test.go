package coverage

import "testing"

func TestZeroScore(t *testing.T) {
	if got := Score(0); got != 0 {
		t.Fatalf("score = %d, want 0", got)
	}
}
