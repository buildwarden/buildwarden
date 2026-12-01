---
feature: loop-merged-pr-progress
status: archived
drivers: []              # loop machinery and rule text only; no driver tree is reached
seams: []                # no GLOBAL-08 seam changes; which pre-release tags wf names changes, not a seam
surfaces: []             # wf and the skills are the loop's tools, not a product surface (UX-01)
repos: []                # only buildwarden/buildwarden: the loop's machinery and rules live here
merge_first: []
areas: [loop, rules, designs]
                         # loop: tools/workflow/check, cmd/wf and queue, and .claude/ (the tick's
                         # Close step, wf-guide); rules: FLOW-03, FLOW-08, FLOW-16 and FLOW-20 in
                         # docs/development/process.md; designs: this document. As intake recorded
security_boundary: none  # no product boundary moves; the change is to the loop's own checks
alters_relationships: false  # no product component's role or interaction changes (FLOW-02)
design_review: required  # FLOW-20's process test may not settle it: it relaxes checks that stop the
                         # loop (Close, Guide, the gate on a merged entry), changes FLOW-16 (pushing:
                         # branch deletion) and how the loop names pre-release tags, and it declares
                         # rule changes (FLOW-14, FLOW-19); P2 fails closed on any doubt
native_validation: []    # nothing runs on a native host; native-tick.sh's cleanup is unchanged
tier2_gaps: []
rules: [FLOW-03, FLOW-04, FLOW-08, FLOW-10, FLOW-11, FLOW-12, FLOW-13, FLOW-14, FLOW-16, FLOW-17,
        FLOW-19, FLOW-20, LOOP-07, LOOP-09, LINT-03, LINT-04, UX-01, GLOBAL-09, GLOBAL-10,
        GLOBAL-11, TEST-01]
rule_changes:
  - {rule: FLOW-03, change: amend, paths: [docs/development/process.md,
     tools/workflow/check/check.go, tools/workflow/check/repos.go,
     tools/workflow/check/check_test.go, tools/workflow/check/repos_test.go]}
  - {rule: FLOW-08, change: amend, paths: [docs/development/process.md,
     tools/workflow/check/merge.go, tools/workflow/check/merge_test.go]}
  - {rule: FLOW-16, change: amend, paths: [docs/development/process.md]}
  - {rule: FLOW-20, change: amend, paths: [docs/development/process.md,
     tools/workflow/check/tags.go, tools/workflow/check/tags_test.go]}
                         # cmd/wf, queue/ and .claude/ are machinery: they change through this
                         # process item, not a rule_changes path (FLOW-14)
concepts: [workflow, done-when, merge-gate, loop-merge, merge-detection, pre-release, tag,
           tag-next, branch-cleanup, program-trunk, work-entry, guide, process-item]
related: [wf-merged-counts-as-pushed.md, wf-squash-merged-pr.md, wf-squash-after-base-moved.md,
          next-skips-merge-wait.md, merge-confirm-attended.md, wf-gate-rest.md,
          program-autonomy.md, loop-parallel.md]
---

# A merged pull request is progress: the loop stops re-checking what has landed

## Problem

Jeff, 2026-12-01 (attended): workflow and process-level validations, as
opposed to the CI of BuildWarden's components, should be lenient enough to
unblock forward progress, especially once a pull request is merged and
validated. The queue logging each item's pull requests, and a step done once
its pull request is merged or detected as merged, is enough of a check.

The attended run `cloud/20261201T002405Z` (00:24Z to 01:11Z) took
relay-release-forms-spec (seam 8, a program item in `buildwarden` and
`buildwarden-specs`) through Publish, both loop merges, Close and both program
syncs. It hit two `wf` defects and one hand-worked Close, each a check reading
a merged pull request against conditions the merge had made moot:

1. **`wf check -step f7-merge` re-gates a merged work entry.** The specs pull
   request #11 merged at `f6-merged-1` (`61d41e6`) and GitHub deleted
   `feat/relay-release-forms-spec` there. `f7-merge` then ran FLOW-08's merge
   gate in every repository `queue.MergeRepos` lists (`cmd/wf/main.go`
   `checkMerge`, `check.MergeReady`), the specs entry included, and gate point
   2 failed on the missing remote branch. The step was released at 00:56:04Z,
   claimed again, and the gate run by hand with `-repository
   buildwarden/buildwarden` (the merge record of #160 says so). `wf next` and
   `wf claim` already skip a merged entry (`queue.gateWait`, `next.go:332`;
   `loopMergeWaitsOnHuman`, `limits.go:430`); only `wf check -step` does not.
   Unattended, the release would repeat on every run until Jeff looked.
2. **`wf tag-next` reads only the latest merge.** `check.TagNext` diffs the
   program trunk's head against its first parent (`mergeChanges`). When #11
   merged, the specs program trunk's CI was still running, so nothing was due.
   The sync #12 (`efe65d0`) followed at 01:05Z and changed no consumable
   (`.github/workflows/release.yml`, `Makefile`), so from then on
   `relay-release-forms/v0.1.0-dev.1`, `relay-claim/v0.2.0-dev.1` and
   `conformance/v0.3.0-dev.1` can never be named: each will be named only
   if a later merge happens to change that directory again. The same race
   took `buildwarden`'s #160 (`9807f1f`): it was named only because the
   sync #161 that followed it changed Go code (`v0.7.0-dev.4` at
   `e2df460`). Pre-releases are how the program's components adopt each
   other (LOOP-07, FLOW-20), so a lost tag stalls the relay's and the
   drivers' adoption of seam 8.
