# default task since it's first
.PHONY: all
all:  vet test

.PHONY: test
test:
	go run github.com/onsi/ginkgo/v2/ginkgo -r -p -randomize-all -keep-going

.PHONY: vet
vet:
	go vet ./...

.PHONY: deps-check
deps-check:
	scripts/deps.sh check

.PHONY: deps-update
deps-update:
	scripts/deps.sh update

# The weekly refresh: update, then check, then the gates; exits non-zero if any of them failed.  Does not commit or push.
.PHONY: deps
deps:
	scripts/deps.sh all
