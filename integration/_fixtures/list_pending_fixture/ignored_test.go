//go:build ginkgo_list_pending_fixture_excluded

package list_pending_test

import . "github.com/onsi/ginkgo/v2"

var _ = PIt("is excluded by a build constraint")
