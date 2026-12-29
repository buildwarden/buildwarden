.PHONY: build test release-build integration-test driver-conformance lint tier1 fmt tidy cover clean sign relay-vm deadcode pin-specs conformance

UNAME_S := $(shell uname -s)
UNAME_M := $(shell uname -m)
# EXE is ".exe" when the target OS is Windows, where warden finds a driver only
# by its .exe name; go env GOEXE follows GOOS, so a cross-build gets none.
EXE := $(shell go env GOEXE)

# The old copies of the container and vz drivers, which this repository still
# builds for its own tests, go in dist/old/: warden runs a driver it finds beside
# itself, and must not run these. One an earlier build left there is removed.
build:
	@mkdir -p dist/old
	@rm -f dist/warden-driver-container$(EXE) dist/warden-driver-vz
	CGO_ENABLED=0 go build -o dist/warden ./cmd/warden/
	go build -o dist/old/warden-driver-container$(EXE) ./cmd/warden-driver-container/
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o dist/warden-relay-linux-amd64 ./cmd/relay/
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o dist/warden-relay-linux-arm64 ./cmd/relay/
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o dist/warden-io-linux-amd64 ./cmd/warden-io/
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o dist/warden-io-linux-arm64 ./cmd/warden-io/
ifeq ($(UNAME_S),Darwin)
ifeq ($(UNAME_M),arm64)
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -o dist/warden-io-darwin-arm64 ./cmd/warden-io/
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -o dist/warden-relay-darwin-arm64 ./cmd/relay/
	CGO_ENABLED=1 go build -o dist/old/warden-driver-vz ./cmd/warden-driver-vz/
	@$(MAKE) sign
endif
endif

# The old copy of the vz driver is the one binary that needs cgo and the virtualization
# entitlement, so it is built on an Apple Silicon Mac only and signed there;
# warden itself is built without cgo on every host and is not signed.
# Use CODESIGN_IDENTITY=- for ad-hoc signing (contributors without a Developer ID).
CODESIGN_IDENTITY ?= -

sign:
ifeq ($(UNAME_S),Darwin)
	@if codesign --force --sign "$(CODESIGN_IDENTITY)" --entitlements entitlements.plist dist/old/warden-driver-vz 2>/dev/null; then \
		echo "Signed warden-driver-vz with virtualization entitlement (identity: $(CODESIGN_IDENTITY))"; \
	else \
		echo "WARNING: codesign failed; VZ driver will not work without entitlement"; \
	fi
endif

test:
	go test ./...
	cd tools/tier1 && go test ./...

# What a release compiles (.goreleaser.yaml, its hook, release.yml): each
# program, for each target, without cgo. Nothing is kept. A target or
# program added there is added here.
RELEASE_TARGETS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64
release-build:
	@for t in $(RELEASE_TARGETS); do \
		echo "== $$t"; \
		GOOS=$${t%/*} GOARCH=$${t#*/} CGO_ENABLED=0 \
			go build ./cmd/warden ./cmd/warden-io ./cmd/relay || exit 1; \
	done

# The released separate driver the integration tests install, as
# <name>@<version>, and run every build with. It is one of finch, podman and
# docker, and the host needs that runtime.
INTEGRATION_DRIVER ?= docker@1.0.0-dev.1
integration-test:
	INTEGRATION_DRIVER='$(INTEGRATION_DRIVER)' ./test-integration.sh

# The driver contract's conformance suite, both tiers, against the driver
# binary DRIVER. The lifecycle tier runs real builds, so it needs a host the
# driver runs on; by default it is the old copy of the container driver, which
# this repository builds. DRIVER_CONFORMANCE_FLAGS are driver-conformance's flags for
# that host (--driver-arg, --config-file, --base-image, --skip,
# --case-deadline, ...). With none it is the qualification tier: every case
# for every guest OS the driver lists. --smoke runs the smoke tier, five
# cases for the first listed guest, and --guest <os> names the guests. go run
# exits 1 for any failure of the command, so through make a guest not run
# (the command's exit 3) and a failed check (1) are told apart by the verdict
# lines only; a caller that needs the code builds the command and runs it.
DRIVER ?= dist/old/warden-driver-container$(EXE)
driver-conformance:
	go run ./conformance/driver/cmd/driver-conformance --driver $(DRIVER) \
		$(DRIVER_CONFORMANCE_FLAGS)

