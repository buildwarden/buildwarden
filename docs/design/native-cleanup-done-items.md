---
feature: native-cleanup-done-items
status: archived
drivers: []              # the native wrapper's cleanup and its test only; no driver tree is reached
seams: []                # no claim, collector, executor, ledger, bootstrap or driver-contract change
surfaces: []             # native-tick.sh is loop machinery, not a product surface (UX-01)
repos: []                # only buildwarden/buildwarden, where native-tick.sh lives; the cleanup it
                         # runs in a second repository's clone is the same function (Design)
merge_first: []
areas: [loop, designs]   # loop: tools/workflow/native/native-tick.sh and native_test.go;
                         # designs: this document. As intake recorded (from loop-native-lead)
                         # less rules: no rule text changes
security_boundary: none  # GLOBAL-06's boundaries are a build's host, environment and relay; this is
                         # the native machine's housekeeping of its own scratch worktrees
alters_relationships: false  # no product component's role or interaction changes (FLOW-02)
design_review: process-test  # FLOW-20: a process item that makes the wrapper do what FLOW-16 and
                         # loop-native-lead's approved design already say; it widens no authority
                         # and touches no reserved rule (Program payoff; Reach, under Design)
native_validation:
  - {host: macos-any, blocking: false, reason: "native-tick.sh runs from the dedicated checkout reset to origin/main, so nothing on the branch reaches a scheduled run before Jeff's merge; the changed function and the cleanup are exercised by native_test.go under bash on Linux in CI and at x2-implement. The macbook's first scheduled run after the merge (bash 3.2) records that the cleanup ran with no new note (backlog native-cleanup-done-items-macbook)."}
  - {host: windows-any, blocking: false, reason: "Same script under Git Bash on windows-desktop; its first scheduled run after the merge records the same (backlog native-cleanup-done-items-windows)."}
tier2_gaps:
  - "macos-any: on main after the merge, the macbook's first scheduled run passes stage worktrees with no new cleanup note, and a done item's worktree whose origin branch remains, when one exists, is removed (backlog native-cleanup-done-items-macbook)"
  - "windows-any: the same on windows-desktop under Git Bash (backlog native-cleanup-done-items-windows)"
rules: [FLOW-03, FLOW-09, FLOW-14, FLOW-16, FLOW-17, FLOW-19, FLOW-20, LOOP-05, LOOP-09,
        GLOBAL-09, GLOBAL-10, GLOBAL-11, TEST-01, TEST-02, TEST-03]
rule_changes: []         # no rule wording or enforcement change; tools/workflow/check/ untouched
concepts: [workflow, native-wrapper, branch-cleanup, scratch-worktree, done-folder, queue-layout,
           native-lead, process-item]
related: [loop-native-lead.md, queue-positions.md, native-loop-fixes.md,
          loop-merged-pr-progress.md]
---

# The native wrapper's cleanup sees a done item under queue/done/

## Problem

`clean_worktrees` in `tools/workflow/native/native-tick.sh` (lines
280-342 on main `9795dbe7`) removes, before the gate, each `.scratch/`
worktree on a branch `feat/<item>`, and then the local branch, when the
item is done or when `origin/feat/<item>` is gone after the prune fetch.
It decides "done" at lines 317-318:

```sh
q=.dev/workflow/queue/$item.yaml
if ! grep -qx 'status: done' "$q" 2>/dev/null &&
	git -C "$clone" rev-parse -q --verify "refs/remotes/origin/$branch" >/dev/null; then
	continue
fi
```

