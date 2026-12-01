# The Componentization Program

How the loop's rules read while the componentization program runs
(FLOW-20). Intake, every step of a program item and the Design of a process
item read this file; no other step needs it. The rules it reads against are
in [`process.md`](./process.md), and the rule format is in
[`README.md`](./README.md).

---

### FLOW-20 — The componentization program is the north star

**Severity:** MUST
**Check:** automated + agent-judgment

The componentization program is the work set out in
[`componentization`](../design/componentization.md): the relay, the
drivers, the kit, the specs and the loop become separate components coupled
through written seams. A *program item* is a queue item whose design lists
that design in `related`. The program is the north star until it completes
(the human, 2026-11-21): work is prioritized to finish it, with as many of
its items in flight at once as the relations allow, even where an item
breaks an interface for a while, and as little of it as possible waits on
the human where the program's design already gives the answer. While this
rule stands:

- **Hold.** An item that is neither a program item nor a process item is
  held unless the human releases it; a fix for a security problem or for a
  regression is held like any other. Intake files it on hold, with a
  blocking question only the human answers that names when it resumes: the
  program's end, unless the human names another point. An item already
  queued or in progress that is neither is held the same way unless the
  human has released it, and keeps its branch and design; on resume it
  returns to Design for what the program changed (FLOW-06). Never held:
  the fix for a failing `main` or program trunk (FLOW-09, FLOW-10), and a
  fix that `follows` a program item. A held item holds no limit and does
  not wait on the human (FLOW-05). The human releases a held item by
  answering its question, or files one unheld at intake; marking a fix
  urgent does not release it.
- **Areas.** A program item names its repositories and areas (FLOW-02) at
  intake where the program's design gives them, and by the end of its
  Design at the latest, so that only real collisions keep it waiting
  (FLOW-05). Its design is scoped so that its review fits one sitting; a
  larger one is split at Design into items that can run side by side.
- **Loop work.** A process item (FLOW-03) carries a **Program payoff**
  section. It shows, with figures and how they were reached, either the
  human interactions it removes that decide nothing (a confirmation with
  one possible answer, a decision restated on every run, a step only the
  human may complete with nothing to judge), counted per week, or the
  program time it saves before the program ends against its own cost in
  steps and review. Its design review, or the process test's session,
  declines one that does neither, and the item is then held until the
  program's end, unless the human releases or closes it. The rules this
  rule *reserves to the human* are, read by a change's effect and not by
  the files it names: any change that widens the loop's own authority,
  that is, lets the loop take without the human a step, merge, push, tag,
  filing or decision it could not take before, removes or narrows a gate
  of the human's, loosens the umbrella test or the process test, relaxes
  or removes a check that stops the loop, or raises a limit, budget or
  permission of the loop's; and any change to a rule about security,
  merging to a trunk, pushing, or release tags without a suffix. A merge
  into a program trunk under the merge gate below, and a pre-release or
  final tag this rule lets the loop create, are the loop's: a change to
  how it takes them is reserved only when it removes or narrows a point
  of the merge gate, lets the loop take two merges into one program trunk
  at once, lets a tag move or be deleted, or meets another clause above;
  a merge or tag the loop may already take is not one it could not take
  before, whatever worker or machinery takes it. A process item whose
  change touches none of
  them is settled by the *process test* in place of the human's review
  (LOOP-09, FLOW-14): its Program payoff section shows this bar is met;
  it touches none of the reserved rules; and a review session that did
  not write the design agrees on each point. A doubt about the second
  point sends the design to the human's review (FLOW-19); one whose
  payoff the session does not find shown is held until the program's end.
  The pass is recorded, and the item's merge to the trunk stays the
  human's (FLOW-08).
