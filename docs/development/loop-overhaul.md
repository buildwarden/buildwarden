# Loop overhaul

This file is the record of an overhaul of the development loop (`wf`, the
phase agents and the rules in this directory) made out of band: by hand, at
Jeff's direction, on 2026-12-01, outside the loop's own process. It has no
design document and no queue item. It is staged in three pull requests:
stage 1 removes false blocks and churn, stage 2 changes authority and
routing, stage 3 folds phases and restructures the state machine.

The reason: 47 of the 82 queue items were the loop amending itself, and
`process.md` grew from 634 to 1,302 lines in three weeks. The audit that
found this proposed 16 more process items; filing them would repeat the
pattern.

Each stage appends what it cut and the evidence for the cut.

## Baseline (before stage 1)

Measured on 2026-12-01 with `wf rounds -state <workflow checkout>`, which
reads the queue and writes nothing. A repeat step is one whose id ends
`-rN`; a return is a `back to design` or `back to implement` history event.
A return drops the steps that were still pending, so the step counts are of
the steps the files still hold.

Totals across the 71 done items (`wf rounds -line`):

```
rounds: 71 done items, 656 steps (9.2 per item), 114 repeat steps, 36 returns (26 to design, 10 to implement)
```

| Done items | Count | Steps | Repeat steps | To design | To implement |
|---|---|---|---|---|---|
| Features | 27 | 453 | 107 | 22 | 10 |
| Process items | 44 | 203 | 7 | 4 | 0 |

18 of the 71 done items have a repeat step or a return. The 11 open items
hold 36 steps and have none yet.

The ten most repeated items (`wf rounds -top 10`), all done:

| Item | Kind | Steps | Repeat steps | To design | To implement |
|---|---|---|---|---|---|
| hyperv-relay-per-build-channel | feature | 40 | 27 | 2 | 4 |
| driver-contract | feature | 33 | 14 | 3 | 1 |
| project-config-trust | feature | 23 | 11 | 2 | 1 |
| build-link-subnet | feature | 22 | 7 | 2 | 1 |
| design-front-matter-retrofit | feature | 20 | 7 | 3 | 0 |
| relay-release-forms-spec | feature | 20 | 6 | 3 | 0 |
| container-inputs | feature | 24 | 6 | 1 | 0 |
| firecracker-driver | feature | 21 | 6 | 0 | 1 |
| relay-conformance-timeout | feature | 16 | 6 | 0 | 1 |
| program-autonomy | process | 10 | 5 | 2 | 0 |

## Stage 1: the per-item runaway check (C12)

Removed:

- `runaway_factor`, and the escalation and hold it drove in `wf next`, the
  waiting count and `QUEUE.md`'s Needs Jeff;
- `wf reestimate`, and the program item's first-runaway exception;
- the step estimate at intake (`wf new -estimate-steps`, `-estimate-runs`),
  its size guide, and the estimate columns of `wf status` and `QUEUE.md`;
- FLOW-13's work budget and its counting exceptions, the digest's runaway
  entry, and "raise an estimate only on Jeff's word".

Kept: the per-run step caps (`run_budget`, `native_budget`), the escalation
on a third return to Design, and `budget.spent`, which the digest reports in
one line and nothing compares. A queue file that carries an estimate and a
`config.yaml` that carries `runaway_factor` still load.

Evidence, from the queue files and digests of 2026-10-28 to 2026-11-30:

- No firing caught a runaway. Eight items were flagged; all were at or near
  done (four waited only on human steps, under a runs trigger since removed;
  the other four had only `f6-open-pr`, a merge confirmation or Close left).
- Every firing, and about six raises made ahead of one, ended with the
  number raised and no work stopped or re-scoped.
- The intake guide said 7 to 9 steps for a small feature, below the step
  template's own 11 to 12: all 13 features first estimated at 9 or fewer
  overspent.
- The one loop the record holds, jks-test-skip-without-jdk's
  `f3-implement-r2` released twice at head `216ce36` on the same failing
  check, was not caught by the estimate (the flag came later, with only the
  merge confirmation left). An agent noticed it and raised a question.

Replaced by a stall detector: when two claims of a step in a row end in a
release by an unattended worker, or a failed done-when under its lease, with
the item's branch head unchanged, `wf release` or `wf done` raises a blocking
question naming what failed, and the step waits for its answer. The only
state is the head each `released` or `failed` history line now names. A
release or failure at a head `wf` cannot read (no branch yet, a missing
checkout) is not counted, and neither is a session's bulk release
(`wf release -session`, `-stale`). The claim that stalled is not counted
again, so the answer gives the step two tries. Both tries can fall in one
run: `wf next` offers a released step again to the run that released it.

## Stage 1: rule-change clearance, tooling fixes, the no-design check (C14 a, c, d)

Removed:

- the automated rule-change clearance: the "rule changes cleared (FLOW-14)"
  check at the Implement, Review, Publish and refresh done-when and as merge
  gate point 9, the `rule change <ID> approved at <sha>` lines and the code
  that matched them, and the classification of a branch's paths at its merge
  base;
- the merge-base tier-1 comparison: `tools/workflow/enforcement-check.sh`,
  `make enforcement`, `wf drops` and CI's "main's enforcement" step;
