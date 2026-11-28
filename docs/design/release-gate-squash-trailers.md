---
feature: release-gate-squash-trailers
status: archived
drivers: []              # CI configuration, rule text and loop instructions; no driver tree is reached
seams: []                # no GLOBAL-08 seam changes; the Tier1-Allow trailer form is unchanged
surfaces: []             # CI and the loop's PR bodies are the process's tools, not a product surface
repos: []                # only buildwarden/buildwarden
merge_first: []
areas: [build, rules, book, loop]
                         # build: .github/workflows/main.yml's tier1 job; rules: LINT-04 in
                         # docs/development/behavioral-linter.md; book: CONTRIBUTING.md's
                         # "Suppressing a finding" bullet and "Cutting a release"; loop:
                         # .claude/agents/wf-publish.md (the PR body) and
                         # .claude/skills/workflow-human/SKILL.md (the program's landing).
                         # Intake recorded none (http-body-path-drift has none)
security_boundary: none  # no product boundary moves; the change adds a check on trunk pushes
alters_relationships: false  # no product component's role or interaction changes (FLOW-02)
design_review: required  # FLOW-20's process test may not settle it: P2 names LINT-03 and the
                         # release workflows, and this change moves the release gate's tier 1 onto
                         # every trunk push and adds guidance on how a PR to the trunk is merged
                         # (merging to a trunk, FLOW-08). It is stricter, not looser, but P2 fails
                         # closed on a doubt; it also has a rule change (FLOW-14, FLOW-19)
native_validation: []    # CI configuration and text; nothing runs on a native host
tier2_gaps: []
rules: [LINT-03, LINT-04, LINT-05, FLOW-01, FLOW-08, FLOW-09, FLOW-10, FLOW-14, FLOW-15, FLOW-17,
        FLOW-19, FLOW-20, LOOP-09, UX-01, GLOBAL-09, GLOBAL-10, GLOBAL-11]
rule_changes:
  - {rule: LINT-04, change: amend, paths: [docs/development/behavioral-linter.md,
     .github/workflows/main.yml]}
                         # .claude/agents/wf-publish.md and .claude/skills/workflow-human/SKILL.md
                         # are machinery: they change through this process item, not a
                         # rule_changes path (FLOW-14). CONTRIBUTING.md is a reference doc (UX-01)
concepts: [ci, tier1, release-gate, suppression, tier1-allow, squash-merge, trunk-ci, pre-release]
related: [tier1-static-checks.md, http-body-path-drift.md, wf-squash-merged-pr.md,
          design-approved-rule-changes.md, sync-pr-tier1.md, program-north-star.md]
---

# A suppression a merge drops fails the trunk's own checks, not the next tag

## Problem

