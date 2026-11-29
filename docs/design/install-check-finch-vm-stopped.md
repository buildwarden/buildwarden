---
feature: install-check-finch-vm-stopped
status: archived
drivers: []              # no driver code changes: the install script asks finch for its VM's
                         # state, as driver/container already does, and edits nothing there
seams: []                # no claim, collector, executor, ledger or driver-contract change
surfaces: []             # install-macos.sh is loop machinery, not the product's CLI
repos: []                # only buildwarden/buildwarden
merge_first: []
areas: [loop, designs]   # loop: tools/workflow/native/install-macos.sh and a test beside it in
                         # tools/workflow/native/; designs: this design. Not rules:
                         # docs/development/loop-profile.yaml is left as it is (Decision 3)
security_boundary: none  # no isolation, relay or ledger code is reached: the change is which
                         # finch command a host check runs, and that it no longer starts a VM
alters_relationships: false  # inside the install script's existing role (LOOP-05)
design_review: process-test  # FLOW-20: a process item touching none of the rules FLOW-20
                         # reserves to Jeff (Program payoff; Reach, under Design)
native_validation:
  - {host: macos-any, blocking: false, reason: "install-macos.sh runs from the dedicated checkout, which resets to origin/main, so it is exercised on main after Jeff's merge; the re-check is case (4) of the open backlog gap native-loop-fixes-macbook (Jeff, the item's source), and tier 0 covers the script's branches with a fake finch (Validation plan, a4)."}
tier2_gaps:
  - "macos-any: install-macos.sh check on the macbook with finch's VM Stopped, on main after the merge (backlog native-loop-fixes-macbook, case (4))"
rules: [FLOW-03, FLOW-09, FLOW-14, FLOW-17, FLOW-19, FLOW-20, LOOP-05, LOOP-09, PROFILE-01, GLOBAL-09, GLOBAL-10, GLOBAL-11, GLOBAL-12, TEST-01, TEST-02, TEST-03]
rule_changes: []         # no rule wording or enforcement change; tools/workflow/check/ untouched
concepts: [install-check, native-validation, finch, finch-vm, finch-vm-start, container-runtime, runtime-check, probe, side-effect]
related: [native-loop-fixes.md, finch-version-starts-vm.md, loop-repository.md]
---

# The macOS install check warns when finch's VM is stopped instead of starting it

## Problem

`tools/workflow/native/install-macos.sh check` (LOOP-05) is meant to warn
when finch's VM is stopped on a machine that serves `macos-finch`: that is
case (4) of the backlog gap `native-loop-fixes-macbook`, and the profile's
`native.check` for `macos-finch` (`docs/development/loop-profile.yaml:37`,
`sh -c "finch vm status | grep -qx Running"`), which `wf native -check`
runs and turns into a `warn` when it fails (`cmd/wf/native.go`,
`installCheck.profile`).

It never warns. `check_host`'s `container-any` branch
(`install-macos.sh:55-62`) finds a working runtime by running `docker
info`, `podman info` and `finch info` in turn, and on finch v1.19.0 `finch
info` starts a stopped VM and exits 0 once it is up (finch-version-starts-vm
found the same for `finch version`). `check_host` runs before
`check_clones`, so by the time the profile check asks `finch vm status`
the check itself has started the VM. Seen twice on the macbook:

- 2026-11-23 (host:macos-any/macbook.20261123T220740Z, unattended, main
  c52926df), backlog `native-loop-fixes-macbook`'s note.
- 2026-11-28 (host:macos-any/macbook.attended-20261129T034957Z, Jeff
  present, main 09d5fa08), log
  `native/macos-any/2026-11-28/install-check-finch-stopped.log` on the
  `workflow` branch: `finch vm status` before: `Stopped`; the check prints
  `ok container runtime: finch (container-any)` and `ok
  buildwarden/buildwarden macos-finch: sh -c finch vm status | grep -qx
  Running`, `Ready.`, exit 0 in 14 s; `finch vm status` after: `Running`.

So a check that says it "changes nothing" (`install-macos.sh:5`) changes the
host, reports a state it made itself, and the case the gap exists to see
cannot be seen.

