# Development Process Standards

How a feature moves from an idea to a merged, archived change, whether the work is
done by a human, an attended agent session, or the unattended feature loop. The
other documents in this directory say what a good change looks like; this one says
how changes are designed, sequenced, validated, and signed off so that the other
standards are actually applied.

See [`README.md`](./README.md) for the rule format.

## The shape of the process

Features move through a work queue. Each feature passes through the development
phases **once**, on its own feature branch. Work goes depth first on the
first item in FLOW-05's order; others advance only while it is blocked
(FLOW-05).

The human takes part at three points, and the loop does everything else:

1. **Questions** Design cannot settle alone (FLOW-07).
2. **The design review**: one interactive session in which the human goes over
   a non-trivial design, after Design and before Plan, and again only when a
   later phase finds the design must change (FLOW-19).
3. **The merge** of the feature's PR, which is the sign-off (FLOW-08). The PR
   carries the archived design (FLOW-12).

Publish takes a feature through the PR slot (FLOW-05): no two features
that collide or are near have pull requests open together, while
disjoint ones may, and their pull requests merge one at a time, each
only while its branch contains `main` (FLOW-08). Publish merges current
`main` and runs a **consolidation pass** against every feature that landed while
it was being built (FLOW-10, FLOW-15), and a refresh runs it again whenever
`main` moves past the branch; either sends the feature back only when the
pass finds real work. This is the routine form of the consolidation that
followed the Windows driver work (the claim / tunnel / collector model). Doing it
per feature keeps the reconciliation small and keeps terminology and shared
abstractions converging rather than forking.

Work is done by **workers** that pull steps from the queue. A worker is the
unattended cloud loop, a human-attended session, or a session on a specific native
host. Every step declares which kind of worker may take it (FLOW-04), so one state
machine covers all three.

While the componentization program runs, [`program.md`](./program.md)
(FLOW-20) changes how these rules read for a program item, holds every
other item that is not a process item, and adds to a process item's design
and its review; intake, a program item's steps and a process item's Design
read it.

---

### FLOW-01 — Design before implementation

**Severity:** MUST
**Check:** automated + agent-judgment

Every feature has a design document under `docs/design/`, written from
[`TEMPLATE.md`](../design/TEMPLATE.md), before implementation begins, and the PR
that lands the feature links it. Changes that carry no design decisions
(dependency bumps, typo fixes, CI-only changes) are exempt.

A feature that changes behaviour a specification defines is also
spec-first: the specification changes before the code that implements
it, and the design lists the change (LOOP-02).

The design phase starts by searching archived designs (FLOW-12) and these standards
for overlap, and cites what it reuses.

The automated part validates the front-matter of each design a PR carries, and
hints, without failing, when code changes with no design in the diff; the agent
part judges whether the design actually covers the change.

---

### FLOW-02 — Designs declare their impact

**Severity:** MUST
**Check:** automated + agent-judgment

A design's front-matter declares what the change reaches, so the behavioral linter
can compare the claim against the diff and the queue can route the work:

- `drivers` — here: which drivers are touched, or `interface` for a
  change made at the level of the driver contract or `driver.Session`
  (ORCH-01).
- `seams` — which versioned seams change (GLOBAL-08).
- `surfaces` — here: which user-facing surfaces change (UX-01, ORCH-03).
- `repos` — every repository the change works in, the one that holds the
  design first, when there is more than that one (LOOP-04).
- `merge_first` — the repositories in `repos`, other than the home, whose
  pull request merges before the home's is listed ready (FLOW-08). Empty
  or absent means none.
- `areas` — the areas of an area map whose files the change edits
  (FLOW-05). A bare name is an area of the map of the item's home
  repository; an area of another repository the item works in is written
  `<owner>/<name>:<area>`. A design that leaves the key out is
  undeclared, as FLOW-05 defines it, and FLOW-05 then treats the item as
  colliding with every item in its repositories. `areas: []` is a
  declaration: the change edits nothing but its own design, though an
  item whose home repository has no map is undeclared whatever it
  declares (FLOW-05).
- `security_boundary` — here: which GLOBAL-06 boundary is altered, if
  any. Any value other than `none` requires a security note in the
  design.
- `alters_relationships` — `true` when the change alters a component's
  role or how components interact: a versioned seam (GLOBAL-08), or which
  component owns a responsibility; here also the bootstrap model (BOOT
  rules), which of relay, collector, executor, orchestrator or a driver
  owns a responsibility, or the driver contract or `driver.Session`.
  Changes inside one component's existing role are `false`. FLOW-05
  limits how many such features are in flight.
- `native_validation` — which native hosts must validate the change, and whether
  each blocks merge (FLOW-09).
- `tier2_gaps` — here: platform validation knowingly deferred (TEST-03).
- `rules` — the rule IDs the design relies on or changes. The list need
  not be complete: one found missing is added in place (FLOW-06).
- `rule_changes` — each rule change the feature makes (FLOW-14), as
  `{rule, change: add | amend | retire, paths}`, `paths` naming every file it
  edits, enforcement included. Empty or absent means none.
- `concepts` — retrieval tags for the archive (FLOW-12).

A key whose bullet begins "here:" is one this repository's profile file
adds to the loop's keys (LOOP-01, its impact keys), and the rest of the
bullet is this repository's entry for that term; a design in a component
whose profile file does not add it leaves it out. Elsewhere, in a bullet
of one of the loop's keys and in the paragraphs below, "here" introduces
this repository's examples of the term.

Declarations are derived conservatively: a change to a shared package
declares everything that depends on it (here a change to `relay/`,
`ledger/`, `collector/` or `driver/` declares every dependent driver and
host, per the TEST-02 caveat). `areas` name what the change edits, not
what depends on it: the area map says which area reaches which.

The automated part diffs the declared `seams`, and the keys the profile
file adds that name trees or files (here `drivers` and `surfaces`),
against the trees and files the change reaches. It checks the declared
`areas` against what those profile keys and the `rule_changes` paths
imply (here `drivers` and `surfaces`), at Design, and against the paths
the change edits, from Implement through Publish and at each refresh of
a feature (FLOW-03). The agent part judges the
security note, where the profile's keys require one (here a
`security_boundary` other than `none`).

---

