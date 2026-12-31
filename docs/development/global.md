# Global Standards

Cross-cutting principles that apply to all three applications; GLOBAL-09 to
GLOBAL-11 apply to all work in this repository, its tooling (`tools/`) included. See [`README.md`](./README.md) for the rule format and
severity/check-type meanings.

---

### GLOBAL-01 — Comments: doc public interfaces, explain only the non-obvious

**Severity:** MUST
**Check:** automated + agent-judgment

Exported identifiers carry Go-style doc comments (`// Name ...`). Implementation
comments are reserved for *why* a piece of code exists, or the specific
algorithm/approach when the implementation is dense or complex to walk through.
They are never a restatement of what the code plainly does. This keeps comments
from drifting out of sync with the code and the documentation they describe.

The automated part flags a new exported identifier with no doc comment. The
agent part judges whether an implementation comment is redundant, or whether it
genuinely explains a non-obvious "why" or a dense approach.

---

### GLOBAL-02 — Formatting: gofmt on touched lines only

**Severity:** SHOULD
**Check:** automated + agent-judgment

Code is `gofmt -s` clean. gofmt is intentionally not a hard CI gate: Go
toolchain-version skew causes repo-wide formatting drift in files nobody touched.
So the linter flags only the lines a change actually touched that are not
gofmt-clean, never pre-existing whole-repo drift. Do not reformat the whole repo
over a toolchain version difference.

---

### GLOBAL-03 — Errors: wrap, don't panic, assert safely

**Severity:** MUST
**Check:** automated + agent-judgment

Errors are wrapped with `%w` to preserve the chain. Library paths do not `panic`
for ordinary failures. Type assertions use the comma-ok form (enforced by the
`forcetypeassert` linter).

---

### GLOBAL-04 — Tests land with the change

**Severity:** MUST
**Check:** automated + agent-judgment

New behavior and bug fixes land with tests in the same change, table-driven where
it fits. This rule is only "don't merge untested behavior"; the tiering, the
platform matrix, and the velocity tradeoffs are in [`testing.md`](./testing.md).

---

### GLOBAL-05 — Reproducibility: enable it, don't enforce it

**Severity:** SHOULD
**Check:** agent-judgment

Do not unnecessarily introduce vectors that stop an otherwise-reproducible build
from reproducing (gratuitous wall-clock reads, unsorted output, map-iteration
order in a path that was previously deterministic). Keep the environment set up
to encourage and enable reproducibility (for example `SOURCE_DATE_EPOCH=0`).

Forcing all builds to reproduce is an explicit non-goal. Many builds are not
reproducible by default, and that is acceptable. This is a "did you needlessly
break something that was working" check, not a "prove this build reproduces" gate.

---

### GLOBAL-06 — Security-boundary changes are high-severity

**Severity:** MUST-review
**Check:** agent-judgment

The security-relevant boundaries are the ones separating the **host OS**, the
**inner build environment**, and the **relay** from one another. Any change that
alters the security posture of one of those boundaries, plus **any change to the
relay itself**, is flagged high-severity and requires an explicit security note
in the change.

CA / key / trust-store handling, the SSRF filter, netns/iptables isolation, and
the socketpair topology are examples *because* they define or cross those
boundaries; they are not the definition. The definition is the boundary.

Scope: this rule binds the default reference stack. See *Deployment modes and the
ledger's role* below.

---

### GLOBAL-07 — Cross-platform by default

**Severity:** MUST
**Check:** automated + agent-judgment

Every component builds and runs across its supported platforms with no gratuitous
host-OS assumptions: no hardcoded `/` path separators, unix-only syscalls,
POSIX-only exec/signal patterns, or `/tmp` hardcoding. Platform-specific logic
goes behind build-tagged files (`*_windows.go` / `*_unix.go` / `platform_<os>.go`)
with stubs so every target compiles.

The orchestrator's Windows-host support is a specific 1.0 instance of this
principle (ORCH-05), not a special case. The automated part builds each component
for its supported targets in CI; the agent part judges the portability of new
code.

---

### GLOBAL-08 — Component independence (asymmetric)

**Severity:** MUST
**Check:** automated + agent-judgment

The three applications are not symmetrically swappable, and the asymmetry is
intentional.

- The **relay** and **executor** are independently usable and expose strong,
  interface-versioned contracts, so a third party can consume either without the
  default orchestrator. For example: a vendor (such as AWS CodeBuild) reuses the
  relay and executor as-is but writes its own orchestrator over proprietary,
  non-public isolation and resource management; or a relay-only deployment uses
  the ledger as a logging document rather than a security document.
