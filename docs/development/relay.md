# Relay Standards

The relay is a program of its own repository,
[buildwarden-relay](https://github.com/buildwarden/buildwarden-relay), and so are
the rules for it, in that repository's
[`docs/rules.md`](https://github.com/buildwarden/buildwarden-relay/blob/program/componentization/docs/rules.md). They keep the numbers they had
here, which the other documents cite:

| Rule | What it asks |
|---|---|
| RELAY-01 | The ledger has a single writer |
| RELAY-02 | All bytes sent to the build match the ledger |
| RELAY-03 | The ledger's signing key and the CA's key live in memory, for one relay |
| RELAY-04 | A change says which of the relay's published shapes it touches |
| RELAY-06 | Hot-path performance |
| RELAY-07 | The relay keeps no build state on disk; the collector is its only output path |
| RELAY-08 | The relay is configured through its claim, which binds the drivers and any other claimant too |

RELAY-05 stays here, with the ledger's specification and schemas (`specs/`) and
their reader (`ledger/`).

See [`README.md`](./README.md) for the rule format.

---

### RELAY-05 — Versioned, long-lived spec and schema docs

**Severity:** MUST
**Check:** automated + agent-judgment

The ledger format is strongly versioned: one spec document per major version, with
prior versions preserved for historical reference and support. Metadata schemas
BuildWarden defines or uses get their own schema documents under the same
per-version discipline, so additional metadata layouts can be added without
disturbing existing ones. The reader stays backward-compatible across the versions
it claims to support.

The relay is a reference implementation. Pre-1.0 it may still drive frequent schema
updates; post-1.0, breaking format changes are rare and deliberate given how long
these documents live.

**Target layout** — documentation and machine-enforced schema live side by side
and are enforced to match:

```
specs/
  build-ledger/
    v1.md                ledger wire-format spec (prose; binary format)
    v2.md                (future major versions kept alongside)
  metadata-http/
    v1.md                schema documentation
    v1.schema.json       machine-enforced schema, beside its doc
  metadata-<name>/
    v1.md
    v1.schema.json
  environment-<type>/
    v1.md                signed environment payload schema documentation
    v1.schema.json
  README.md              index of the specs
```

`build-ledger/` is prose only (it describes a binary wire format, with no JSON
counterpart). Each `metadata-<name>/` carries the doc and the machine schema
together. `environment-<type>/` holds the schemas of signed environment
payloads (an OCI image, a VM disk chain), paired like `metadata-<name>/`.

**Schema identity.** A schema's `$id` is a stable name, not a location. Ids
already written into ledgers, including the pre-migration
`https://github.com/buildwarden/buildwarden/schemas/v1/<name>.json` forms,
never change; new schemas take ids that mirror their `specs/` path.

**Enforced-to-match**, split by what is checkable:

- Deterministic: a machine schema and its doc are co-located, share the major
  version, and CI fails if one changes in a commit without the other. A new schema
  version with no matching doc, or vice versa, is a hard fail.
- Agent-judgment: field-level parity, i.e. the doc actually describes what the
  schema enforces and has not drifted in meaning.

The layout is in place: the ledger spec and every schema live under `specs/`,
and tier 1's `schema-doc` check enforces the deterministic half.
