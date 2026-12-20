package plain_test

import (
	"fmt"
	"os"
	"testing"
	"time"
)

// TestPlain is a plain Go test.  With PROBE_PLAIN_HOLD it waits, for up to two minutes, until that file exists.
func TestPlain(t *testing.T) {
	if path := os.Getenv("PROBE_PLAIN_HOLD"); path != "" {
		deadline := time.Now().Add(2 * time.Minute)
		for {
			if _, err := os.Stat(path); err == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("gave up waiting for %s", path)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if os.Getenv("PROBE_LOG") != "" {
		fmt.Println("plain: finished")
	}
}