- The **orchestrator** is deliberately not composable that way. It is the
  opinionated integrator: it enforces strong security boundaries by default and
  treats the relay and executor as fixed, non-substitutable strong dependencies.
  It is not required to support swapping in a different relay or executor, and it
  is not engineered to run in a reduced or logging-only mode.

**Versioned seams** (same pre/post-1.0 posture as the ledger format in RELAY-05):

- Relay public interface: the claim protocol (`relaycfg/`: per-build config
  pushed over a host-initiated tunnel, relay identity and `ca.cert.pem` returned),
  the collector protocol carried over that tunnel, control plane, and the DNS /
  artifact / heartbeat protocol. `cmd/collector` is the reference standalone
  consumer for third-party orchestrators.
- Executor public interface: the `initialize` invocation contract, the
  bootstrap config it reads (`bootstrap/`), plus its side of the relay
  protocol.
- Driver contract: how `warden` finds a driver binary (`warden-driver-<name>`),
  the commands it runs on it, and the messages of a build, as specified in
  [`specs/driver-contract/`](../../specs/driver-contract/v1.md) and checked by
  the driver conformance suite (`conformance/driver/`, TEST-05). A driver the
  project did not write is a supported consumer of this contract. What such
  a driver must do to the relay and the executor is theirs to state, in the
  two seams above, and not this contract's. The contract also states the
  build-link guarantee (seam 7, DRV-79 to DRV-83): the isolation every
  driver keeps between the build and anything but its relay, and proves in
  its own native validation. The Go packages under `driver/`
  are a kit for writing a driver and are not part of the seam.

Pre-1.0 these seams may still move. Post-1.0 they are stable and change rarely and
deliberately, with explicit interface versioning. The driver contract is
supported but **unstable before 1.0**: it may change in any release with no
deprecation window, and a change to it updates its specification and its suite
in the same change. The orchestrator's other internals (`cmd/warden/`,
`internal/`, and the Go API of the kit under `driver/`) are **not** covered by this obligation.
Opening the driver contract does not make the orchestrator composable the
other way: a conforming driver starts BuildWarden's relay and delivers
BuildWarden's executor, and substitutes neither. `warden` cannot verify that
of a driver it did not ship; it records which driver binary ran, in the
build's output directory.

The claim protocol, the collector protocol, the relay guest API, the
`initialize` contract and the bootstrap config are written as
specifications in the specs repository, `buildwarden/buildwarden-specs`
(TEST-05), each released under its own version; the collector protocol
is two specifications, its outputs and its inputs and signals. A change
to one of those five seams changes its specification first: that
specification is released, and the change here moves its pin,
`tools/conformance/<specification>/go.mod`, to that release. For them
those pin files are the contract documents the automated part checks.
The ledger format is specified there too (RELAY-05), in ten directories, each
under its own version: a change to it is released there first in the same way,
and `tools/conformance/ledger/go.mod` pins the ten. A pin on `main` is always a
tag, which nobody can move: a release or, until BuildWarden 1.0.0, a pre-release,
`vX.Y.Z-dev.N` or `-rc.N`. It is never a commit. On a program trunk a specification
may also be at a commit of the specs repository until it is tagged.

The automated part requires a change touching a versioned seam to also change that
seam's contract document. It also holds a specification that is here, the driver
contract's, to its schema: `v<N>.md` and `v<N>.schema.json` are side by side and
change together.

---

### GLOBAL-09 — Least surprise: the default is the obvious choice

**Severity:** SHOULD
**Check:** agent-judgment

The default option is a sane and ideally obvious choice. A default is what
happens when nobody names a value: a flag or config key left unset, an argument
a caller omits, a choice the code makes on its own. It serves the common case and
is what a user who has not read the code would expect. A design lists each
default it adds or changes, why it is the obvious one and what overrides it, in
its **Defaults and overrides** section; a default in
the diff that the section does not list is a finding under this rule. UX-07 and
ORCH-03 apply this to configuration.

---

### GLOBAL-10 — Explicit over implicit: a provided value is used exclusively

**Severity:** MUST
**Check:** agent-judgment

When a value is provided (a flag, a config key at any level, an environment
variable, an argument or field a caller sets), it is used exclusively instead of
the default:

- it is not merged with the default or a lower level's value, or appended to it;
- the default is not tried when the provided value fails. A provided value
  that cannot be used is an error that names it and its fix (UX-04, UX-08).