relay-vm:
	./tools/relay-vm/build-initramfs.sh

lint:
	golangci-lint run
	cd tools/tier1 && golangci-lint run -c ../../.golangci.yml
	@$(MAKE) --no-print-directory tier1

# Tier-1 static checks over the diff from TIER1_BASE to HEAD (LINT-02).
# TIER1_FLAGS are tier1's other flags (-json, -all). The default base is
# origin/main, or origin/$(WF_TRUNK) when WF_TRUNK is set: the development
# loop sets it to the trunk an item targets when it runs a gate, so the diff
# is the one CI measures from the pull request's base on any trunk.
TIER1_BASE ?= $(if $(WF_TRUNK),origin/$(WF_TRUNK),origin/main)
TIER1_FLAGS ?=
# tier1 is built for the host, whatever GOOS the caller set, and then run with
# that GOOS, so `GOOS=<os> make lint` checks <os>'s build-tagged files.
HOSTEXE := $(if $(filter windows,$(shell go env GOHOSTOS)),.exe,)
tier1:
	@mkdir -p dist
	cd tools/tier1 && GOOS=$$(go env GOHOSTOS) GOARCH=$$(go env GOHOSTARCH) \
		go build -o ../../dist/tier1$(HOSTEXE) ./cmd/tier1
	./dist/tier1$(HOSTEXE) -base $(TIER1_BASE) $(TIER1_FLAGS)

# Code unreachable from any main or test, per platform. Remove what
# all three report, or say why it stays.
DEADCODE := golang.org/x/tools/cmd/deadcode@v0.38.0
# go install pkg@version runs outside this module and would build with the Go
# on PATH; pin it to the module's toolchain, which deadcode needs to load the
# packages, and reinstall when dist/deadcode was built with another.
deadcode:
	@want=$$(go env GOVERSION); \
	if [ "$$(go version $(CURDIR)/dist/deadcode 2>/dev/null | cut -d' ' -f2)" != "$$want" ]; then \
		GOTOOLCHAIN=$$want GOBIN=$(CURDIR)/dist go install $(DEADCODE); \
	fi
	@for os in linux darwin windows; do \
		echo "== $$os"; GOOS=$$os $(CURDIR)/dist/deadcode -test ./... ; \
	done

# golines wraps non-test lines over lll's limit (.golangci.yml).
fmt:
	gofmt -s -w .
	golangci-lint fmt -E golines

tidy:
	go mod tidy

# Moves the pins of the seam specifications, the go.mod of each
# tools/conformance/<directory>/. Give SPECS="<directory>@<version>
# ...", SPECS=latest or REF=<commit>; it has no default. A pin is moved by this
# target and never by go get, which keeps the old pin's harness version.
pin-specs:
	SPECS='$(SPECS)' REF='$(REF)' sh tools/conformance/pin-specs.sh

# The seam specifications' suites against the relay, the disk collector and
# warden built from this checkout. Each suite's command is built from the release its
# own module tools/conformance/<directory>/ pins, with that release's harness,
# and runs against each target in tools/conformance/targets/; one table is
# printed per target. With TARGETS unset it runs every target whose file
# declares this host's OS and prints each one it leaves out; a named target
# that cannot run here is an error. SUITES names the specifications whose
# suites run (all seven by default), SPECS_DIR=<checkout> builds the suites from
# a checkout of the specs repository instead of the pins, and OCI_RUNTIME runs
# relay-oci with that runtime. The relay targets need Linux and root or user
# namespaces, and relay-oci root and its runtime.
conformance:
	@TARGETS='$(TARGETS)' SUITES='$(SUITES)' SPECS_DIR='$(SPECS_DIR)' OCI_RUNTIME='$(OCI_RUNTIME)' \
		sh tools/conformance/conformance.sh

cover:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

clean:
	rm -rf dist/ vz-test coverage.out
