.PHONY: policy

policy:
	$(MAKE) --no-print-directory go-policy

GO ?= go
GO_VERIFY_ARGS ?=
GO_LOCAL_TRUST ?=

.PHONY: go-hygiene go-policy go-lint go-contracts go-verify-changed go-verify go-tests go-fuzz go-docs go-osv go-verify-sdl go-sdl-staging

go-hygiene go-policy go-lint go-contracts:
	GOENV=off GOWORK=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly $(GO) -C implementations/tooling/go run ./cmd/goverify $(patsubst go-%,%,$@) -repo-root "$(CURDIR)" $(GO_VERIFY_ARGS)

go-verify-changed:
	GOENV=off GOWORK=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly $(GO) -C implementations/tooling/go run ./cmd/goverify verify-changed -repo-root "$(CURDIR)" $(GO_LOCAL_TRUST) $(GO_VERIFY_ARGS)

go-verify go-tests go-fuzz go-docs:
	GOENV=off GOWORK=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly $(GO) -C implementations/tooling/go run ./cmd/goverify $(patsubst go-%,%,$@) -repo-root "$(CURDIR)" $(GO_VERIFY_ARGS)

go-osv:
	GOENV=off GOWORK=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly $(GO) -C implementations/tooling/go run ./cmd/goverify osv_scan -repo-root "$(CURDIR)" $(GO_VERIFY_ARGS)

# SDL-only staging of the committed source.
go-sdl-staging:
	GOENV=off GOWORK=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly $(GO) -C implementations/tooling/go run ./cmd/goverify $(patsubst go-%,%,$@) -repo-root "$(CURDIR)" $(GO_VERIFY_ARGS)

# Canonical CI also has the separate proof and regression producers.
go-verify-sdl: go-verify go-tests go-fuzz go-osv go-docs
