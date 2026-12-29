# Component seams

A *seam* is a boundary between two of BuildWarden's components where another
implementation may take the place of one side: a relay written in another
language, a collector that stores outputs somewhere other than a disk, an
executor for another guest. Each seam is specified in its own document, with
numbered requirements, and comes with a conformance suite that checks an
implementation of either side against them.

The specifications of every seam but the ledger and the driver contract live
in their own repository,
[buildwarden/buildwarden-specs](https://github.com/buildwarden/buildwarden-specs),
and are released one at a time, each under its own tags
`<directory>/vX.Y.Z`. Where this book's other pages describe a seam (the
[architecture](./architecture.md) among them), they explain it; the
specification is the contract.

## The seams

| Seam | Between | Specification | Implemented here by | Suite | Pinned at |
|---|---|---|---|---|---|
| 1, the claim | The claimant and the relay | [relay-claim](https://github.com/buildwarden/buildwarden-specs/blob/relay-claim/v0.1.0/relay-claim/v1.md) ([OpenAPI](https://github.com/buildwarden/buildwarden-specs/blob/relay-claim/v0.1.0/relay-claim/v1.openapi.json)) | The claimant, `relaycfg/` and `driver.Session`; the relay is [buildwarden-relay](https://github.com/buildwarden/buildwarden-relay) | [relay-claim cases](https://github.com/buildwarden/buildwarden-specs/tree/relay-claim/v0.1.0/relay-claim/cases) | `relay-claim@v0.1.0` |
| 2, the outputs a collector stores | The relay and the collector | [collector-outputs](https://github.com/buildwarden/buildwarden-specs/blob/collector-outputs/v0.2.0-dev.1/collector-outputs/v1.md) ([OpenAPI](https://github.com/buildwarden/buildwarden-specs/blob/collector-outputs/v0.2.0-dev.1/collector-outputs/v1.openapi.json)) | `collector/` (`cmd/collector`); the relay is [buildwarden-relay](https://github.com/buildwarden/buildwarden-relay) | [collector-outputs cases](https://github.com/buildwarden/buildwarden-specs/tree/collector-outputs/v0.2.0-dev.1/collector-outputs/cases) | `collector-outputs@v0.2.0-dev.1` |
| 2, the inputs and signals a collector serves | The relay and the collector | [collector-inputs](https://github.com/buildwarden/buildwarden-specs/blob/collector-inputs/v0.1.0/collector-inputs/v1.md) ([OpenAPI](https://github.com/buildwarden/buildwarden-specs/blob/collector-inputs/v0.1.0/collector-inputs/v1.openapi.json)) | `collector/` (`cmd/collector`); the relay is [buildwarden-relay](https://github.com/buildwarden/buildwarden-relay) | [collector-inputs cases](https://github.com/buildwarden/buildwarden-specs/tree/collector-inputs/v0.1.0/collector-inputs/cases) | `collector-inputs@v0.1.0` |
| 3, the relay's guest API | The relay and the build environment | [relay-guest-api](https://github.com/buildwarden/buildwarden-specs/blob/relay-guest-api/v0.1.0/relay-guest-api/v1.md) (OpenAPI: [artifacts](https://github.com/buildwarden/buildwarden-specs/blob/relay-guest-api/v0.1.0/relay-guest-api/v1.artifacts.openapi.json), [context](https://github.com/buildwarden/buildwarden-specs/blob/relay-guest-api/v0.1.0/relay-guest-api/v1.cwd.openapi.json), [control](https://github.com/buildwarden/buildwarden-specs/blob/relay-guest-api/v0.1.0/relay-guest-api/v1.control.openapi.json)) | The build environment's side, `cmd/warden-io/`; the relay is [buildwarden-relay](https://github.com/buildwarden/buildwarden-relay) | [relay-guest-api cases](https://github.com/buildwarden/buildwarden-specs/tree/relay-guest-api/v0.1.0/relay-guest-api/cases) | `relay-guest-api@v0.1.0` |
| 4, the ledger | The relay and every reader | [Ledger Wire Format v1](../specs/build-ledger/v1.md) and its metadata schemas, in this repository until milestone M6 | `ledger/` | `specs/specs_test.go` and the ledger's own tests | Not pinned: it is in this repository |
| 5, the executor's `initialize` | The launcher and the executor | [executor-initialize](https://github.com/buildwarden/buildwarden-specs/blob/executor-initialize/v0.1.0/executor-initialize/v1.md) | `cmd/warden-io/` | None yet: its own tests hold it | `executor-initialize@v0.1.0` |
| 6, the bootstrap config | Its producer and the executor, carried by the relay | [bootstrap-config](https://github.com/buildwarden/buildwarden-specs/blob/bootstrap-config/v0.1.0/bootstrap-config/v1.md) | `bootstrap/` | [bootstrap-config cases](https://github.com/buildwarden/buildwarden-specs/tree/bootstrap-config/v0.1.0/bootstrap-config/cases) | `bootstrap-config@v0.1.0` |
| 8, a relay's release | Whoever publishes a relay and the driver that runs it | [relay-release-forms](https://github.com/buildwarden/buildwarden-specs/blob/relay-release-forms/v0.1.0-dev.2/relay-release-forms/v1.md) | The driver's side, `driver/relaysource/` | `driver/relaysource/`'s own tests; the specification's suite judges a release, and the relay's repository publishes them | `relay-release-forms@v0.1.0-dev.2` |
| 9, the driver contract | `warden` and a driver binary | [Driver contract v1](../specs/driver-contract/v1.md) and its schema, in this repository until phase K2. It also states seam 7, the build-link guarantee every driver keeps (DRV-79 to DRV-83) | `internal/drivers/` and `internal/build/` (warden's side); `driver/drivercmd/` (the kit). Each driver is in its own repository | `conformance/driver/` (`make driver-conformance`) | Not pinned: it is in this repository |
| The driver registry (not one of the numbered seams) | Whoever serves a registry and the client that installs drivers from it | [driver-registry](https://github.com/buildwarden/buildwarden-specs/blob/driver-registry/v0.1.0-dev.1/driver-registry/v1.md) | The client's side, `internal/drivers/` and `internal/drivers/registry/` | [driver-registry cases](https://github.com/buildwarden/buildwarden-specs/tree/driver-registry/v0.1.0-dev.1/driver-registry/cases) | `driver-registry@v0.1.0-dev.1` |

## Which version this repository implements

This repository pins one version of each of the eight specifications, in a Go
module of its own, `tools/conformance/<directory>/go.mod`, which requires that
specification's module and names its command, `bw-conformance-<directory>`, in
a `tool` directive. The last column above is that pin, as
`<directory>@<version>`, and every link in a row names the ref the pin is at:
the tag `<directory>/vX.Y.Z` for a release, or, for a branch in progress that
pins an unreleased commit of the specifications, that commit. `main` pins
releases only.

In three things the claim that `warden` and `cmd/collector` send is ahead of the
version of `relay-claim` pinned here. It always has `upstream_ca_certs`, `null`
where there are none, as `relay-claim/v0.2.0-dev.2` defines it. And it has
`upstream_allow` where the build sets one, which the release after that defines
(CLAIM-56), and `trailing_download_timeout_seconds` where the build sets a wait,
which a later one defines (CLAIM-57, with the relay's part in `relay-guest-api`
GUEST-61). An older relay refuses the last two as unknown fields. `warden-io` is ahead
in one: it saves the relay's Java truststore and makes none, as INIT-27 of
`executor-initialize`'s next version asks; the bytes are those the pinned version
asks for.

The `conformance` workflow builds each pinned command and runs its suite against
the disk collector and `warden`, as a client of driver registries, built from
this repository, each described by a target file in
`tools/conformance/targets/`, on Linux and Windows. On macOS a maintainer runs the
same suites. The suite of `driver-registry` runs against `warden` alone, and
`warden` is given no other. The relay is held to its suites in its own repository.
`make conformance` runs the same locally. A pin is
moved with `make pin-specs`, which rewrites the module and the refs on this
page together (and the copies of two schemas: the manifest's of
`relay-release-forms` in `driver/relaysource/`, and the driver file's of
`driver-registry` in `internal/drivers/registry/`), and never with `go get`:

```sh
make pin-specs SPECS="relay-claim@v0.2.0"   # the named specifications, to releases
make pin-specs SPECS=latest                 # all eight, to their newest releases
make pin-specs REF=<commit>                 # all eight, to one unreleased commit
```