- **Interfaces.** A program item may break an interface for the program,
  and its design names each break:
  - the Go API of any package, the driver contract, and the internals of
    the drivers, relay, executor and collector (GLOBAL-08), within the
    BOOT rules and RELAY-08;
  - a seam's behaviour, by a new pre-1.0 release of its specification
    first (GLOBAL-08, LOOP-02), each implementation adopting it as LOOP-07
    sets out;
  - a CLI flag, subcommand, config key, environment variable or output
    form, with no alias or removal window (UX-03, ORCH-03), only where the
    program's change needs it; the CLI and config otherwise keep their
    shape (the human: "mostly similar"), and a rename for its own sake is
    not a program break. A form a tagged release exposed is refused with
    an error that names its replacement (UX-04), never silently ignored;
    one no release exposed may simply go. The reference docs change with
    it (UX-01), with a migration note for a released form. Where tier 1
    flags the removal, the commit carries a `Tier1-Allow` trailer whose
    reason names this rule (LINT-05).

  These never break: the ledger wire format (`specs/build-ledger/v1.md`)
  and its signatures, which change only additively; the reader's support
  for every ledger a release wrote; a schema `$id` already written
  (RELAY-05); and any security boundary (GLOBAL-06). If the program needs
  a new major version of the ledger format, it is developed as a *working
  draft* beside v1 on the program trunk, marked unreleased in the document
  and in the specifications index, and written by no build tagged from
  the program trunk; the design that opens it is component design, and it
  is finalized and released as that version only when the program lands.
  A program trunk may
  lack a capability for a while when the design that removes it names the
  gap and the item that restores it; the program trunk still passes its
  own checks, no such state opens a boundary, and no gap is open when it
  lands. Compatibility kept by trying the new interface and then the old
  one is a fallback (GLOBAL-10, GLOBAL-11).
- **Program trunk.** Each repository the program works in has a *program
  trunk*, `program/componentization`, which the loop's configuration
  records beside its trunk (LOOP-01). It is not a trunk, and it moves only
  by merged pull requests. A program item that is not a process item and
  changes none of the loop's machinery or the repository's CI and release
  configuration works against it wherever these
  rules name the trunk an item forks from, merges, is refreshed against,
  opens its pull request to, or is archived on. The loop merges such an
  item's pull request into it when the merge gate below passes, and merges
  the trunk into it whenever the trunk moves past it, each as a merge
  commit, never a squash or a rebase. A process item, and any change to
  the loop's rules or machinery, goes to the trunk by the human's merge
  (LOOP-09).
- **Human gates.** A step waits on the human only when it is one of three
  kinds (the human, 2026-11-21): *setup*, the one-time setup of the
  program's repositories and infrastructure; *component design*, a
  question or review about a component's seams, boundaries, contracts or
  security posture, not about the strategy to implement it, and the
  design of a process item the process test may not settle (LOOP-09); and
  *privileged* work, which needs
  the human's privileges or configuration: a merge to a trunk, a change
  to CI or release configuration, a release without a suffix, making a
  repository public, the machines of the hosts table (LOOP-05), a native
  step only the human's attended machine can take, and a failure only
  those can fix. An escalation of a program item that does not converge,
  below, also reaches the human. The loop decides everything else, and
  records it:
  - A program feature's design review is taken by the *umbrella test*
    when every component-design point holds: the design implements the
    components, seams and boundaries the program's design names for one
    of its phases, or a filed split, follow-up or re-sequencing of them,
    within that phase's work; no blocking or flagged question is open; it
    declares no rule change (FLOW-14), and changes no loop machinery and
    no check that enforces a loop rule (LOOP-09); its
    `security_boundary` is `none`, or its only trip is GLOBAL-06's relay
    clause and its security note shows no boundary's posture changes;
    and each interface break is one this rule allows. A review session
    that did not write the design judges each point, and checks the
    item's repositories and areas against the area map and the
    repository's dependency edges; a failure of that check, or a
    disagreement on anything but a component-design point, returns the
    design to Design (FLOW-06). A design that fails a component-design
    point is reviewed by the human (FLOW-19).
  - On a program item, a question is blocking, or flagged, only when it
    is component design or needs setup or privileged work; any other
    question proceeds as assumed on Design's recommendation, and the
    umbrella test's session confirms it (FLOW-07, FLOW-19). A design
    follows the human's recorded decisions: one that departs from a
    decision on component design flags the question, and one that
    departs from a decision on strategy records the departure.
  - A program item that does not converge escalates later than other
    items: it escalates when it returns to Design more than four times
    (FLOW-06).
    A CI failure Publish cannot repair escalates as FLOW-11 says. A program
    sync whose conflict the loop cannot resolve leaves the program trunk
    as it is, and escalates: the loop files a program item that resolves
    it, whose first step is the escalation.
  - A tier-2 MUST finding the loop may not defer (FLOW-08) returns the
    item to Design for a change that conforms; it reaches the human only
    to be dismissed, or when the posture or contract it protects would
    have to change.
  - The loop files a phase's items once the gate before its wave is met,
    a reconciliation item that adopts a pre-release on a program trunk
    (LOOP-07), and the relations between items that their designs name;
    and it changes an area map where a program item's design, reviewed or
    passed by the umbrella test, names the change, or where the change
    brings the map's `reaches` in line with the repository's dependency
    edges (FLOW-05). It places what it files (FLOW-05): a phase's items by
    the phase order of the program's design, and any other program item
    as intake places one, above every released item of its class that is
    not a program item; and it records each placement.
  - Releasing a hold, marking a fix urgent and the order of the queue are
    the human's word whenever given; no step waits on it.
  - Every repository on the program's list is created private in the
    setup. A repository not on it is a new component, and proposing one
    is component design; making one public is privileged work.
