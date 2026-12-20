package b

import (
	"testing"

	"example.com/modb/lib"
)

func TestB(t *testing.T) {
	if lib.Answer() != 42 {
		t.Fatal("wrong answer")
	}
}
