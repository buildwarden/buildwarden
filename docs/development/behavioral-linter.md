# The Behavioral Linter

The behavioral linter is the enforcement arm of this doc set: an agent (plus a
deterministic tier) that checks a change against the standards, runs per-PR and
before cutting a release from trunk, and keeps the project's standards from
eroding.

See [`README.md`](./README.md) for the rule format.

## The load-bearing decision

**The LLM agent must not hold a hard veto over trunk.** It is tempting to let the
agent be the gate; do not. A non-deterministic model holding a silent veto either
blocks good releases on false positives or waves through regressions on false
negatives, and it is not reproducible. Deterministic checks do the blocking; the
agent informs a human who signs off. This is what keeps releases trustworthy and
the gate auditable.

---

### LINT-01 — Every rule is machine-consumable

**Severity:** MUST
**Check:** automated

Each standard carries an `ID`, a `severity` (MUST / MUST-review / SHOULD), a
`check-type` (automated / agent-judgment / hybrid), and a one-line "how to check".
A rule with no check-type is a documentation bug. The rule index is extractable
(parse the `### <ID> — <title>` headers plus the `**Severity:**` / `**Check:**`
lines) so a human and the agent read the exact same source. This is the mechanism
that lets the docs double as the linter's ruleset.

---

### LINT-02 — Two tiers, every rule mapped to one

**Severity:** MUST
**Check:** automated

- **Tier 1, deterministic:** `golangci-lint` + `go test` + custom static checks for
  the `automated`-tagged rules. Examples: a new exported symbol without a doc
  comment (GLOBAL-01); a cgo import under `cmd/warden-io` (EXEC-01); a ledger write
  outside `loop()` (RELAY-01); a surface change with no docs diff (UX-01, ORCH-03);
  a schema change with no doc change (RELAY-05); an input mutation not landing under
  `inputs/` (ORCH-02).
- **Tier 2, judgment:** the agent evaluates the `agent-judgment` rules against
  what the change ships. Whether a change followed the development loop
  (queue state, report format, branch and push hygiene, a design's
  agent-amended lists and wording, FLOW-06) is tier 1's and the loop's own
  tooling's, and is no tier-2 finding; of the process rules tier 2 judges
  the agent part of FLOW-02, FLOW-06, FLOW-14, FLOW-15, LINT-08, LOOP-01
  to LOOP-03 and PROFILE-01.

Hybrid rules split: the mechanical half runs in tier 1, the judgment half in tier 2.
Implementing the tier-1 checks is Deep-dive #2.

---

### LINT-03 — Release-gate policy: deterministic hard-fail, agent advisory-with-teeth

**Severity:** MUST
**Check:** automated

Tier 1 red blocks the release outright. Tier 2 MUST-severity findings require
explicit human sign-off (acknowledge, or dismiss with a recorded reason) before the
release proceeds. A MUST names the trigger that reaches the defect; a finding
the agent can name no trigger for is a SHOULD, except under GLOBAL-06, a SEC
rule, RELAY-01 to RELAY-03 or RELAY-05, and one with a trigger keeps its
rule's severity however unlikely. SHOULD findings are
informational and are listed for the human once: one the agent marks a
`defect` (wrong behaviour a user can reach) is fixed with the MUST findings of
its report, or in one round when a full pass (LINT-04) has none; any other is a
`note` and starts no work. The agent never auto-blocks, never auto-approves
trunk, and never dismisses a MUST finding.

Per PR, the sign-off is the human's merge (FLOW-08): the PR body lists the
open findings, and a dismissal is recorded as a PR comment. A pull request the
loop merges into a program trunk carries its findings, any MUST finding it
deferred among them, into the program's records, and the human's merge of the
program trunk into its trunk signs them off (FLOW-08, FLOW-20). A pre-release a
program trunk tags needs tier 1 green on its commit; the full gate above is
for a release without a suffix. For releases, the gate needs a concrete home (a required PR check a human
toggles, a release-checklist item, or a branch-protection rule), tied to how
releases are cut today (GoReleaser on a tag push). That wiring is decided at
implementation time.