- the `no-design` label, CI's `labeled` and `unlabeled` triggers, and
  `wf sync-shape` with CI's program sync step.

Changed:

- tier 1's "code changed and no design is in the diff" (FLOW-01) is a hint and
  fails nothing; `-no-design` still silences it;
- FLOW-14 gains a route: a tested bug fix to `tools/workflow/`, `tools/tier1/`,
  the native wrapper or a skill, one that makes a check more correct or more
  lenient on an observed false block, is an ordinary PR with one fresh-context
  review of its diff. A change to what the merge gate, the release gate, the
  autonomous merge, the native push and tag scripts or the FLOW-18 check
  accepts keeps a design and a review;
- a PR that touches a rule file says so in its body, and FLOW-14 carries the
  brake on new self-policing text.

Kept: `rule_changes` in a design's front-matter, its approval by name in the
design review, the Plan gate's comparison with the approved design, and the
refusal of a program sync whose resolution edits a rule or machinery path
(`wf sync-program -head`). An older design's `rule change <ID> approved at
<sha>` lines are read past.

Evidence, from both verifiers of the audit:

- The clearance never stopped an unapproved rule edit: no hit in 50 digests,
  82 queue files or any review report, where every clearance line is `ok`.
- Its false blocks: jks-test-skip-without-jdk, finished at `216ce36`, held
  about 2.3 days on a `needs:` line; driver-contract's Review failed on a
  `wf drops` defect of main's; and an attended session recorded a TEST-02
  approval Jeff did not mean, to get past it. Its repairs were #105 (561
  design lines), #133 and #145 (+1,361 lines).
- Seven of the ten failed tier-1 CI runs outside tier 1's own branch were the
  FLOW-01 no-design check, all on hand-made fix, chore, spike or sync PRs,
  none on a loop feature branch. All seven PRs labelled `no-design` merged.
- About 24 of the 47 process items were small tool or wording fixes of 4 to
  5 steps, with designs of 100 to 700 lines (493 for +60/-13 of shell in
  #155, 710 for +26 skill lines in #162).
- The diff review stays because it is what caught the two recorded tooling
  defects that failed open (program-north-star: merge gate point 5, and a
  skill that allowed deleting a remote branch).

## Stage 1: a merged pull request is GitHub's answer (C14 b)

Removed: every proof of a merge from git history. `wf` no longer looks for a
commit on the trunk whose subject names the pull request, compares trees, or
replays a squash with `git merge-tree --merge-base`; FLOW-16's paragraph
describing those proofs went with them. CONTRIBUTING.md's git floor for
`wf` drops from 2.40 to 2.38, which `git merge-tree --write-tree` needs.

Now: a pull request is merged when `GET repos/{owner}/{repo}/pulls/{N}`
reports `merged: true`, and its `merge_commit_sha` is what the queue records.
A read that fails is not merged, and every check runs as before. Once the
pull request is merged, the item's earlier done-when checks in that
repository report the merge and pass, as #163 arranged; #163 asked GitHub
only after the git proofs held, and this asks GitHub alone.

Kept, as both verifiers required: at the merge step, each head of the branch
still around, on the remote (one `git ls-remote`) and in the checkout, is
compared with the head the pull request merged, from the same response. A
head that is that commit or an older one of it is reported safe to delete;
any other fails the step and names the commits a deletion would lose. A
remote that cannot be read fails the step too, and is not read as a branch
that is gone.

Also kept: the trial merges of the program sync and of the area check, which
use `git merge-tree` to answer a different question.

Evidence, from the audit's verifiers and `wf rounds`:

- Five process items patched merged-proof edge cases, each after a merge
  Jeff had already made: wf-merged-counts-as-pushed (4 steps),
  wf-squash-merged-pr (4), wf-squash-after-base-moved (5),
  release-gate-squash-trailers (5) and loop-merged-pr-progress (in flight).
  The first three record hand-advances for #78, #79, #90 and #104. The audit
  notes that release-gate-squash-trailers also fixed a real defect, release
  trailers lost in a squash.
- The proofs' one real catch: 13 seconds after #107 merged, a publish agent
  pushed `82cc0ef` and re-created the branch with a commit not on `main`.
  The head comparison still catches that case.

## Stage 1: standing frictions (C16 a, c, e)

Removed: `lll` and `gocyclo` on `_test.go` files, the `auto-tidy` workflow,
and the intake skill's paragraph that worked around wf's flag parsing.

Now:

- Both linters stay on non-test code at the same limits (99 columns, 15).
  `make fmt` also runs `golangci-lint fmt -E golines`, which wraps a non-test
  line over 99 columns.
- `wf` reads a flag wherever it stands. A word that is not a flag fails the
  command and names the word; only `wf commit` takes such words, its paths.
- CI's `tidy` job is the one check of `go mod tidy`.

Evidence, from the audit's verifiers:

- About 31 lint-only fix-up commits in 17 of about 40 feature PRs (#115 to
  #163), about 17 of them naming tests; none is credited with a defect.
  Splits of production functions that `gocyclo` forced stay.
- `auto-tidy` failed 44 of 44 scheduled runs since 2026-02-02, each at
  `make lint` with exit 127, before the step that commits.
- `wf` stopped reading flags at the first word that was not one and said
  nothing, so a `-hold` or `-urgent` after an unquoted value was dropped.

Not in the repository: the cloud environment's `golangci-lint` is built with
go1.25 and refuses this module (go 1.26.3), as on 2026-12-01. The fix is one
line in the environment's setup script, the `go install` of CI's `lint` job
with `GOTOOLCHAIN` set to the module's Go.

## Stage 1: the program rule in its own file; one home per rule (C13 b, d)

Moved: FLOW-20, FLOW-08's merge gate and program sync, and the program
clauses of FLOW-03, FLOW-04, FLOW-05, FLOW-06, FLOW-07, FLOW-14 and FLOW-19,
from `process.md` to [`program.md`](./program.md). The rule text and the gate's
points are moved as written; nothing a program item is held to is dropped.
`process.md` keeps one sentence that says who reads `program.md`, and one in
FLOW-08 that names the gate.

Removed:

- the native commit-and-push paragraph from the six `wf-*.md` agents, the
  same seven lines in each. The `workflow-native` skill has it and now tells
  the agent it dispatches.
- FLOW-17's account of how the native tag and push scripts work. The
  `workflow-native` skill, the scripts, their tests and
  `settings.native.json`'s denies hold it.
- in `wf-publish.md`, the second copy of the cancelled-job sentence, the
  second and third statements of one loop merge at a time, and the program
  clause on CI repair.
- "while FLOW-20 stands" and bare `(FLOW-20)` citations in the agents and
  skills where they restated the rule. Each file that acts differently on a
  program item names `program.md` once.

Kept: FLOW-11's cancelled-job paragraph, which no code enforces and which
has an incident (2026-11-23) and a use (2026-11-30).

Sizes, lines / words:

| File | Before | After |
|---|---|---|
| `process.md` | 1,291 / 12,307 | 971 / 8,824 |
| `program.md` | none | 327 / 3,365 |
| `wf-design.md` | 130 / 1,298 | 122 / 1,235 |
| `wf-guide.md` | 34 / 289 | 26 / 232 |
| `wf-implement.md` | 50 / 437 | 42 / 380 |
| `wf-plan.md` | 54 / 524 | 46 / 462 |
| `wf-publish.md` | 198 / 2,120 | 188 / 2,003 |
| `wf-review.md` | 179 / 1,802 | 172 / 1,746 |
| `workflow-human` | 231 / 2,306 | 232 / 2,303 |
| `workflow-intake` | 178 / 1,701 | 178 / 1,706 |
| `workflow-native` | 341 / 3,034 | 340 / 3,029 |
| `workflow-tick` | 400 / 3,574 | 400 / 3,564 |

Evidence, from the audit's verifiers: FLOW-20 was 243 lines and about 2,560
words of `process.md`, a fifth of it, and 34 lines outside the rule named
it; the native-push paragraph was byte-identical in six agent files. This
lowers reading and amendment cost. Nothing shows it lowers review rounds.

## Stage 1: summary

Removed:

- the per-item runaway check, `wf reestimate`, the intake estimate and
  FLOW-13's work budget, with the `re-estimate` record kind;
- the automated rule-change clearance, merge gate point 9 (the gate keeps
  its numbers: 10 is still 10), `enforcement-check.sh`, `make enforcement`,
  `wf drops`, the `no-design` label and `wf sync-shape`;
- every proof of a merge from git history;
- `auto-tidy.yml`, `lll` and `gocyclo` on test files, and the intake
  skill's flag-order workaround;
- the native-push paragraph in six agents, FLOW-17's account of the native
  scripts, and FLOW-20 from `process.md`.

In their place: the stall detector; one sentence in a PR body when it
touches a rule file; FLOW-14's ordinary-PR route for a tested tooling fix;
GitHub's `merged` with the head comparison before a branch is deleted;
`make fmt` wrapping long lines; flags read anywhere on a `wf` command line;
`program.md`; and `wf rounds`, which gives the baseline above and the same
numbers after each stage.

For Jeff, on the `workflow` branch (none is needed for `wf` to run; old
keys and fields are read past):

- `config.yaml`: delete the `runaway_factor` line.
- `README.md`: delete `runaway_factor` from the `config.yaml` row and the
  sample; change the `budget:` comment to say `spent` is reported and
  nothing compares it, and drop `estimate` from the sample; drop
  `re-estimate` and `wf reestimate` from the records section and the
  command list; change "an open blocking question or a spent runaway
  budget" to "an open blocking question"; add `wf rounds` to the command
  list.
- Queue files: nothing. `budget.estimate` may stay or go.

For Jeff, in the environment and on GitHub:

- the cloud environment's setup script installs `golangci-lint` v2.15.0
  built with the module's Go (`GOTOOLCHAIN=go1.26.3 go install
  github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0`); the
  installed 2.5.0, built with go1.25, refuses the module, and `make fmt`
  now needs it;
- delete the `no-design` label from the repository, and `auto-tidy` from
  the branch protection's required checks if it is listed there;
- a native machine that keeps a built `dist/wf` rebuilds it from `main`
  after the merge: an older `wf` still applies the removed checks.

Left for Jeff to decide: whether CI should print, without failing, the
changed files under `docs/development/`, `tools/tier1/`,
`tools/workflow/check/` and `.claude/`. Both verifiers of the audit asked
for it; stage 1 added nothing mechanical in the clearance's place.

Left for stage 2 (authority and routing): `rule_changes` in a design and
its approval by name, the Plan gate's comparison with the approved design,
the sync's refusal of a resolution that edits a rule or machinery path
(so the profile's `rules.paths`, `machinery` and `rule_jobs` stay), who may
merge what, and the hold. Left for stage 3 (phases and the state machine):
the phases and their steps, the step templates, the refresh and merge
steps, and the queue file's shape.

## Stage 2: amend in place instead of returning to Design (C04)

The Stage 2 entries are in the order the units were made, and a later one
replaces parts of an earlier one, marked where it does. "Stage 2: summary"
at the end is the rule as merged.

A return to Design re-seeds the design, a human design review and the plan.
Before this stage it was also the only remedy for a front-matter list that
was short, and for one unnamed error case the code kept.

Now (FLOW-06):

- An agent amends in place, in any phase after Design: an added area
  (`wf declare`, which Plan no longer refuses and which no longer asks that
  the approved design's surfaces or rule paths imply the area), `surfaces`,
  `rules` (the list need not be complete), a feature's `rule_changes`
  `paths`, and a driver added to `drivers` when the diff changes no path in
  its area and `native_validation` is unchanged.
- Jeff's, as one blocking question raised with `wf declare -ask`, with no
  phase change: `seams`, `security_boundary`, `alters_relationships`,
  `design_review`, a `drivers` or `native_validation` change that adds or
  removes a validation host, and a removed area. The attended session that
  records his yes makes the change and records `Amendment ... approved at
  <sha>`, the commit the Plan gate then compares with.
- As built: behaviour the code has, the design does not name and the work
  keeps is one `As built` bullet and the same question to Jeff. The review
  judges the bullet with the diff. It was the third remedy in `wf-review.md`,
  beside removing the behaviour and returning to Design; C05 made the
  return Jeff's answer, so there are two.
- The Plan gate's comparison since the approval is narrowed to `seams`,
  `security_boundary`, `alters_relationships`, the blocking hosts, `repos`
  and which rules change. It no longer compares areas or a feature's rule
  paths.
- Each amendment is one bullet in the design's Design review section, and
  Publish copies the bullets into the PR body.

Kept:

- A new repository and a new rule change still return to Design (a
  decision that cannot work as written did too, until C05 sorted it by
  its test), with the fresh review and the escalation
  on the third return. 18 of the 26 recorded returns were Jeff changing a
  decision (13) or a real design defect (5).
- A driver's area is still added only where the approved design lists the
  driver and declares no shared area: a driver's tree the design did not
  plan to edit can add a validation host.
- `design_review` stays out of agents' hands. Right after wf-gate-rest's
  mode changed to the process test, that test caught a merge-gate bypass.
- A kept behaviour always gets Jeff's yes and the reviewer's reading.
  project-config-trust's kept behaviour, read again as a delta, produced
  a14: a reproduced out-of-memory crash on a `./warden.toml` linked to
  `/proc/self/pagemap`.
- A process item's rule paths are still compared after its process test,
  which read them.
- Tier 1's `drivers-claim` and `design-front-matter` checks are unchanged;
  only what a finding costs changed.

Where the audit's two verifiers differed, the stricter was taken: every As
built entry is a question to Jeff (one verifier asked that only for an item
with a security boundary, or a default, fallback, trust or input-handling
choice), and the blocking hosts and `repos` stay in the Plan gate, which
both left out of its list.

Evidence, from the verifiers' re-check of the 26 returns to Design:

- 4 were front-matter alone, and none found a defect:
  detached-prepare-windows-exe (`drivers` widened to all five; 3 steps and
  24 hours for Jeff's "as recommended, no native validation added"),
  program-autonomy (`rule_changes` paths; "implementation stands"),
  wf-gate-rest (the review mode) and design-front-matter-retrofit r3
  (`rules` lacked BOOT-06 and BOOT-02; it reached the third-return
  escalation and waited 18 hours).
- 2 were "code kept, design amended": project-config-trust F1 (design,
  review and plan repeated; estimate 14 steps, spent 21) and seam-specs.
- The Plan gate's comparison of areas and rule paths has no recorded
  catch. Of 79 `declared at` history lines, the only changes after an
  approval were one seam (a return this stage keeps), one area added
  before the review, and wf-gate-rest's mode.
- The verifiers put the saving at 3 to 6 of the 26 returns and 10 to 25
  steps, most of it calendar time on unattended items.

For Jeff, on the `workflow` branch: in `README.md`, the sentence on `wf
declare` reads "nothing in Plan; from Implement on, an agent may only add
areas within the approved design". It becomes "after Design an agent may
only add areas (a driver's area only within the approved design), and `wf
declare -ask TEXT` raises a blocking question for a change that is Jeff's".
No queue file changes: an item in flight reads as before.

## Stage 2: designs state decisions; one test for what goes to Jeff (C05)

Before this stage a design was read as a literal contract: "Plan follows
the design literally", and an implementer that found a decision could not
work as written returned to Design, which re-seeded the design, a human
design review and the plan.

Now (FLOW-06):

- One test, by paths and fields, says what is Jeff's. A finding is his when
  resolving it would change a file under `specs/` or `conformance/` or a
  seam; text under `docs/book/src/guide/` or which config values are read;
  a default, override or fallback (the As built entries of C04 are this
  point); the Security note or a security bound; an option he chose among;
  the expectation of an existing test of approved behaviour or of a native
  validation case; or the front-matter fields C04 gave him.
- What is his is one blocking question (`wf declare -ask`), with findings
  met together batched into it, and no phase change. The agent finishes
  the tasks the answer cannot change and returns `waiting on q<N>`; the
  tick releases the step, and the next agent on the branch applies the
  answer, with rework added to the plan as tasks.
- Everything else is the agent's. Where the code does not do what the
  design says, it is a deviation: one entry in the design's new
  **Deviations** section, written in the commit that makes it, copied to
  the PR body and judged once by the review. Mechanism the design does not
  name needs no entry.
- The review compares the diff with the design's Decisions. A departure
  with no entry is a MUST, and so is an entry that meets the test and was
  not asked. A deviation that meets none of it is not a finding.
- A return to Design is left for three cases: Jeff answers "redesign"; his
  answer adds, changes or removes a requirement of a seam's specification;
  or the work needs a repository or a rule change the design lacks. A
  failed native validation and a consolidation finding go back to
  Implement, which applies the same test.
- `TEMPLATE.md`: each decision is numbered and stated once; a call
  sequence, a syscall, or a byte or retry count is not a decision unless
  the number is the decision (a security bound, a retry a user sees);
  **Design** is a proposal as to mechanism; a Validation plan case names
  what it expects to observe; a design with no `seams`, `security_boundary:
  none` and `alters_relationships: false` aims at one page.

Kept:

- The human design review of a seam-level change, and the review, plan and
  escalation on the third return that a return to Design brings.
- **Decisions**, **Defaults and overrides**, the Security note and the
  Validation plan in the template, with every section `wf check` asks for.
  The one-page tier is chosen by front-matter fields that only Jeff
  changes after an approval, and drops no section.
- The review's reading of the diff against the design. It is what caught
  the departures on record: driver-contract `dd370cbbf4f4` finding 1 (a
  blocked doctor printed "ok", and a test was changed to expect it) and
  `ab5a4674ea98` finding 4, project-config-trust F1, firecracker-driver
  finding 5.
- C04's rule that a kept behaviour the design does not name is always a
  question to Jeff.

Where the audit's two verifiers differed, the stricter was taken: a
question blocks the tasks that depend on it (one verifier had the agent
proceed on its recommendation and Jeff check at the PR); the template
keeps its sections and gains no second template (one verifier called a
lighter tier a risk, so the tier is set by front-matter, not by the
designer's judgment). The Design review, Consolidation and Archive summary
sections stay in the design file, since `wf` reads them: stage 3.

Evidence, from the verifiers' re-check:

- Of the 26 returns to Design, 13 came from Plan, Implement, Review or
  validation. None of the fresh design reviews that followed one caught a
  defect: all 10 answered questions raised after a return took the
  recommendation.
- container-subnet-cross-home-race: Decision 5 fixed "`network ls` then
  one `network inspect`"; the return cost 4 minutes of design work, 27.8
  hours for "(A)" as recommended, and 31.4 hours until Implement resumed.
- driver-contract task 20 (TOML key case): Jeff answered in 4.9 hours;
  Implement resumed after 79.3, the rest being the reset. Under the test
  it is still his (which config values are read, `specs/`), and so is the
  clean row (`conformance/driver/`, native case 6). Both changed the
  driver contract, so both would still return.
- seam-specs: Jeff ordered by hand that 34 divergences be recorded as
  found and approved once. Batching is now the rule.
- The verifiers put the saving at about 4 returns removed outright
  (counted with C04's) and the reset removed from about 6 more: 20 to 30
  steps and 6 to 10 sittings.

Not done: the audit's probe step for `wf-design` (check a design's factual
claims before review), which both verifiers supported, was not in this
unit.

## Stage 2: review and consolidation findings are fixed where they are found (C06)

Before this stage nothing routed an open tier-2 MUST at the end of Review:
`wf-review.md` said "the tick sends MUST findings back to `wf-implement`",
the tick's procedure named only a red tier 1, and Review's done-when asks
for a report, not for its findings. Consolidation could fix "wording and
terminology" only, so anything else was a return to Implement and a replay
of review, guide, merge-main and consolidate; and what consolidation did
commit was reviewed by nobody.

Now (FLOW-06, FLOW-10):

- One routing rule, in the tick's step 4: no review ends on a red tier 1
  or an open finding of severity `MUST`. `wf-implement` is dispatched with
  the report for the fix and `wf-review` again on the delta, inside the
  same step. An open MUST gets one such round; one still open after it
  goes to the PR body (LINT-03: tier 2 never blocks on its own), or is
  deferred on a program item as before.
- A review after a fix or a consolidation judges the delta: tier 1 on the
  whole diff, tier 2 with full judgment on the branch's own commits since
  the last report's head, earlier findings carried with their status. A
  review after a return to Design reads the whole diff. (C10 made every
  later pass a delta and the carry one line per finding.)
- `f6-consolidate` and a feature's refresh fix in place what meets none of
  FLOW-06's test (a duplicated helper, a missing planned test, a test's
  timing), up to 150 added plus removed lines outside `docs/design`,
  re-running `make lint` and `make test`, each fix a `Fixed in
  consolidation` line. Past the cap the rest returns to Implement.
- When a consolidation's or refresh's own commits change any file but the
  item's design document, `wf-publish` returns `review-delta` and the tick
  dispatches `wf-review` on the delta before the step ends, on the first
  pass too. This is an instruction inside the step, not a seeded step: it
  needs no change to the step templates or to `Back()` (stage 3), and
  in-flight items keep their steps.

Kept: the first independent review in full; consolidation's own first
pass, which found what review missed twice; a re-review of every fix
commit; native validation and its return to Implement.

Not done here (stage 3, `queue/phases.go`): a return to Implement still
re-seeds the whole tail; replays the tick closes inline still count
against the run budget; `Back()` still drops pending host steps; no path
test decides guide, merge-main or consolidate.

Evidence, from the verifiers' re-check: of the 10 returns to Implement, 3
came from consolidation (firecracker-driver's `hashFile` duplicate,
hyperv-relay-per-build-channel r2's missing plan-task-36 tests,
relay-conformance-timeout's review MUST, which passed guide and merge-main
first: 16 steps against an estimate of 8); each cost 5 to 6 counted steps
and 7 to 14 minutes. In-step fixing already worked where it happened
(firecracker's `f4-review`, hyperv r4 "Fixed in-step"). Fix rounds do
carry defects: hyperv `f4-review-r4` found MUST M4 in a fix commit, and
firecracker's consolidation commit 5914299 broke a specification against
its schema, caught only because an unrelated return forced a re-review;
hyperv's 5ac5532 changed `clean.go` in consolidation unreviewed. Hence
the delta review. The verifiers' estimate is about 12 to 17 fewer counted
steps over the record, not measured; the 5 returns from native validation
are untouched.

## Stage 2: the fix round reads the report and is gated before review (C08)

Before this stage `wf-implement.md` had no instruction for a fix: its
step 1 was "work the plan in order", the tick handed every agent five
strings (feature, step, three paths), and the lint of another platform's
files rested on the fixing agent alone. C06 added one sentence pointing
an in-step fixer at the report; this unit makes it the whole route.

Now:

- `wf-implement.md` has a "Returned for a fix" section, taken in place of
  step 1 when the tick hands over a review report or the newest `back to
  ...` history entry is `back to implement`: read that entry and the
  newest `reports/<feature>/<head12>.json` and `.md`; fix the red tier 1,
  the open MUST ids (and, since C10, the `defect` SHOULDs) and the named
  failure, and the same defect elsewhere on the branch; do not walk the plan again; return each id with its
  commit and how it was verified. After a `back to design` the plan's
  changed tasks are worked as before.
- The tick's dispatch names what each agent must read: the queue file,
  the design, the newest report and the newest `back to ...` entry, with
  no summary of its own, and nothing an implementer returned goes to
  `wf-review`.
- Inside a review's fix loop the tick continues the `wf-implement`
  subagent the run already has, with the report's path, and falls back to
  a fresh one, which the section above serves. The reviewer is always
  fresh.
- The fast gate has a platform half `wf` runs (`platform_gate` in the
  profile file, `check/platform.go`): `GOOS=<os> make lint` for each of
  Linux, Windows and macOS, the host's apart, for which the branch's diff
  has a Go file tagged by its name or its `//go:build` line. It runs
  wherever the fast gate does (`wf done -run` in Implement and Review),
  and the tick runs `wf check -run` after a fix and before the re-review,
  so a red gate goes back to the fixer without costing a review. A branch
  whose profile file predates the key has no platform gate until it
  merges `main`.

