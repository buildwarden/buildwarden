# Component seams

A *seam* is a boundary between two of BuildWarden's components where another
implementation may take the place of one side: a relay written in another
language, a collector that stores outputs somewhere other than a disk, an
executor for another guest. Each seam is specified in its own document, with
numbered requirements, and comes with a conformance suite that checks an
implementation of either side against them.

The specifications of every seam but the driver contract live
in their own repository,
[buildwarden/buildwarden-specs](https://github.com/buildwarden/buildwarden-specs),
and are released one at a time, each under its own tags
`<directory>/vX.Y.Z`. Where this book's other pages describe a seam (the
[architecture](./architecture.md) among them), they explain it; the
specification is the contract.

## The seams

| Seam | Between | Specification | Implemented here by | Suite | Pinned at |
|---|---|---|---|---|---|
| 1, the claim | The claimant and the relay | [relay-claim](https://github.com/buildwarden/buildwarden-specs/blob/relay-claim/v0.2.0-dev.7/relay-claim/v1.md) ([OpenAPI](https://github.com/buildwarden/buildwarden-specs/blob/relay-claim/v0.2.0-dev.7/relay-claim/v1.openapi.json)) | The claimant, `relaycfg/` and `driver.Session`; the relay is [buildwarden-relay](https://github.com/buildwarden/buildwarden-relay) | [relay-claim cases](https://github.com/buildwarden/buildwarden-specs/tree/relay-claim/v0.2.0-dev.7/relay-claim/cases) | `relay-claim@v0.2.0-dev.7` |
| 2, the outputs a collector stores | The relay and the collector | [collector-outputs](https://github.com/buildwarden/buildwarden-specs/blob/collector-outputs/v0.2.0-dev.7/collector-outputs/v1.md) ([OpenAPI](https://github.com/buildwarden/buildwarden-specs/blob/collector-outputs/v0.2.0-dev.7/collector-outputs/v1.openapi.json)) | `collector/` (`cmd/collector`); the relay is [buildwarden-relay](https://github.com/buildwarden/buildwarden-relay) | [collector-outputs cases](https://github.com/buildwarden/buildwarden-specs/tree/collector-outputs/v0.2.0-dev.7/collector-outputs/cases) | `collector-outputs@v0.2.0-dev.7` |
| 2, the inputs and signals a collector serves | The relay and the collector | [collector-inputs](https://github.com/buildwarden/buildwarden-specs/blob/collector-inputs/v0.2.0-dev.6/collector-inputs/v1.md) ([OpenAPI](https://github.com/buildwarden/buildwarden-specs/blob/collector-inputs/v0.2.0-dev.6/collector-inputs/v1.openapi.json)) | `collector/` (`cmd/collector`); the relay is [buildwarden-relay](https://github.com/buildwarden/buildwarden-relay) | [collector-inputs cases](https://github.com/buildwarden/buildwarden-specs/tree/collector-inputs/v0.2.0-dev.6/collector-inputs/cases) | `collector-inputs@v0.2.0-dev.6` |
| 3, the relay's guest API | The relay and the build environment | [relay-guest-api](https://github.com/buildwarden/buildwarden-specs/blob/relay-guest-api/v0.2.0-dev.6/relay-guest-api/v1.md) (OpenAPI: [artifacts](https://github.com/buildwarden/buildwarden-specs/blob/relay-guest-api/v0.2.0-dev.6/relay-guest-api/v1.artifacts.openapi.json), [context](https://github.com/buildwarden/buildwarden-specs/blob/relay-guest-api/v0.2.0-dev.6/relay-guest-api/v1.cwd.openapi.json), [control](https://github.com/buildwarden/buildwarden-specs/blob/relay-guest-api/v0.2.0-dev.6/relay-guest-api/v1.control.openapi.json)) | The build environment's side, `cmd/warden-io/`; the relay is [buildwarden-relay](https://github.com/buildwarden/buildwarden-relay) | [relay-guest-api cases](https://github.com/buildwarden/buildwarden-specs/tree/relay-guest-api/v0.2.0-dev.6/relay-guest-api/cases) | `relay-guest-api@v0.2.0-dev.6` |
| 4, the ledger | The relay and every reader | [build-ledger](https://github.com/buildwarden/buildwarden-specs/blob/build-ledger/v0.1.0-dev.1/build-ledger/v1.md), the wire format, and the nine schemas [below](#the-ledgers-schemas) | The reader, `ledger/`; the relay is [buildwarden-relay](https://github.com/buildwarden/buildwarden-relay) | None yet: `ledger/`'s own tests, and the live tests of a released relay in `driver/relaysource/` | `build-ledger@v0.1.0-dev.1` |
| 5, the executor's `initialize` | The launcher and the executor | [executor-initialize](https://github.com/buildwarden/buildwarden-specs/blob/executor-initialize/v0.2.0-dev.1/executor-initialize/v1.md) | `cmd/warden-io/` | [executor-initialize cases](https://github.com/buildwarden/buildwarden-specs/tree/executor-initialize/v0.2.0-dev.1/executor-initialize/cases) for Linux guests; its own tests for macOS and Windows | `executor-initialize@v0.2.0-dev.1` |
| 6, the bootstrap config | Its producer and the executor, carried by the relay | [bootstrap-config](https://github.com/buildwarden/buildwarden-specs/blob/bootstrap-config/v0.2.0-dev.6/bootstrap-config/v1.md) | `bootstrap/` | [bootstrap-config cases](https://github.com/buildwarden/buildwarden-specs/tree/bootstrap-config/v0.2.0-dev.6/bootstrap-config/cases) | `bootstrap-config@v0.2.0-dev.6` |
| 8, a relay's release | Whoever publishes a relay and the driver that runs it | [relay-release-forms](https://github.com/buildwarden/buildwarden-specs/blob/relay-release-forms/v0.1.0-dev.7/relay-release-forms/v1.md) | The driver's side, `driver/relaysource/` | `driver/relaysource/`'s own tests; the specification's suite judges a release, and the relay's repository publishes them | `relay-release-forms@v0.1.0-dev.7` |
| 9, the driver contract | `warden` and a driver binary | [Driver contract v1](../specs/driver-contract/v1.md) and its schema, in this repository until phase K2. It also states seam 7, the build-link guarantee every driver keeps (DRV-79 to DRV-83) | `internal/drivers/` and `internal/build/` (warden's side); `driver/drivercmd/` (the kit). Each driver is in its own repository | `conformance/driver/` (`make driver-conformance`) | Not pinned: it is in this repository |
| The driver registry (not one of the numbered seams) | Whoever serves a registry and the client that installs drivers from it | [driver-registry](https://github.com/buildwarden/buildwarden-specs/blob/driver-registry/v0.1.0-dev.2/driver-registry/v1.md) | The client's side, `internal/drivers/` and `internal/drivers/registry/` | [driver-registry cases](https://github.com/buildwarden/buildwarden-specs/tree/driver-registry/v0.1.0-dev.2/driver-registry/cases) | `driver-registry@v0.1.0-dev.2` |

### The ledger's schemas

The ledger's format is ten directories of the specifications' repository, each
with a version of its own: `build-ledger`, in the row above, and one for each
kind of metadata and of environment a ledger holds.

| What it describes | Specification | Pinned at |
|---|---|---|
| A request, as its record opens | [metadata-http-open](https://github.com/buildwarden/buildwarden-specs/blob/metadata-http-open/v0.1.0-dev.1/metadata-http-open/v1.md) ([schema](https://github.com/buildwarden/buildwarden-specs/blob/metadata-http-open/v0.1.0-dev.1/metadata-http-open/v1.schema.json)) | `metadata-http-open@v0.1.0-dev.1` |
| A response's headers | [metadata-http-headers](https://github.com/buildwarden/buildwarden-specs/blob/metadata-http-headers/v0.1.0-dev.1/metadata-http-headers/v1.md) ([schema](https://github.com/buildwarden/buildwarden-specs/blob/metadata-http-headers/v0.1.0-dev.1/metadata-http-headers/v1.schema.json)) | `metadata-http-headers@v0.1.0-dev.1` |
| A response's body, as its record closes | [metadata-http-body](https://github.com/buildwarden/buildwarden-specs/blob/metadata-http-body/v0.1.0-dev.1/metadata-http-body/v1.md) ([schema](https://github.com/buildwarden/buildwarden-specs/blob/metadata-http-body/v0.1.0-dev.1/metadata-http-body/v1.schema.json)) | `metadata-http-body@v0.1.0-dev.1` |
| An artifact the build uploaded | [metadata-artifact](https://github.com/buildwarden/buildwarden-specs/blob/metadata-artifact/v0.1.0-dev.1/metadata-artifact/v1.md) ([schema](https://github.com/buildwarden/buildwarden-specs/blob/metadata-artifact/v0.1.0-dev.1/metadata-artifact/v1.schema.json)) | `metadata-artifact@v0.1.0-dev.1` |
| What replaces metadata that was redacted | [metadata-redacted](https://github.com/buildwarden/buildwarden-specs/blob/metadata-redacted/v0.1.0-dev.1/metadata-redacted/v1.md) ([schema](https://github.com/buildwarden/buildwarden-specs/blob/metadata-redacted/v0.1.0-dev.1/metadata-redacted/v1.schema.json)) | `metadata-redacted@v0.1.0-dev.1` |
| The build environment | [metadata-environment](https://github.com/buildwarden/buildwarden-specs/blob/metadata-environment/v0.1.0-dev.1/metadata-environment/v1.md) ([schema](https://github.com/buildwarden/buildwarden-specs/blob/metadata-environment/v0.1.0-dev.1/metadata-environment/v1.schema.json)) | `metadata-environment@v0.1.0-dev.1` |
| The build environment, in ledgers written before `metadata-environment` | [metadata-environment-container](https://github.com/buildwarden/buildwarden-specs/blob/metadata-environment-container/v0.1.0-dev.1/metadata-environment-container/v1.md) ([schema](https://github.com/buildwarden/buildwarden-specs/blob/metadata-environment-container/v0.1.0-dev.1/metadata-environment-container/v1.schema.json)) | `metadata-environment-container@v0.1.0-dev.1` |
| An OCI image, as the signed payload of the environment record | [environment-oci-image](https://github.com/buildwarden/buildwarden-specs/blob/environment-oci-image/v0.1.0-dev.1/environment-oci-image/v1.md) ([schema](https://github.com/buildwarden/buildwarden-specs/blob/environment-oci-image/v0.1.0-dev.1/environment-oci-image/v1.schema.json)) | `environment-oci-image@v0.1.0-dev.1` |
| A VM's disk chain, as the signed payload of the environment record | [environment-vm-disk-chain](https://github.com/buildwarden/buildwarden-specs/blob/environment-vm-disk-chain/v0.1.0-dev.1/environment-vm-disk-chain/v1.md) ([schema](https://github.com/buildwarden/buildwarden-specs/blob/environment-vm-disk-chain/v0.1.0-dev.1/environment-vm-disk-chain/v1.schema.json)) | `environment-vm-disk-chain@v0.1.0-dev.1` |

## Which version this repository implements

This repository pins one version of each specification. For the eight with a
conformance command that is in a Go module of its own, `tools/conformance/<directory>/go.mod`, which requires that
specification's module and names its command, `bw-conformance-<directory>`, in
a `tool` directive. The ledger's ten directories have no command, and one module
pins them all, `tools/conformance/ledger/go.mod`. The last column above is that pin, as
`<directory>@<version>`, and every link in a row names the ref the pin is at:
the tag `<directory>/vX.Y.Z` for a release, or, for a branch in progress that
pins an unreleased commit of the specifications, that commit. `main` pins
tags only: releases and, until BuildWarden 1.0.0, pre-releases, `vX.Y.Z-dev.N` or
`-rc.N`. A pull request to a program trunk may pin a specification at a
commit until it is tagged, with the harness it names taken from the same commit
by a `replace` line; the ledger's directories that are at a commit are all at
one.

The claim that `warden` and `cmd/collector` send is the one that the version of
`relay-claim` pinned here defines. It always has `upstream_ca_certs`, `null`
where there are none (CLAIM-26). It has `upstream_allow` only where the build
sets one (CLAIM-56), and `trailing_download_timeout_seconds` only where the build
sets a wait (CLAIM-57, with the relay's part in `relay-guest-api` GUEST-61): a
relay made for an older version refuses these two as unknown fields.

The `conformance` workflow builds each pinned command and runs its suite against
the disk collector and `warden`, as a client of driver registries, built from
this repository, each described by a target file in
`tools/conformance/targets/`, on Linux and Windows. On macOS a maintainer runs the
same suites. The suite of `driver-registry` runs against `warden` alone, and
`warden` is given no other. On Linux it also runs the suites of
`executor-initialize` and `bootstrap-config` against `warden-io`, in containers of
Debian, Alpine, Enterprise Linux 9 and 10 and Fedora, which needs Docker. What
`warden-io` does in macOS and Windows guests is held by its own tests and by
builds on native hosts. The relay is held to its suites in its own repository.
`make conformance` runs the same locally. A pin is
moved with `make pin-specs`, which rewrites the module and the refs on this
page together (and the copies of two schemas: the manifest's of
`relay-release-forms` in `driver/relaysource/`, and the driver file's of
`driver-registry` in `internal/drivers/registry/`), and never with `go get`:

```sh
make pin-specs SPECS="relay-claim@v0.2.0"   # the named specifications, to releases
make pin-specs SPECS="relay-claim@<commit>" # the same, to a commit, on a program trunk
make pin-specs SPECS="ledger@v0.1.0"        # the ledger's ten directories, to that release of each
make pin-specs SPECS="ledger@<commit>"      # the same, to one commit
make pin-specs SPECS=latest                 # every one, to its newest release
make pin-specs SPECS=newest                 # every one, to its highest version, pre-releases included
make pin-specs REF=<commit>                 # every one, to one unreleased commit
```
