package fixture_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
)

type T = testing.T

func runSuite(t *T) { RunSpecs(t, "Suite") }

func TestSuite(t *T) { runSuite(t) }

func TestPlain(t *testing.T) {}
