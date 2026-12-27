# AGENTS.md

Context for AI agents working in this repository. It is a map, not a rulebook:
every standard lives in [`docs/development/`](docs/development/README.md), and
when this file and a rule disagree, the rule wins.

BuildWarden runs a build in an isolated environment whose only network path is a
**relay**. The relay records every byte the build receives to a signed,
tamper-evident ledger and streams all of its outputs to a host-side
**collector**.

## Where things are

| You need | Read |
|---|---|
| The standards (rule IDs, severities, checks) | [`docs/development/README.md`](docs/development/README.md) and the files it lists |
| How work is designed, queued, built, reviewed and merged: the development loop | `LOOP.md` in [`buildwarden/buildwarden-ai-workflow`](https://github.com/buildwarden/buildwarden-ai-workflow); what it reads from this repository is [`docs/development/loop-profile.yaml`](docs/development/loop-profile.yaml) |
| How each component works, as pseudocode | [`docs/book/src/concepts/overview.md`](docs/book/src/concepts/overview.md) |
| The package layout | [`docs/book/src/contributing/structure.md`](docs/book/src/contributing/structure.md) |
| The bootstrap model every driver follows | [`docs/development/bootstrap.md`](docs/development/bootstrap.md) |
| Designs of open work (draft or active), and the template of what a design states | [`docs/design/`](docs/design/) |
| The componentization program: where it ends, the seams, the phases and their order | `docs/program/componentization.md` in [`buildwarden/buildwarden-ai-workflow`](https://github.com/buildwarden/buildwarden-ai-workflow), while the program runs; how its items run is the loop's `LOOP.md`, "Program items" |
| The seam specifications (the claim, the collector, the relay guest API, `initialize`, the bootstrap config) and the driver registry's, the version of each this repository pins, and their conformance suites | [`docs/book/src/concepts/seams.md`](docs/book/src/concepts/seams.md); the pins in `tools/conformance/<directory>/go.mod`, moved only by `make pin-specs` |
| The ledger wire format and its metadata schemas, and the driver contract | [`specs/`](specs/README.md): `build-ledger/v1.md`, each schema's `v<N>.md` beside its `v<N>.schema.json`, and `driver-contract/v1.md`, with its suite in `conformance/driver/` |
| The static checks `make lint` runs on a change (tier 1) | [`docs/development/tier1.md`](docs/development/tier1.md); `tools/tier1/` |
| Setup, commands, tests, releases | [`CONTRIBUTING.md`](CONTRIBUTING.md) |
| User-facing behavior (CLI, config, output) | [`docs/book/src/guide/`](docs/book/src/guide/) |

## Principles

The Zen of Python (`python -m this`) is the standard for everything here,
whatever the language: BuildWarden's code and interfaces first, and the code
and rules that drive its development as well. Where a choice is open, three
readings of it decide most cases:

- **Simple, flat and explicit.** One obvious way to do a thing; a special
  case is not a reason for a new rule or a new path; if it is hard to
  explain, it is the wrong design.
- **Componentization is namespacing.** Each component, repository and rule
  owns one scope, and unrelated scopes do not leak into one another. How
  BuildWarden is developed is a separate scope from what BuildWarden does.
- **Explicit configuration, with reasonable defaults.** Behaviour comes from
  what is configured or from a documented default. Nothing compensates
  silently for what was not configured: report or refuse instead, so the
  outcome is predictable.

## Working here

- BuildWarden is a reference implementation (GLOBAL-12): trust in a
  ledger is its operator's. Never make a component depend on
  BuildWarden's own releases, artifacts or verification, or record the
  system itself in signed ledger content.
- Before pushing: `make test` and `make lint`, the latter once more with
  `GOOS=<os>` for each other platform whose build-tagged files you touched.
  If `go` misbehaves, run it through `mise exec -- go ...`.
- CI does not run on macOS. The host `macos-any` runs the commands in
  [`testing.md`](docs/development/testing.md), "macOS", on a Mac.
- Work on a feature branch and push it at each green checkpoint; never push
  `main` or a program trunk, force-push, or delete a remote branch. Merging a
  pull request is the human's call.
- A user-facing change updates its reference docs in the same change (UX-01), and
  a change to a component's flow updates its pseudocode in `overview.md`.
- The firecracker driver's copy here (`driver/firecracker/`,
  `tools/firecracker-vm/`, its row in `cmd/warden/linked.go`) is frozen: no
  change, fixes and security fixes included, until a later step removes it.
  The driver is developed in
  [`buildwarden/buildwarden-driver-firecracker`](https://github.com/buildwarden/buildwarden-driver-firecracker).
- The container driver's copy here (`driver/container/`,
  `cmd/warden-driver-container/`, `cmd/warden-pause/`) is frozen: no change,
  fixes and security fixes included, until a later step removes it. The
  driver is developed in
  [`buildwarden/buildwarden-driver-container`](https://github.com/buildwarden/buildwarden-driver-container).
- The vz driver's copy here (`driver/vz/`, `cmd/warden-driver-vz/`,
  `tools/vz-image-prep/`) is frozen: no change, fixes and security fixes
  included, until a later step removes it. The driver is developed in
  [`buildwarden/buildwarden-driver-vz`](https://github.com/buildwarden/buildwarden-driver-vz).
- The qemu driver's copy here (`driver/qemu/`, `tools/build-vm/`,
  `tools/win-image-prep/`, its row in `cmd/warden/linked.go`) is frozen: no
  change, fixes and security fixes included, until a later step removes it.
  The driver is developed in
  [`buildwarden/buildwarden-driver-qemu`](https://github.com/buildwarden/buildwarden-driver-qemu).