**Jeff's direction** (the item's `source`, 2026-11-28): no check starts the
VM; the container-any probe uses `finch vm status` for finch, as
finch-version-starts-vm (now on main) does for warden; a stopped VM is a
warn naming `finch vm start`, not a FAIL. This design implements that; its
assumed questions are the details the direction does not settle.

## Prior art

- **finch-version-starts-vm** (archived, #153): the container driver asks
  finch `vm status` on macOS and Windows in place of its version query,
  reads the trimmed stdout (`Running` up; `Stopped` down and startable;
  `Nonexistent` down with the hint `finch vm init`; a failure or any other
  word down, quoted), and doctor never starts the VM. This design takes the
  same reading and the same hints for the install script, and keeps docker
  and podman's probe as it is, as that design kept their version query.
  Its `[driver.container] start_finch_vm` setting is the driver's and is
  not read here: the install check starts nothing, whatever a build may do.
- **native-loop-fixes** (archived): wrote case (4) and the install check's
  report shape (`ok`/`warn`/`FAIL`, only `FAIL` counted as a problem, and
  `install` refusing while a problem stands), and fix 10, which bans a pipe
  into `grep -q` in the native scripts (`TestNoPipeIntoGrepQ`). Kept.
- **loop-repository** (archived): moved the per-host checks into the
  profile's `native.check`, run by `wf native -check`, where a failure
  warns. Kept, and the profile is not edited (Decision 3).
- **native-prepare-windows-exec** (archived): the precedent for a process
  item's tracked native validation and its Program payoff and Reach.
- No other design in `docs/design/` has `install-check` or `finch-vm` among
  its concepts.

## Decisions

1. **No host check starts a VM: finch's probe is `finch vm status`.** One
   helper, `finch_vm`, runs `finch vm status` once per `check` run and
   keeps its trimmed stdout, or `failed` when it exits non-zero. It is the
   only finch command the install script runs. `finch info` and `finch
   version` are never run, and nothing runs `finch vm start` or `finch vm
   init`. docker and podman keep `<runtime> info`: neither starts Docker
   Desktop or a podman machine (a stopped one makes `info` fail), so their
   probe has no side effect to remove.
   - *Rejected: keep `finch info` and run `check_clones` first,* so the
     profile check sees the VM before it is started. The check would still
     start the VM, which the script's header says it never does, and the
     container-any line would still report a runtime the check brought up.
   - *Rejected: `finch info` after `finch vm status` says `Running`,* to
     also ask the engine inside. finch-version-starts-vm's Decision 1 (b)
     declined the same for the driver; a Running VM whose engine does not
     answer shows at the first container call, and the install check is a
     readiness report, not a build.
2. **A stopped VM is a warn naming `finch vm start`, never a FAIL** (Jeff).
   - `container-any`: docker and podman are asked first, as now; the first
     that answers is the runtime. Then finch: `Running` is `ok container
     runtime: finch (container-any)`. When none answers and finch is
     installed with its VM not running, the warn names finch's state and
     its fix in place of the generic "no working docker/podman/finch" line:
     `warn  finch's VM is Stopped (finch vm status; this check does not
     start it): finch vm start (container-any)`.
   - `macos-finch`: finch installed and `Running` is `ok finch, VM Running
     (macos-finch)`; installed and not `Running` is the same warn as above
     with `(macos-finch)`; not installed is the warn it is today.
   - The state words and fixes follow finch-version-starts-vm: `Stopped`
     names `finch vm start`; `Nonexistent` names `finch vm init`; a failed
     query or any other word is quoted, with `finch vm status` as the thing
     to run (question a2).
   `install` still refuses only on a FAIL, so a stopped VM never stops an
   install, as it never did.
3. **The profile's `native.check` for `macos-finch` is unchanged.** It
   already asks `finch vm status` and already warns through `wf native
   -check`; with Decision 1 it now sees the VM as it was. It does not name
   `finch vm start`, so the install script's `macos-finch` line carries the
   hint (question a1).
   - *Rejected: edit `loop-profile.yaml` to print the hint.* It edits
     `docs/development/` (PROFILE-01) for a fault in the install script, and
     `wf native -check`'s warn line does not carry a command's own output.
4. **Windows is not changed here.** `install-windows.ps1`'s
   `Check-ContainerHost` runs `finch info` too (line 81). Nothing has
   observed finch's behaviour on windows-desktop, which reaches docker
   first, and Jeff's direction names the macOS script (question a3).

## Questions

### Blocking

None.

### Assumed

- **a1. The `macos-finch` line names the VM's state too (Decisions 2, 3).**
  Proceeding with (A): `check_host macos-finch` reports the VM's state from
  the shared probe, a warn naming `finch vm start` when it is stopped,
  beside the profile check's own warn. Options: (A) as stated; (B) only
  `container-any` reports the VM, and the `macos-finch` stop shows only as
  the profile check's warn, which does not name `finch vm start`; (C) (B)
  plus an edit to `loop-profile.yaml` so its command prints the hint, an
  edit to `docs/development/`. Recommended (A): it is the one line that
  names the fix Jeff asked for on the host that needs it, at the cost of a
  second warn for the same stop. Confirm.
- **a2. States other than Stopped (Decision 2).** Proceeding with (A):
  `Nonexistent` warns naming `finch vm init`; a failed `finch vm status`
  or an unknown word warns quoting it; none is a FAIL. Options: (A) as
  stated, finch-version-starts-vm's reading; (B) every non-Running state
  names `finch vm start`; (C) `Nonexistent` or a failure is a FAIL.
  Recommended (A): (B) gives a fix that fails on a machine with no VM, and
  (C) would make a missing VM stop `install`, a check that stops the loop
  which today does not. Confirm.
- **a3. macOS only (Decision 4).** Proceeding with (A): `install-windows.ps1`
  is unchanged. Options: (A) as stated; (B) the same probe in
  `Check-ContainerHost`, with a windows-any native gap to see it. Recommended
  (A): the finding and Jeff's direction are the macOS script's, and on
  windows-desktop `finch info` is reached only when docker and podman both
  fail, which no run has recorded. A Windows finding is its own item.
  Confirm.
- **a4. Tracked native validation on the existing gap (Validation plan).**
  Proceeding with (A): `blocking: false`; the macbook re-check is case (4)
  of the open gap `native-loop-fixes-macbook`, run on main after Jeff's
  merge, with no new gap. Options: (A) as stated, per the item's source;
  (B) a new gap drained on the waiting branch before the merge. Recommended
  (A): the install script runs from the dedicated checkout at origin/main,
  so a branch check means an attended session of Jeff's. Confirm.
- **a5. No time limit on `finch vm status`.** Proceeding with (A): the probe
  runs unbounded, as the profile check's `finch vm status` already does.
  Options: (A) as stated; (B) a limit through a background job and `kill`,
  since macOS has no `timeout(1)`. Recommended (A): the status query starts
  nothing (no limactl outlives it), and both runs seen answered at once.
  Confirm.

## Design

### `tools/workflow/native/install-macos.sh`

```
finch_vm()                              # once per check run; result in $finch_state
    if $finch_state is set: return
    out = $(finch vm status 2>/dev/null) or finch_state = failed
    finch_state = out with surrounding whitespace removed

finch_hint(host)                        # the warn for a finch whose VM is not Running
    Stopped:     warn "finch's VM is Stopped (finch vm status; this check does not start it): finch vm start ($host)"
    Nonexistent: warn "finch has no VM (finch vm status: Nonexistent): finch vm init ($host)"
    failed:      warn "finch vm status failed: run it to see why ($host)"
    other word:  warn "finch's VM is <word> (finch vm status) ($host)"

check_host macos-finch
    no finch:            warn "no finch: macos-finch work will fail"     (unchanged)
    finch_vm; Running:   ok   "finch, VM Running (macos-finch)"
    otherwise:           finch_hint macos-finch

check_host container-any
    for r in docker podman: command -v r && r info -> rt = r; break      (unchanged)
    no rt and finch on PATH: finch_vm; Running -> rt = finch
    rt:                       ok "container runtime: $rt (container-any)"
    no rt, finch on PATH:     finch_hint container-any
    no rt, no finch:          warn "no working docker/podman/finch: container-any work will fail"
```

The state is tested with `case` or `=`, never a pipe into `grep -q`
(native-loop-fixes fix 10). The script's final `case "$cmd"` runs only when
the script is executed, not sourced (`[ "${BASH_SOURCE[0]}" = "$0" ]`), so a
test can source it and call `check_host`; run as now, it behaves as now.
The header's "report only; changes nothing" becomes true.

### The test (`tools/workflow/native/native_test.go`)

`TestInstallMacosFinch` sources `install-macos.sh` under bash with `PATH`
set to a temporary directory that holds only fake `finch`, `docker` and
`podman` scripts (`#!/bin/sh`, builtins only, so no real runtime on the CI
runner is found). Each fake appends its arguments to a call log; `finch vm
status` prints the case's state or exits 1; `docker info` and `podman info`
exit as the case says. Cases, for `check_host container-any` and
`check_host macos-finch`: Running; Stopped; Nonexistent; status fails; an
unknown word; docker answers (finch never asked); no finch. Each asserts
the `ok`/`warn` line, that none prints `FAIL`, that `finch vm status` ran
at most once across both hosts in one run, and that the call log holds no
`finch info`, `finch version`, `finch vm start` or `finch vm init`. The
test skips where bash is missing.

No other repository is reached (`repos` is empty).

### Reach

Every rule, machinery path and configuration key this change reaches:

- Machinery: `tools/workflow/native/install-macos.sh` (`check_host`, a new
  `finch_vm` and `finch_hint`, the sourced-or-run guard) and
  `tools/workflow/native/native_test.go` (`TestInstallMacosFinch`). Not
  reached: `tools/workflow/check/`, `cmd/wf` (`wf native -check` is read as
  it is), `native-tick.sh`, `native-run.sh`, `native-push.sh`,
  `native-tag.sh`, `install-windows.ps1`, `settings.native.json`,
  `.claude/`, `tools/tier1/`, `docs/development/`, `driver/container/`.
- Configuration keys: none. The profile's `native.check` (PROFILE-01) is
  read as before; `config.yaml`, `hosts.yaml` and `.claude/settings*.json`
  are unchanged; `[driver.container] start_finch_vm` is not read.
- Rules relied on, none changed: LOOP-05 (the install check), PROFILE-01,
  FLOW-09 (tracked native validation), FLOW-17 (`make test` and `make lint`
  before a push), FLOW-03, FLOW-14 and FLOW-20 (process item, process
  test), TEST-01 to TEST-03, GLOBAL-09 to GLOBAL-11. GLOBAL-12: the
  install script is the loop's machinery on Jeff's machine; it reaches no
  ledger content, release, key or component's trust, and treats no
  runtime build as second-class.
- By effect (FLOW-20's reserved rules): the loop takes no step, merge,
  push, tag, filing or decision it could not take before; the check takes
  one action fewer (it no longer starts finch's VM). No FAIL is added or
  removed: `container-any` and `macos-finch` were warn-only before and
  stay so, and `install`'s refusal on a FAIL is unchanged, so no check that
  stops the loop is relaxed or added. No gate of Jeff's, limit, budget,
  permission, or rule about security, merging, pushing or tags changes.

## Program payoff

FLOW-20's bar: the human interactions it removes that decide nothing, per
week, or the program time it saves against its cost.

**What it removes.** Case (4) of `native-loop-fixes-macbook` cannot pass
while the check starts the VM, so the gap cannot close, and the case can
only be run with someone stopping finch's VM by hand. The gap's note shows
the cost so far (backlog/native-gaps.yaml, 2026-11-23 to 2026-11-28): the
case was run twice with the VM stopped, the second time in an attended
macbook session of Jeff's (2026-11-28, "Jeff present"), and each found the
same fault and ended with "needs a change to install-macos.sh (a process
item, Jeff's call)": a confirmation with one possible answer. Four macbook
runs in six days (11-23, 11-24, 11-25, 11-28) wrote the gap's note and
kept it open, two of them (11-23, 11-28) recording (4)'s finch case as
failing. Counted: about one re-run of a known failure a week while the gap
stays open (two in the first six days, one of them attended), each a few
minutes of Jeff's at the machine (stop the VM, run the check, read it), and
about four gap notes a week that restate the case, which reach him through
the digests. After the fix, one re-check
on main passes (4) and nothing about it reaches him again.

**What the program gets.** `macos-finch` and `container-any` are hosts the
program's container-driver items validate on (componentization's driver
phases; driver-contract and prebuilt-artifacts each had an
`f6-validate-macos-finch` step). The install check is how Jeff knows the
macbook is ready for them; with this fix a stopped VM shows as a warn with
its fix instead of a false `ok`, and the check stops changing the state a
native session would otherwise find. This is not counted in the figure
above: builds now start a stopped VM themselves (`start_finch_vm`, default
true), so a missed warn costs a build's start time, not a failed step.

**Cost.** One process item: about 30 changed lines of shell and 120 of Go
test; four steps (x1-design, x2-process-test, x2-implement, x3-merge) and
Jeff's merge; no new native gap (case (4) of the existing one).

## Defaults and overrides

- **Changed: finch's probe in the install check is `finch vm status`**, in
  place of `finch info`. The obvious choice (GLOBAL-09): it is the one
  finch query that reports the VM without starting it, the profile's check
  and the container driver already use it, and Jeff chose it. No override
  (GLOBAL-10): the install check has no settings, and a check that may
  start the VM is not offered.
- **Kept: the container-any order, docker, podman, finch, first that
  answers.** It is the existing probe order, not a fallback (GLOBAL-11):
  each runtime is asked once, the line names the one that answered, and a
  stopped finch is reported only when none did.
- **Dropped fallback: none.** No retry, no start-then-ask.
- No other default, override, merge or fallback.

## Cross-driver impact

No driver's code changes. The container driver's own finch check
(finch-version-starts-vm) is unchanged and not called. The other hosts'
lines (`macos-vz`, `macos-qemu`, `qemu-any`) are unchanged.

## Validation plan

- **Tier 0 (TEST-02):** `TestInstallMacosFinch` (Design), on every
  platform that has bash, CI's Linux included; `TestNoPipeIntoGrepQ` over
  the edited script.
- **Tier 1:** `make lint` and `make test` (FLOW-17); the script keeps its
  `shellcheck` directive line for a local run. No build-tagged file is
  touched.
- **Tier 2, tracked (FLOW-09, a4), macos-any on the macbook, backlog
  `native-loop-fixes-macbook` case (4)**, on main after the merge: (1) with
  `finch vm status` `Stopped`, `install-macos.sh check` prints the
  macos-finch and container-any warns naming `finch vm start`, the profile
  check's macos-finch warn, no FAIL for finch, and `finch vm status` is
  still `Stopped` after; (2) after `finch vm start`, both lines are `ok`.
  The re-check's evidence goes in that gap's note; the gap's other cases
  are unchanged.
- **Deferred gaps:** none beyond that case. Windows: question a3.

## Implementation plan

Written after the process test (FLOW-20). Outline, in order:

1. `install-macos.sh`: `finch_vm`, `finch_hint`, the two `check_host`
   branches, the sourced-or-run guard (LOOP-05; no pipe into `grep -q`).
2. `native_test.go`: `TestInstallMacosFinch` (TEST-01, TEST-02).
3. `make lint`, `make test`; archive this design with its summary; open the
   PR (FLOW-17, FLOW-12). The backlog note for case (4) is the macbook
   session's after the merge.

## Design review

- r1, 2026-11-29: process test passed at 56d72a6 (FLOW-20). Judged by a
  wf-review session that did not write the design (worker
  cloud/20261129T105626Z-2's x2-process-test).
  - **P1, payoff shown.** Checked, not taken on the design's word:
    `backlog/native-gaps.yaml`'s `native-loop-fixes-macbook` is `status:
    open`, and its note records (4)'s finch case failing on 2026-11-23
    (unattended, c52926df) and on 2026-11-28 (attended, "Jeff present",
    09d5fa08), the latter ending "needs a change to install-macos.sh (a
    process item, Jeff's call)"; the log
    `native/macos-any/2026-11-28/install-check-finch-stopped.log` shows
    `Stopped` before, `ok container runtime: finch (container-any)` and the
    profile's macos-finch `ok`, and `Running` after. The cause is as stated:
    `install-macos.sh:57-59` runs `finch info` in the container-any loop.
    While the check starts the VM, case (4) cannot pass, so each attempt is
    a re-run whose outcome is known, and the attended one is a step only
    Jeff completes (stop the VM, run, read) with nothing to judge; the
    figure, about one such re-run a week (two in six days, one attended),
    is reached from the note's dates and shown. Cost: one process item of
    four steps, ~30 lines of shell and a test. Met. One figure is
    overstated, not load-bearing: of the four macbook notes (11-23, 11-24,
    11-25, 11-28) only 11-23 and 11-28 restate (4)'s finch failure (11-24
    does not name (4), 11-25 says "not rerun"), and the gap stays open for
    (1)-(3) after this fix, so the "four notes a week" do not all go away;
    the re-run figure meets the bar on its own.
  - **P2, no reserved rule touched.** Read by effect. The paths reached,
    `tools/workflow/native/install-macos.sh` (`check_host`'s macos-finch and
    container-any branches, `finch_vm`, `finch_hint`, a sourced-or-run
    guard) and `tools/workflow/native/native_test.go`, are machinery, none
    in the profile's rule paths (`docs/development/`, `tools/tier1/`,
    `tools/workflow/check/`); `rule_changes` is empty; `.claude/`,
    `settings.native.json`, `config.yaml`, `hosts.yaml` and
    `loop-profile.yaml` are untouched, so no limit, budget or permission
    rises. `install-macos.sh` is run only by a person (nothing in the tree
    calls it; `native-tick.sh` only names it as launchd's installer), and
    `install` refuses only on a `bad` (FAIL); both branches changed call
    only `ok`/`warn` before and after, so no check that stops the loop is
    relaxed, removed or added, and `wf native -check` (the profile check) is
    read unchanged. The change removes an action (`finch info` starting the
    VM) and adds none: no `finch vm start` or `init`. The guard changes
    nothing when the script is executed. No step, merge, push, tag, filing
    or decision becomes the loop's, no gate of Jeff's narrows, and no rule
    about security, merging, pushing or tags changes; `security_boundary:
    none` holds (no isolation, relay or ledger code).
  - **P3.** Agreed on P1 and P2.
  - Notes for Implement, not findings: the queue's `areas` is `[loop]`
    while the front matter says `[loop, designs]`; the diff's only
    `docs/design/` path is this design, which `insideAreas` exempts
    (`check/areas.go`), and it is archived in place, so `[loop]` covers the
    diff. Sourcing the script in the test also applies its `set -uo
    pipefail` and `export PATH=...` to the test's shell: set the fake `PATH`
    after sourcing, or the real Homebrew finch on a Mac runner is found
    ahead of the fakes.

## Consolidation

Implement and publish, 2026-11-29 (FLOW-10, FLOW-15), on
`feat/install-check-finch-vm-stopped` at `0c0a62d`. Branched from
`origin/main` at `8fafdf24` (#153, `feat/finch-version-starts-vm`); `main`
had not moved by publish, so nothing landed to reconcile and no merge of
`main` was needed.

- **Departure from the Design, wording only:** `TestInstallMacosFinch`
  skips on Windows as well as where bash is missing, which the Design did
  not name. Git Bash cannot take a Windows temporary directory as its
  `PATH`, and the script is macOS's; CI runs `tools/workflow`'s tests on
  Linux, where it runs.
  No decision changes; nothing goes back to Design.
- **Review notes taken** (x2-process-test): the fakes' `PATH` is set after
  the script is sourced, since sourcing prepends Homebrew's directories;
  the queue's `areas: [loop]` covers the diff (this design is the only
  `docs/design/` path).
- **Terminology:** the script, its comments, the test and this design use
  the same words: `finch vm status` and its states `Running`, `Stopped`,
  `Nonexistent`; `finch vm start` and `finch vm init` as the named fixes.
- **FLOW-15 sweep:** loop machinery only. `make deadcode`: no Go outside a
  test changes, so its list is `main`'s. Duplication: `finch_vm` is the one finch
  query, shared by both hosts; the test's helpers (`writeFakeRuntimes`,
  `runCheckHosts`, `finchCalls`) are its own and repeat no existing helper.
  `docs/book/src/concepts/overview.md` describes product components, not
  `tools/workflow`, and is unchanged. No user-facing surface
  (`surfaces: []`), so no reference docs (UX-01).
- **Seams:** `seams: []`, so no **Specification changes** section (LOOP-02).
- **Rules proposed:** none. **Follow-ups filed:** none. **Regressions
  `main` already has:** none found.
- **`dist/wf check`**, its trial-merge lines: it printed none (no other
  item's branch to trial-merge).
- **Gates:** `make lint` and `make test` pass at the archive commit.

## Rollback notes

Revert the PR's merge commit on `main`. Nothing on the `workflow` branch
depends on it: no queue schema, stamp or digest format changes. After a
revert, `install-macos.sh check` again runs `finch info`, which starts a
stopped finch VM and reports it `ok` (the fault in Problem), and case (4)
of `native-loop-fixes-macbook` cannot pass.

## Archive summary

Process item (FLOW-20 process test r1 passed at `56d72a6`), implemented
2026-11-29 on `feat/install-check-finch-vm-stopped`.

- **Built.**
  - `tools/workflow/native/install-macos.sh`: `finch_vm` runs `finch vm
    status` once per run and keeps its trimmed stdout, or `failed`; it is
    the only finch command the script runs. `finch_hint` warns per state:
    `Stopped` names `finch vm start`, `Nonexistent` names `finch vm init`,
    a failed query or another word is quoted. `check_host container-any`
    asks `docker info` and `podman info` as before, then finch's VM state;
    `check_host macos-finch` reports the VM's state. Neither is ever a
    FAIL. The subcommand `case` runs only when the script is executed, not
    sourced, so a test can call `check_host`.
  - `tools/workflow/native/native_test.go`: `TestInstallMacosFinch`, seven
    cases (Running, Stopped, Nonexistent, status fails, an unknown word,
    docker answers, no finch) against fake `finch`, `docker` and `podman`;
    it asserts the lines, no FAIL, at most one finch call and that call
    `finch vm status`. Skips where bash is missing and on Windows.
- **Decisions taken:** finch's probe is `finch vm status` and nothing starts
  or inits the VM (Decision 1); a VM that is not Running is a warn naming
  its fix, never a FAIL (Decision 2, Jeff); the `macos-finch` line names
  the state too (a1); finch-version-starts-vm's reading of the states
  (a2); `loop-profile.yaml` unchanged (Decision 3); macOS only (a3); the
  native re-check is case (4) of `native-loop-fixes-macbook` on main after
  the merge (a4); no time limit on the query (a5).
- **Rejected:** keeping `finch info` and running `check_clones` first;
  `finch info` after a `Running` status; editing the profile's
  `native.check` to print the hint; the same probe in
  `install-windows.ps1` (its `Check-ContainerHost` still runs `finch info`
  when docker and podman both fail); a timeout on the query; `Nonexistent`
  or a failure as a FAIL.
- **For a future design touching `install-check`, `finch`, `finch-vm` or
  `probe`:** on finch v1.19.0 `finch info` and `finch version` start a
  stopped VM; only `finch vm status` reports it without side effect. The
  install check is report-only and must stay so; a host check that needs a
  runtime's engine must not start it. `install-windows.ps1` has the same
  `finch info` probe, unobserved on windows-desktop: a Windows finding is
  its own item. The script can be sourced for tests; keep the subcommand
  dispatch behind the `BASH_SOURCE` guard, and set a test's fake `PATH`
  after sourcing.