The release workflow's `tier1` job runs `./dist/tier1 -base <previous tag
without a suffix>` (LINT-03, LINT-04). For `v0.7.0-dev.1`, tagged on
`program/componentization` at `d88e25fe`, it failed (run 46176904798) with
one MUST: `specs/metadata-http-body/v1.md [RELAY-05 schema-doc]`. The change
is #93 (http-body-path-drift), a prose-only erratum whose schema was left
unchanged on purpose. Two of its PR commits (`ad39ceb9`, `72af1e16`) carried
`Tier1-Allow: RELAY-05 specs/metadata-http-body/v1.md: ...`, but #93 was
squash-merged as `353e8a7d` with an empty body, so `main` has no commit
carrying the allow. tier1 reads trailers only from the commits in
`base..head` (`tools/tier1/diff/diff.go` `readTrailers`,
`tools/workflow/check/suppression.go` `Trailers`), so the release range had
none.

The suppression was lost on 2026-11-04 and found on 2026-11-28. The
signal was there the whole time:

- **`main`'s push CI failed at `353e8a7d`** (run 41861303865, `tier1`: the
  same MUST). The push's `tier1` judges only `github.event.before..after`,
  so the next push, #94's `1f61b0c1` 25 minutes later, judged only #94 and
  was green on tier 1. Every push since has been green, and main's head
  never showed the failure again.
- **The loop reads only a trunk's head.** The tick records each trunk from
  the check runs of its head (`wf main`, `workflow-tick` step "record each
  trunk"); `main.yaml` did not exist until 2026-11-16 and has recorded main
  green ever since. FLOW-09's "a failure that CI reports on `main` after a
  merge" never fired, because no head ever failed.
- **The tag gate reads the same head.** `wf tag-next` names a pre-release
  only on a head whose checks are green (`check.TagNext`, `headGreen`), and
  `d88e25fe`'s were. So the tag was created, and it is immutable: the
  number `v0.7.0-dev.1` is spent with no release (FLOW-17).

So a check that would have failed every tag from then on was invisible
until a tag ran it. PR #149 (`fix/http-body-trailer`, an empty commit that
carries the trailer again) is the immediate unblock and is outside this
item. This design is the lasting guard: a merge that leaves the release
range with a finding its PR did not have, however the merge was made,
fails the trunk's own checks at that push and stays failed until fixed.

It will happen again without one. The repository allows merge, squash and
rebase; Jeff merged #90 to #94 by squash. FLOW-20 ends the program with
Jeff's squash merge of each program trunk into its trunk
(`workflow-human` item 6), which rewrites every program commit, and FLOW-20
asks for `Tier1-Allow` trailers on program moves and on removals tier 1
flags.

## Prior art

- **tier1-static-checks** (a5, Decision 5): suppressions are commit
  trailers, printed with the report; *rejected* there: a checked-in
  suppressions file. This design keeps trailers as the only form.
- **http-body-path-drift**: the trailer this incident lost, and the
  pattern (a prose-only fix to one half of a schema pair) that will need
  it again.
- **wf-squash-merged-pr**: squash merges are a real and accepted way PRs
  land on `main`; *rejected* there: requiring merge commits through the
  repository setting alone. This design likewise does not depend on the
  merge method.
- **design-approved-rule-changes** (Decision 6 in CI): the enforcement
  comparison runs on PRs only, because a squash leaves its approval
  commits off `main`. The same loss of branch commits, met there by
  scoping a check to PRs, is met here by checking the trunk after it.
- **sync-pr-tier1**: the `tier1` job's push and sync handling, which this
  design leaves as it is and adds one step beside.
- **program-north-star** (Decision 15): pre-release tags on a program
  trunk only on a head whose checks passed; this design makes those
  checks include the release gate's tier 1, so a doomed tag is not named.
- **LINT-03, LINT-04**: the release gate's tier 1 over
  `last-release-tag..HEAD`; a pre-release needs tier 1 green on its commit.
- **FLOW-09, FLOW-10**: a red trunk files the merged item's follow-up and
  holds refreshes against that trunk; reused unchanged.

## Decisions

1. **Every push to a trunk or a program trunk also runs the release
   gate's tier 1** (question a1). `main.yml`'s `tier1` job gains a step,
   on `push` only, that runs exactly what `release.yml`'s `tier1` job
   runs, with the base taken from `HEAD` rather than the tag's parent:

   ```yaml
      # LINT-04: the release gate's tier 1, as release.yml runs it, on every
      # push to a trunk or program trunk. The push's own tier1 judges only
      # before..after, so a finding a merge brings into the release range
      # (a Tier1-Allow trailer a squash dropped) would show first at a tag.
      - name: tier1 against the previous release
        if: github.event_name == 'push'
        run: |
          prev=$(git describe --tags --abbrev=0 --match 'v*' --exclude '*-*' HEAD)
          ./dist/tier1 -base "$prev"
          ./dist/tier1 designs -all
   ```

   A dropped suppression then fails `ci` on the push that lands it, and on
   every later push until a commit restores it, because the range keeps
   the finding and only a trailer in the range clears it. Each later head
   is red, so the tick's trunk record sees it (FLOW-09 files the merged
   item's follow-up, FLOW-10 holds refreshes against that trunk), and `wf
   tag-next` names no pre-release on it (`headGreen`). The check is
   independent of the merge method, the repository's squash message
   setting, a message edited by hand, and the program's landing squash.

   *Rejected:*
   - (b) tier1 or the release gate also reading the trailers of the PRs
     merged in the range (fetching `refs/pull/<n>/head` and mapping a
     squash commit to its PR by the `(#n)` in its subject). It needs the
     network in tier 1, depends on a subject convention, and by effect
     widens what clears a release-gate finding to commits that are not on
     the trunk, which is relaxing a check FLOW-20 reserves to Jeff.
   - A checked-in suppressions file, which survives any merge. It reverses
     tier1-static-checks a5 and makes a suppression outlive its range.
   - Refusing a squash merge that drops a trailer. No agent sees the
     merge before it happens, and a ruleset that could refuse it is
     Jeff's (FLOW-08); see Decision 3.
   - Running the release-range step on PRs too. A PR's own commits still
     carry their trailers, so it catches nothing the PR's `tier1` does not,
     and it would fail every open PR on any debt `main` already has.

2. **The step mirrors the release workflow rather than sharing a script
   with it** (question a2). Copying its three lines into `main.yml`, with
   a comment naming `release.yml`, keeps `release.yml` unedited: the
   release workflows are among the paths FLOW-20 reserves to Jeff, and
   a shared script would make every later edit to the push step an edit
   to the release gate. The step passes no `-no-design`, as the release
   does not: what it judges is what the tag will judge. FLOW-01's
   exemption of a push is about the push's own diff, which the existing
   `tier1` step still judges with `-no-design`; over a release range,
   FLOW-01 always finds designs and passes, as it does at a tag.
   *Rejected:* a shared `tools/tier1/release-gate.sh` called by both
   (edits `release.yml`); `-no-design` on the new step (the push would no
   longer show what the tag shows).

3. **The merge point says what a squash must keep; no repository setting
   is changed by this design** (question a3). Detection alone still costs
   a red trunk, a follow-up and a fix PR each time. So:
   - **The loop's PR body.** `wf-publish` adds a **Tier1-Allow trailers**
     section to a PR whose commits carry any (`git log --format=%B
     <trunk>..<head>`, lines matching `^Tier1-Allow:`), listing each line
     verbatim and saying: merge with a merge commit, or keep these lines
     in the squash message. The verbatim lines also survive a squash under
     the `PR_BODY` message setting, since tier1 reads a trailer on any line
     of a commit message.
   - **The program's landing.** `workflow-human` item 6 adds that each
     landing squash keeps, in its message, every `Tier1-Allow` line of the
     range, listed as above.
   - **Contributors.** `CONTRIBUTING.md`'s **Suppressing a finding**
     bullet says the trailer must reach the trunk: a merge commit keeps
     it, a squash keeps it only in its message, and a lost one fails
     `main`'s `ci` until a commit carrying it again lands. **Cutting a
     release** says every push to `main` or a program trunk runs the same
     tier 1 the release runs.

   The repository's merge methods and squash message setting are Jeff's,
   as its rulesets are (FLOW-08); the loop changes neither. The current
   `COMMIT_MESSAGES` keeps commit bodies, trailers included. Disabling
   squash would contradict FLOW-20's landing squash. *Rejected:* making a
   setting part of the guard (it can be changed or bypassed by an edited
   message, and wf-squash-merged-pr already declined to depend on one).

4. **LINT-04 names the push run** (question a4), so the rule says where
   tier 1 judges the release range: at release and on every trunk push.
   LINT-03 is unchanged: "a pre-release a program trunk tags needs tier 1
   green on its commit" now holds by the head's own checks. See **Rule
   changes**.

## Questions

### Blocking

None.

### Assumed

- **a1. The lasting guard.** Options: (a) a repository setting only
  (Jeff's: no squash, or keep `COMMIT_MESSAGES`); (b) tier1 or the release
  gate also reads the trailers of the PRs merged in the range; (c) rule
  or documentation text only (a PR carrying trailers merges with a merge
  commit); (d) every trunk push runs the release gate's tier 1, plus the
  text of (c) at the merge point (Decisions 1, 3). Proceeding with (d);
  confirm. Flagged: it moves the release gate's tier 1 (LINT-03, LINT-04)
  onto every trunk push and adds guidance on merging to a trunk
  (FLOW-08), rules FLOW-20 reserves to Jeff, and it departs from the
  per-push scope `main.yml`'s `tier1` has had since tier1-static-checks.
- **a2. How the step is written.** Options: (a) copy `release.yml`'s lines
  into `main.yml`, no `-no-design`, with `tier1 designs -all` (Decision
  2); (b) a shared script that `release.yml` also calls; (c) as (a) with
  `-no-design`. Proceeding with (a); confirm.
- **a3. The merge point.** Options: (a) the loop's PR body lists the
  trailers verbatim and asks for a merge commit or a squash that keeps
  them, `workflow-human` item 6 says the same for the landing, and
  `CONTRIBUTING.md` explains it (Decision 3); (b) detection only, no text;
  (c) (a) plus a repository setting change, which is Jeff's. Proceeding
  with (a), no setting changed by the loop; confirm, and say if you want
  a setting changed yourself.
- **a4. The rule text.** Options: (a) amend LINT-04 to name the push run
  (Decision 4); (b) leave the rules and change only CI. Proceeding with
  (a); confirm.

## Design

### The tier1 job

`main.yml`'s `tier1` job gains the step in Decision 1 after its `tier1`
step and before **main's enforcement**. It runs on `push` events only,
which `main.yml` takes for `main` and `program/**`. The job already checks
out with `fetch-depth: 0`, which fetches tags, and already builds
`dist/tier1` and installs golangci-lint. Its result is part of `tier1`,
so `ci-ok` and the head's check runs carry it: the tick's trunk record,
FLOW-10's red-trunk hold and `wf tag-next`'s `headGreen` read it with no
change to `wf`.

The base is the latest tag without a suffix reachable from `HEAD`
(`v0.6.0` today on both `main` and the program trunk); pre-release tags
are excluded as LINT-04 says. A head that is itself a final tag gets an
empty range, and the release workflow judges that tag against the one
before. No reachable final tag makes `git describe` fail and the step
fail (see **Defaults and overrides**).

Cost: the release run's `tier1` job took 40 s, the push `tier1` job
49 s (run 46166580335); the step adds about that to each push to `main`
or a program trunk.

### Order of landing

The step judges the whole release range on the first push after this
item merges. It must merge after #149, which restores #93's trailer:
with #149, `dist/tier1 -base v0.6.0` gives 0 MUST and 1 suppressed on
`main` (checked 2026-11-28); without it, `main` would go red on the
merge. The program trunk gets both through the same program sync.
Implement checks `dist/tier1 -base v0.6.0` on `origin/main` and on
`origin/program/componentization` and records the result in the PR
body; any other finding there is filed as its own fix (FLOW-09) before
this PR is marked ready.

### `wf-publish`'s PR body

In `f6-open-pr` and a process item's PR (the same paragraph): when
`git log --format=%B <trunk>..<head>` has lines matching
`^Tier1-Allow:`, the body gets a **Tier1-Allow trailers** section with
each such line verbatim, and one sentence: "Merge with a merge commit, or
keep these lines in the squash message: tier 1 reads them from the
trunk's history, and a squash that drops them fails the next push's
`ci` (LINT-04)." No other PR body changes.

### `workflow-human` item 6

"He squash-merges each" becomes "He squash-merges each, keeping in the
message every `Tier1-Allow` line of the range (`git log --format=%B
<trunk>..<program trunk> | grep '^Tier1-Allow:'`), which the session
shows him first."

### The rule and contributor text

LINT-04 as **Rule changes** gives. `CONTRIBUTING.md` as Decision 3.

### Every rule, machinery path and configuration key the change reaches

- **Rules changed:** LINT-04 (where tier 1 judges the release range).
- **Rules relied on, unchanged:** LINT-03 (the release gate; its
  pre-release clause now holds by the head's checks), LINT-05 (the
  trailer form and its printing), FLOW-01 (the push's own `-no-design`),
  FLOW-08 (Jeff's merge and his settings), FLOW-09 (a red trunk files the
  merged item's follow-up), FLOW-10 (the red-trunk hold), FLOW-14 (the
  `tier1` job is a rule-running job), FLOW-17 (tags are immutable),
  FLOW-20 (pre-releases on green heads, the landing squash), LOOP-09.
- **CI:** `.github/workflows/main.yml`, the `tier1` job: one new step.
- **Machinery paths:** `.claude/agents/wf-publish.md` (the PR body
  section); `.claude/skills/workflow-human/SKILL.md` (item 6, one clause).
- **Rule paths:** `docs/development/behavioral-linter.md` (LINT-04).
- **Book:** `CONTRIBUTING.md` (two bullets).
- **Configuration keys:** none added or changed. Read: the `push` event's
  ref; the repository's tags.
- **Not reached:** `.github/workflows/release.yml`, `tools/tier1/`,
  `tools/workflow/` (no `wf` code: `wf main`, `wf tag-next` and the trunk
  record already read the head's checks), `config.yaml`, every
  `.claude/settings*.json` list, every push, merge and tag path, the
  repository's merge settings and rulesets, the workflow branch.

## Program payoff

Figures from this incident, `origin/main`'s history and the CI runs named
in **Problem**:

- **This incident's cost.** Latent 24 days (2026-11-04 to 11-28, about
  100 first-parent commits on `main`). Found by a tag: one pre-release
  number spent for good (`v0.7.0-dev.1`), every pre-release from `main`
  or the program trunk blocked until #149 merges and syncs, an attended
  native session's diagnosis, a fix PR, and this item. Pre-releases are
  how the program's components adopt each other (LOOP-07, FLOW-20), so a
  blocked tag stalls program work, not only a release.
- **With the step.** The 2026-11-04 push stays red, the next tick's trunk
  record files the fix as http-body-path-drift's follow-up unattended
  (FLOW-09), `wf tag-next` names no tag on a red head, and the fix is the
  one-line trailer commit. What remains for Jeff is merging that fix,
  which he did here anyway (#149). Removed per incident: the attended
  diagnosis, the spent tag, and the blocked pre-releases (24 days of
  latency here becomes one tick).
- **How often.** The one PR so far whose commits carried trailers lost
  them (#93; no other commit on any branch carries one but #149's).
  FLOW-20 asks for trailers on program moves and on tier-1-flagged
  removals, which land on the program trunk by loop merges (merge
  commits, safe) and then reach `main` all at once in the landing squash,
  which happens once and certainly. Without the guard, the first release
  without a suffix after the program fails on every one of them, found at
  that tag; with it, the landing's text keeps them, and if it does not,
  the landing push is red at once.
- **Cost.** One process item: about 2 steps to implement (the `main.yml`
  step; the LINT-04, `CONTRIBUTING.md`, `wf-publish` and `workflow-human`
  text), Review, and Jeff's design review, which P2 sends it to anyway.
  About 45 s of runner time per push to `main` or a program trunk.
  Against one spent tag and a stalled program trunk per incident, and a
  failed first release after the landing, it pays back at its first
  catch.

## Defaults and overrides

- **Every push to a trunk or program trunk runs tier 1 over the release
  range** (new default). It is the obvious choice (GLOBAL-09): LINT-03
  already requires a pre-release's commit to pass tier 1, and the release
  runs exactly this; running it at the push shows the result where the
  loop reads it. Override: none.
- **The base is the latest tag without a suffix reachable from `HEAD`**,
  as `release.yml` takes it. No fallback: with no such tag, `git describe`
  fails and the step fails, naming the error in the log (fail closed,
  GLOBAL-10, GLOBAL-11). Both trunks reach `v0.6.0`.
- **The PR body's trailer section** appears only when the range has a
  `Tier1-Allow` line; otherwise the body is as today. No fallback.

## Cross-driver impact

None: no driver, executor or relay code is reached; CI's other jobs and
the `changes` classifier are unchanged.

## Rule changes

### LINT-04 (amend), `docs/development/behavioral-linter.md`

Current:

> The linter runs on a diff, never the whole repo: the PR diff per-PR, and
> `last-release-tag..HEAD` at release, where the last release tag is the
> last tag without a suffix (a pre-release, FLOW-20, is not one). This keeps
> it from re-flagging pre-existing debt and keeps it cheap and focused, the
> same spirit as gofmt-on-touched-lines (GLOBAL-02).

Proposed:

> The linter runs on a diff, never the whole repo: the PR diff per-PR, and
> `last-release-tag..HEAD` at release, where the last release tag is the
> last tag without a suffix (a pre-release, FLOW-20, is not one). Tier 1
> also runs over `last-release-tag..HEAD`, as the release runs it, on every
> push to a trunk or a program trunk, so a finding a merge brings into the
> release range that its PR did not have, such as a `Tier1-Allow` trailer
> a squash merge dropped (LINT-05), fails the trunk's head at once and not
> first at a tag. This keeps it from re-flagging pre-existing debt and keeps
> it cheap and focused, the same spirit as gofmt-on-touched-lines
> (GLOBAL-02).

Severity MUST and check automated, before and after. Enforcement:
`main.yml`'s `tier1` job gains the **tier1 against the previous release**
step (Decision 1), on push events to `main` and `program/**`; tier 1's
code and `release.yml` are unchanged. Why: #93's trailer was lost at a
push whose failure the next push hid, and found 24 days later by a tag
(**Problem**).

## Validation plan

- **Tier 0:** none; no Go code changes.
- **Tier 1:** before the PR is ready, `dist/tier1 -base v0.6.0` and
  `dist/tier1 designs -all` on `origin/main` (after #149) and on
  `origin/program/componentization` exit 0, recorded in the PR body. The
  PR's own `tier1` and `main's enforcement` run as for any PR touching a
  rule-running job.
- **CI on the merge:** the first push to `main` after the merge shows the
  new step green, with `0 MUST` and #149's suppression listed; the first
  program-trunk push after the next sync shows the same. A negative case
  is shown locally only, never on a trunk: a scratch branch from #93's
  parent `a0d508c2` carrying #93's tree in one commit with no trailer,
  run through `dist/tier1 -base v0.6.0`, exits 1 with the RELAY-05
  finding; with #149's trailer commit on top, exits 0.
- **Tier 2:** none.
- **Native:** none (`native_validation: []`).

## Implementation plan

1. Confirm #149 has merged and reached the program trunk; run `dist/tier1
   -base v0.6.0` and `dist/tier1 designs -all` on `origin/main` and
   `origin/program/componentization`, and file any other finding as its
   own fix (FLOW-09, **Order of landing**).
2. `main.yml`'s **tier1 against the previous release** step, with its
   comment (LINT-04, FLOW-14).
3. LINT-04's wording as approved; `CONTRIBUTING.md`'s two bullets
   (UX-01).
4. `wf-publish`'s **Tier1-Allow trailers** body section and
   `workflow-human` item 6's clause (FLOW-14).
5. The local negative case of the Validation plan; `make test`, `make
   lint` (FLOW-17).

## Design review

- r1, 2026-11-28: approved at 529ff0eb. Jeff approved the design as read at 529ff0eb, in one ask covering the whole design: Decisions 1 to 4 as written; a1 (d), a2 (a), a3 (a) with no repository setting changed, a4 (a), each as recommended (a1 flagged, approved with the rest); rule change LINT-04 approved at 529ff0eb. No changes folded in. Order of landing: this item's PR merges after buildwarden/buildwarden#149, which restores #93's trailer.
  sitting: 2026-11-28T19:05Z-19:10Z UTC, asks: 1 (0 in batches)

## Consolidation

## Rollback notes

## Archive summary

Approved at design review r1 (2026-11-28, Jeff, at 529ff0eb, including the
LINT-04 amendment); implemented and published the same day as a process
item. The PR to `main` carries this design. It merges after
buildwarden/buildwarden#149 (on `main` at `e4f809fe`), which restored #93's
lost `Tier1-Allow` trailer.

- **Built.** `main.yml`'s `tier1` job gains **tier1 against the previous
  release**, on `push` only (to `main` and `program/**`): the base is the
  latest tag without a suffix reachable from `HEAD`, then `dist/tier1 -base
  "$prev"` and `dist/tier1 designs -all`, as `release.yml` runs them, with
  no `-no-design`. LINT-04 names that push run over
  `last-release-tag..HEAD`. `CONTRIBUTING.md`'s **Suppressing a finding**
  says a trailer must reach the trunk (a merge commit keeps it, a squash
  only in its message) and **Cutting a release** says every trunk push runs
  the release's tier 1. `wf-publish`'s PR body gains a **Tier1-Allow
  trailers** section when the branch's commits carry any; `workflow-human`
  item 6 has the program's landing squash keep every `Tier1-Allow` line of
  the range. No `wf`, `tier1` or `release.yml` code changed.
- **Decisions taken:** detect on every trunk push rather than at a tag (a1
  (d)); copy the release's lines rather than share a script, so
  `release.yml` stays unedited (a2 (a)); text at the merge point, no
  repository setting changed by the loop (a3 (a)); amend LINT-04 (a4 (a)).
- **Rejected:** reading trailers from the PRs merged in the range (network
  in tier 1, a subject convention, and a relaxation of what clears a
  release-gate finding); a checked-in suppressions file (reverses
  tier1-static-checks a5); refusing a squash merge (no agent sees it, and
  rulesets are Jeff's); running the release-range step on PRs (catches
  nothing a PR's own tier1 does not, and fails every PR on trunk debt); a
  shared release-gate script; `-no-design` on the new step.
- **Order of landing, checked before publish:** `origin/main` `e4f809fe`:
  `tier1 -base v0.6.0` 0 MUST, 1 suppressed, `designs -all` clean.
  `origin/program/componentization` `d88e25fe`: 1 MUST (RELAY-05, #93's),
  which #149 clears at the next program sync; until that sync a push to
  `program/**` fails the new step.
- **For a future design touching `ci`, `tier1`, `release-gate`,
  `suppression`, `tier1-allow`, `squash-merge`, `trunk-ci` or
  `pre-release`:** a suppression lives only in commit trailers on the
  trunk's history, so any merge that rewrites commits (a squash, the
  program's landing) must carry them in its message; the trunk-push step
  is what catches a lost one, and `ci-ok`, the tick's trunk record,
  FLOW-10's red-trunk hold and `wf tag-next`'s `headGreen` read it with no
  change. Changing the release gate's tier 1 means changing both
  `release.yml` and this step, which mirror each other by copy.