3. **Close's `git branch -d` tests against the wrong trunk.** The tick's
   Close step (`workflow-tick` step 2.4) says `git branch -d` the branch. Run
   from a checkout on `main`, `-d` refuses a branch merged into
   `program/componentization`; the run deleted both branches from the program
   trunk's checkout instead (digest, "f8-close: done in both repositories;
   branches deleted with `-d` from the program trunk's checkout").
   `native-tick.sh` already sets the item's trunk as the branch's upstream
   before `-d` (its line 272); the cloud's text does not say so.

The digest put both defects under **Blocked on Jeff**, filing being his call;
this item is his answer. He also asked for a survey of the other done-when and
gate checks for the same pattern, and a proposal for which become "merged pull
request recorded = done" and which stay strict.

## Prior art

- **wf-merged-counts-as-pushed** (archived): Publish's and process
  Implement's done-when pass on an early merge (`check.mergedEarly`). Its
  lesson, quoted: "a check that compares the branch with `main` or the
  remote must say what it means once the human has merged and GitHub has
  deleted the branch." This design applies that lesson to every check that
  runs per repository, and to the merge gate.
- **wf-squash-merged-pr**, **wf-squash-after-base-moved** (archived): the
  merge proofs `check.merged()` and `refMerged()` (ancestry, equal tree,
  patch-id). Reused unchanged as the detection of a merge the queue has not
  recorded yet. `-D` stays allowed only after those proofs (FLOW-16).
- **next-skips-merge-wait**, **merge-confirm-attended** (archived): merge
  steps complete by the merge confirmation's done-when, whoever runs it.
  Unchanged.
- **program-autonomy**, **wf-gate-rest** (archived): FLOW-08's merge gate, the
  one-merge-at-a-time claim, `tag-due` records and `wf tag-next -due`. The
  gate's ten points are unchanged for an unmerged pull request; this design
  only stops running them where nothing is left to merge. `tag-due` records
  are read as before, and a due tag still counts as taken.
- **loop-parallel** (archived): work entries, `f6-merged-<n>` and
  `work[].merged`, which `wf done` records at each confirmation. This design
  makes that record the one every later check reads.
- **FLOW-14, LOOP-09**: `tools/workflow/` outside `check/` and `.claude/`
  change only through a process item; this is one.

## Decisions

**D1. One "merged" predicate for every repository an item works in.** A
repository's pull request is *merged* when the queue records its merge (a work
entry's `merged`, or, new, the home's `pr.merged`), or, while the queue has
not recorded it yet, when the merge confirmation's proofs (`check.merged()`)
show it. Every check that runs per repository asks this first.

- Alternatives: recorded only (rejected: a pull request Jeff merges between
  two runs, before its `f6-merged-<n>` is confirmed, would still be
  re-gated and fail on its deleted branch); detected only (rejected: re-proves
  on every call what the queue already records, and the proofs fail once a
  later sync moves the trunk past a squash in rare tree shapes).

**D2. After the merge, a repository is not checked again but by the merge
confirmation and Close.** In a merged repository, every done-when check
(`Phase`), the refresh check (`Refresh`), the merge gate (`MergeReady`, `wf
check -step`), `MergeWaitsOnHuman` and the `next`/`claim` gate wait report
`merged at <sha> (recorded | detected), not checked again (FLOW-03)` and pass
there. `check.each` gains this skip; `merged()` and `closed()` keep running,
since they are the merge's own checks and Close's cleanup.
`queue.MergeRepos` stays as it is (it says what a step covers);
`queue.Unmerged` (today the unexported `unmerged`) becomes the one list
`checkMerge`, `gateWait` and `loopMergeWaitsOnHuman` iterate.

- Alternatives: fix `checkMerge` alone (rejected: `Refresh` has the same
  shape, running `mainMerged`, `pushed`, `prGreen` and the area checks in a
  merged entry whose branch is gone, which fails the first refresh an item
  takes between `f6-merged-<n>` and `f7-merge`); drop merged entries from
  `MergeRepos` (rejected: `MergeRepos` also feeds `LoopMerges`, and a step
  whose entries all merged must still be recognized as a loop merge so its
  confirmation runs).

**D3. The home's pull request records its merge too.** `queue.PR` gains
`merged`, the merge commit, written by the merge confirmation exactly as
`work[].merged` is (`cmd/wf/main.go` around line 1132), so the queue logs every
pull request of an item and its merge in one shape. `wf validate` checks it is
a commit id, as for work entries. Close's `merged()` passes on a recorded
merge commit that is on the trunk, without re-reading branch refs; it still
proves an unrecorded one.

