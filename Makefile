export GOWORK := off
export GOTOOLCHAIN := local
# GNU Make 3.81 discards the exit status of $(shell ...).
manifests := $(shell files=$$(find . -type d \( -name '.*' ! -name '.' -o -name vendor \) -prune -o -type f -name go.mod -print) && printf '%s\n' "$$files" || echo FAILED)
ifneq ($(filter FAILED,$(manifests)),)
$(error module discovery failed)
endif
MODULES := $(sort $(patsubst ./%,%,$(patsubst %/go.mod,%,$(manifests))))
ifeq ($(strip $(MODULES)),)
$(error empty module inventory)
endif
ifdef RELEASE_EXPECTED_MODULES
ifneq ($(MODULES),$(RELEASE_EXPECTED_MODULES))
$(error module inventory changed)
endif
unexport RELEASE_EXPECTED_MODULES
endif

.PHONY: test test-integration test-e2e test-live cover bench fuzz
.PHONY: lint fix modules
.PHONY: release-patch release release-inspect release-resume release-finish release-abandon

.PHONY: vuln matrix
test test-integration test-e2e test-live cover bench fuzz lint vuln:
	@python3 -u scripts/check.py $(patsubst test-%,%,$@) $(MODULES)

matrix:
	@set -e; for target in modules lint test test-integration test-e2e test-live vuln cover fuzz bench; do \
		$(MAKE) --no-print-directory "$$target"; \
	done

# Apply Go fixes, formatting and automatic lint fixes.
fix:
	@for module in $(MODULES); do \
		printf '\n[fix] %s\n' "$$module"; \
		(cd "$$module" && go fix ./... && golangci-lint fmt && golangci-lint run --fix ./...) || exit $$?; \
	done

# List all discovered modules used by tests and releases.
modules:
	@printf '%s\n' $(MODULES)

# Prepare and publish the next patch release after confirmation.
release-patch:
	@./scripts/release.sh patch "$$RELEASE_SOURCE"

# Prepare a breaking release; v2+ requires an import-path migration.
release:
	@./scripts/release.sh break "$$RELEASE_SOURCE"

# Inspect the saved release and remote refs.
release-inspect:
	@./scripts/release.sh inspect

# Resume the saved release without changing its version or candidate.
release-resume:
	@./scripts/release.sh resume

# Archive a successfully published and verified release.
release-finish:
	@./scripts/release.sh finish

release-abandon:
	@./scripts/release.sh abandon