A merge or a fallback is allowed only when it is explicitly named as one: in the
surface's reference docs (UX-01) and in the design's **Defaults and overrides**
section, with what triggers it. A merge or fallback in the diff that the section
does not name is a finding under this rule. Layered precedence (UX-07, ORCH-03)
is this rule across levels: the highest level that sets a value is the value.
ORCH-03's "changes are additive" is about changes to the config surface, not
about how an override resolves. A documented deprecated alias (UX-03) is a
second name for the same value, not a fallback.

---

### GLOBAL-11 — Minimal magic: predictable over resilient

**Severity:** MUST
**Check:** agent-judgment

Predictability of behavior is more important than resiliency against failures.
Good, reasonably obvious defaults (GLOBAL-09) with predictable, simple behavior
when they are overridden (GLOBAL-10) make the stronger design. By default, when
an operation fails, it stops and says what failed and how to fix it (UX-04). A
path, source or value that runs only on failure is allowed only when it is named
as a fallback under GLOBAL-10; one the design's **Defaults and overrides**
section does not name is a finding under this rule. A bounded retry of the same
operation with the same inputs, reported as it happens, is not another path. Any
other contingency for a failure found in validation that is not named as a
run-time fallback is the human's to choose, by a question to them.

---

### GLOBAL-12 — BuildWarden is a reference implementation

**Severity:** MUST
**Check:** agent-judgment

BuildWarden shows the model, the ledger specification and the promise of
a complete-inputs document signed by secured infrastructure, through a
system that works as shipped. An operator may run it as it is, or
replace any of its components with their own, internally secured
version. So:

- **Trust in a ledger is its operator's.** A ledger is exactly as
  trustworthy as the orchestrator, the host and the infrastructure that
  produced it ("What the record proves" in the ledger's specification, which
  [Component seams](../book/src/concepts/seams.md) links).
  Nothing makes BuildWarden's project, releases or keys a root of that
  trust.
- **The ledger records the build's inputs and its environment**,
  statically incorporated inputs such as system libraries included, not
  the system that produced it. What is known about the relay, a driver or
  another component (its version, release form, source or digest) is
  unsigned metadata at most: optional, and never needed by a reader.
- **A rebuilt or patched component is not less trustworthy than an
  official one.** No interface, record, check, message or document
  treats a component the operator built, patched, mirrored or forked as
  second-class, or leads a consumer to expect an official build.
- **Components standardize interfaces.** A component meets the others at
  a seam (GLOBAL-08) and may offer reasonable optimizations behind it,
  but none hard-links to BuildWarden's own releases, artifacts or
  verification: no release URL, manifest, digest or key of BuildWarden's
  is built in as a requirement or a trust anchor. GLOBAL-08's asymmetry
  stands: the orchestrator runs BuildWarden's relay and executor, and
  which build of them it runs, from which source, is the operator's.
- **Sources and verification are operator configuration.** Where a
  component comes from (a release, an internal mirror, a local path, a
  self-built environment) and how it is checked (a digest, a signature,
  an allow list, nothing) are configured, and each source is used as any
  other (GLOBAL-10). A release may be the default source; it is not a
  preferred one.
- **The reference implementation verifies nothing by default.** No
  integrity check of a component (a digest, a signature, an allow list),
  not even of a digest the configured source itself supplies, runs unless
  the operator configures it or a design the human approved
  says otherwise: it runs what the configured source gives it.

This rule does not forbid integrity mechanisms. Verification the
operator configures is honored, and the ledger's own hashes and
signatures (RELAY-01 to RELAY-05) are what the ledger produces, not a
check of the system.

The agent part judges a design, in its review, and a diff, in tier 2. Each of these is
a finding: a BuildWarden release, manifest, digest, key or verification
required by a component or a specification, or built in as its trust
anchor; a signed ledger record of the system or its components, or such
a field a reader needs; wording that ranks an official build above a
rebuilt one; a source or a verification that is not configuration;
verification on by default that no approved design names. The fix makes
it configuration or unsigned, optional metadata, or removes it.

---

## Deployment modes and the ledger's role

The **default reference stack** is the relay plus the opinionated orchestrator
plus the executor. In that stack the ledger is a **security document**, and the
security-boundary rules (GLOBAL-06) bind it fully.

Running the relay standalone with the ledger as a **logging document** rather than
a security artifact is a supported *use of the relay* (GLOBAL-08). Such a
deployment owns its own boundary decisions, and GLOBAL-06 does not bind it. We do
not engineer the default orchestrator for that mode.

This scoping matters for review: GLOBAL-06 severity applies to
changes in the reference stack, and a downstream integrator running relay-only in
logging mode is responsible for its own security posture.
