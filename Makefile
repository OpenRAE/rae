.PHONY: policy

policy:
	uv run --project implementations/tooling/python --frozen --no-default-groups nox -f noxfile.py -s policy

# Native candidates. #1804 activates these beside the prepared commit hook.
GO ?= go
GO_VERIFY_ARGS ?=
GO_LOCAL_TRUST ?=

.PHONY: go-hygiene go-policy go-lint go-contracts go-verify-changed go-verify go-tests go-fuzz go-integration go-docs go-osv go-verify-sdl go-verify-runtime go-sdl-staging go-sdl-runtime-integration

go-hygiene go-policy go-lint go-contracts:
	GOENV=off GOWORK=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly $(GO) -C implementations/tooling/go run ./cmd/goverify $(patsubst go-%,%,$@) -repo-root "$(CURDIR)" $(GO_VERIFY_ARGS)

go-verify-changed:
	GOENV=off GOWORK=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly $(GO) -C implementations/tooling/go run ./cmd/goverify verify-changed -repo-root "$(CURDIR)" $(GO_LOCAL_TRUST) $(GO_VERIFY_ARGS)

go-verify go-tests go-fuzz go-integration go-docs:
	GOENV=off GOWORK=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly $(GO) -C implementations/tooling/go run ./cmd/goverify $(patsubst go-%,%,$@) -repo-root "$(CURDIR)" $(GO_VERIFY_ARGS)

go-osv:
	GOENV=off GOWORK=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly $(GO) -C implementations/tooling/go run ./cmd/goverify osv_scan -repo-root "$(CURDIR)" $(GO_VERIFY_ARGS)

# SDL-only staging and the pinned runtime check. The second target requires CI.
go-sdl-staging go-sdl-runtime-integration:
	GOENV=off GOWORK=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly $(GO) -C implementations/tooling/go run ./cmd/goverify $(patsubst go-%,%,$@) -repo-root "$(CURDIR)" $(GO_VERIFY_ARGS)

# Each owner uses its own complete model; extraction adapts authority inputs.
# Canonical CI also retains the separate proof and regression producers.
go-verify-sdl: go-verify go-tests go-fuzz go-osv go-docs

go-verify-runtime: go-verify go-tests go-fuzz go-osv go-integration
