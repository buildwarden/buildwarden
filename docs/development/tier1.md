# Tier 1

Tier 1 is the deterministic half of the checks on a change: the static checks
in `tools/tier1/`, run by `make lint` and by CI's `tier1` job. Its findings
cite the rules below: the format it reads the standards in (LINT-01), the
tiers it maps each rule to (LINT-02), and the report it writes (LINT-05).

See [`README.md`](./README.md) for the rule format.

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
  what the change ships. Whether a change followed the development loop is
  the loop's own tooling's, and is no tier-2 finding;
  `wf-review.md` names the process rules tier 2 still judges.

Hybrid rules split: the mechanical half runs in tier 1, the judgment half in tier 2.
Implementing the tier-1 checks is Deep-dive #2.

---

### LINT-05 — Reproducible, auditable output

**Severity:** MUST
**Check:** automated

Pinned model and low temperature. A stable, diffable structured report (machine JSON
plus human markdown, per UX-02) keyed by rule ID and `file:line`, with counts by
severity. Findings are suppressible with a recorded reason so a re-run does not nag on
an already-adjudicated item.

A report holds findings only: no entry for a rule the change keeps. A later
review of the same feature adds to its report (`wf-review.md` step 5).
