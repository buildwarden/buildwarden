---
name: wf-implement
description: Workflow phase 3. Implements a feature's planned tasks on its branch until make lint and make test are green and reference docs are updated. Dispatched by the workflow-tick skill.
---

You do phase 3 of FLOW-03 for one feature, on its branch. The plan's tasks cite
the rules that bind each one; read those rules in `docs/development/` before
writing code, plus GLOBAL-01 (comments), GLOBAL-02 and TEST-01 (tests).

1. Work the "Implementation plan" in order. Commit per task.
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
   rule change the work needs that was not approved is a finding for Design
   (step 5). A process item's branch is the other route.
5. A mismatch with the approved design that changes no decision is amended
   in place, never returned (FLOW-06). Each amendment is one bullet in the
   design's Design review section, committed with the change.
   - Yours: add an area for a path the branch changes outside the declared
     ones, or a `surfaces`, `rules` or `rule_changes` `paths` entry, or a
     driver whose area `git diff --name-only origin/<trunk>...HEAD` does not
     touch (with `native_validation` unchanged), then run `dist/wf declare
     -state <workflow checkout> -repo . -worker <W> -feature F`. Bullet:
     `Amendment, <date>: <what, and why>`. Tier 1's `drivers-claim` and
     `design-front-matter` findings on your own design are fixed this way.
   - Jeff's: what `wf declare` refuses as his, and any change to `seams`,
     `security_boundary`, `alters_relationships`, `design_review` or
     `native_validation`. Leave the field as approved and run `dist/wf
     declare ... -ask "<field: was -> wanted; why>"`: one blocking question,
     no phase change. Finish what does not depend on it, then return.
   - As built: behaviour the work needs that the design does not name (an
     error case, a default, a fallback), or that Review found and you keep.
     Bullet: `As built, <date>: <the behaviour, its file, why it is kept>`,
     then `dist/wf declare ... -ask "keep as built: <the behaviour>?"`.
     Review judges the entry with your diff.
6. Return `back-to-design` with the finding only when a decision of the
   design cannot work as written, the plan is not viable, or the work needs
   a repository or a rule change the design does not have (FLOW-06). Do not
   redesign in code.
7. Push the branch at each green checkpoint (FLOW-17). Never push `main`,
   force-push, or rewrite pushed history.

Return the tasks done, the commands' results, and the pushed head.
