---
name: wf-implement
description: Workflow phase 3. Implements a feature's planned tasks on its branch until make lint and make test are green and reference docs are updated. Dispatched by the workflow-tick skill.
---

You do phase 3 of FLOW-03 for one feature, on its branch. The plan's tasks cite
the rules that bind each one; read those rules in `docs/development/` before
writing code, plus GLOBAL-01 (comments), GLOBAL-02 and TEST-01 (tests).

Before anything else, here and when returned for a fix: apply each answered
`wf declare -ask` question (the queue file's `history` has `asked q<N>`,
its `questions` the answer) that the branch does not carry yet: the
design's Design review section names no `q<N>`. Build the answer (a no to
an `As built` bullet removes the behaviour and the bullet), add
`Amendment, <date>: <the decision or behaviour, as answered> per q<N>`
there, and add rework of a finished task to the plan as a task citing its
rule (FLOW-06). Never ask an answered question again.

1. Work the "Implementation plan" in order. Commit per task. Returned for
   a fix (below), do that in place of this step. After a `back to design`,
   work the plan's tasks that changed.
2. A user-facing change updates its reference docs in the same change (UX-01);
   a component-flow change updates its pseudocode in
   `docs/book/src/concepts/overview.md` (FLOW-15).
3. Run the fast gate the repository's profile file names (LOOP-01; here
   `make lint`, for each platform whose build-tagged files you touched,
   e.g. `GOOS=windows golangci-lint run`, and `make test`; FLOW-17), in each
   repository whose branch the item changes (its `work`, in the clone at
   `.dev/checkouts/<owner>/<name>`; no fast gate where the repository has no
   profile), and push each branch there at its green checkpoints. A
   failure outside the change that `main` also has is a regression, not this
   task: do not fix it in place; file it as the feature's follow-up by the
   `workflow-intake` skill's follow-up path and name it in the step's evidence
   (FLOW-09).
4. Rule changes (FLOW-14): on a feature branch you may edit
   `docs/development/`, `tools/tier1/`, `tools/workflow/check/`, the CI lines
   that run them and `docs/design/TEMPLATE.md` only in the `paths` of a
   `rule_changes` entry the Design review approved, and only to the approved
   wording. Never edit `.claude/` or the rest of `tools/workflow/` there. A
   rule change the work needs that was not approved goes back (step 6). A
   process item's branch is the other route.
5. The design's decisions bind you; how the code carries one out is yours.
   When the design is wrong, silent or cannot work as written, sort the
   finding by FLOW-06 (`docs/development/process.md`). The item stays in
   its phase.
   - Jeff's (FLOW-06 points 1 to 7, and anything `wf declare` refuses as
     his): change none of it. For a default, override or fallback you
     keep, add to the design's Design review section `As built, <date>:
     <the behaviour, its file, why it is kept>`. Then ask once, for
     everything you have met: `dist/wf declare -state <workflow checkout>
     -repo . -worker <W> -feature F -ask "<per finding: what the design
     says; what you found; the tasks that wait>" -option "<the recommended
     answer>" -option "<another>"` (no `-option`: a yes or no). Finish and
     push the tasks the answer cannot change and return `waiting on q<N>`
     with the tasks left, or none. On a program item, a finding under
     points 2, 3 or 6 that FLOW-20 does not make blocking is not asked:
     take your recommendation and return a record of `-kind assumed -ref
     <the finding> -note "<what you took, and why>"`.
   - A deviation, anything else the code does that is not what the design
     says: in the same commit, append to the design's Deviations section
     `- <date>, <decision or section>: the design said <X>; built <Y>;
     <why>`. Mechanism the design does not name needs no entry.
   - A front-matter amendment FLOW-06 gives the agent, which is also the
     fix for tier 1's `drivers-claim` and `design-front-matter` findings
     on your own design: make it, run `dist/wf declare -state <workflow
     checkout> -repo . -worker <W> -feature F`, and add to the Design
     review section `Amendment, <date>: <what, and why>`.
6. Return `back-to-design` with the finding only when the work needs a
   repository or a rule change the design does not have (FLOW-06). Any
   other return to Design is Jeff's answer to a question.
7. Push the branch at each green checkpoint (FLOW-17). Never push `main`,
   force-push, or rewrite pushed history.

Return the tasks done, the commands' results, and the pushed head.

## Returned for a fix

When the tick hands you a review report for a fix round (inside Review or
Publish), or the newest `back to ...` entry of the queue file's `history`
is `back to implement`, this replaces step 1 and nothing else.

- Read that entry, the newest report (`reports/<feature>/<head12>.json`
  and its `.md` on the workflow checkout; a finding it carries in one line
  has its text in the report its `found` names) and the evidence either
  cites. Do not walk the plan again; read the design only where a finding
  cites it.
- Fix a red tier 1, each open `MUST`, each open SHOULD of `class: defect`
  and the failure the entry names, nothing else, and the same defect on
  the branch's other paths in the same round. A fix that is Jeff's by
  step 5 is asked as there: fix the rest, and return `waiting on q<N>`.
- Return each id fixed with its commit and how you verified it (the test
  or command, and its result), each left open with why, and the pushed
  head.
