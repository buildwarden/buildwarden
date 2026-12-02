# AGENTS.md

Context for AI agents working in this repository. It is a map, not a rulebook:
every standard lives in [`docs/development/`](docs/development/README.md), and
when this file and a rule disagree, the rule wins (FLOW-14).

BuildWarden runs a build in an isolated environment whose only network path is a
**relay**. The relay records every byte the build receives to a signed,
tamper-evident ledger and streams all of its outputs to a host-side
**collector**.

## Where things are

| You need | Read |
|---|---|
| The standards (rule IDs, severities, checks) | [`docs/development/README.md`](docs/development/README.md) and the files it lists |
| How a feature is designed, built, reviewed and merged | [`docs/development/process.md`](docs/development/process.md) |
| How work is designed, queued, reviewed and merged once the rebuilt loop takes over | `LOOP.md` in [`buildwarden/buildwarden-ai-workflow`](https://github.com/buildwarden/buildwarden-ai-workflow) |
| The Loop Contract: the rules the development loop runs under in every repository it works in (LOOP-01 to LOOP-09) | [`docs/development/loop-contract.md`](docs/development/loop-contract.md) |
| This repository's profile under the contract: its trunk, gates, paths and checks (PROFILE-01) | [`docs/development/loop-profile.md`](docs/development/loop-profile.md) |
| How each component works, as pseudocode | [`docs/book/src/concepts/overview.md`](docs/book/src/concepts/overview.md) |
| The package layout | [`docs/book/src/contributing/structure.md`](docs/book/src/contributing/structure.md) |
| The bootstrap model every driver follows | [`docs/development/bootstrap.md`](docs/development/bootstrap.md) |
| Designs, past and in progress | [`docs/design/`](docs/design/); new ones start from [`TEMPLATE.md`](docs/design/TEMPLATE.md) |
| The componentization program: where it ends, the seams, the phases and their order; and its rule, with the hold and the merge gate (FLOW-20) | [`docs/design/componentization.md`](docs/design/componentization.md); [`docs/development/program.md`](docs/development/program.md) |
| The feature loop: queue state, phase agents, entry points | the `workflow` branch's `README.md`; [`.claude/skills/`](.claude/skills/) (`workflow-tick`, `workflow-human`, `workflow-native`, `workflow-intake`) and [`.claude/agents/`](.claude/agents/) |
| The seam specifications (the claim, the collector, the relay guest API, `initialize`, the bootstrap config), the version of each this repository pins, and their conformance suites | [`docs/book/src/concepts/seams.md`](docs/book/src/concepts/seams.md); the pins in `tools/conformance/<directory>/go.mod`, moved only by `make pin-specs` |
| The ledger wire format and its metadata schemas, and the driver contract | [`specs/`](specs/README.md): `build-ledger/v1.md`, each schema's `v<N>.md` beside its `v<N>.schema.json`, and `driver-contract/v1.md`, with its suite in `conformance/driver/` |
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

- Start a feature with a design (FLOW-01); check `docs/design/` for archived
  designs that overlap first.
- BuildWarden is a reference implementation (GLOBAL-12): trust in a
  ledger is its operator's. Never make a component depend on
  BuildWarden's own releases, artifacts or verification, or record the
  system itself in signed ledger content.
- Before pushing: `make test` and `make lint`, the latter for each platform whose
  build-tagged files you touched (FLOW-17). If `go` misbehaves, run it through
  `mise exec -- go ...`.
- Push your feature branch at each green checkpoint; never push `main`,
  force-push, or delete a remote branch (FLOW-16, FLOW-17). Open the PR to `main`
  once the work is ready, without asking; merging it is the human's call (FLOW-08).
- A user-facing change updates its reference docs in the same change (UX-01), and
  a change to a component's flow updates its pseudocode in `overview.md`
  (FLOW-15).