- Alternative: leave the home's merge in history text only (rejected: Jeff's
  direction asks for each item's pull requests, and their merges, in state;
  a check cannot read history text).

**D4. `wf tag-next` names a tag for each consumable changed since its last
tag, on the program trunk's current head.** For each tag prefix (`""` for a
repository released whole, each specification directory in the
specifications repository, the harness first), the base is the commit of the
highest-version tag under that prefix that is reachable from the head, a
release or a pre-release, a `tag-due` record counting as a tag at its
recorded head. The prefix is due when `git diff --name-only <base> <head>`
changes a consumable under it (the existing `consumables` filter: not
`docs/`, not Markdown, and in the specifications repository only a module
directory). A prefix with no reachable tag is due when the head has any
consumable file under it (its first pre-release). The head must be green
(`headGreen`, unchanged); if it is not, nothing is named and the next run
looks again, losing nothing, because the base does not move until a tag does.
The head-level refusal ("the head is tagged" or "has a pre-release due")
becomes per prefix: a prefix tagged at the head has an empty diff. `-rc`
(`TagNextRC`) is unchanged.

- Replayed on `buildwarden-specs` at `efe65d0`: `relay-claim` (base
  `relay-claim/v0.1.0`, `cases/*.go` changed) names `relay-claim/v0.2.0-dev.1`;
  `conformance` (base `conformance/v0.2.1`, `attach/`, `inprocess/` changed)
  names `conformance/v0.3.0-dev.1`; `relay-release-forms` (no tag, a module)
  names `relay-release-forms/v0.1.0-dev.1`; `collector-*`,
  `bootstrap-config`, `executor-initialize`, `relay-guest-api` are unchanged
  since their tags and name none. These are the three tags the digest lists,
  and no other.