### FLOW-03 — Phases, transitions, and definitions of done

**Severity:** MUST
**Check:** automated

Each feature is a queue item whose state records its current phase, its
branch, the repositories it works in and what its design declares
(FLOW-02). The phases are:

| # | Phase | Done when |
|---|-------|-----------|
| 0 | Branch setup | Branch exists on the remote. |
| 1 | Design | Design doc complete per FLOW-02; the queue records what it declares, and its areas cover what its other fields imply (FLOW-02); no unanswered blocking question (FLOW-07); whether it needs a design review decided (FLOW-19). |
| 2 | Plan | The design review recorded as approved, or validly skipped, before planning starts (FLOW-19). Implementation and testing tasks listed, each citing the rules it must satisfy; rework of existing code is listed as explicit tasks. What the review decided unchanged since its last approval, when there is one (FLOW-19); a skipped review is rechecked by its skip criteria. |
| 3 | Implement | Tasks done; the fast gate green (LOOP-01; here `make lint`, also for each other platform whose build-tagged files the branch changes, and `make test`); reference docs updated in the same change (UX-01). |
| 4 | Review | Behavioral-linter tier 1 green; tier-2 report produced for the diff (LINT-04), after the fix round an open MUST gets (FLOW-06). |
| 5 | Guide | User-facing narrative docs (guides, examples) written or updated, or, for each surface the design declares, the guide page that already covers it named in the design (`Guide: no change: <path> covers <surface>.`). |
| 6 | Publish | Once the PR slot is free (FLOW-05): current `main` merged; consolidation section filled (FLOW-10, FLOW-15); design archived with its summary on the branch (FLOW-12); PR opened (no confirmation needed, FLOW-08) with CI green (FLOW-11); blocking native validation done (FLOW-09); each pull request its design names to merge first merged, and the loop has seen it (FLOW-08). |
| 7 | Merge | The human merged the PR (FLOW-08). The loop confirms it, in an unattended run or in an attended session (FLOW-04); there is no step for the human to claim. The PR is ready for the merge only while its branch contains its trunk (FLOW-08); when that moves past it, a refresh step brings it up to date (FLOW-10). |
| 8 | Close | Merged branches and validation leftovers cleaned up (FLOW-16); the design is archived on `main`. |

A transition happens only when the phase's done-when checks pass mechanically
(files present, sections filled, commands green), never on an agent's own report
that it is done. From Plan through Publish, and at each refresh of a
feature (FLOW-10), each done-when also checks that the queue still
records what the design declares; from Implement through Publish, and
at each refresh of a feature, that every path each of its branches
changes lies in an area the design declares in that repository's map
(FLOW-02). A path outside them is
settled by adding its area in place (FLOW-06). The merge confirmation (phase 7's
done-when) and Close run neither; a feature's refresh runs both,
including one taken while the pull request waits at Merge, and a
process item's refresh runs neither. An item the queue records
no declaration for, because it finished Design before the queue
recorded declarations, is not compared with its design; its diff check
reads the areas the queue records, so with none it is undeclared
(FLOW-05) and no path lies outside them.

An item has a branch in each repository it works in, under one name, and
the queue records each branch and its pull request. Where a done-when
names the branch, the fast gate, `main`, the reference documents or the
PR, it holds in each of those repositories, read through that
repository's profile (LOOP-01). In a repository that has not adopted the
contract (LOOP-08), which the loop's configuration records with no
profile, there is no profile to name a gate: the fast gate and the
reference-document checks do not run there, no path there is a rule
path, and the branch, area, trunk and pull-request checks do run. The
design and its review are the home's. "`main`" in the tables above reads
as each repository's trunk.

Once an item's pull request in a repository has merged, as the queue
records it or, until it does, as GitHub reports it (FLOW-08), no check reads that repository's branch, pull request or
report again: a done-when, a refresh and a merge gate report the merge
there and pass, and only the merge confirmation and Close run in it. The
queue records each pull request an item opens and the commit it merged
as; that record is the item's account of the repository's work.

A **process item** (queue `kind: process`) changes the rules the loops run
under: `docs/development/`, `.claude/` or `tools/workflow/`. Its design is
settled by the human in a design review (FLOW-19); after that the loop works on its
branch, and nothing it changes reaches the running loop until the human merges
it (FLOW-14). A feature may also change the rules of a component it works in, and
their enforcement, never a loop rule (LOOP-09), when its design review
approves each change by name (FLOW-14); `.claude/` and the
rest of `tools/workflow/` change through a process item or, for a tested
bug fix, an ordinary PR (FLOW-14):

| # | Phase | Done when |
|---|-------|-----------|
| 1 | Design | The design document exists on the branch and its design review is recorded as approved (FLOW-19). |
| 2 | Implement | The branch is pushed (FLOW-17), the design archived on it with its summary, and its PR open with CI green. |
| 3 | Merge | A human merged it into `main` (FLOW-08), confirmed as phase 7's merge is. Its PR is ready and is refreshed as a feature's is (FLOW-08, FLOW-10). |
| 4 | Close | As phase 8, and its state step done when the human recorded one: a `human` step that brings the `workflow` branch in line with the merged change. Only the human records it, at the design review or later; the queue's tooling adds it when Close is entered, or at once when it is recorded during Close, and Close's own step waits for it. |

A feature whose home has adopted the contract has the phases above,
whichever repository that is. A feature whose home has not adopted it is
**tracked**. The queue records it, its repository and its pull
request. Its phases are two, Work and then Merge, each one `human` step
(FLOW-04), and no done-when check runs for them. FLOW-05's limits
neither count it nor hold it.

Queue state lives on the `workflow` orphan branch, not on `main`,
so that high-churn bookkeeping stays out of the code history.

---

### FLOW-04 — Steps declare who may take them

**Severity:** MUST
**Check:** automated

Every pending step carries an affinity:

- `cloud` — design, planning, implementation, review, docs, CI fixes. Taken by the
  unattended loop.
- `human` — answering blocking questions, the design review (FLOW-19),
  and escalations: CI repair exhausted (FLOW-11), a third return to Design
  (FLOW-06), a branch that did not delete on merge (FLOW-16).
  Also a tracked item's steps (FLOW-03), and a step its design adds that
  only the human may take, such as cutting a release.
