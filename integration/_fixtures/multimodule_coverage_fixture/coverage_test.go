package coverage

import "testing"

func TestPositiveScore(t *testing.T) {
	if got := Score(1); got != 1 {
		t.Fatalf("score = %d, want 1", got)
	}
}
