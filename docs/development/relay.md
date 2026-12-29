# Relay Standards

The relay is a program of its own repository,
[buildwarden-relay](https://github.com/buildwarden/buildwarden-relay), and so are
the rules for it but one, in that repository's
[`docs/rules.md`](https://github.com/buildwarden/buildwarden-relay/blob/program/componentization/docs/rules.md). They keep the numbers they had
here, which the other documents cite:

| Rule | What it asks |
|---|---|
| RELAY-01 | The ledger has a single writer |
| RELAY-02 | All bytes sent to the build match the ledger |
| RELAY-03 | The ledger's signing key and the CA's key live in memory, for one relay |
| RELAY-04 | A change says which of the relay's published shapes it touches |
| RELAY-05 | The ledger's specification and schemas are versioned and long-lived, and a schema and its document match |
| RELAY-06 | Hot-path performance |
| RELAY-07 | The relay keeps no build state on disk; the collector is its only output path |
| RELAY-08 | The relay is configured through its claim, which binds the drivers and any other claimant too |

RELAY-05 is the rule of the ledger format's specification, so it is with it, in
[`build-ledger/README.md`](https://github.com/buildwarden/buildwarden-specs/blob/main/build-ledger/README.md)
of buildwarden/buildwarden-specs, and is checked there. This repository keeps the
format's reader, `ledger/`, which stays backward-compatible across the versions
it claims to support. The version it implements is the pin that
[Component seams](../book/src/concepts/seams.md) shows.