- **Records.** Each decision this rule lets the loop take in the human's
  place (a loop merge, a deferred tier-2 MUST finding, a protected one
  sent back to Design, an umbrella test, a process test, a security note
  read under the umbrella test, a question settled as assumed, a departure
  from a decision on strategy, a return to Design past the second, a
  program sync's conflict resolution, a filed item or
  relation, an area-map change, a pre-release or final tag, a hold resumed at the program's
  end) is recorded in the
  workflow branch's program records, named in the run's digest, and listed
  again in the pull request that lands the program trunk. The human may
  call any back: a blocking question on an open item, or a follow-up
  program item for a merged one.
- **Pre-releases.** On a program trunk, the loop may tag a pre-release,
  `vX.Y.Z-dev.N` (`<directory>/vX.Y.Z-dev.N` for a specification), on a
  head whose checks passed, for each consumable that a merge changed since
  that consumable's last tag, a tag recorded as due included, however many
  merges have landed since, and `-rc.N` once the component's last
  phase has merged on its program trunk and its CI and conformance suites
  pass at the latest pre-releases of what it consumes, on a commit whose
  checks passed. Each is
  published as a pre-release that moves no `latest`, and is never moved
  or deleted. On a program trunk a pre-release is a release for LOOP-07; a
  trunk names only releases without a suffix. A release without a suffix
  is the human's, cut from the trunk through the full release gate
  (LINT-03).
- **Moves.** A program item whose change only moves code between packages,
  modules or repositories, with no change in behaviour, says so in its
  design. Where the move trips a path-coupling check, it carries a
  `Tier1-Allow` trailer whose reason names this rule (LINT-05). Review
  judges that the change is only a move.
- **Overview.** A program item may leave FLOW-15's overview sweep to the
  last item of its phase, which the phase's designs name.

Nothing else is relaxed. GLOBAL-06, GLOBAL-09 to GLOBAL-11, the BOOT
rules, the relay's ledger, key and claim rules (RELAY-01 to RELAY-03,
RELAY-05, RELAY-08), the SEC rules, UX-01, UX-04, FLOW-11, FLOW-18 and
the LOOP rules other than LOOP-07 and LOOP-09 apply to program items as
written; FLOW-06, FLOW-07, FLOW-08, FLOW-14, FLOW-19, LOOP-07
and LOOP-09 apply as this rule reads them.

The program ends when every component works as intended when built from
its own repository, and the human has squash-merged each program trunk
into its trunk, or earlier by the human's word. A process item that the
loop holds until the program's last phase has merged lands it: its design
names one pull request per repository from the program trunk to the
trunk, whose body lists the program records and the evidence that each
component works when built from its own repository, and its own change
retires this rule. Before the landing pull requests open, the loop tags
each program trunk's head `program/componentization-final`, recorded, so
the per-item merge commits stay reachable; it is never moved or deleted.
Its Close resumes every item held until the program's
end, each returning to Design for what the program changed, and records
it; the human may close any of them instead.

