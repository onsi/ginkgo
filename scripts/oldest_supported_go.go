//go:build ignore

// oldest_supported_go reads the JSON from https://go.dev/dl/?mode=json on stdin and prints the
// oldest supported Go release as "1.N.0".  Go supports its two newest stable release series, and
// go.dev/dl lists exactly those, so the oldest supported release is the smallest series listed.
// Used by scripts/deps.sh:  curl -fsS 'https://go.dev/dl/?mode=json' | go run scripts/oldest_supported_go.go
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func main() {
	var releases []struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
	}
	if err := json.NewDecoder(os.Stdin).Decode(&releases); err != nil {
		fmt.Fprintln(os.Stderr, "cannot parse the Go release list:", err)
		os.Exit(1)
	}
	oldest := -1
	for _, r := range releases {
		parts := strings.Split(strings.TrimPrefix(r.Version, "go"), ".")
		if !r.Stable || len(parts) < 2 || parts[0] != "1" {
			continue
		}
		if minor, err := strconv.Atoi(parts[1]); err == nil && (oldest == -1 || minor < oldest) {
			oldest = minor
		}
	}
	if oldest == -1 {
		fmt.Fprintln(os.Stderr, "no stable Go releases found")
		os.Exit(1)
	}
	fmt.Printf("1.%d.0\n", oldest)
}