- Alternatives: walk every first-parent merge since the last `tag-due` or
  `tag` record and union their changes (rejected: equivalent for the trunk's
  history but not per prefix, and it needs a record per repository that a
  fresh repository lacks); also tag when the merge lands even with CI
  running (rejected: FLOW-20 tags only a commit whose checks passed); have
  the tick hand-write the missing `tag-due` records (rejected: what the
  defect forced; it decides nothing and needs Jeff's word each time).

**D5. Close deletes a branch against the trunk it merged into.** The tick's
Close step says: in each repository, take the trunk `dist/wf trunk -feature F
[-repository R]` prints, set it as the branch's upstream (`git branch -u
origin/<trunk> <branch>`), then `git branch -d <branch>`, as `native-tick.sh`
does. FLOW-16 says "the trunk it merged into". `-D` stays limited to a
squash proved by `wf check` (FLOW-16, unchanged).

**D6. Guide passes on a named page that already covers the change.** Phase
5's done-when passes when the branch changes a guide path (today), or when the
design has, for each surface it declares, a line `Guide: no change: <path>
covers <surface>.` whose path exists at the branch head under one of the
profile's guide prefixes (`loop-profile.yaml`'s `reference_docs.guides`).
`wf-guide` returns `no-change` and writes those lines when the pages it finds
already show the behaviour. The UX-01 reference-docs check of Implement is
unchanged.

- Alternative: drop the check (rejected: it is the only mechanical sign that
  Guide looked at all).

**D7. What stays strict.** Everything before a merge that guards the merge
itself or the components: FLOW-08's merge gate, all ten points, on every
unmerged pull request, point 5's tier-2 report keyed to the exact PR head
included (q3); component CI (`prGreen`, the fast gate, FLOW-11); the
rule-change clearance (FLOW-14); security notes and protected findings
(points 5 and 7); the area and declaration checks before Publish; the merge
proofs before `-D` (FLOW-16); Close's remote-branch escalation (q2).

## Questions

### Blocking

None.

### Assumed

- **q1 (D1, D2). Proceeding with: a merged repository is skipped by every
  check but the merge confirmation and Close, merged meaning recorded or
  detected by the merge proofs; confirm.** Options: (a) recorded or detected
  (recommended: Jeff's "merged, or detected as merged"); (b) recorded only;
  (c) fix `wf check -step` alone and leave `Refresh` and the rest. Flagged:
  touches FLOW-08's merge gate (which pull requests it runs on), a rule
  FLOW-20 reserves to Jeff.
- **q2 (D7). Proceeding with: Close's remote-branch check and its
  `f8-escalate-branch` step stay as they are; confirm.** Options: (a) no
  change (recommended: GitHub deletes head branches on merge in every
  configured repository, the records show no escalation this month, and
  only Jeff may delete a remote branch, FLOW-16/17); (b) Close passes on the
  merge and the archive, and a remote branch left behind is listed under
  **Blocked on Jeff** with its command instead of holding the item.
- **q3 (D7). Proceeding with: merge gate point 5 keeps reading the tier-2
  report of the exact PR head, so the archive commit at Publish still needs
  the short delta review it got today (`reports/relay-release-forms-spec/02a975fd2f88.md`);
  confirm.** Options: (a) no change (recommended: Jeff's direction keeps
  FLOW-08's pre-merge gate intact); (b) point 5 accepts a report whose head
  differs from the PR head only by commits that change nothing but the
  item's own design document. Flagged: (b) would narrow a point of FLOW-08's
  merge gate, reserved to Jeff.
- **q4 (D4). Proceeding with: a consumable's base is its highest-version tag
  reachable from the head, a `tag-due` record counting as a tag at its head,
  and an untagged module directory gets its first `-dev.1`; confirm.**
  Options: (a) as stated (recommended: reproduces exactly the three missed
  tags and nothing else); (b) the base for an untagged directory is the
  program trunk's fork point from its trunk. Flagged: amends FLOW-20's
  pre-release clause, which says when the loop may tag.
- **q5 (D6). Proceeding with: Guide's `Guide: no change: <path> covers
  <surface>.` line, one per declared surface, the path checked to exist
  under a guide prefix; confirm.** Options: (a) as stated (recommended); (b)
  a `no-change` reason in the step's note, unchecked; (c) no change to
  Guide. Not flagged: it departs from no decision of Jeff's, and the
  reference-docs check (UX-01) is unchanged.
- **q6 (D3). Proceeding with: the home's merge is recorded as `pr.merged`,
  and Close reads it; confirm.** Options: (a) as stated (recommended); (b)
  no new key, Close re-proves as today.

## Design

### Survey: checks that re-read a merged or validated pull request

Every done-when and gate check under `tools/workflow/check/`, and the skill
rules that drive them, read against "what does this mean once the pull
request has merged and the branch is gone":

| Check (where) | Runs | After a merge today | Proposal |
|---|---|---|---|
| Merge gate, `MergeReady` via `wf check -step` (`merge.go`, `main.go:checkMerge`) | f7-merge, f6-merged-n | Gates a merged entry; point 2 fails on the deleted branch | Skip a merged repository (D2) |
| `gateWait`, `loopMergeWaitsOnHuman` (`next.go`, `limits.go`) | next, claim, waiting limit | Skip a recorded merge | Use the shared predicate, so a detected merge is skipped too (D1) |
| `Refresh` (`check.go`) | f6-refresh, x2-refresh | `each` runs `mainMerged`, `pushed`, `prGreen`, `consolidationNamesMain`, `insideAreas` in a merged entry: fails | Skip a merged repository (D2) |
| Phase 3 to 6 per-repository checks (`each`) | Implement to Publish | Same shape as `Refresh` for a merged entry; Publish's home already has `mergedEarly` | Skip a merged repository (D2); `mergedEarly` stays for the home |
| Phase 7 `merged()` | f7-merge, x3-merge | Proofs; passes with the branch gone (PR commit on the trunk) | Unchanged; records `pr.merged` for the home (D3) |
| `MergedFirst` | f6-merged-n | Proofs | Unchanged |
| Close `closed()` | f8-close, x4-close | Re-proves the merge, then branch gone and archive on the trunk | Reads the recorded merge (D3); branch checks unchanged |
| Close's `git branch -d` (tick skill) | f8-close | Refuses a program-trunk merge from a `main` checkout | Against the item's trunk (D5) |
| `TagNext` (`tags.go`) | each tick, `wf tag-next -due` | Only the latest merge; a missed window is lost | Since each consumable's last tag (D4) |
| Phase 5 guide (`referenceDocs` guides) | f5-guide | Needs a guide change even when a page already covers it | Or a named covering page (D6) |
| Phase 4 `tier2Report`, gate 5 `gateReport` | f4-review, merge gate | Keyed to the exact head | Unchanged (q3) |
| `prGreen`, fast gate, rule clearance, gates 3, 7, 9 | Publish, merge gate | Pre-merge | Unchanged (D7) |
| `wf stale` (`main.go:staleItem`) | each tick | Asks `check.Merged` first | Unchanged |

### The predicate

`check` gains `(c *checker) mergedAt() (sha, how string)`: the repository's
recorded merge (`c.at.work.Merged`, or `c.f.PR.Merged` at the home), else
`merged()`'s proofs run in a probe checker as `mergedEarly` does today and
confirmed by GitHub's own state (`gh api repos/R/pulls/N`, `.merged` true,
read through the gate's `GitHub` interface; a failed read is not merged),
else `""`. `each(check)` runs `check` only where `mergedAt` is `""`, and adds one
passing result `merged at <sha> (<how>), not checked again (FLOW-03)`
otherwise. `merged()`, `closed()` and `MergedFirst` do not go through it.
`MergeReady` starts with it and returns that one result for a merged
repository; `MergeWaitsOnHuman` returns false there. `checkMerge` prints the
line and checks the rest; when every repository the step covers has merged
it passes, and the confirmation (`wf done`) records the merges.

On the queue side, `Unmerged(f, st)` is the exported list of covered
repositories with no recorded merge, used by `gateWait`,
`loopMergeWaitsOnHuman` and `mergeBusy`; a detected merge reaches them
through `MergeGate`, which now passes for it.

### Tags

`TagNext` is rewritten per prefix as D4 says. `programHead` keeps its
specs-item and config checks; its "head is tagged / has a pre-release due"
refusal moves into `TagNextRC`, which still needs it. A new
`(c *checker) tagBase(repo, prefix, head string) (base string, ok bool)`
reads `c.taken(repo)` (tags and due records) for the prefix, keeps those
whose commit (a due record's `head`) is an ancestor of the head, and returns
the one nearest the head (`git merge-base --independent`), the highest by
`parseVersion`'s order among those. `consumables` is reused on the diff,
read with `--no-renames`.
`wf tag-next` and `tag-next -due` print and record as before, one line per
tag, all at the head checked.

Once this merges, the next tick's `wf tag-next -due -repository
buildwarden/buildwarden-specs` names the three missed tags at the then head,
and a native session creates them. No record is written by hand.

### Close

The `workflow-tick` skill's Close paragraph (step 2.4) reads: in each
repository, `dist/wf trunk` gives the trunk the item merged into; set it as
the branch's upstream and `git branch -d` it, `-D` only for a squash `wf check`
has proved. `closed()` is unchanged but for reading the recorded merge.

### Guide

`docsTouched` (guides) also passes when the design's body has, for each
declared surface, a `Guide: no change: <path> covers <surface>.` line whose
`<path>` exists at the branch head under a guide prefix; the result names
the lines. `wf-guide`'s step 2 gains the `no-change` return with those lines.

### What it reaches

Rules: FLOW-03 (a paragraph, phase 5's row), FLOW-08 (the merge gate's
preamble), FLOW-16 (the trunk a branch is tested against), FLOW-20
(Pre-releases). FLOW-17 needs no change: its tag clause says the cloud
records "each tag `wf tag-next` names as due, at the commit it checked",
which still holds. Machinery: `tools/workflow/check/{check.go, repos.go,
merge.go, tags.go}` and their tests; `tools/workflow/cmd/wf/main.go`
(`checkMerge`, the confirmation recording `pr.merged`);
`tools/workflow/queue/{queue.go (PR.Merged, validate), next.go (Unmerged),
limits.go}` and tests; `.claude/skills/workflow-tick/SKILL.md` (Close);
`.claude/agents/wf-guide.md` (no-change). Configuration keys: none
(`config.yaml`, `hosts.yaml`, `loop-profile.yaml` unchanged; `reference_docs.guides`
is read, not changed). The queue schema gains `pr.merged`, optional; no
migration, since an absent key is "not recorded" and detection covers it.

## Defaults and overrides

- **A merged repository is not checked again** (new default, D2). Obvious
  (GLOBAL-09): nothing is left to merge or push there, and the branch is
  gone. No override. The merge recorded in the queue is used exclusively
  when present (GLOBAL-10).
- **Detected merge** (named fallback, D1): used only when the queue has not
  recorded the merge yet; triggered by a merge between the step's
  confirmation and the check; the user sees `merged at <sha> (detected), not
  checked again` in `wf check` and `wf done` output, and the next
  confirmation records it (GLOBAL-11).
- **A tag's base is the prefix's highest reachable tag, a due one included**
  (new default, D4). No override. An untagged module directory starts at
  `-dev.1` of `v0.1.0` or of the next minor after its latest release, as
  `nextVersion` already says; that is the default, not a fallback.
- **Close tests a branch against the trunk `wf trunk` prints** (D5). No
  override; `-D` stays limited as today.
- **Guide's covering page** (override of the default "a guide changes",
  D6): used exclusively when every declared surface has a line; the check's
  result names each line.

## Program payoff

Figures from `program/records.yaml` (2026-11-24 to 12-01), the digests of
2026-11-30, the queue history of relay-release-forms-spec, and the program
design's phase table:

- **This week's occurrences.** One two-repository program item merged by
  loop merges (relay-release-forms-spec), and it hit all three: one
  `f7-merge` release and re-claim with a hand-scoped gate (defect 1), three
  specification pre-releases lost (defect 2, and `buildwarden`'s `#160`
  saved only because the sync after it changed Go code), and two branch
  deletions hand-worked from the program trunk's checkout. Two lines went
  under **Blocked on Jeff** that decide nothing: each has one possible
  answer, "fix the tool". Unattended, the gate defect would have released
  `f7-merge` on every run until Jeff looked: an item at Merge only he could
  unstick, with nothing to judge.