- `host:<name>` — work that needs native hardware, for example `host:macos-vz`
  (the macOS/arm64 laptop) or `host:windows-hyperv` (the Windows desktop). A
  name `<os>-<driver>` is specific to that platform; `<os>-any` needs the
  platform and no one driver; `<capability>-any` (such as `qemu-any` or
  `container-any`) runs on any native machine that has the capability. The
  workflow branch's `hosts.yaml` lists the machines that serve each host
  name, one or more, and only the human changes it.

A feature may be **led** by a host name, which any worker may set or
change, each change recorded in the item's history and the run's digest
(FLOW-09). Its steps of Branch setup through Guide that would be `cloud`
carry that `host:<name>` instead; its design review stays `human`, and its
Publish, Merge and Close stay `cloud`. A claim by a worker that serves the
lead starts a queued led feature, and no other claim does.

A merge step, and a step confirming that a pull request its design names
to merge first has merged (FLOW-08), stays `cloud` and is never offered
to a worker (FLOW-05).
A `human` or `host:<name>` worker may also complete one, which is the one exception to
taking only steps whose affinity a worker satisfies: the same done-when
check runs, so the step completes only once the merge has happened, and a
step already done is not completed again. Completing it records the
human's merge; it never makes one (FLOW-08).

A worker takes only steps whose affinity it satisfies: a machine satisfies
each host name the table lists for it, for a step in a repository the
table lists for that machine (only the queue's own repository when it
lists none; a led item's step is in every repository the item works
in), and a `host:<name>` step goes to whichever such worker next takes
steps. A step is offered when
every step it needs is done and, unless it is `human`, its feature has reached
the step's phase; no worker may claim or complete a host or cloud step of a
later phase. A step is claimed with a
lease (claimant plus expiry) recorded on the `workflow` branch, and only
when FLOW-05's limits allow the claim, whoever the worker is. A claim
names the worker's kind and session, and a machine's session names the
machine. When the
push of a claim is rejected because the branch moved, the claim is asked
again on the new state: it stands if the step may still be claimed
there, and otherwise it is lost and the worker re-reads state. A
machine's lease lasts 20 hours, or what the human sets in `config.yaml`;
its session renews it while it is actively working on the step, and a
renewal counts nothing against the run's budget. A `cloud` or `human`
lease lasts what the human sets, 120 minutes when he sets none. When a
machine's scheduled session ends, the machine releases every lease that
session still holds, and a machine releases at its next run any lease an
earlier scheduled session of it left; an attended session releases its
leases at its close, and a lease it leaves runs to its expiry. An expired
lease may be reclaimed.

---

### FLOW-05 — Depth first, in class order

**Severity:** SHOULD
**Check:** automated

Work goes deep, not wide. Open items are taken in class order, and within a
class in-progress items come before queued ones, then the higher priority:

1. **In implementation**: an in-progress feature in Implement (phase 3)
   through Close, or an in-progress process item in Implement (phase 2) or
   Close, except while it only waits for the human's merge. An item whose
   open PR needs a refresh (FLOW-10) is in implementation.
2. **Process items** (FLOW-03), which are usually short and change the rules
   the rest of the queue runs under.
3. **Fixes and adoptions**: a feature that `follows` an item, fixing or
   finishing it, which starts only once that item is done; and a
   reconciliation item (LOOP-07), which the queue marks with `adopts` and
   which starts once the release it adopts exists (LOOP-04). Intake
   places a reconciliation item below the open fixes unless the human
   says otherwise.
4. **New functionality**: every other feature.

An open item's priority is its position in this order, 1 for the first;
a done item has none. The queue's tooling (`wf`) renumbers the open items
whenever a change moves one: an item queued or moved, started, changing
class, or done. Renumbering changes the numbers, never the order. Only
the human places an item, at intake or by moving it, except where a rule
places it (FLOW-09, LOOP-04), and the position asked for is kept
as nearly as the item's class, and its status within that class, allow.

While a process item is in progress, a worker matching one of its `holds`
(affinity patterns such as `cloud` or `host:*`) takes no new step, whatever
the class of the item the step belongs to, so disruptive work waits for the
rules to settle; a step it already claimed stays claimed, and finishing the
process item releases the hold. A hold names workers and covers work in
every repository. Otherwise a worker takes the next ready step
of the first item in that order, and keeps taking that item's steps until it
blocks: on a step whose affinity it does not satisfy (FLOW-04), an
exhausted budget, a limit below, or the human's merge (FLOW-08). Only then
does it take steps from the next item down, and it returns to the earlier
item as soon as that one has a ready step again.

A worker starts a queued item only when every item ahead of it is
blocked. Two items that change the same thing are likely to need an
involved consolidation once the first lands, so the limits below bound
how many such items are in flight. Items that do not collide may be in
flight, and have pull requests open, side by side; their pull requests
merge one at a time (FLOW-08).

**How two items relate.** An item names the repositories it works in and
the areas it changes (FLOW-02). A repository's *area map* gives each
area its paths, its mode and the areas it reaches. The map is kept with
the queue state, where the Areas entry of the repository's profile says
(LOOP-01), and it changes only in an attended session, on the human's
word: no agent changes it otherwise. Two items cannot both change an
*exclusive* area; any number may change an *ordered* area, and the
later to merge is put in order by its refresh (FLOW-10). Area A *reaches* area B when code in A
depends on code in B; only exclusive areas reach and are reached. A
repository with no map is one exclusive area. An item is *undeclared*
when its `areas` are left out, when its home repository, the first it
names and the one that holds its design (FLOW-02, LOOP-04), has no map,
or when they name an area the map lacks, until the map has it;
an undeclared item is taken to change the whole of each repository it
names. A declared item whose areas are `[]` changes nothing but its own
design (FLOW-02). Two features are:

- **colliding** when they share an exclusive area; when they have a
  repository in common and either is undeclared; when both change a
  seam that has no specification (LOOP-02); or when the human says so in
  a design review (FLOW-19);
- **near** when they do not collide and an area of one reaches an area of
  the other, both change the same rule (FLOW-14), or both change a seam
  that has a specification;
- **disjoint** otherwise.

A process item is outside these relations: it stops other work only
through `holds`. A tracked item (FLOW-03) is shown with its relations and
neither holds nor waits.