`wf commit` moves a done item to `queue/done/<item>.yaml` (queue-positions,
#126; `tools/workflow/queue/commit.go:532`), and `wf migrate -done` moved
every earlier done item there. A done item therefore never has
`queue/<item>.yaml`, the `grep` never matches, and the first test is dead:
a done item's worktree is removed only when its branch is also gone from
`origin`. The two landed the same day (#126 and loop-native-lead's #129),
so the test has never matched on a machine.

That disagrees with FLOW-16 ("by the machine at its next scheduled run once
the item is done or its branch is gone from that repository's remote",
`docs/development/process.md:860-865`), with the wrapper's own comments
(`native-tick.sh:43-44`, `:269-279`), with the workflow-native skill's
Close (`.claude/skills/workflow-native/SKILL.md:303-305`) and with
loop-native-lead's approved design (**Cleaning up on a machine**). A done
item whose remote branch survives keeps its worktree and local branch on
the machine for good, silently: the `continue` writes no leftover note, so
nothing reaches `native/status/<machine>.yaml` or a digest. A remote branch
survives a done item when Close's escalation (`f8-escalate-branch`,
`x4-escalate-branch`) ends with the branch kept, when an item is closed
without its branch merged, or in a repository not set to delete head
branches on merge.

Found by the windows-desktop attended native session
`20261201T062253Z` while it read `native-tick.sh` for
native-loop-fixes-windows' gone-program-branch case.

## Prior art

- **loop-native-lead** (archived; Jeff's review) designed the cleanup:
  "when `.dev/workflow/queue/<item>.yaml` says `status: done`, or
  `origin/feat/<item>` is gone after the prune fetch". Its path was right
  when written; queue-positions moved done items the same day. This
  design keeps its behavior and its safe forms unchanged and only points
  the done test at where `wf` now keeps a done item.
- **queue-positions** (archived) made `queue/done/` the home of a done item
  and taught `wf` to read both folders (`tools/workflow/queue/queue.go:581`,
  `for _, folder := range []string{"queue", doneFolder}`). `wf trunk`,
  which `item_trunk` calls for the same item a few lines later, already
  finds a done item there.
- **native-loop-fixes** (archived) set the native scripts' shell
  conventions this follows: no pipe into `grep -q` (`TestNoPipeIntoGrepQ`),
  and a function tested by extracting it from the script, as
  `TestNativeTickAPIKey` does.
- **loop-merged-pr-progress** (archived) fixed the cloud side of the same
  lifecycle (Close deletes a branch against the trunk it merged into); the
  machine side it left to this cleanup, unchanged.
- FLOW-16 is relied on, not changed.

## Decisions

**D1. The wrapper reads both folders in a small function, `item_done`.**
`item_done <item>` succeeds when `.dev/workflow/queue/<item>.yaml` or
`.dev/workflow/queue/done/<item>.yaml` has the line `status: done`, each
file tested on its own with `grep -qx ... 2>/dev/null`. Reading
`queue/<item>.yaml` too keeps a workflow checkout without `queue/done/`
(none exists today, but a done item's file between its `status: done` and
`wf commit`'s move is one) working, and costs one line.
Alternatives:
- (a) Ask `wf` (a new `wf native -done <item>`, or parse `wf trunk`'s or
  another command's output): `wf` owns the layout, but it is a Go change
  in `cmd/wf` and `queue/` for a two-path test, one more build-time
  dependency of a cleanup that today needs `dist/wf` only for the trunk,
  and `item_trunk` already swallows `wf`'s failures, so a `wf` error here
  would have to choose a side too. Rejected for scope; recorded as Q1.
- (b) Test only that `queue/done/<item>.yaml` exists: shorter, but a file
  there that is not done (a hand edit) would remove a live item's
  worktree. The `status: done` line is the item's state; the folder is
  only where it is kept. Rejected.
- (c) Drop the done test and correct the comments to "branch gone": makes
  the code and the comments agree by narrowing FLOW-16's cleanup, which
  would then need a rule change (FLOW-14) and leaves the surviving-branch
  case for good. Rejected.

**D2. Nothing else in the cleanup changes.** The worktree is still removed
with `git worktree remove` only when clean, a dirty one is still a
leftover note that fails the run, and the local branch is still deleted
only with `git branch -d` against the item's trunk (FLOW-16). A done item
whose branch `-d` refuses (its branch carries commits its trunk lacks, as
in a kept escalation) is now named in the run's leftovers, where before it
was silent: that is FLOW-16's "reporting ... a branch `-d` refuses instead
of removing it", the intended behavior.

**D3. Tests extract the functions and run them against a real git
layout.** Rejected: a test that greps the script for `queue/done` (it
would pass on a broken condition).

## Questions

### Blocking

None.

### Assumed

- **Q1. Read the two queue paths in the shell, or ask `wf`?** Options: (a)
  `item_done` in `native-tick.sh` reads `queue/<item>.yaml` and
  `queue/done/<item>.yaml`; (b) a new `wf` subcommand reports an item's
  status and the wrapper calls it. Recommended: (a), D1. Proceeding with
  (a); confirm.
- **Q2. Is the native validation tracked or blocking?** Options: (a)
  tracked, the first scheduled run of each machine after the merge; (b)
  blocking `f6-validate-*` steps on the branch. Recommended: (a): the
  wrapper runs from `origin/main`, so no scheduled run reads the branch,
  and the change is one shell function whose two cases the tests run
  under bash; an attended run on the branch would test only that `grep`
  works on macOS and Git Bash, which the existing line already does.
  Proceeding with (a); confirm.
- **Q3. Does this take the process test?** Options: (a) `process-test`;
  (b) Jeff's review. Recommended: (a): read by its effect, the change lets
  the wrapper remove a done item's clean worktree and `-d`-safe local
  branch, which FLOW-16 and loop-native-lead's approved design already
  require of it; it adds no step, merge, push, tag, filing or decision,
  narrows no gate, relaxes no check and raises no limit (Reach, under
  Design). Proceeding with (a); a doubt at the test sends it to Jeff
  (FLOW-20, P2 fails closed).

## Design

### The change

In `tools/workflow/native/native-tick.sh`, add beside `item_trunk`:

```sh
# item_done succeeds when item $1 is done: its queue file says status: done,
# in queue/ or, once wf commit has moved it, in queue/done/ (FLOW-16).
item_done() {
	local q
	for q in ".dev/workflow/queue/$1.yaml" ".dev/workflow/queue/done/$1.yaml"; do
		grep -qx 'status: done' "$q" 2>/dev/null && return 0
	done
	return 1
}
```

and in `clean_worktrees` replace the `q=...` line and the `grep` with
`if ! item_done "$item" && git -C "$clone" rev-parse ...; then continue; fi`,
dropping `q` from its `local` line. The comment above `clean_worktrees`
(`:269-279`) says "whose item is done (its queue file in queue/ or
queue/done/ says so)". The function runs with the wrapper's working
directory at the dedicated checkout, as the line it replaces does, for both
the checkout's own worktrees and a listed clone's (`clean_worktrees
<owner>/<repo>` from `reset_clones cleanup`): the queue is one, on the
`workflow` branch, whatever repository the branch is in.

`item_done` is POSIX shell plus `local`, already used throughout the
script, so it runs under macOS's bash 3.2 and Git Bash as the rest does.

### Tests

In `tools/workflow/native/native_test.go`:

- `TestNativeTickItemDone`: extracts `item_done` and runs it in a temporary
  directory: done under `queue/done/` (succeeds), done under `queue/`
  (succeeds), open under `queue/` with `status: in_progress` (fails), no
  file (fails), and `status: done` only in a comment or a step's indented
  `status: done` line (fails: `-x` matches the top-level line only).
- `TestNativeTickCleanDoneItem`: extracts `clean_worktrees` and
  `item_done`, stubs `note_leftover`, `clean_scratch_dir` and `item_trunk`
  (prints `main`), and builds a bare `origin` and a clone with
  `feat/x` pushed and merged into `main`, `feat/y` pushed and not merged,
  and worktrees `.scratch/x` and `.scratch/y`. Cases:
  1. `queue/done/x.yaml` done, `origin/feat/x` still there: `.scratch/x`
     removed and local `feat/x` deleted (the source's case, failing on
     main today).
  2. `queue/y.yaml` open, `origin/feat/y` there: `.scratch/y` and `feat/y`
     kept, no note.
  3. `queue/done/y.yaml` done, branch unmerged, `origin/feat/y` there:
     worktree removed, `feat/y` kept, a `not deleted (not merged into
     main; FLOW-16)` note (D2).
  4. A dirty `.scratch/x` of a done item: kept, `has changes` note,
     `dirty_worktree=1`.
  It skips where `posixBash` does (no POSIX bash), like the other wrapper
  tests.

### Reach

Every rule, machinery path and configuration key the change reaches:

- Machinery: `tools/workflow/native/native-tick.sh` (`item_done`, new;
  `clean_worktrees`, one condition and its comment) and
  `tools/workflow/native/native_test.go` (two tests). Nothing in
  `cmd/wf`, `queue/`, `check/`, `.claude/`, `settings.native.json` or the
  install scripts.
- Rules relied on, unchanged: FLOW-16 (the cleanup it already requires),
  FLOW-17 (no push is added: the cleanup pushes nothing), FLOW-09 and
  TEST-03 (the tracked native gaps).
- Configuration: none. No `config.yaml` key, limit, budget,
  `runaway_factor` or allow list; no new environment variable.

Read by effect against FLOW-20's reserved list: no step, merge, push, tag,
filing or decision the loop could not take before (the removal and the
`-d` deletion are FLOW-16's, already taken for every item whose branch is
gone); no gate of Jeff's removed or narrowed; the umbrella and process
tests untouched; no check that stops the loop relaxed (a dirty worktree
still fails the run; a refused `-d` is now reported where it was silent);
no limit raised; no security, merge-to-trunk, push or tag rule changed.

## Defaults and overrides

None. The change adds no default, override, merge or fallback: `item_done`
reads the queue's own state, and `BW_SCRATCH_DAYS` and the other wrapper
variables are untouched. The second path is not a fallback between
sources: an item's file is in exactly one of the two folders, and either
saying `status: done` is the same fact.

## Program payoff

FLOW-20's bar: the human interactions it removes that decide nothing, per
week, or the program time it saves against its cost.

**How it was counted.** From the `workflow` branch at this design's
commit: 72 items in `queue/done/`, their history from 2026-10-28 to
2026-12-01 (about 5 weeks); `grep -l escalate-branch` over them; the
`delete_branch_on_merge` setting of each repository in `config.yaml`
(REST `repos/<owner>/<repo>`); and `git ls-remote` of each repository's
`feat/*` against the queue.

- **Occurrence.** 3 of 72 done items (4%) reached a branch escalation
  (`vz-nocgo-build`, `wf-squash-after-base-moved`,
  `loop-merged-pr-progress`), about 0.6 a week; 11 of 72 had host or led
  steps that make work on a machine. Every repository the loop reaches
  that answered deletes head branches on merge (8 of 9; ai-workflow is not
  readable from this session), and no done item's branch survives on any
  of them today. So the silent leak is rare: an escalation that keeps its
  branch, or an item closed unmerged, on an item that had led work on a
  machine, which at these rates is on the order of one every few weeks
  as led work grows (loop-native-lead merged on 2026-11-30, so led
  worktrees are new).
- **What each occurrence costs today.** Nothing reports it, so it is found
  by reading the machine (as this item was, in an attended session) and
  cleaned by hand: an attended interaction with Jeff on the machine that
  decides nothing (the only answer is FLOW-16's, already written), plus
  the lingering worktree's disk against the wrapper's 40G floor
  (`BW_MIN_FREE_GB`), which skips runs when crossed. It also makes the
  wrapper's comments, the skill's Close and FLOW-16 wrong about the
  machine, which the next attended session reading them relies on.
- **Cost.** One unattended implement step (one function, one condition,
  two tests: about 60 lines, mostly test), the process test's session, and
  Jeff's merge, which every item takes. No attended native step: the
  validation is tracked on runs that happen anyway.
- **Net.** Small on both sides: it removes, per occurrence, one
  hand-cleanup interaction on a machine and one more round of a
  rule-versus-code discrepancy being rediscovered, at a cost of about two
  unattended steps and no interaction of Jeff's beyond the merge. Over the
  program's remaining phases that is an expected handful of interactions
  removed, against none added. This meets the bar narrowly, by cost rather
  than by volume; a session that finds it not shown should hold it
  (FLOW-20) rather than send it to review.

## Cross-driver impact

None. No driver tree, image or VM is touched; the cleanup handles git
worktrees only, and test images, VMs and containers stay the skill's.

## Validation plan

- Tier 0: `make test` runs the two new tests in `tools/workflow/native`
  (under bash on Linux in CI); `TestNoPipeIntoGrepQ` still passes (no pipe
  into `grep -q`).
- Tier 1: `make lint`; `dist/wf check` at Publish.
- Tier 2 (tracked, Q2): the first scheduled run after the merge on the
  macbook (bash 3.2) and on windows-desktop (Git Bash) passes stage
  `worktrees` with no new cleanup note and, if a done item's worktree with
  a surviving origin branch is on the machine then, removes it. Backlog
  `native-cleanup-done-items-macbook` and
  `native-cleanup-done-items-windows`.

## Implementation plan

1. Add `item_done` to `native-tick.sh` and use it in `clean_worktrees`;
   update the function's comment (FLOW-16, D1, D2).
2. Add `TestNativeTickItemDone` and `TestNativeTickCleanDoneItem` to
   `native_test.go`, case 1 shown failing on main's script first (TEST-01,
   TEST-02).
3. `make test`, `make lint` (FLOW-17); push.

## Design review

- r1, 2026-12-01: process test passed at f7e38f8 (FLOW-20). Judged by a
  wf-review session that did not write the design (worker
  cloud/20261201T105600Z's x2-process-test).
  - **The defect, checked against the code.** On main `9795dbe7`,
    `native-tick.sh:317-318` is `q=.dev/workflow/queue/$item.yaml` and
    `if ! grep -qx 'status: done' "$q" 2>/dev/null && git ... rev-parse
    ... origin/$branch`. `wf commit` moves a done file to `queue/done/`
    (`queue/commit.go:532-534`, `f.Status == "done" && s.doneDir`), and
    `wf` reads both folders (`queue/queue.go:579-581`). On the `workflow`
    branch at `d8dc045`, all 72 done items are under `queue/done/` and no
    file in `queue/` has a top-level `status: done` (only steps' indented
    lines, which `-x` does not match): the test is dead, as Problem says.
    FLOW-16 (`process.md:859-865`), the wrapper's comments (`:43-44`,
    `:269-279`) and the skill's Close (`SKILL.md:304-306`) all say "done
    or branch gone".
  - **P1, payoff shown.** Figures checked, not taken on the design's word:
    72 files in `queue/done/`, their earliest history 2026-10-28; `grep -l
    escalate-branch` names exactly the three it lists; 11 carry a
    host-affinity step; `delete_branch_on_merge` is true on 8 of the 9
    repositories in `config.yaml` (REST; `buildwarden-ai-workflow` not
    readable here either). The section gives the rate and how it was
    reached and says plainly the bar is met narrowly: each occurrence
    today is a silent leak found only by an attended look on the machine
    and cleaned by hand, an interaction whose only answer FLOW-16 already
    gives, plus disk against `BW_MIN_FREE_GB`, which skips runs; the cost
    is two unattended steps and the merge. A refused `-d` note recurs at
    most once (the worktree is gone at the next run, so the branch is not
    revisited), so the change adds no recurring interaction. Met, modestly.
  - **P2, no reserved rule touched.** Read by effect. Paths reached:
    `tools/workflow/native/native-tick.sh` (one new function, one
    condition, one comment) and `native_test.go`; `rule_changes: []`; no
    `cmd/wf`, `queue/`, `check/`, `.claude/`, `settings.native.json`,
    `config.yaml` key, limit, budget, `runaway_factor` or allow list. The
    effect is that the wrapper removes a done item's clean `.scratch/`
    worktree and `-d`-deletes its local branch when the origin branch
    survives: a step FLOW-16 (Jeff's rule) and loop-native-lead's design
    (Jeff's review) already give the machine, and that it already takes
    for every item whose branch is gone. It pushes nothing and touches no
    remote; FLOW-16's pushing clause and FLOW-17 are relied on, not
    changed. No gate of Jeff's narrows; no check that stops the loop is
    relaxed (a dirty worktree still sets `dirty_worktree` and fails the
    run; a refused `-d` becomes a reported leftover where it was silent);
    the umbrella and process tests are untouched; no security, merge,
    push or tag rule changes. No doubt found.
  - **P3.** Agreed on P1 and P2 as above. D1's rejection of (b) and (c)
    and D3's rejection of a grep test are sound; Q1-Q3's recommendations
    stand.
  - **For x2-implement (not findings against the test):** (1) drop `q`
    from `clean_worktrees`' `local` line, as the Design says. (2) Case 3
    should also assert the worktree is gone and the note text names
    `main`, since `item_trunk` is stubbed. (3) `item_done`'s comment-line
    and indented-line cases belong in `TestNativeTickItemDone` as listed;
    a `status: done ` with trailing space or CRLF line end fails `-x`, the
    same as the line it replaces, so no new case is needed unless `wf`
    can write one.

## Consolidation

**2026-12-01, at x2-implement (branch at 60a88ca, `main` at 9795dbe).**
`origin/main` had not moved since the fork, so nothing landed to
consolidate against and no merge was needed. An independent review of the
implementation reported no verified findings. FLOW-15 sweep: no product
component's flow changed, so `overview.md` is untouched; the two new
functions are the only code, with no duplicate elsewhere in the wrapper;
`clean_worktrees`' comment was reflowed (wording only).

## Rollback notes

Revert the PR. `clean_worktrees` again reads only `queue/<item>.yaml`, so a
done item's `.scratch/` worktree and local branch are again removed only
once its origin branch is gone; nothing else in the wrapper, `wf` or the
queue changes, and no state written by the new code needs undoing.

## Archive summary

Approved by FLOW-20's process test at r1 (2026-12-01, `f7e38f8`); q1 to q3
taken as recommended. A process item: no tier-2 report.

- **Built.** `item_done <item>` in `tools/workflow/native/native-tick.sh`
  succeeds when `.dev/workflow/queue/<item>.yaml` or
  `.dev/workflow/queue/done/<item>.yaml` has the exact line `status: done`.
  `clean_worktrees` uses it in place of its dead test of `queue/<item>.yaml`
  alone, so a done item's clean worktree is removed, and its local branch
  `-d`-deleted against the item's trunk, even while its origin branch
  survives. Tests: `TestNativeTickItemDone` (six cases, comment and
  indented step lines included) and `TestNativeTickCleanDoneItem` (a real
  bare origin and checkout: a merged done item cleaned, an unmerged one
  whose worktree goes and whose branch `-d` refuses with a leftover note
  naming its trunk, a dirty worktree kept and marked, a live item kept).
- **Decisions.** The shell reads both folders (D1); asking `wf` was
  rejected for scope, testing only the file's presence in `queue/done/` as
  unsafe against a hand edit, and narrowing the comments to "branch gone"
  as needing a FLOW-16 change. Nothing else in the cleanup changed (D2):
  `git worktree remove` without force, `git branch -d` only. A refused `-d`
  on a done item is now a reported leftover, where it was silent.
- **For a future design touching `native-wrapper`, `branch-cleanup`,
  `done-folder` or `queue-layout`.** The wrapper knows the queue layout in
  `item_done` only; a change to where `wf` keeps a done item (or to its
  `status:` line) must change that function, or move the test into `wf`
  (Q1's alternative). Native validation is tracked, not blocking: the
  macbook's and windows-desktop's first scheduled runs after the merge
  (backlog `native-cleanup-done-items-macbook`,
  `native-cleanup-done-items-windows`).