---

### LINT-04 — Scoped to the change

**Severity:** MUST
**Check:** automated

The linter runs on a diff, never the whole repo: the PR diff per-PR, and
`last-release-tag..HEAD` at release, where the last release tag is the
last tag without a suffix (a pre-release, FLOW-20, is not one). Tier 1
also runs over `last-release-tag..HEAD`, as the release runs it, on every
push to a trunk or a program trunk, so a finding a merge brings into the
release range that its PR did not have, such as a `Tier1-Allow` trailer
a squash merge dropped (LINT-05), fails the trunk's head at once and not
first at a tag. This keeps it from re-flagging pre-existing debt and keeps
it cheap and focused, the same spirit as gofmt-on-touched-lines
(GLOBAL-02).

Tier 2 judges a feature's whole diff once. A later review judges, in full
and as new code, only what the branch gained since the last reviewed head
(fixes, consolidation, merge resolutions, a human's commits): whether the
findings are closed, whether the delta breaks a rule, and whether it still
matches the design's decisions. The whole diff is judged a second time only
after a return to Design, or once when the first diff had over 100 files or
10,000 changed lines. Tier 1 runs on the whole diff every time.

---

### LINT-05 — Reproducible, auditable output

**Severity:** MUST
**Check:** automated

Pinned model and low temperature. A stable, diffable structured report (machine JSON
plus human markdown, per UX-02) keyed by rule ID and `file:line`, with counts by
severity. Findings are suppressible with a recorded reason so a re-run does not nag on
an already-adjudicated item.

A report holds findings only: no entry for a rule the change keeps. A later
review of the same feature adds to its report: new findings in full, each
earlier one still open or just closed as one line, nothing else. The agent
fixes text and formatting itself (a document's sentence, a design's
wording, gofmt, line length; nothing in a specification) and records each
such fix; any change to code is the implementer's and is reviewed.

---

### LINT-06 — Invocation

**Severity:** SHOULD
**Check:** agent-judgment

A repo-local agent, triggered three ways: in the Review phase of the development
process, against the feature diff (FLOW-03); per-PR (fixes are cheapest there); and
pre-release from trunk (the diff since the last release tag). The deterministic tier
is plain CI; the agent tier is handed the diff plus the extracted rule index.

The agent's prompt and procedure live in this directory; tool-specific definitions
(`.claude/agents/`, `.kiro/agents/`) are thin wrappers over them (FLOW-14), so every
tool runs the same check.

---

### LINT-07 — Bootstrap in report-only mode

**Severity:** SHOULD
**Check:** agent-judgment

Tier 2 starts advisory-only for a release or two to tune severities and suppress
false positives, then promotes to sign-off-gating once its report is trusted.
Shipping it as a hard gate on day one guarantees a noisy revolt.

---

### LINT-08 — The linter is the doc set's own drift check

**Severity:** MUST
**Check:** agent-judgment

If a rule cannot be expressed as either an automated check or an agent-judgment
prompt, it is too vague to keep and must be sharpened or dropped. Authoring a rule
and authoring its check are one activity: each rule's `Check:` line is its linter
spec.

---

## How the full release gate composes

Cutting a release from trunk runs, in order:

1. **Tier-1 deterministic** — `make lint` + `make test` + the custom static checks.
   Hard-fail.
2. **Full test matrix** — all tiers on all relevant runners (TEST-02, TEST-07).
   Hard-fail.
3. **Security suite** — if the release diff trips GLOBAL-06, the TEST-08 security
   suite plus adversarial pen-tester agent. Hard-fail once designed (Deep-dive #1).
4. **Tier-2 behavioral report** — the agent's findings, signed off by a human.
   MUST-severity findings gate on the human signature, not on the agent (LINT-03).