**The limits.** A feature *holds* a limit from the claim that takes it.
A holder's *set* is the holder and the other holders it collides with;
for the PR slot, collides with or is near. No holder's set may number
more than the limit: a claim that takes a limit is allowed only while
the claimant's set, and the set of every holder it relates to, would
stay within it. Only holders are counted and an item that holds is
never refused, so no two items wait for each other.
Process items are not counted because they are short and already ranked
ahead of fixes and features; one that would disrupt running work declares
`holds`. An item on hold, whose open blocking question names when it
resumes (`resumes`), is not counted while it is held.

- **In progress.** A feature takes it when it starts and holds it while
  it is in progress.
- **`alters_relationships`.** A feature that declares
  `alters_relationships: true` (FLOW-02) takes a slot with the claim of
  its Plan step and holds it until it is done, a return to Design
  included, because two such features reshape the same structure and
  make each other's consolidation costly. A feature whose design
  discovers it alters relationships waits at the end of Design until a
  slot is free.
- **The PR slot.** A feature takes the PR slot with the claim of the
  step that merges `main` at the start of Publish and holds it until its
  PR merges, a return to Implement or Design after the PR is open
  included. Its limit is 1, so no two features that collide or are near
  have pull requests open together. When related features wait for the
  slot, the higher priority goes first. A feature finished through Guide
  waits for the slot, so its consolidation runs against a `main` that
  the items related to it leave alone until its PR merges. A disjoint
  item may merge meanwhile; the open PR then waits for its refresh
  (FLOW-10) before it may merge (FLOW-08).

**Waiting on the human.** A fourth limit bounds what waits on the
human: a queued feature does not start while that many items, or more,
wait on the human. An item
waits on the human when it is in progress and has a `human` step of a
phase it has reached that could be taken now, an open blocking
question, or a pull request waiting for
the human's merge; it counts once, and
neither a tracked item nor an item on hold (`resumes`) counts. This limit
counts by no relation and stops only a
start: work in progress goes on, so the count can pass it. A fix that
`follows` an item, the fix for a failing `main` or program trunk
(FLOW-09), a security fix the human has marked urgent, a process
item and a tracked item start whatever
the count. Only the human marks a security fix urgent; the mark lifts
this limit for it, and nothing else.

The in-progress limit, the `alters_relationships` limit and the waiting
limit are the values the human sets in the workflow branch's
`config.yaml`: 5 features in progress, 1 `alters_relationships` slot
and 8 items waiting when it sets none. Every claim is checked
against the limits, whoever the worker is (FLOW-04). A feature waiting
behind others periodically merges `main` with conflict-only fixes, so its
consolidation stays as small as it can.

---

### FLOW-06 — Implementation does not silently redesign

**Severity:** MUST
**Check:** agent-judgment

A design's decisions bind the work; how the code carries one out is the
implementer's. When Plan, Implement or Review finds that the design is
wrong, silent or cannot work as written, the agent that meets it sorts the
finding by the test below, in any phase after Design, and the item stays in
its phase.

**The human's.** The finding is the human's when resolving it would:

1. change a file under a specification or conformance path (here `specs/`
   or `conformance/`), or a seam;
2. change a config key, a flag, an exit code or a documented output
   format of the user's reference (here `docs/book/src/guide/`), other
   than as the design gives it, or which config values are read;
3. add or change a default, an override or a fallback (GLOBAL-09 to
   GLOBAL-11), or keep one the code has and the design does not name
   (**as built**). A bounded, reported retry (GLOBAL-11) and a constant
   inside a mechanism are not one;
4. change the design's Security note or a security bound;
5. reverse an option the human chose among: an answered question or a
   decision of a design review;
6. change what an existing test of approved behaviour, or a native
   validation case, expects;
7. change `seams`, `security_boundary`, `alters_relationships` or
   `design_review`, remove an area or a driver, or change `drivers` or
   `native_validation` so that a validation host is added or removed or a
   driver is added whose area the diff changes.

A fix that makes a failure stop and say what failed and how to fix it
(UX-04), with the reference text that documents it, meets none of these.

The agent changes none of these. It raises one blocking question (`wf
declare -ask`, FLOW-07) that gives what the design says, what was found,
the options with the recommended one first, and the plan tasks that depend
on the answer; findings met together go in one question. It finishes the
tasks that do not depend on the answer and stops short of those that do;
its step is released, not done, so the item waits where it is. On a
program item, a finding under points 2, 3 or 6 that FLOW-20 does not make
blocking is not asked: the agent takes its recommendation, with a record
of kind `assumed`, and the review judges it.
The answer is applied where the item stands, with no new design, design
review or plan: a front-matter change by the attended session, which
declares it as the human and records it with `(q<N>), approved at <sha>`,
the commit the Plan gate then compares with (FLOW-19); anything else by
the implementer, before any other work on the branch, which records it as
`Amendment, <date>: <what> per q<N>` and adds rework of finished tasks to
the plan as tasks. An answered question is not asked again. A no to an
as-built behaviour is a fix on the branch.

**The agent's.** Everything else is resolved on the branch and recorded in
the commit that makes it:

- a **deviation**, where the code does not do what the design says: one
  entry in the design's **Deviations** section, giving what the design
  said, what was built and why. Mechanism the design does not name needs
  no entry;
- a front-matter amendment: an added area, which `wf declare` copies (a
  driver's area only where the approved design lists the driver and
  declares no shared area); `surfaces`; `rules`; the `paths` of a
  feature's approved rule change; and a driver added to `drivers` when the
  branch's diff changes no path in that driver's area and
  `native_validation` is unchanged, as when the diff reaches a shared
  package (FLOW-02).