Kept: the fresh, independent review of every fix; the cold start, which
is the only route for a return from a native machine or a later run; the
report format, which already carries rule, file, line, finding and
suggestion.

Not done: a structured `wf back` brief, a hand-off note beside the
report, a "class of defect" field in the report, and `-report` and
`-findings` flags on `wf back -to 3` (the risk verifier's alternative to
the brief; the back entries already cite their evidence path).

Evidence, from the verifiers' re-check: of 18 to 23 `implement-rN` steps,
8 to 12 followed a return to Design and need the revised plan, 5 came
from a native machine, and about 4 were a review or consolidation finding
in the same run; the in-step loop is where most fixes are made
(firecracker-driver wrote five reports inside one `f4-review`). Of the
re-reviews that found a new MUST in a fix, one was a class missed
(hyperv-relay-per-build-channel 29a57eaea52f M4, the third variant of a
service read reported as "not installed") and one a skipped lint
(firecracker-driver e68c41338370 finding 17, errorlint in
`slots_linux.go`: "the commit's FLOW-17 per-platform lint was missed").
The verifiers' estimate is 1 to 3 rounds over the record, plus a cheaper
start for each return to Implement (10 on done items by `wf rounds`; the
verifier counted 11 events with an open item's); not measured, and no
transcript shows whether a continued implementer does better than a
fresh one.

## Stage 2: review converges (C10)

What changed, in `wf-review.md`, `behavioral-linter.md` (LINT-02 to
LINT-05), the tick's step 4, `wf-implement.md`, `wf-publish.md` and
FLOW-06:

- One full tier-2 pass per feature. Every later review judges the delta,
  everything the branch gained since the last reviewed head (fixes,
  consolidation, merge resolutions, a human's commits), as new code with
  full judgment, and answers three things: are the findings closed, does
  the delta break a rule, does it still match the design's decisions. A
  second full pass is made only after a return to Design, or once when
  the first diff had over 100 files or 10,000 changed lines. Tier 1 still
  runs on the whole diff every time.
- A delta pass adds to the report: new findings in full, each earlier one
  still open or just closed as one line, nothing else. Reports have no
  entry for a rule with no finding. The file is still
  `reports/<feature>/<head12>.json` and `.md`, which Review's done-when
  and merge gate point 5 key on; an open MUST or MUST-review is always
  carried, because the gate reads only the newest report
  (`TestDeltaReport`). No Go changed but that test.
- The reviewer fixes text and formatting itself (a document's sentence,
  the design's wording and lists, gofmt, line length; nothing under
  `specs/`, since the final pass), where the fix meets none of FLOW-06's test.
  Any change to code goes to the implementer and gets a delta pass. This
  replaces "Fixing findings is not your job".
- A MUST names its trigger. A finding the reviewer can name no trigger
  for is a SHOULD `note`, except under GLOBAL-06, a SEC rule, RELAY-01 to
  RELAY-03 or RELAY-05; one with a trigger keeps its severity however
  unlikely (the final pass dropped the "hypothetical or unlikely"
  downgrade, as the evidence verifier asked).
- Each SHOULD is a `defect` (wrong behaviour a user can reach) or a
  `note`. Defects are fixed in the round the MUSTs start, or in one round
  when a full pass has no MUST; a delta pass's defect starts none. A note
  starts no round, no SHOULD returns an item to Implement, and the PR
  body lists the open SHOULDs once.
- Tier 2 reviews what the diff ships. The loop's own bookkeeping (queue
  state, report format, branch and push hygiene, FLOW-07, FLOW-10,
  FLOW-17, LINT-06, LINT-07, LOOP-04 to LOOP-09) is no tier-2 finding, and
  the design's wording and the lists an agent amends are amendments
  (C04), never a MUST.

Kept: the first independent full review; full judgment on every fix,
which is where re-reviews found real defects
(hyperv-relay-per-build-channel M4, driver-contract finding 4,
firecracker-driver 13, 15 and 18); the agent part of FLOW-02, FLOW-06,
FLOW-14, FLOW-15, LINT-08, LOOP-01 to LOOP-03 and PROFILE-01 in tier 2; tier 1 on every head; the merge gate's reading of open MUSTs.

Where the verifiers differed: the delta's full judgment and the SHOULD
classes are the risk verifier's, and so is the rule list, which keeps
FLOW-02's judgment of the design's accuracy as that verifier asked.
Self-fixes are held to text and lint, the evidence verifier's stricter
limit, and so is the likelihood rule: a trigger requirement only.

Evidence: 57 reports on 26 features; 31 re-reviews, of which 20 added no
new finding; 138 SHOULD findings, 91 of them under TEST and GLOBAL rules;
about 554 rule entries, mostly sign-offs. hyperv-relay-per-build-channel's
report grew from 14 KB to 44 KB over seven reports with five SHOULDs
carried open and never fixed. One re-review in 31 found what the first
full pass missed (driver-contract 78a4a6ea0e8b, on a 191-file diff),
which is the second-pass trigger. SHOULD-only rounds: build-link-subnet
and pre-release-cleanup; firecracker-driver findings 9 and 10 were real
bugs labelled SHOULD, which is the `defect` class. The verifiers'
estimate is 3 to 5 rounds over the record and about half the report
volume; not measured.

## Stage 2: the final pass (review findings)

Four reviewers read the finished stage-2 diff. What they found and what
changed:

- An answer to a `wf declare -ask` question had an applier only on the
  plain Implement path. Now: an agent that returns `waiting on q<N>` is
  always released, never done, so the phase that asked runs again;
  `wf-implement` applies each answered question before anything else, in
  a fix round too, and records it as `Amendment ... per q<N>`; the tick
  sends `wf-implement` first when a Review, Guide or Publish step's item
  has an answer the branch does not name; the review raises an answer
  that is not on the branch as a MUST.
- Points 2 and 3 of FLOW-06's test sent ordinary fixes to Jeff. Replayed
  on hyperv-relay-per-build-channel, six fixes the record settled without
  him (review M2 and r4 M4, native C2, F2, F3, F6) met them, and so did
  container-subnet-cross-home-race's five-reading retry. Point 2 is now
  config keys, flags, exit codes and documented output formats; point 3
  is defaults, overrides and fallbacks only; a bounded, reported retry is
  none, and a fix that makes a failure stop and say why (UX-04) is the
  agent's.
- The reviewer's rule list dropped rules that give Review a part. Tier 2
  again judges FLOW-02 (the Security note, `seams`, `security_boundary`
  against the diff) and Review's part of LOOP-01 to LOOP-03 and
  PROFILE-01; "never a MUST" covers only the lists an agent amends.
- `wf`: the approval baseline moves only on an `Amendment` bullet that
  names a blocking question the queue holds as answered, and never back
  to a commit a review recorded; a release while a blocking question is
  open counts toward no stall; `wf declare -ask` takes `-option`, the
  first recommended, so a question with three options no longer records
  "yes"; an over-limit refusal after Design says "ask", not "back to
  Design"; an area the map lacks is a wrong name, not a question.
- Also: RELAY-08's unplanned claim field is a question, not a return;
  removing a driver is Jeff's; the reviewer fixes nothing under `specs/`;
  the "hypothetical or unlikely" downgrade is gone; a program item's
  finding under points 2, 3 or 6 that FLOW-20 does not make blocking is
  taken as assumed and recorded.

## Stage 2: summary

Who may do what, as merged:

- **The agent that meets a finding** fixes it where it stands. It amends
  `areas`, `surfaces`, `rules`, a feature's rule `paths` and an untouched
  driver in place; records a departure from the design as one Deviations
  entry; and builds mechanism the design does not name with no entry.
- **Jeff** decides what meets FLOW-06's seven-point test (specifications
  and seams, the documented interface, defaults and fallbacks, security,
  an option he chose, an approved test's expectation, his front-matter
  fields). He is asked once, by one blocking question with its options,
  and the item stays in its phase. Front-matter is applied by the
  attended session, anything else by `wf-implement`.
