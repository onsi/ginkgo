package plain

import "testing"

func TestSkip(t *testing.T) {
	t.Skip("ordinary Go test")
}
