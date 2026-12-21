# default task since it's first
.PHONY: all
all:  vet test

# The test plan's procs scale to fit this machine's GOMAXPROCS, which an inherited GOMAXPROCS lowers. Or set the plan's total: `make test TEST_PROCS=8`,
# or any -plan-proc-scale: `make test PLAN_SCALE=0.5` (TEST_SCALE, its old name, still works).
# Narrow it with GINKGO_FLAGS: `make test GINKGO_FLAGS='--focus=billing'`.
PLAN_SCALE = $(or $(TEST_SCALE),$(if $(TEST_PROCS),max-procs:$(TEST_PROCS),fit))

# A built ginkgo, not `go run`, so signals reach ginkgo itself.
.PHONY: test
test:
	@tmp=$$(mktemp -d) && trap 'rm -rf "$$tmp"' EXIT && go build -o "$$tmp/ginkgo" ./ginkgo && "$$tmp/ginkgo" -plan=test -plan-proc-scale=$(PLAN_SCALE) $(GINKGO_FLAGS)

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

# Exits non-zero unless everything that differs from BASE (default origin/master), committed or not, is nothing but dependency versions. Run it after committing the refresh.
.PHONY: deps-audit
deps-audit:
	scripts/deps.sh audit $(BASE)