- **How often from here.** Seam work is spec-first in a second repository
  (LOOP-02): S2, S3, S4, K1's remainder and K2's move each land at least one
  item in `buildwarden-specs` and `buildwarden`, about 6 to 8 items, at this
  week's pace about one a week. Each specs merge lands with its CI running
  (the tick merges and then syncs in the same run, as today), so each is a
  tag lost unless a later merge happens to touch the same directory. Per
  such item: about 2 interactions with Jeff that decide nothing (the
  defect lines, or a hand-written `tag-due` record on his word), 1 to 3
  loop hand-works, and a pre-release the next adoption item (LOOP-07) waits
  for. About 2 interactions a week removed, 12 to 16 over the program, and
  the adoption items unblocked a run earlier each time.
- **Cost.** One process item: this design, Jeff's design review (P2 sends
  it to him anyway), about 3 implement steps (check, queue and cmd/wf, the
  two `.claude/` texts and the rule text), Review and Publish; 8 steps
  estimated. It pays back at the second two-repository program merge.

## Cross-driver impact

None: no driver tree, and no product code, is reached.

## Rule changes

### FLOW-03 (amend), `docs/development/process.md`

Phase 5's row. Current:

> | 5 | Guide | User-facing narrative docs (guides, examples) written or updated. |

Proposed:

> | 5 | Guide | User-facing narrative docs (guides, examples) written or updated, or, for each surface the design declares, the guide page that already covers it named in the design (`Guide: no change: <path> covers <surface>.`). |

A paragraph added after the one that begins "An item has a branch in each
repository it works in". Current: none. Proposed:

> Once an item's pull request in a repository has merged, as the queue
> records it or, until it does, as the merge confirmation's proofs show it
> (FLOW-08), no check reads that repository's branch, pull request or
> report again: a done-when, a refresh and a merge gate report the merge
> there and pass, and only the merge confirmation and Close run in it. The
> queue records each pull request an item opens and the commit it merged
> as; that record is the item's account of the repository's work.

Severity MUST and check automated, before and after. Why: defect 1 and
`Refresh`'s same shape (**Problem**, D2), and Guide (D6). Enforcement:
`check.each` skips a merged repository through `mergedAt`; `docsTouched`
accepts the covering-page lines; `closed()` reads the recorded merge.

### FLOW-08 (amend), `docs/development/process.md`

Current:

> While FLOW-20 stands, the loop merges a program item's pull request into
> its program trunk, which is not a trunk, and nothing else, except the
> program sync below. It merges a program item's pull request, in each
> repository the item has one, only while the *merge gate* passes on its
> head:

Proposed:

> While FLOW-20 stands, the loop merges a program item's pull request into
> its program trunk, which is not a trunk, and nothing else, except the
> program sync below. It merges a program item's pull request, in each
> repository the item has one that has not merged yet, only while the
> *merge gate* passes on its head; a pull request already merged, as the
> queue records it or the merge confirmation's proofs show it (FLOW-03), is
> not gated again, and nothing is merged there:

The ten points are unchanged. Severity MUST and check automated, before and
after. Why: defect 1. Enforcement: `MergeReady` returns the merge for a
merged repository; `checkMerge` checks the rest; the queue's gate wait reads
the same predicate. Nothing changes for an unmerged pull request.

### FLOW-16 (amend), `docs/development/process.md`

Current:

