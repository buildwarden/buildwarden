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
