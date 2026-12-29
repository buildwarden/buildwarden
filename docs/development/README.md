# BuildWarden Development Standards

Guidance, process, and best practices for developing BuildWarden, whether the
developer is a human or an AI agent. These documents exist to keep a high
standard while keeping development productive and release velocity healthy.

## The core idea: the docs are the ruleset

Every standard here is written as an atomic, identified, severity-tagged **rule**.
The same document a human reads is the checklist that tier 1
([`tier1.md`](./tier1.md)) and a review execute. There is one source of truth, not a pile of
prose that drifts away from a separate list of checks.

This is deliberate. The project's comment philosophy (GLOBAL-01) exists to stop
comments from drifting out of sync with code. The same instinct applies to
standards: a rule that no longer matches the code should be a visible, greppable,
reviewable line, not an unwritten assumption.

These are the project's invariants: what BuildWarden's code and interfaces
are held to. How BuildWarden is developed (how work is designed, queued,
reviewed and merged) is a separate scope, the development loop's, in
[`buildwarden/buildwarden-ai-workflow`](https://github.com/buildwarden/buildwarden-ai-workflow)
(`LOOP.md`). That loop reads one file here,
[`loop-profile.yaml`](./loop-profile.yaml): this repository's trunk, its
gates, its native hosts' commands and the paths that trigger a design review.

## Rule format

Each rule is a subsection headed by its ID and title, followed by two metadata
lines and a body:

```markdown
### RELAY-05 — Versioned, long-lived spec and schema docs

**Severity:** MUST
**Check:** automated + agent-judgment

Body describing the rule, the rationale, and how it is checked.
```

This format is LINT-01's and is the same for every component.

### ID scheme

| Prefix     | Domain                                             | File |
|------------|----------------------------------------------------|------|
| `GLOBAL-`  | Cross-cutting principles                           | `global.md` |
| `RELAY-`   | RELAY-05: the ledger's spec and schemas (`specs/`); the relay's other rules are in its repository | `relay.md` |
| `ORCH-`    | Orchestrator (`cmd/warden/`, `internal/`)          | `orchestrator.md` |
| `EXEC-`    | In-VM executor (`cmd/warden-io/`)                  | `in-vm-executor.md` |
| `BOOT-`    | Build-environment bootstrap model (all drivers)    | `bootstrap.md` |
| `UX-`      | UX / CLI / configuration                           | `ux-cli-config.md` |
| `TEST-`    | Testing and dev-velocity                           | `testing.md` |
| `LINT-`    | Tier 1: LINT-01, LINT-02, LINT-05                  | `tier1.md` |
| `SEC-`     | The TEST-08 security suite                         | `security-suite.md` |

### Severity

- **MUST** — a hard requirement. A deterministic violation blocks the release gate.
- **MUST-review** — high-severity; requires an explicit reviewer/human sign-off,
  because the mechanical check cannot fully judge it.
- **SHOULD** — a strong recommendation; surfaced as informational, not blocking.

### Check-type

Tells which tier enforces the rule (LINT-02):

- **automated** — a deterministic check (a `golangci-lint`/`go test` result, a
  `go/analysis` pass, a git-diff coupling check, or a ripgrep script).
- **agent-judgment** — evaluated by a reviewer, human or agent, reading the diff
  against the rule.
- **hybrid** — a mechanical part enforced automatically plus a judgment part
  evaluated in review (stated as `automated + agent-judgment`).

A rule with no check-type is a documentation bug (LINT-01). If a rule cannot be
expressed as either an automated check or an agent-judgment prompt, it is too
vague to keep and must be sharpened or dropped.

## The three applications

BuildWarden is three independently-meaningful applications, not three layers of
one monolith (see GLOBAL-08):

- **Relay** — a program of its own repository,
  [`buildwarden/buildwarden-relay`](https://github.com/buildwarden/buildwarden-relay):
  the MITM proxy, DNS, ledger writer, control plane, fairness scheduler. It keeps no
  build state on disk; the **collector** (`collector/`, plus the standalone `cmd/collector/`) is
  its single output path and input source, reached over a tunnel the host opens
  when it claims the relay (`relaycfg/`). The collector is part of the relay's
  public contract (GLOBAL-08, RELAY-07), not a fourth application.
- **Orchestrator** — `cmd/warden/` and `internal/`: the host CLI, driver
  dispatch, config, inspect, and image lifecycle.
- **In-VM executor** — `cmd/warden-io/`: the build-environment guest agent
  (`initialize` / `fetch` / `post` / `trust`).

## Documents

1. [`global.md`](./global.md) — cross-cutting principles (comments, errors,
   tests, reproducibility, security boundaries, cross-platform, component
   independence, defaults and overrides, the reference implementation);
   GLOBAL-09 to GLOBAL-11 cover the whole repository.
2. [`relay.md`](./relay.md) — the versioned specs and schemas of the ledger
   (RELAY-05), and where the relay's other rules are.
3. [`orchestrator.md`](./orchestrator.md)
4. [`in-vm-executor.md`](./in-vm-executor.md)
   - [`bootstrap.md`](./bootstrap.md) — the bootstrap model every driver shares:
     isolate, deliver the executor, start it, then everything over the relay.
     Changing the model needs a signed comparison (BOOT-07).
5. [`ux-cli-config.md`](./ux-cli-config.md)
6. [`testing.md`](./testing.md)
7. [`security-suite.md`](./security-suite.md) — the TEST-08 security suite design.
8. [`tier1.md`](./tier1.md) — tier 1, the deterministic checks: the rule
   format it reads (LINT-01), the two tiers (LINT-02) and its report (LINT-05).

## Relationship to the other guidance files

This directory is authoritative for *standards*. The other guidance files point
here rather than restate rules, so the drift this doc set prevents does not move
elsewhere:

- `AGENTS.md` is the tool-neutral map for agents; `CLAUDE.md` imports it.
- `CONTRIBUTING.md` holds setup, commands, testing, pull requests and releases;
  the mdbook's `contributing/development.md` includes it verbatim.
- The mdbook's `contributing/structure.md` describes the package layout and cites
  rule IDs for the patterns it mentions.

A new rule found in one of those files is moved here and replaced by its ID.