The automated part: wf chooses an item's trunk, checks the queue's program
mark against the design's `related`, takes an umbrella-test or
process-test line as an approval, counts a held item toward no limit,
seeds a program item's escalations at the later points above, and merges
with a merge commit only; a test refuses a ledger working draft on a
pull request or push to the trunk. The agent part: intake and Design
judge whether an item is a program item and which kind a question is;
the design review, the umbrella test's session or the process test's
session judges a Program payoff, each interface break, each reserved
rule and each point of its test.

**The merge gate.** The loop merges a program item's pull request into
its program trunk, which is not a trunk, and nothing else, except the
program sync below. It merges a program item's pull request, in each
repository the item has one that has not merged yet, only while the
*merge gate* passes on its head; a pull request already merged, as the
queue records it or GitHub reports it (FLOW-03), is
not gated again, and nothing is merged there:

1. the base is the program trunk;
2. the head is the one recorded for the item's pull request and the
   remote branch's head;
3. every check on it passed or was skipped, none failed, and every check
   the program trunk's protection requires passed;
4. the branch contains the program trunk;
5. the tier-2 report is for that head and has no open MUST finding but
   one the records defer;
6. no human step of the item is pending;
7. its `security_boundary` is `none`, or its only trip is GLOBAL-06's
   relay clause with no change to a boundary's posture, which its review
   accepted; otherwise the human acknowledges its security note before
   the merge;
8. each pull request its design names to merge first has merged;
9. (removed);
10. GitHub reports the pull request mergeable by its base branch's
    protection for any caller, read before the merge (`mergeable_state`
    `clean`, `unstable` or `has_hooks`), never while it is still being
    computed.

The *program sync* is a pull request whose head merges the trunk into
the program trunk. The loop merges it once points 1 to 4 and 10 pass,
where the
head in point 2 is the one the sync step recorded and point 4 also needs
the head to contain the trunk, and point 5 on its conflict-resolution
commit when it had one. The loop merges with a merge commit,
never a squash or a rebase, pinned to the head it checked, and records
the merge. It merges into a program trunk one pull request at
a time per repository: no loop merge in a repository is taken while
another holds its claim, and under the claim the loop reads the program
trunk's head again, runs the gate on it and merges at once. The loop
defers a MUST finding
only after one fix round, and never one under GLOBAL-06, a SEC rule,
RELAY-01 to RELAY-03 or RELAY-05, or that breaks what this rule says never
breaks: such a finding returns the item to Design for a change that
conforms. It never dismisses one. The human's merge of the program trunk
into its trunk is the sign-off for everything the loop merged there, and
its pull request lists each deferred finding and each security note to
acknowledge.

A merge step of a pull request into a program trunk, and the confirmation
of one a design names to merge first into a program trunk, are offered to
a `cloud` worker, which merges while the gate passes for its repository
(FLOW-04). The gate's points are checked by `wf check`
(`tools/workflow/check/merge.go`), which is authoritative for what each
reads.

**How the other rules read.** While this rule stands:

- FLOW-03: a process item's Design is done when the design document exists
  on the branch and Design has recorded whether it takes the process test
  or the human's design review; its design review recorded as approved, or
  its process test as passed, comes before Implement starts.
- FLOW-04: an umbrella test and a process test are `cloud` steps.
- FLOW-05: an item held at a program trunk's merge on a security note or a
  finding only the human may clear waits on the human.
- FLOW-19: on a program item a question is flagged only when it is
  component design: when it changes a seam in a way the program's design
  does not name for the item's phase, changes a security boundary's
  posture, a component's boundary or a contract, or departs from an earlier
  decision of the human's on component design. `design_review` is also
  `umbrella` for a program feature or `process-test` for a process item,
  in the front-matter and the queue. An `umbrella` review is taken by the
  umbrella test; its line `umbrella test passed at <sha>` is an approval; a
  failed component-design point makes it `required`, and any other failed
  point returns the feature to Design (FLOW-06). A `process-test` review is
  taken by the process test; its line `process test passed at <sha>` is an
  approval; a failed or doubtful reserved-rule point makes it `required`.