A front-matter amendment and an as-built behaviour are each one bullet of
the design's **Design review** section, `Amendment, <date>: <what, and
why>` or `As built, <date>: <the behaviour, its file, why it is kept>`.
The review of the branch judges every entry against the diff, once
(LINT-04): a departure from a decision that has no entry is a MUST, and so
are an entry that meets the test above and was not asked, and an answer
the branch does not carry. Publish copies
the entries into the PR body. A finding on a document the item delivers
other than its own design (another design's front-matter, a guide, a
specification) that meets none of the test is a fix on the branch.

The feature returns to Design, with the finding recorded, only when the
human answers a question with "redesign", when an answer adds, changes or
removes a requirement of a seam's specification (LOOP-02), or when the
work needs a repository or a rule change the design does not have. The
changed design then goes through a design review again, judged on its
delta (FLOW-19), and planning adds any alteration of already-implemented
code as explicit tasks. A feature that returns to Design more than twice
escalates to a `human` step instead of looping again.

A red tier 1 and an open MUST finding of the review of the branch are no
return: they are fixed inside the step that reviewed, and the review then
judges the fix, tier 1 on the whole diff and tier 2 on the branch's
commits since its last report (LINT-04). An open MUST gets one such round,
and so does a SHOULD the review marks a defect (LINT-03); one still open
after it is listed in the PR body (FLOW-08), or deferred on a program
item (FLOW-20). No other SHOULD starts a round or a return. Publish's consolidation fixes in place or
returns the feature to Implement (FLOW-10), and a failed native validation
returns it to Implement (FLOW-09), neither with a new design review. A return
drops every pending step of the phase it returns to and the pending
template steps of later phases, which are seeded again on re-entry. Other
pending steps of later phases stay, and Design reconciles them with the
new design, except a pending refresh step (FLOW-10), which is dropped:
Publish merges `main` again. A native validation already done in Publish
is queued again.

---

### FLOW-07 — Questions are asked in design, in two kinds

**Severity:** MUST
**Check:** agent-judgment

Questions about intent are raised during Design, not discovered mid-implementation.
Each question is one of:

- **Blocking** — the design cannot proceed without the answer. The feature waits on
  a `human` step; the worker moves on to other work.
- **Assumed** — the design proceeds on a stated default, recorded in the design as
  "proceeding with X; confirm". Assumptions are confirmed in the design review
  (FLOW-19), and must all be confirmed before planning starts.

Every question states the options considered and a recommended answer. A
later phase asks what FLOW-06 gives the human where it meets it, as one
blocking question and with no return to Design. Questions live in the feature's queue state on the
`workflow` branch and in the loop's digest, not as GitHub issues.

---

### FLOW-08 — Only a human merges to trunk

**Severity:** MUST
**Check:** automated

This is LINT-03 applied to the process. No agent approves or merges a PR
to a trunk, in any repository, and auto-merge is not enabled by agents. The human's merge is the sign-off: it
covers the PR, the archived design it carries, and the tier-2 behavioral report,
whose open findings the PR body lists. The human acknowledges them by merging, or
dismisses one with a recorded reason in a PR comment. Changes that declare a
`security_boundary` additionally need the security note acknowledged (GLOBAL-06).

The loop merges a program item's pull request into its program trunk,
which is not a trunk, only while the merge gate of
[`program.md`](./program.md) passes (FLOW-20).

There is no sign-off step in the queue: the loop sees the merge of each
pull request an item records, in whichever repository it is (FLOW-03,
phase 7). Only a tracked item's merge is recorded by a `human` step
(FLOW-04); the merge is still the sign-off, and the step only the queue's
record of it. An item with pull requests in several repositories is
signed off by the merge of each. Its design names any that must merge
first. Each of those is opened in Publish and is ready for the merge as
any other is, and the home's Publish, and any step that needs one of
those merges, waits until the loop has seen it (FLOW-03, phase 6).

A pull request is ready for the human's merge only while its branch
contains trunk and its checks have passed on that head. Each merge to
a trunk therefore leaves every other open pull request to that trunk
waiting for a refresh (FLOW-10), and the loop lists none of them as
ready until it has had one. Where the trunk's host can refuse a merge that is not
ready, the human has it do so (LOOP-08). That setting is the human's,
as the merge is: no agent changes a trunk's or a program trunk's
protection. A merge the
human makes all the same is still the sign-off.

Neither pushing a feature branch (FLOW-17) nor opening its PR to its
trunk is a trunk change, and neither needs confirmation. An agent opens the PR once the work
is ready (Publish, or a fix); the human's review is the merge, or comments on the
PR when more is wanted.

---

### FLOW-09 — Native validation: blocking or tracked

**Severity:** MUST
**Check:** automated + agent-judgment

Native validation is tier-2 testing (TEST-02) that cannot run in CI today, for
example VZ on macOS/arm64 or Hyper-V on Windows. Whether it blocks merge is decided
per host in the design:

- **Blocking** when the change is specific to that host's driver or lifecycle: it
  reaches that driver's tree, or alters behavior only that host exercises. Such a
  feature waits in Publish on a `host:<name>` step, which runs after
  consolidation and which the PR's opening needs.
- **Tracked** otherwise: the gap is recorded in `tier2_gaps` and on the `workflow`
  branch's native-gap backlog, satisfying TEST-03, and the feature may merge.

Native sessions drain their host's steps and backlog in batches, testing `main` plus
every waiting branch in one sitting rather than one session per feature. Each
native machine also runs a scheduled session that starts an agent only when a
host step it serves is ready, or when a trunk, a program trunk or a waiting
branch of a repository it lists has moved since its last finished sweep of open
backlog entries, and never while the human has not confirmed the priority order; it starts from trunk, is bound by the
unattended loop's limits (FLOW-13) and records what it did in the digest.
Every scheduled run, including one that stops before an agent starts, also
records the machine's outcome and a one-line reason in `native/status/<machine>.yaml` on the `workflow` branch, so a
silent failure is still visible. A failure
the feature's branch causes returns the feature to Implement with the
logs attached, where FLOW-06 sorts what the fix needs. A regression `main` already has, found while the
feature is built, validated or consolidated, is queued at once as the feature's
immediate follow-up unless the human explicitly says otherwise: the session that
found it files a fix item that `follows` the feature, at the top of the fixes,
and the feature neither waits for it nor absorbs it.
A failure that CI reports on `main` after a merge is such a regression:
the run that sees it files the fix the same way, as the follow-up of the
item whose pull request that merge was, and files nothing when the
merge was no item's. A follow-up filed with no human present takes the
repositories and areas of the item it follows (FLOW-02), for its design
to confirm. The full matrix before a release (TEST-02) is the backstop for every
tracked gap.

A feature whose design or implementation itself needs a native host (for
example a platform or hypervisor update, or a driver only that platform
builds) is **led** by that host from its first step (FLOW-04): any worker
may name the host name as the item's lead, at intake or later, and a
machine that serves it takes the item's steps through Guide that would
otherwise be `cloud` (FLOW-04). Its Publish runs on the cloud, and its
native validation is blocking or tracked as its design says. A process
item's native work is done in an attended native session or tracked as
native gaps, as its design says; it is never led.

---

### FLOW-10 — Publish consolidates

**Severity:** MUST
**Check:** agent-judgment

Publish, after merging each trunk the item has a branch on (FLOW-03),
reviews the feature against everything that landed on each since the
branch forked, and records in the design's consolidation section:

- terminology aligned with the canonical terms used in `main` and these standards,
- shared abstractions reused instead of duplicated (one code path where two
  drivers or components do the same thing),
- versioned seams that more than one feature changed (GLOBAL-08),
- behavior or convention changes the rest of the codebase must now follow.

A convention that emerges from consolidation and should bind future work is
proposed as a new or amended rule in this directory. It lands in the same PR
only as a rule change the design review approved (FLOW-14); otherwise the
feature goes back to Design for a review of it (FLOW-06), or the rule becomes a
follow-up item. Rule changes go through the human's merge like any other change.

Consolidation, and a feature's refresh, fix in place what they find that
meets none of FLOW-06's test: wording, a duplicate, a planned test that is
missing, a test's timing. The gates run again and each fix is a line of
the consolidation section naming its commit. Past 150 added plus removed
lines outside the design documents, the work left goes back to Implement.
When the step's own commits, its merge of the trunk apart, change any
file but the item's design document, the review judges the branch's
commits since its last report before the step ends, on the first pass
too, and routes what it finds as Review does (FLOW-06).

A PR that waits for the human's merge may be merged only while its
branch contains its trunk (FLOW-08). Whenever a trunk has moved past the
item's branch on it, a **refresh** step merges that trunk into that
branch again, runs the gates in that repository, and repeats this review
and FLOW-15's sweep over what landed since that branch last merged its
trunk, as a dated entry in the consolidation section naming the trunk.
The PR is ready again when the step's checks pass. It pushes only while
the pull request is still open. A feature that has merged its trunks in
Publish and has not finished Publish is refreshed the same way when a
trunk moves, before its PR is opened or listed as ready. No refresh of a
branch is taken while its trunk is known to fail its own checks (the
trunk's `main.yaml`, `repos/<owner>/<name>/main.yaml` for a second
repository), except for the item that fixes that trunk (FLOW-09): it
would fail on the same failure. A refresh that finds work beyond
conflict fixes and wording sends the feature back as above; its pull
request is then a draft until the feature is published again, and it
keeps the PR slot (FLOW-05). A process item's open PR is refreshed the
same way, without the review.

"Its pull request" reads per repository throughout.

---

### FLOW-11 — CI repair is bounded

**Severity:** MUST
**Check:** automated

The Publish phase fixes CI failures for at most three attempts per distinct
failure before escalating to a `human` step. A failure that does not reproduce is
treated as a flaky test under TEST-04: quarantined and filed as a defect, never
retried until green.

A job that was cancelled before any of its steps ran (no runner took it:
runner capacity, a queue timeout) is not a failure and not an attempt. Any
loop session, in any phase, re-runs it at most once per workflow run per
head, in all sessions together: a run whose `run_attempt` is above 1 has had
its re-run. When the re-run is cancelled the same way, or was already used,
the session re-runs nothing, records the head's CI as pending with the run's
URL, and reports it in its return and the run's digest; a later push or the
human's re-run settles it. A job that ran a step and then failed is a failure
under the paragraph above.

---

### FLOW-12 — Merged designs are archived for reuse

**Severity:** MUST
**Check:** automated

On merge, the feature's design document has its status set to `archived` and its
summary section filled in. Publish makes both changes on the feature branch, so
they are part of the feature's PR and land in the same merge as the code, and
refreshes the summary whenever the PR changes after review. The summary records
what was built, the decisions taken and the alternatives
rejected, and what a future design touching the same `concepts` needs to know. The
archive is `docs/design/` itself; retrieval is by front-matter (`concepts`,
`drivers`, `seams`, `rules`). Designs written before this standard carry no
front-matter and are retrofitted when a new design first relies on them.

---

### FLOW-13 — Unattended steps are bounded and visible

**Severity:** SHOULD
**Check:** automated

The unattended loop runs once a day in the cloud, and each native machine runs
its scheduled session on its own schedule (FLOW-09). Each run takes steps one
at a time (read state, claim, work, write state) until no step it may take is
ready or the run's budget is spent, and writes state after every step so an
interrupted run loses at most the step in progress. All state it needs lives in
the repository, never in a long-running conversation. No unattended run takes a
step while the human has not confirmed the priority order. A run spends its
budget in FLOW-05 order, so the first item in FLOW-05's order can use all of it.
The cloud run spends `run_budget`. A scheduled native session spends its own
budget, `native_budget`, which falls back to `run_budget` when unset, so
native and integration testing never compete with the cloud loop; a step it
takes for an item a machine leads counts against it like any other. Only a
step that changes the item's repositories counts against the run's budget:
every claim of a step before the item's Merge phase, whichever worker makes
it, except the first claim of a refresh (FLOW-10); renewing a lease does not
(FLOW-04). From Merge on (a merge or its confirmation, an `f6-merged-<n>`,
Close and its state step), and the records and digest a run writes, nothing
counts. No unattended run takes a step of an item with an open blocking
question (FLOW-07). A step that two claims in a row release, or fail the
done-when of, with the item's branch head unchanged is stalled: `wf` raises a
blocking question that names what failed. The steps an item has spent are
reported and stop nothing. The loop posts a periodic
digest (what moved, what is blocked on a human, what is waiting on a native host,
what open items spent), and notifies when a new blocking question appears. Done
items are left out of the digest's blocked and spent lines, of `wf status` and
of `QUEUE.md`. Reading archived designs (FLOW-01, FLOW-12) and
open native gaps from merged designs (FLOW-09) are not affected.

---

### FLOW-14 — Agent tooling is a thin layer over this doc set

**Severity:** MUST
**Check:** automated + agent-judgment

Agent definitions and skills (for example under `.claude/` or `.kiro/`) carry
phase instructions and cite rule IDs; they do not restate rules. When a rule and an
agent definition disagree, the rule wins and the definition is fixed. Agents do not
change their own definitions or these standards on `main` without the human.
There are three routes, and each reaches the running loop only through the
human's merge (FLOW-08):

- **A tested bug fix** to `tools/workflow/`, `tools/tier1/`, the native
  wrapper or a skill, one that makes a check more correct, or more lenient on
  a false block already observed. It is an ordinary PR with no queue item, no
  design document and no design review, and one fresh-context review of the
  diff before the PR opens.
- **A process item** (FLOW-03), whose design the human settles in a design
  review (FLOW-19), before the loop implements it on its branch. It is the route
  for every other change to `.claude/` and to `tools/workflow/` outside
  `check/`, the loop's own machinery, for a loop rule (LOOP-09), and for a
  rule change no feature needs. A change to what the merge gate, the release
  gate, FLOW-20's autonomous merge, the native push and tag scripts or the
  FLOW-18 check accepts always takes it, with a short design and a review.
- **A rule change a feature's design declares.** A feature's design may
  declare a change to the invariants and profile of a component it works
  in and to their enforcement, and never to a loop rule (LOOP-\*,
  FLOW-\*, LINT-\*) or its enforcement (LOOP-09). A *rule
  change* is an edit to
  this directory (a rule, its severity or check type, the README index), to
  the code that enforces the rules (`tools/tier1/`, `tools/workflow/check/`,
  and the jobs of `.github/workflows/` that run tier 1, `golangci-lint` or
  `tools/workflow`, and the `needs:` entries that name them), or to
  `docs/design/TEMPLATE.md`. The design lists each one
  in its `rule_changes` front-matter (FLOW-02) and its **Rule changes**
  section, with the current and proposed wording, severity and check, and what
  the enforcement change does. The design review approves each change by name
  (FLOW-19); Plan gives each approved change a task, and Implement makes it on
  the feature branch. A rule change found after the review sends the
  feature back to Design (FLOW-06) for a review of that change.

A PR that changes a file under the rule-change paths above says so in its
body. The automated part is the Plan gate's comparison of `rule_changes` with
the approved design (FLOW-19); the agent part judges whether each edit matches
the approved wording. A self-policing check or rule paragraph added for an
incident names the incident, and is deleted after two false blocks or when it
has not fired on a real defect across the next ten items.

---

### FLOW-15 — Publish sweeps duplication, dead code and the overview

**Severity:** MUST
**Check:** automated + agent-judgment

FLOW-10 looks across features; this sweep looks inside the codebase the feature
leaves behind. Publish records its results in the design's consolidation
section, and a refresh (FLOW-10) runs it again on the branch with `main`
merged:

- **Dead code.** `make deadcode` reports code unreachable on Linux, macOS and
  Windows, tests included. A function unreachable on all three is removed, or kept
  with a stated reason: exported API of the library packages third-party
  orchestrators embed (`relay/`, `collector/`, `ledger/`, `relaycfg/`,
  `bootstrap/`), or cgo-only code the cross-platform run cannot see
  (`driver/vz`), which is checked on a macOS host instead.
- **Duplication.** Two implementations of one job are merged into one path: two
  translators, two CA installers, or one setup step done both on the host and in
  the executor. Where the copies have drifted, the merged path keeps the correct
  behavior and the design says which one that was.
- **The overview.** [`concepts/overview.md`](../book/src/concepts/overview.md)
  holds pseudocode for each core component. A change to a component's flow
  updates its pseudocode in the same change, so users and agents can read how
  BuildWarden works without reverse-engineering it.

---

### FLOW-16 — Merged branches are cleaned up

**Severity:** MUST
**Check:** automated + agent-judgment

When a feature's PR merges, the Close phase removes what the feature no
longer needs, with no PR and no human step:

- its branch in each repository it works in, on the remote and locally,
  and any worktree checked out on it. The host deletes a remote branch on
  merge where the repository is set to (on GitHub, "Automatically delete
  head branches"); Close confirms each is gone, and escalates to a
  `human` step with the exact command for each that is not;
- on each native machine, the worktrees and local branch its sessions made for
  the item, in each repository's checkout there: not by Close, which cannot
  reach them, but by the machine at its
  next scheduled run once the item is done or its branch is gone from
  that repository's
  remote, with `git worktree remove` and `git branch -d` only, reporting a
  worktree with uncommitted changes or a branch `-d` refuses instead of
  removing it;
- the branches it was stacked on, once they are merged too;
- the leftovers of its validation: test images and containers, downloaded
  media, scratch output, and anything created outside the documented cache
  locations.

Work a design names as continuing on the same branch starts again from trunk
under the same branch name, since the merge deletes the branch; its
implementation plan lists the remaining tasks. Follow-up work tracked anywhere
else (a
deviation, a deferred question, a validation left for another host) is not a
reason to keep a branch; it starts from trunk on a new one.

Deleting a branch loses any commit its pull request did not merge. A pull
request is merged when GitHub reports it merged, and its branch is deleted
only after the merge step's `wf check` has compared each head of the branch
still around, on the remote and in the checkout, with the head the pull
request merged: `git branch -d` with the item's trunk as the branch's
upstream, or, where that refuses a squash-merged branch, `git branch -D`. A
head that differs goes to the human with the commits it holds, and an agent
deletes nothing there. Caches a later build reuses (prepared images,
support images) stay. An agent without permission to delete lists the
exact commands for the human instead of skipping the step.

The automated part reports remote and local branches already merged into trunk
that no open design claims.

---

### FLOW-17 — Feature branches are pushed at checkpoints

**Severity:** MUST
**Check:** agent-judgment

An agent pushes its feature branch to the remote, without asking, whenever the
work reaches a successful checkpoint: the change is committed, and the
repository's fast gate is green (LOOP-01; here `make test` and `make lint`,
lint run for each platform whose build-tagged files the change touches). An
item that works in several repositories has a branch of the same name in
each, pushed to that repository at its own checkpoints. The pushed branch is
the backup and the hand-off point.

Opening the PR to its trunk or program trunk needs no confirmation either
(FLOW-08). Pushing never includes any repository's trunk itself, a
program trunk other than its creation at its trunk's head on the human's
word, a force-push, rewriting history that is already on the remote,
deleting a remote branch (FLOW-16), or a tag, except a pre-release tag or
a program trunk's final tag FLOW-20 lets the loop create, and a release
tag an attended session pushes on the human's word; no tag is moved or
deleted. The loop creates its tags only on a native machine, and an
unattended session there pushes only through the loop's push, tag and
state-commit scripts (the `workflow-native` skill).

---

### FLOW-18 — Agent sessions are recorded privately

**Severity:** MUST
**Check:** automated + agent-judgment

Agent sessions are recorded with the Entire Checkpoints CLI, which links each
session's prompts and transcript to the commits it produced. Recording serves
three uses: a daily run resumes the previous run's session instead of starting
cold (`entire session resume`), the Review phase and the human's design review and
merge read why a
change was made alongside the diff, and past sessions become searchable memory.
Every worker records its sessions this way, on whichever machine it runs. A
native machine whose session cannot be recorded takes no step of an item it
leads in that run, and its report says so.

The recordings go only to the private `buildwarden/buildwarden-sessions`
repository, named by the `checkpoint_remote` setting in `.entire/settings.json`.
They are never pushed to this public repository, and the CLI's temporary shadow
branches, which can hold unredacted data, are never pushed anywhere. Secret
redaction is best-effort, so a session does not handle secrets in its prompts.

Session memory is supplementary: the standards and the archived designs
(FLOW-12) are authoritative, and where they disagree with a recalled session, they
win.

The automated part checks that the public remote carries no `entire/` refs and
that the settings name the private remote; the agent part judges what a session
put into its prompts.

---

### FLOW-19 — Non-trivial designs get a design review

**Severity:** MUST
**Check:** automated + agent-judgment

After Design and before Plan, the human reviews a non-trivial design in one
interactive session with an agent (the `workflow-human` skill), not on a PR or
as a list of questions. The session goes over, at a high level:

- what changes and how: the components, seams and flows touched, before and
  after, with the `overview.md` pseudocode change where a flow changes;
- the repositories and areas it declares (FLOW-02), and the open items it
  is near or collides with, and why (FLOW-05); the human may narrow or
  widen the areas, name a collision the area map does not show, or have
  the map changed;
- the Validation plan and what Plan will work from: native validation steps,
  tier-2 gaps, and, on a re-review, the finding and the tasks it touches;
- the risks and what is deferred: native validation, tier-2 gaps, rules changed;
- the defaults, overrides and named fallbacks the design adds or changes
  (GLOBAL-09 to GLOBAL-11);
- each `rule_changes` entry (FLOW-14), shown with its current and proposed
  wording and answered on its own: approved, approved with a change, or
  rejected. Up to one question call's worth of entries may be shown
  together;
- each assumed question, confirmed or turned into a change (FLOW-07). The
  human may confirm, in one answer, every assumed question that is not
  flagged as recommended, naming any exceptions; each exception is then
  answered on its own. A question is flagged, and always answered on its
  own, when it touches a security boundary or a seam, or departs from
  prior art or from an earlier decision of the human's.

It ends approved, or with changes that send the feature back to Design with the
human's notes as the finding. The design's **Design review** section records each
review: its date, its outcome, the decisions taken, and for an approval, the
commit of the design as approved, with any changes made in the sitting folded in
(`approved at <sha>`). A
rejected rule change sends the feature back to Design (FLOW-06), unless the
review keeps the feature and the design drops the change.

Plan works from the approved design and holds to its decisions, not to
its mechanism. What Plan finds against it is sorted by FLOW-06, and only a
return to Design brings a second review, by the delta rule below.

Design decides whether the review is needed and records it as
`design_review: required` or `skip`, in the
front-matter and the queue. `skip` is
allowed only when the design declares `alters_relationships: false`, no `seams`,
`security_boundary: none` and no blocking `native_validation`; raises no assumed
question; declares no `rule_changes`; declares no fewer repositories or
areas than intake recorded, where declaring areas when intake recorded
none counts as fewer; and the branch changes no rule in this directory.
Every skipped review is listed in the digest, so the human can call
one back. An archived design need not carry `design_review`: it is past the
gate, and designs archived before this rule never had the key.

When a feature returns to Design (FLOW-06), a fresh review follows the new
design. Whether it may be skipped is judged on what changed since the last
approval, not on the whole design: `skip` is allowed when the impact fields
above and `repos` are unchanged from the design at its
approved commit, no question is open, and no rule changed since that
commit. A minimal change after an approval
needs no re-approval.

The automated part checks the recorded decision, the skip criteria and that each
review the queue seeded has an approval (a `rule change` line is not one): a
design-review step's completion and the Plan gate check its approval, and the
Plan gate fails on a change since it, or since the human's amendment after
it (FLOW-06), to `seams`, `security_boundary`, `alters_relationships`, the
blocking hosts, `repos`, or which rules change (for a process item, their
`paths` too). The agent part
judges whether the session covered the design.

---

## Bootstrap order

Done so far: the windows-driver integration line and this doc set landed on
`main`; Hyper-V Phase 5a is complete (re-validation in
[`vm-driver-release-plan.md`](../design/vm-driver-release-plan.md), consolidation
in the archived [`hyperv-windows-prepare.md`](../design/hyperv-windows-prepare.md));
and the legacy guidance files (`CLAUDE.md`, `AGENTS.md`, `CONTRIBUTING.md`, the
mdbook `contributing/` tree) now point here instead of restating rules, with
`DEVELOPING.md` folded into `CONTRIBUTING.md` and UX-04 / UX-09.

Remaining, highest first:

1. **Stand up the workflow**
   ([`workflow-bootstrap.md`](../design/workflow-bootstrap.md)): the `workflow`
   orphan branch with the queue state and the native-gap backlog, the agent
   definitions under `.claude/` (FLOW-14), the daily loop (FLOW-13), session
   recording to the private sessions repository (FLOW-18), and
   behavioral-linter tier 2 in report-only mode (LINT-07).
2. **Normal queue**, in the priority order recorded on the `workflow` branch:
   the open items in the README, then feature work such as the Firecracker
   driver.
