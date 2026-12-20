package y

import (
	"testing"

	"example.com/extra/lib"
)

func TestY(t *testing.T) {
	if lib.Answer() != 42 {
		t.Fatal("wrong answer")
	}
}
