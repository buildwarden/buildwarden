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
(`wf release -session`, `-stale`).