> Deleting a branch loses any commit not on trunk, so a branch is deleted only
> after it is shown to be contained in trunk (`git branch --merged`, the PR's
> merge commit, ...

Proposed:

> Deleting a branch loses any commit not on trunk, so a branch is deleted only
> after it is shown to be contained in the trunk it merged into, the program
> trunk for an item that works against one (FLOW-20): `git branch -d` with
> that trunk as the branch's upstream, `git branch --merged` against it, the
> PR's merge commit, ...

The rest of the paragraph (the squash proofs, `-D` only after `wf check`) is
unchanged. Severity MUST and check automated + agent-judgment, before and
after. Why: the hand-worked Close (**Problem** 3). Enforcement: none in
`check/`; the tick's Close text (D5), as `native-tick.sh` already does.

### FLOW-20 (amend), `docs/development/process.md`, Pre-releases

Current:

> On a program trunk, the loop may tag a pre-release,
> `vX.Y.Z-dev.N` (`<directory>/vX.Y.Z-dev.N` for a specification) after a
> merge that changes a consumable, and `-rc.N` once ...

Proposed:

> On a program trunk, the loop may tag a pre-release,
> `vX.Y.Z-dev.N` (`<directory>/vX.Y.Z-dev.N` for a specification), on a
> head whose checks passed, for each consumable that a merge changed since
> that consumable's last tag, a tag recorded as due included, however many
> merges have landed since, and `-rc.N` once ...

The rest of the bullet is unchanged. Severity MUST and check automated +
agent-judgment, before and after. Why: defect 2. Enforcement: `TagNext`
per prefix (D4). No tag moves or is deleted, and only a commit whose checks
passed is tagged, as before.

## Validation plan

Tier 0 (`go test ./...` in `tools/workflow`, TEST-01), each test named for
its case:

- `TestTagNextSinceLastTag`: a fixture specs repository with a merge that
  changes `relay-claim/cases/` and `conformance/`, a later merge that changes
  only `.github/` and `Makefile`, and a new module directory: names exactly
  the three tags; with the head red, none, and once green, the same three; a
  due record at the head names none; a whole-repository fixture names
  `vX.Y.Z-dev.N` after a docs-only merge that follows a code merge.
- `TestMergeGateSkipsMergedEntry`: `wf check -step f7-merge` on a two-entry
  item whose specs entry has `merged` recorded and no remote branch passes
  with the merged line and gates the home; with the merge only detected
  (the PR commit on the program trunk, no record), the same.
- `TestRefreshSkipsMergedEntry`, `TestPhaseSkipsMergedEntry`: the per
  repository checks report the merge.
- `TestCloseReadsRecordedMerge`, `TestValidatePRMerged`.
- `TestGuideNoChangeLine`: a line per surface with an existing path passes;
  a missing path, a path outside the guide prefixes, or a surface with no
  line fails.
- Existing gate, tag and close tests keep passing unchanged for unmerged
  pull requests (the gate's ten points).

Replay: `dist/wf tag-next -repository buildwarden/buildwarden-specs` built
from the branch, on the workflow branch at `9ecac71`, prints the three tags
(not `-due`; nothing is recorded by the replay). `wf check -step f7-merge`
replayed on relay-release-forms-spec's queue file before its merge
confirmation (workflow history) passes without `-repository`.

Tier 1: `make lint`, `make test`, `(cd tools/tier1 && go run ./cmd/tier1 designs
-base origin/main)`. Tier 2: Review's report. No native host: nothing
changes in `tools/workflow/native/`.

## Implementation plan

1. `check`: `mergedAt`, `each`'s skip, `MergeReady` and `MergeWaitsOnHuman`
   early return, `closed()` reading the record; tests (FLOW-03, FLOW-08,
   TEST-01).
2. `queue`: `PR.Merged` with validation, exported `Unmerged` used by
   `gateWait`, `loopMergeWaitsOnHuman` and `mergeBusy`; `cmd/wf`'s
   `checkMerge` and the confirmation recording `pr.merged`; tests
   (FLOW-03, FLOW-08).
3. `check/tags.go`: `tagBase`, per-prefix `TagNext`, `programHead`'s refusal
   moved to `TagNextRC`; tests and the replay (FLOW-17, FLOW-20).
4. Guide: `docsTouched`'s covering-page lines; `wf-guide.md`'s `no-change`
   return (FLOW-03, UX-01).
5. `workflow-tick` Close text (FLOW-16, D5).
6. Rule text: FLOW-03, FLOW-08, FLOW-16, FLOW-20 as approved, nothing else
   (FLOW-14).

## Design review

- r1, 2026-12-01: approved at `719057d` (Jeff, attended, `workflow-human`
  item 3; read from the published page at that commit). Decisions D1 to D7
  as written; no change folded in.
  - rule change FLOW-03 approved at `719057d`
  - rule change FLOW-08 approved at `719057d`
  - rule change FLOW-16 approved at `719057d`
  - rule change FLOW-20 approved at `719057d`
  - Assumptions: q1 (a) recorded or detected; q3 (a) the tier-2 report stays
    keyed to the exact PR head; q4 (a) a consumable's base is its highest
    reachable tag, a due record counting, an untagged module directory
    starting at `-dev.1`; q2, q5 and q6 (a) as stated. All confirmed.

## Consolidation

**2026-12-01, review of a41d04c (on `main` at 2478295).** Each finding was
reproduced by an independent verifier; each fix has a test that fails on
a41d04c.

1. *MUST, `tags.go` `tagBase`.* The base was the highest version reachable
   from the head, but `-dev < -rc < release` and `nextPre` keeps counting
   `-dev.N` after an `-rc`, so the base stayed on the `-rc`'s older commit
   and a tagged or due head was named again on every tick. Fixed: the base
   is the reachable candidate nearest the head (`git merge-base
   --independent`), ties by version, a candidate at the head making it the
   base. `TestTagNextNearestBase`. Commit 4a886b7.
2. *MUST, `repos.go` `mergedAt`.* A detected merge rested on local refs and
   a trunk commit naming the pull request, and skipped the whole merge gate
   for one that might still be open with its refs deleted or stale. Fixed:
   a detected merge also needs GitHub's `merged` field true (`GitHub.Merged`,
   REST); a failed read is not merged and every check runs. Recorded merges
   are unchanged. This is narrower than FLOW-03's "as the merge
   confirmation's proofs show it", never wider: it adds a condition before
   anything is skipped, and its fallback is the pre-change behavior, the
   full gate. `wf-publish` PUTs no merge in a repository the check reports
   merged. `TestMergeGateOpenPRNamedOnTrunk`, `TestMergeGateSkipsMergedEntry`,
   `TestGhCLIMerged`. Commit cac1a3f. `HomeMerge` now records the home's
   merge from the merge step's proofs as `WorkMerges` does, so a rebase or
   fast-forward home merge is recorded too (`TestHomeMergeFastForward`).
3. *SHOULD, `check.go` `prCommits`.* `git log --grep` matched any line of a
   message. Fixed: only a subject GitHub writes counts, `Merge pull request
   #N ` at its start or `(#N)` at its end. `TestPRCommitsSubjectOnly`.
   Commit 5cf3357.
4. *SHOULD, `check.go` `Refresh`.* `declaredStill` and `archivedOn(branch)`
   ran at a merged home and failed once the branch was deleted. Fixed: not
   run at a merged home. `TestRefreshSkipsMergedHome`. Commit 1b9818b.
5. *SHOULD, `tags.go`.* The diff since the base used rename detection, so a
   file moved out of a module listed only its new path. Fixed:
   `--no-renames`. `TestTagNextMovedOut`. Commit 4a886b7.
6. *SHOULD, `wf-guide.md`.* The `no-change` return preceded step 3's commit
   and push. Fixed: it follows them. Commit dab760d.

**2026-12-01, re-review of fc85d28.** Reproduced by the re-review; the fix's
test fails on fc85d28.

7. *MUST, `check.go` `HomeMerge` and `WorkMerges`.* Commit cac1a3f made
   `HomeMerge` record the home's merge from the merge step's proofs alone,
   with no read of GitHub, as `WorkMerges` already did for each work entry.
   The proofs pass for a stale local `feat/<x>` the trunk contains with no
   `origin/feat/<x>`, and `mergeCommit` then gives the trunk's head, so the
   merge confirmation (each `f6-merged-<n>` and the merge step) could write
   `pr.merged` or a work entry's `merged` for a pull request still open;
   `mergedAt` then read it as recorded and skipped the gate there. Fixed:
   both now go through `confirmedMerge`, which returns the proofs' merge
   only once GitHub's `merged` field for that pull request is true; open,
   or a failed read, records nothing (fail closed). `mergedAt`'s detected
   merge uses the same function. A rebase or fast-forward merge GitHub
   confirms is still recorded. The merge confirmation's own done-when
   (`merged`) is unchanged. `recordMerges` in `cmd/wf/main.go` is the only
   writer of either field (`declare` only carries an existing value over).
   `TestMergeRecordedOnlyOnGitHub` (open, unreadable, merged, home and work
   entry), `TestHomeMergeFastForward` (confirmed), `TestAttendedConfirmsAMerge`
   (through `wf done`).

The replay on `buildwarden/buildwarden-specs` (wf built from this branch,
`tag-next` without `-due`) still names exactly `conformance/v0.3.0-dev.1`,
`relay-claim/v0.2.0-dev.1` and `relay-release-forms/v0.1.0-dev.1`.

## Rollback notes

Revert the PR. The rule text of FLOW-03, FLOW-08, FLOW-16 and FLOW-20 goes
back with the code, and the loop is again strict on a merged repository
(the merge gate and `Refresh` run in it and fail on its deleted branch) and
`wf tag-next` again reads only the latest merge. The queue's new `pr.merged`
key is optional: a reverted `wf` reads queue files leniently, ignores it and
drops it on its next write, and Close re-proves the home's merge as before.
No tag moves; tags named by the new `tag-next` and created stay.

## Archive summary

Approved at r1 (2026-12-01, `719057d`, Jeff, attended), with rule changes
FLOW-03, FLOW-08, FLOW-16 and FLOW-20; q1 to q6 confirmed as recommended. A
process item: no tier-2 report; an independent review and an adversarial
re-review ran instead (**Consolidation** 1 to 7).

- **Built.** One "merged" predicate, `mergedAt` in `check/repos.go`: a
  repository's pull request is merged when the queue records it (a work
  entry's `merged`, or the home's new `pr.merged`) or, until then, when the
  merge step's proofs show it *and* GitHub's `merged` field for that pull
  request is true (`confirmedMerge`; open or a failed read is not merged).
  `check.each`, `Refresh`, the merge gate (`MergeReady`, `wf check -step`),
  `MergeWaitsOnHuman` and `next`/`claim`'s gate wait skip a merged
  repository and report `merged at <sha> (recorded | detected)`;
  `queue.Unmerged` is the one list they iterate. `HomeMerge` and
  `WorkMerges` record a merge only once GitHub confirms it; `recordMerges`
  in `cmd/wf/main.go` is the only writer. Close reads the recorded merge.
  `wf tag-next` names, per tag prefix, a pre-release for each consumable
  changed since its nearest reachable tag (a `tag-due` record counting),
  on a green head, so a merge that landed while CI ran is not lost
  (`tagBase`, `--no-renames`). Guide passes on `Guide: no change: <path>
  covers <surface>.` lines checked under the profile's guide prefixes. The
  tick's Close deletes a branch with the item's trunk as its upstream.
- **Decided.** Recorded or detected (q1), the detection narrowed to need
  GitHub's `merged` field: the proofs alone pass for a stale local branch
  the trunk contains, so they never skip a gate or write a record on their
  own. Point 5 stays keyed to the exact PR head (q3). Close's remote-branch
  escalation stays (q2). A consumable's base is its nearest reachable tag,
  not its highest version, since `-dev.N` counts on after an `-rc`.
- **Rejected.** Recorded only (a merge Jeff makes between runs would be
  re-gated); fixing `wf check -step` alone (`Refresh` has the same shape);
  dropping merged entries from `MergeRepos` (it feeds `LoopMerges`);
  walking every merge since the last tag record; tagging a head whose CI
  is still running; an unchecked Guide no-change note.
- **For a future design** touching `merge-detection`, `merge-gate` or
  `tag-next`: every skip after a merge rests on `mergedAt`; widen it only
  with a GitHub read or a queue record behind it, and keep its failure
  mode the full gate. Anything that writes `pr.merged` or `work[].merged`
  goes through `confirmedMerge`. `tagBase` must stay the nearest tag, not
  the highest, while `-dev` keeps counting past `-rc`.
