package mixedpkg

// Label is not a Ginkgo label
func Label(name string) string {
	return name
}

var Name = Label("not-a-spec-label")
