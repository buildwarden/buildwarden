---
feature: reference-implementation
status: archived
drivers: []              # rule and agent text only; no driver tree is reached
seams: []                # no seam's specification changes; GLOBAL-12 constrains future seam work
surfaces: []             # no CLI, config or output change
repos: []                # only buildwarden/buildwarden
merge_first: []
areas: [rules, book, designs, loop]
                         # rules: GLOBAL-12 in global.md, its README entry, FLOW-11 in process.md;
                         # book: AGENTS.md's Working here; designs: componentization.md's principle
                         # and its Amendments entry; loop: .claude/agents/wf-review.md (U6),
                         # wf-design.md (the U-point range), wf-publish.md (re-run, merge line),
                         # .claude/skills/workflow-tick/SKILL.md (re-run, merge line) and a comment in
                         # tools/workflow/queue/phases.go (the U-point range). As intake recorded
security_boundary: none  # no boundary's posture moves: the change states who owns trust in a ledger,
                         # as specs/build-ledger/v1.md already does, and adds no check or mechanism
alters_relationships: false  # no component's role or interaction changes (FLOW-02)
design_review: required  # FLOW-20's process test may not settle it: GLOBAL-12 is a rule about trust
                         # (read with GLOBAL-06), the umbrella test gains a point, and FLOW-11's
                         # amendment sets how many CI re-runs the loop takes without Jeff. P2 fails
                         # closed; and it has rule changes (FLOW-14, FLOW-19)
native_validation: []    # text only; nothing runs on a native host
tier2_gaps: []
rules: [GLOBAL-06, GLOBAL-08, GLOBAL-09, GLOBAL-10, GLOBAL-11, GLOBAL-12, RELAY-01, RELAY-05,
        FLOW-11, FLOW-14, FLOW-19, FLOW-20, LINT-01, TEST-04, LOOP-09]
rule_changes:
  - {rule: GLOBAL-12, change: add, paths: [docs/development/global.md, docs/development/README.md]}
  - {rule: FLOW-11, change: amend, paths: [docs/development/process.md]}
                         # .claude/ and tools/workflow/ are machinery: they change through this
                         # process item, not as rule_changes paths (FLOW-14)
concepts: [reference-implementation, trust, operator-configuration, component-independence,
           relay-release-forms, umbrella-test, ci-repair, ci-rerun, program]
related: [componentization.md, relay-release-forms-spec.md, design-principles.md, driver-contract.md]
---

# BuildWarden is a reference implementation: trust is the operator's, components standardize interfaces and never hard-link to BuildWarden's releases or verification

## Problem

`relay-release-forms-spec` (seam 8, on the M6 path) over-validated twice. r1
made BuildWarden's release manifest the trust root for every relay form; r2
pinned that manifest's hash in every launcher and added a signed ledger
record of which relay ran. Both contradict the model the ledger
specification already states (`specs/build-ledger/v1.md`, **What the
record proves**: the record is exactly as trustworthy as the orchestrator
and the host). Jeff sent both back (that design's Design review, r1
2026-11-23 and r2 2026-11-28). Nothing in `docs/development/` says it, so
the next session or design can make the same mistake. Jeff chose to state
it in three places: a GLOBAL rule, a pointer in `AGENTS.md`, and the
program's design with an umbrella-test point (the queue file's `source`).

