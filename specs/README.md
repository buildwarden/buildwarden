# Specifications

The driver contract, how an orchestrator such as `warden` runs a driver
binary, is specified here, in `driver-contract/`, until it moves to the
specifications repository with its conformance suite.

Every other specification of BuildWarden is in that repository,
[buildwarden/buildwarden-specs](https://github.com/buildwarden/buildwarden-specs):

- **The ledger format**: the wire format and the schema of each kind of
  metadata, in ten directories there. Their index is
  [`build-ledger/README.md`](https://github.com/buildwarden/buildwarden-specs/blob/main/build-ledger/README.md),
  which also has RELAY-05, the rule they follow. They were in this directory
  before, and their schemas' `$id`s still name this repository: an `$id` is a
  name inside signed ledgers and never changes.
- **The other component seams** (the claim, the collector, the relay's guest
  API, the executor's `initialize`, the bootstrap config and a relay's release).

The
[Component seams](https://github.com/buildwarden/buildwarden/blob/main/docs/book/src/concepts/seams.md)
page lists them all, with the version of each this repository implements.

## Layout

```
specs/
  README.md                          this index
  driver-contract/v<N>.md            the driver contract, one per contract version
  driver-contract/v<N>.schema.json   ... and the schema of its JSON documents, beside it
```

A schema and its document share a major version and change together
(GLOBAL-08).

## Documents

- [Driver contract, v1](driver-contract/v1.md), with the schema of its JSON
  documents, [`v1.schema.json`](https://github.com/buildwarden/buildwarden/blob/main/specs/driver-contract/v1.schema.json)
  (`$id`
  `https://github.com/buildwarden/buildwarden/specs/driver-contract/v1.schema.json`).
  Its examples are checked against the schema by `specs/specs_test.go`.
