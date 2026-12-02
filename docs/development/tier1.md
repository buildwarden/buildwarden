# Tier 1

Tier 1 is the deterministic half of the checks on a change: the static checks
in `tools/tier1/`, run by `make lint` and by CI's `tier1` job. Its findings
cite the rules below: the format it reads the standards in (LINT-01), the
tiers it maps each rule to (LINT-02), and the report it writes (LINT-05).

See [`README.md`](./README.md) for the rule format.

## What it runs on, and what it blocks

Tier 1 runs on a diff, never the whole repository, so it does not flag debt
that was there before the change, the same spirit as gofmt on touched lines
(GLOBAL-02). `make lint` and a pull request's `tier1` job run it over the
change against its base. The release workflow runs it over
`last-release-tag..HEAD`, where the last release tag is the last tag without
a suffix, and so does every push to `main` or a program trunk: a finding a
merge brings into the release range that its pull request did not have, such
as a `Tier1-Allow` trailer a squash merge dropped, fails the trunk's head at
once and not first at a tag.

An unsuppressed MUST or MUST-review finding fails the run, and a failed run
blocks the merge or the release outright. SHOULD findings are printed and do
not fail it. Tier 1 is deterministic: no model takes part in it, and none
holds a veto over a release.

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
- **Tier 2, judgment:** a review evaluates the `agent-judgment` rules against
  what the change ships. The review step is the development loop's, in
  [`buildwarden/buildwarden-ai-workflow`](https://github.com/buildwarden/buildwarden-ai-workflow);
  whether a change followed that loop is no finding against these standards.

Hybrid rules split: the mechanical half runs in tier 1, the judgment half in tier 2.

---

### LINT-05 — Reproducible, auditable output

**Severity:** MUST
**Check:** automated

A stable, diffable structured report (machine JSON, `tools/tier1/report.schema.json`,
plus human text, per UX-02) keyed by rule ID and `file:line`, with counts by
severity. Findings are suppressible with a recorded reason, a `Tier1-Allow`
commit trailer, so a re-run does not nag on an already-adjudicated item.

A report holds findings only: no entry for a rule the change keeps.