Two agent wording slips are folded in on his word. FLOW-11 bounds repair of
a CI *failure* but says nothing of a job cancelled before it ran (no runner:
capacity). On 11-24 two agents read it differently: one re-ran such a job
twice, another counted the cancel as "attempt 1 of 3". And `wf-publish.md`'s
closing paragraph (and the tick's **Never** list) still say the loop merges
"with `--merge --match-head-commit`", beside the REST merge
(`gh api -X PUT .../merge -f merge_method=merge -f sha=<head>`) the step
text itself uses since `wf-gate-rest`.

## Prior art

- `specs/build-ledger/v1.md`, **What the record proves** and **Header
  Metadata**: the relay signs what the orchestrator asserts; header and
  record metadata are unsigned and informational. GLOBAL-12 states this as
  a rule over the whole system; the wire format is unchanged.
- GLOBAL-08: relay and executor have versioned seams; the orchestrator is
  the opinionated integrator, not engineered to swap in a different relay
  or executor. GLOBAL-12 keeps that asymmetry and adds that *which build*
  of BuildWarden's relay or executor runs, and from where, is the
  operator's (a2).
- global.md's **Deployment modes**: the reference stack and the relay-only
  logging use. GLOBAL-12 reuses the term "reference".
- `design-principles.md` (GLOBAL-09 to GLOBAL-11): a provided value is used
  exclusively, fallbacks are named. Operator-configured sources and
  verification follow them.
- `relay-release-forms-spec`'s r1 and r2 entries: Jeff's words, which the
  rule follows point by point.
- `wf-gate-rest`: moved the loop's merges to the REST call; the closing
  lines were missed.

## Decisions

1. **A GLOBAL rule, GLOBAL-12, MUST, agent-judgment.** Placed after
   GLOBAL-11, as the last cross-cutting principle. Lost: a RELAY or ORCH
   rule (the principle spans every component and the specs); a SHOULD (it
   would not stop a third over-validation); `automated` (no deterministic
   pattern tells a trust root from an optional, operator-set digest).
2. **The rule forbids hard-linking, not integrity.** It names what a
   component may not do (BuildWarden's release, manifest, digest, key or
   verification as a requirement or built-in trust anchor; the system in
   signed ledger content) and says plainly that verification an operator
   configures is honored, and that the ledger's own signatures are the
   ledger, not trust in the system. Lost: a blanket "no verification".
3. **"Verifies nothing by default" covers every integrity check of a
   component** (a3, Jeff: (b)), a digest the configured source supplies
   included, with "unless the operator configures it or a design the human
   approved says otherwise". The ledger's own hashes and signatures are its
   output, not a check. Lost: provenance only (a3 (a), which let a
   source-supplied digest be checked by default); no exception (a future
   approved need would need a rule change).
4. **The umbrella test gains U6** for program designs; the existing U6 and
   U7 become U7 and U8. A failed U6 is component design, so it goes to
   Jeff's review like U1 to U5 (a7). Lost: a FLOW-19 list entry (a4).
5. **componentization.md states the principle in its Design**, with an
   **Amendments** entry; seam 8's row is not reworded here (a6).
6. **FLOW-11 gains a paragraph on jobs cancelled before they ran**: not a
   failure, not an attempt, one re-run per workflow run per head, read from
   `run_attempt`, then pending and reported (a5). Lost: one re-run per
   session (two sessions re-run twice, as on 11-24); counting it as an
   attempt (spends repair budget on no failure); a `human` step (an
   interaction that decides nothing; the head's next push or Jeff's re-run
   settles it).
7. **The merge line names the REST merge** in `wf-publish.md` and in
   `workflow-tick`'s **Never** list. No rule changes: FLOW-08 names no
   command.

## Questions

### Blocking

None.

### Assumed

- **a1. GLOBAL-12's severity and check.** Options: (a) MUST,
  agent-judgment; (b) MUST-review; (c) SHOULD. Proceeding with (a): tier 2
  judges diffs and the design review judges designs; a finding blocks like
  any MUST. Confirm. Flagged: a rule about trust that bounds what any
  future security design may add (GLOBAL-06).
- **a2. GLOBAL-08 stands unamended.** Options: (a) GLOBAL-12 says how the
  two read together: GLOBAL-08's "BuildWarden's relay" is any build of it,
  from any source the operator configures; (b) amend GLOBAL-08's
  non-substitution sentence too. Proceeding with (a), one sentence in
  GLOBAL-12. Confirm. Flagged: reads an earlier decision of Jeff's
  (GLOBAL-08's asymmetry).
- **a3. Scope of "verifies nothing by default".** Options: (a) the
  provenance of components (relay, executor, drivers, images): no check
  against BuildWarden's releases unless configured; the ledger's
  signatures, the build's TLS trust and a digest the operator's own
  configured source supplies are not "verification" in this sense; (b)
  every integrity check. Jeff: (b), on 2026-11-28; folded into GLOBAL-12. Flagged: touches
  what a driver checks before it runs the relay (env-relay).
- **a4. No FLOW-19 or template change.** Options: (a) none: GLOBAL-12 is
  a rule like any other, which the review reads, and U6 covers program
  items; (b) add GLOBAL-12 to FLOW-19's list of what the review shows, or a
  template prompt. Proceeding with (a), lean. Confirm.
- **a5. The re-run unit and what follows.** Options: (a) one re-run per
  workflow run per head, in all sessions, read from the run's
  `run_attempt`; after it, pending, reported in the return and the digest's
  **Blocked on Jeff**; (b) one re-run per job per session; (c) a `human`
  step after the first cancel. Proceeding with (a). Confirm. Flagged: sets
  how many CI re-runs the loop takes without Jeff (FLOW-20's reserved
  limits).
- **a6. Seam 8's row is left to `relay-release-forms-spec`.** Its redo
  rewords the row and Decisions under Jeff's r1 and r2; this item adds the
  principle and says how a published hash reads. Proceeding. Confirm.
- **a7. Numbering.** New U6; old U6 (areas) and U7 (agreement) become U7
  and U8; "a failed U1 to U5" becomes "U1 to U6", "a failed U6" becomes
  "U7", `wf-design.md`'s "U1 to U6" becomes "U1 to U7", and the
  `ToHumanReview` comment in `tools/workflow/queue/phases.go` follows.
  Proceeding. Confirm.

## Design

### GLOBAL-12 and its index

Added to `docs/development/global.md` after GLOBAL-11, worded as under
**Rule changes**. `docs/development/README.md`'s entry for `global.md`
adds "the reference implementation" to its list. Nothing else indexes the
GLOBAL rules by number: tier 2 extracts the index from the headers
(LINT-01), and `tools/tier1/rules.yaml` lists only `automated` rules, so
it is not edited. FLOW-20's "Nothing else is relaxed" already covers
GLOBAL-12 for program items; it is not amended.

### AGENTS.md

One bullet in **Working here**, after the first:

> - BuildWarden is a reference implementation (GLOBAL-12): trust in a
>   ledger is its operator's. Never make a component depend on
>   BuildWarden's own releases, artifacts or verification, or record the
>   system itself in signed ledger content.

### componentization.md

A subsection after **Where the program ends**:

> ### BuildWarden is a reference implementation
>
> Every component, seam and phase of this program is designed to
> GLOBAL-12. A seam standardizes an interface; no component hard-links to
> BuildWarden's own releases, artifacts or verification. Where a
> component's build comes from (a release, an internal mirror, a local
> path, a self-built environment) and how it is verified are the
> operator's configuration, and the reference drivers verify nothing by
> default, not even a digest the source itself supplies. The ledger records the build's inputs and environment; what is
> known about the relay or another component is unsigned metadata at
> most, as trustworthy as the system around it
> (`specs/build-ledger/v1.md`, **What the record proves**). A relay the
> operator rebuilt or patched is as trustworthy as one BuildWarden
> released. A release's published digests (seam 8) are information about
> that release, never a trust root. The umbrella test's U6 checks each
> program design against this.

And an **Amendments** entry: "2026-11-28, by `reference-implementation`,
approved in its design review. Added the subsection **BuildWarden is a
reference implementation** under Design. Nothing amended in place."

### The umbrella test (`.claude/agents/wf-review.md`)

New point after U5:

> - U6: the design keeps GLOBAL-12. It fails when it makes a BuildWarden
>   release, manifest, digest, key or verification a requirement or a
>   built-in trust anchor of any component or specification (pinned in a
>   launcher, a driver, the kit or a seam), or records the system itself
>   (the relay, a driver or another component: its version, form, source
>   or digest) in signed ledger content or as a field a reader needs.
>   Such facts are unsigned, optional metadata at most. Verification the
>   operator configures passes.

Renumbered as a7; the outcome paragraph sends a failed U1 to U6 to Jeff's
review.

### The re-run rule in the agents

`wf-publish.md`'s CI repair sentence and its refresh's "wait for CI on the
new head", and `workflow-tick`'s trunk recording, each add: "A job
cancelled before it ran is FLOW-11's: one re-run per run per head, read
from `run_attempt`, never counted as an attempt." No agent restates the
rule.

### The merge line

`wf-publish.md`'s closing paragraph and `workflow-tick`'s **Never** list:
"with `--merge --match-head-commit`" becomes "with the REST merge
(`gh api -X PUT repos/<owner>/<name>/pulls/<n>/merge -f
merge_method=merge -f sha=<head>`), pinned to the head `wf check`
passed".

### What is not changed

The ledger wire format and every schema; existing code. The kit's
`driver/relaysource` (`Relay.Verify`, and its "replace it with the
published file" message) is reworked by `relay-release-forms-spec`'s redo,
which GLOBAL-12 then binds; this item does not touch it.

### Every rule, machinery path and configuration key the change reaches

| Kind | Item | Change |
|---|---|---|
| Rule | GLOBAL-12 | Added |
| Rule | FLOW-11 | Amended: a paragraph on jobs cancelled before they ran |
| Rule (read) | GLOBAL-06, GLOBAL-08, GLOBAL-09 to GLOBAL-11, RELAY-01, RELAY-05, FLOW-19, FLOW-20, TEST-04 | Unchanged |
| Rule document | `docs/development/global.md`, `docs/development/README.md`, `docs/development/process.md` | As above |
| Guidance | `AGENTS.md` | One bullet |
| Design | `docs/design/componentization.md` | One subsection, one Amendments entry |
| Machinery | `.claude/agents/wf-review.md` | U6 added, U7 and U8 renumbered, outcome ranges |
| Machinery | `.claude/agents/wf-design.md` | "U1 to U6" becomes "U1 to U7" |
| Machinery | `.claude/agents/wf-publish.md` | Re-run pointer (two places); merge line |
| Machinery | `.claude/skills/workflow-tick/SKILL.md` | Re-run pointer; merge line |
| Machinery | `tools/workflow/queue/phases.go` | Comment only: "U1 to U5" becomes "U1 to U6" |
| Enforcement | `tools/tier1/rules.yaml` | Not edited: GLOBAL-12 is agent-judgment; FLOW-11 keeps its owner |
| Configuration | `config.yaml`, `.claude/settings*.json` | None |

## Program payoff

Figures from `queue/relay-release-forms-spec.yaml` and its design's review
entries:

- **Two redos of a program design on the M6 path.** The item's estimate
  rose from 12 to 18 steps on r1 (Jeff: "the redo starts over"); r2 sends
  b1, b5 and b7 to b13 and the umbrella amendments back again. Two design
  rounds and two review sittings (r2: 18:55-19:10 UTC, 2 asks) went to a
  trust model the ledger specification already excluded, and seam 8 has
  been in Design since 11-23: 5 days. Without a written rule, each later
  design touching sources, release forms or ledger records (seam 8, the
  driver contract's preference list, M6's driver adoptions, the K5 driver
  index) can repeat it; one avoided redo saves about 6 steps and a
  sitting.
- **Re-runs.** On 11-24 two sessions misread FLOW-11 (one re-ran twice,
  one spent an attempt). A read from `run_attempt` makes the answer the
  same for every session; at the observed rate of runner-capacity cancels
  (macOS jobs, 11-24 and 11-25) that is about one misjudged CI step a week
  removed.
- **Cost.** One process item: about 6 steps (this design, the review, one
  Implement step of text edits, Review, Publish), and one review by Jeff,
  which the item needs anyway (P2).

## Defaults and overrides

- **The reference implementation verifies nothing by default**: no
  integrity check of a component runs unless configured (GLOBAL-12, new
  default as a rule; a3 (b)). Obvious
  choice (GLOBAL-09): trust is the operator's, so the operator says what
  to check. Override: the operator's configured verification, used
  exclusively (GLOBAL-10), or a design the human approved. No fallback.
- **A job cancelled before it ran is re-run once per run per head**
  (FLOW-11). Not a fallback (GLOBAL-11): a bounded retry of the same
  operation with the same inputs, reported. Override: none; Jeff may
  re-run by hand.

## Cross-driver impact

None today: no driver code changes. GLOBAL-12 binds every driver's later
designs alike (ORCH-01).

## Rule changes

### GLOBAL-12 (add), `docs/development/global.md`

Current: none. Proposed, after GLOBAL-11:

> ### GLOBAL-12 — BuildWarden is a reference implementation
>
> **Severity:** MUST
> **Check:** agent-judgment
>
> BuildWarden shows the model, the ledger specification and the promise of
> a complete-inputs document signed by secured infrastructure, through a
> system that works as shipped. An operator may run it as it is, or
> replace any of its components with their own, internally secured
> version. So:
>
> - **Trust in a ledger is its operator's.** A ledger is exactly as
>   trustworthy as the orchestrator, the host and the infrastructure that
>   produced it ([What the record proves](../../specs/build-ledger/v1.md#what-the-record-proves)).
>   Nothing makes BuildWarden's project, releases or keys a root of that
>   trust.
> - **The ledger records the build's inputs and its environment**,
>   statically incorporated inputs such as system libraries included, not
>   the system that produced it. What is known about the relay, a driver or
>   another component (its version, release form, source or digest) is
>   unsigned metadata at most: optional, and never needed by a reader.
> - **A rebuilt or patched component is not less trustworthy than an
>   official one.** No interface, record, check, message or document
>   treats a component the operator built, patched, mirrored or forked as
>   second-class, or leads a consumer to expect an official build.
> - **Components standardize interfaces.** A component meets the others at
>   a seam (GLOBAL-08) and may offer reasonable optimizations behind it,
>   but none hard-links to BuildWarden's own releases, artifacts or
>   verification: no release URL, manifest, digest or key of BuildWarden's
>   is built in as a requirement or a trust anchor. GLOBAL-08's asymmetry
>   stands: the orchestrator runs BuildWarden's relay and executor, and
>   which build of them it runs, from which source, is the operator's.
> - **Sources and verification are operator configuration.** Where a
>   component comes from (a release, an internal mirror, a local path, a
>   self-built environment) and how it is checked (a digest, a signature,
>   an allow list, nothing) are configured, and each source is used as any
>   other (GLOBAL-10). A release may be the default source; it is not a
>   preferred one.
> - **The reference implementation verifies nothing by default.** No
>   integrity check of a component (a digest, a signature, an allow list),
>   not even of a digest the configured source itself supplies, runs unless
>   the operator configures it or a design the human approved (FLOW-19)
>   says otherwise: it runs what the configured source gives it.
>
> This rule does not forbid integrity mechanisms. Verification the
> operator configures is honored, and the ledger's own hashes and
> signatures (RELAY-01 to RELAY-05) are what the ledger produces, not a
> check of the system.
>
> The agent part judges a design, in its review (FLOW-19) and, for a
> program item, the umbrella test, and a diff, in tier 2. Each of these is
> a finding: a BuildWarden release, manifest, digest, key or verification
> required by a component or a specification, or built in as its trust
> anchor; a signed ledger record of the system or its components, or such
> a field a reader needs; wording that ranks an official build above a
> rebuilt one; a source or a verification that is not configuration;
> verification on by default that no approved design names. The fix makes
> it configuration or unsigned, optional metadata, or removes it.

Severity and check: none before; MUST, agent-judgment after. Why: Jeff's
direction (the queue file's `source`, and `relay-release-forms-spec` r1
and r2). Enforcement: tier 2 reads the rule from its header (LINT-01); no
tier-1 entry (`tools/tier1/rules.yaml` lists `automated` rules only). The
umbrella test's U6 (`.claude/agents/wf-review.md`) applies it to program
designs. `docs/development/README.md`'s `global.md` entry gains "the
reference implementation".

### FLOW-11 (amend), `docs/development/process.md`

Current:

> The Publish phase fixes CI failures for at most three attempts per distinct
> failure before escalating to a `human` step. A failure that does not reproduce is
> treated as a flaky test under TEST-04: quarantined and filed as a defect, never
> retried until green.

Proposed (the first paragraph unchanged, a second added):

> The Publish phase fixes CI failures for at most three attempts per distinct
> failure before escalating to a `human` step. A failure that does not reproduce is
> treated as a flaky test under TEST-04: quarantined and filed as a defect, never
> retried until green.
>
> A job that was cancelled before any of its steps ran (no runner took it:
> runner capacity, a queue timeout) is not a failure and not an attempt. Any
> loop session, in any phase, re-runs it at most once per workflow run per
> head, in all sessions together: a run whose `run_attempt` is above 1 has had
> its re-run. When the re-run is cancelled the same way, or was already used,
> the session re-runs nothing, records the head's CI as pending with the run's
> URL, and reports it in its return and the run's digest; a later push or the
> human's re-run settles it. A job that ran a step and then failed is a failure
> under the paragraph above.

Severity and check: MUST, automated, before and after; `tools/tier1/rules.yaml`
keeps its owner ("branch protection and PR checks"). Why: two agents read
the current text two ways on 11-24. Enforcement: unchanged; the count is
auditable from the run's `run_attempt`. The agents point to it
(`.claude/agents/wf-publish.md`, `.claude/skills/workflow-tick/SKILL.md`).

## Validation plan

Text only. Tier 0: `make lint`, `make test`. Tier 1: `tier1 designs -base
origin/main` on this design, the rule-index self-check (GLOBAL-12's header
parses, LINT-01), and `wf check` for the approved wording (FLOW-14). Tier
2: the diff against the approved wording. No native host.

## Implementation plan

1. GLOBAL-12 in `global.md` and the README entry, as approved (FLOW-14,
   LINT-01).
2. FLOW-11's paragraph in `process.md`, as approved (FLOW-14).
3. `AGENTS.md`'s bullet (FLOW-14: a pointer, not a restatement).
4. `componentization.md`'s subsection and Amendments entry.
5. `wf-review.md`'s U6 and renumbering; `wf-design.md`'s range;
   `phases.go`'s comment (a7).
6. The re-run pointers and the merge line in `wf-publish.md` and
   `workflow-tick/SKILL.md`.

## Design review

- r1, 2026-11-28: approved at 37fcc44, read at 743f111. Jeff reviewed the
  design in the attended session (workflow-human).
  - Each rule change was asked on its own:
    - rule change GLOBAL-12 approved at 37fcc44 (asked at 743f111; its
      default-verification bullet and closing paragraph reworded by a3's
      fold-in)
    - rule change FLOW-11 approved at 37fcc44
  - a1 (a), a2 (a), a5 (a): as recommended.
  - a3 (b), a change: "verifies nothing by default" covers every integrity
    check of a component, a digest the configured source supplies
    included, unless the operator configures it or an approved design says
    otherwise. Folded into GLOBAL-12, Decision 3, Defaults and the
    componentization.md subsection.
  - a4, a6, a7 as recommended (batch).
  - Sequencing: relay-release-forms-spec's f1-design-r3 is held until this
    item's PR is merged to main.
  - sitting: 2026-11-28, asks: 8 (1 a batch covering a4, a6 and a7)

## Consolidation

- **Landed since the fork:** nothing. The branch forked from `origin/main`
  at `e4f809f` (#149, fix/http-body-trailer), still its head at publish,
  so no merge was needed and nothing on `main` needed reconciling.
- **Not yet landed, related:** relay-release-forms-spec's f1-design-r3 is
  held until this PR is merged (Design review r1). Its redo owns seam 8's
  row in `componentization.md` and the kit's `driver/relaysource`, which
  GLOBAL-12 then binds (a6).
- **Terminology:** "reference implementation", "operator", "configured
  source" and "verifies nothing by default" read the same in GLOBAL-12,
  `AGENTS.md`, `componentization.md`'s subsection and U6. FLOW-11's
  "cancelled before it ran" and "one re-run per run per head, read from
  `run_attempt`" read the same in `process.md`, `wf-publish.md` and
  `workflow-tick`; the agents point to FLOW-11 and do not restate it.
- **FLOW-15 sweep:** text only; no code, so no dead code or duplication.
  `overview.md` is unchanged: no component flow changes.
- **Specification changes:** none; `seams: []`.

## Rollback notes

Revert the PR. No queue field, configuration key or code path changes, so
nothing else needs undoing; relay-release-forms-spec's held redo would then
need Jeff's word on what binds it instead.

## Archive summary

Implemented 2026-11-28 by the cloud loop, as a process item, approved at
design review r1 (`37fcc44`, read at `743f111`) with a3 changed to (b)
and every other assumption at its recommendation.

- **Built.** GLOBAL-12 (`docs/development/global.md`, MUST,
  agent-judgment, indexed in `docs/development/README.md`): BuildWarden is
  a reference implementation; trust in a ledger is its operator's; no
  component may make a BuildWarden release, manifest, digest, key or
  verification a requirement or built-in trust anchor, or record the
  system itself in signed ledger content; sources and verification are
  the operator's configuration, and the reference drivers verify nothing
  by default, a digest the configured source supplies included, unless
  the operator configures it or a design the human approved says
  otherwise. FLOW-11 (`docs/development/process.md`) gains a paragraph: a
  job cancelled before it ran is not a failure or an attempt; it is
  re-run once per workflow run per head, read from `run_attempt`, then
  left pending and reported. `AGENTS.md` points to GLOBAL-12 in **Working
  here**; `componentization.md` gains the subsection **BuildWarden is a
  reference implementation** and an **Amendments** entry. `wf-review.md`'s
  umbrella test gains U6 (old U6 and U7 become U7 and U8; a failed U1 to
  U6 goes to Jeff's review); `wf-design.md`'s range and the `phases.go`
  comment follow. `wf-publish.md` and `workflow-tick` point to FLOW-11 for
  re-runs, and their merge line names the REST merge pinned to the head
  `wf check` passed.
- **Decisions taken:** a GLOBAL rule, MUST, agent-judgment (a1 a);
  GLOBAL-08 unamended, GLOBAL-12 reading its "BuildWarden's relay" as any
  build of it (a2 a); "verifies nothing by default" covers every
  integrity check of a component (a3 b, Jeff's change); no FLOW-19 or
  template change (a4 a); one re-run per run per head from `run_attempt`
  (a5 a); seam 8's row left to relay-release-forms-spec (a6 a); the new
  point is U6, renumbering the rest (a7 a).
- **Rejected:** a RELAY or ORCH rule; a SHOULD; an `automated` check; a
  blanket ban on verification; provenance-only default verification (a3
  a); amending GLOBAL-08; a FLOW-19 list entry; re-runs per session or
  per job, counting a cancel as a FLOW-11 attempt, or a `human` step
  after it; rewording seam 8 here; appending the point as U8.
- **Validated.** `make lint` and `make test` green; text only, no native
  host, and no tier-2 report (a process item has no Review phase).
- **For future designs touching `reference-implementation`, `trust`,
  `operator-configuration`, `component-independence`,
  `relay-release-forms`, `umbrella-test`, `ci-repair`, `ci-rerun` or
  `program`:** a published digest, manifest or key of BuildWarden's is
  information about a release, never a trust root or a default check;
  where a component comes from and how it is verified is configuration
  the operator sets, honored exclusively (GLOBAL-10), and absent it the
  reference verifies nothing. Facts about the relay or another component
  are unsigned, optional metadata at most, never signed ledger content or
  a field a reader needs. A program design must pass U6. A CI job
  cancelled before it ran is FLOW-11's re-run once per run per head, never
  a repair attempt; agents point to FLOW-11 rather than restate it.