- **A return to Design** happens only on his "redesign", on an answer
  that changes a seam specification's requirement, or for a new
  repository or rule change. Consolidation and a failed native
  validation return to Implement, never to Design.
- **The review** judges the whole diff once and every later change as a
  delta. A red tier 1, an open MUST and a `defect` SHOULD are fixed
  inside the reviewing step, a MUST in one round, by an implementer that
  starts from the report. The reviewer fixes text and formatting only.
- **Consolidation** fixes up to 150 lines in place and has its commits
  reviewed as a delta.
- **`wf`** lints each other platform the branch's tagged files need, with
  the fast gate.

Kept, because the record shows each catching real defects: Jeff's design
review on seam-level designs and the delta review after a return; the
first independent full tier-2 review; full judgment on every fix commit;
native validation, which caused 4 to 5 of the 10 returns to Implement,
all real; the third-return escalation; the merge gate's reading of open
MUSTs; Jeff merging every trunk. The Plan gate still compares `seams`,
`security_boundary`, `alters_relationships`, the blocking hosts, `repos`
and which rules change.

Line counts, `origin/main` to this branch:

| File | Before | After |
|---|---|---|
| `docs/development/process.md` | 971 | 1,056 |
| `.claude/agents/wf-design.md` | 122 | 122 |
| `.claude/agents/wf-guide.md` | 26 | 26 |
| `.claude/agents/wf-implement.md` | 42 | 93 |
| `.claude/agents/wf-plan.md` | 46 | 47 |
| `.claude/agents/wf-publish.md` | 188 | 201 |
| `.claude/agents/wf-review.md` | 172 | 248 |
| `.claude/skills/workflow-human/SKILL.md` | 232 | 248 |
| `.claude/skills/workflow-intake/SKILL.md` | 178 | 178 |
| `.claude/skills/workflow-native/SKILL.md` | 340 | 340 |
| `.claude/skills/workflow-tick/SKILL.md` | 401 | 439 |

