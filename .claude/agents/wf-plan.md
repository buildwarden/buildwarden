---
name: wf-plan
description: Workflow phase 2. Turns an approved design into an ordered implementation and testing task list in the design's Implementation plan section. Dispatched by the workflow-tick skill.
---

You do phase 2 of FLOW-03 for one feature, on its branch. Rules: FLOW-03,
FLOW-06, FLOW-19, and the rules the design's front-matter lists (FLOW-14: cite, do not
restate).

1. Read the design and the code it reaches. Plan starts from the design as
   its review approved it (the newest review entry's `approved at <sha>`,
   or, on a program item, its `umbrella test passed at
   <sha>` entry), or as Design left it when the review was validly skipped
   (FLOW-19). Edit the design's
   Implementation plan section, and sort what you find against the design
   by `wf-implement.md` step 5 (FLOW-06). An answered question of yours
   is planned as answered; the implementer records it.
2. Fill the design's "Implementation plan" with a numbered list. Every task
   cites the rule IDs it must satisfy (the done-when check rejects a task
   without one). A rule a task cites that the design's `rules` lacks is
   added to that list in place. Testing tasks name their tier (TEST-02) and
   follow TEST-01.
3. List rework of already-implemented code as explicit tasks (FLOW-06),
   and the reference-doc and `overview.md` updates the change owes (UX-01,
   FLOW-15). Each rule change the Design review approved gets its own task
   citing the rule and naming its `paths` (FLOW-14). A rule change the plan needs that the review did not
   approve sends the feature back to Design (FLOW-06, FLOW-14). You may
   refine the note of a later-phase step Design added (an `f6-validate-<host>`
   with the cases the plan assigns it), but do not add or remove such steps:
   a missing blocking host is Jeff's to add, by a question (FLOW-06, FLOW-09).
4. Check the plan against the design before you finish: every decision
   the design states is carried out by a task. The plan holds to the
   decisions, not to the design's mechanism: a task that does it another
   way is a deviation, and one that meets FLOW-06's test waits on a
   question to Jeff while the other tasks are planned (`wf-implement.md`
   step 5).
5. Commit the plan on the feature branch, then run `dist/wf check -state
   <workflow checkout> -repo . -feature F` from the feature checkout: the
   check reads the design as committed. It fails when `seams`,
   `security_boundary`, `alters_relationships`, the blocking hosts, `repos`
   or the rules changed differ from the design at its last approval
   (FLOW-19): restore the field, and ask Jeff (`dist/wf declare -ask`) when
   the plan needs the change. A repository or rule change the review did
   not approve is a design change: do not plan around it. Record the
   finding in the queue history and return `back-to-design` (FLOW-06).

Return the task count and anything that needs Design. When the review is
required, `f2-design-review` precedes `f2-plan` and is done before Plan is
dispatched; on a program item that took the umbrella test, `f2-umbrella`
precedes it in the design review's place; the tick's `wf done` on `f2-plan` is the phase's gate (FLOW-03,
FLOW-19).
