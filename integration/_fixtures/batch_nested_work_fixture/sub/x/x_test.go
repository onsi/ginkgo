package x

import (
	"testing"

	"example.com/extra/lib"
)

func TestX(t *testing.T) {
	if lib.Answer() != 42 {
		t.Fatal("wrong answer")
	}
}