Stage 2 added text: 2,718 lines became 2,998. The aim of less text was
not met here. The routing it adds replaces whole phases of replay, and
stage 3 is where the phase text goes.

For Jeff:

- Merge by override. `tier1` prints one hint (code paths changed with no
  design in the diff), which is this change being made outside the loop.
- A native machine that keeps a built `dist/wf` rebuilds it from `main`
  after the merge; an older `wf` has no `-ask` and no platform gate.
- On the `workflow` branch nothing is needed for `wf` to run. `README.md`
  can gain `wf declare -ask TEXT [-option A]...` in the command list, the
  report fields `pass`, `previous` and a SHOULD's `class`, and a note
  that a release while a blocking question is open names no head.
- In-flight branches carry the old profile file and get no platform gate
  until they merge `main`. Their designs have no Deviations section and
  need none: the section is written when the first entry is.
- Any replay run to measure rounds against the baseline above runs on
  Opus, not Fable, as Jeff asked, so a lower count is the rules' and not
  a stronger model's. No unit of stage 2 ran one.
- To decide: whether three of these rules should be checks.
  Nothing in `wf` refuses `wf done` on Implement while a question is
  open, checks that a MUST got its fix round, or that a consolidation's
  commits were reviewed. Each is the tick's instruction only.

Exposed until stage 3:

- `Back()` is unchanged: a return still drops and re-seeds the whole
  tail, so each remaining return costs what it did.
- The in-step fix loop, the delta review after consolidation and the
  answer-first dispatch live in the tick's text, with no done-when check
  behind them.
- An agent-written `Amendment` bullet that names an answered question and
  carries `approved at <sha>` still moves the Plan gate's baseline. The
  review judges every Amendment bullet; `wf` cannot tell who wrote one.
- A program item's assumed finding rests on the review reading the
  record.

Left for stage 3: folding phases and moving the review last; the step
templates; `Back()` and what a return re-seeds; scoping native
re-validation to what a fix touched; seeding the fix round and the delta
review as steps `wf` checks; and cutting the phase text these two stages
added to.
