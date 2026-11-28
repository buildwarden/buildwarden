---
feature: native-prepare-windows-exec
status: archived
drivers: []              # no driver code changes; the Hyper-V refresh script is run, not edited
seams: []                # no claim, collector, executor or ledger change
surfaces: []             # wf and the native wrapper are loop machinery, not the product's CLI
repos: []                # only buildwarden/buildwarden
merge_first: []
areas: [loop, designs]   # tools/workflow/ (cmd/wf, queue, native) and this design. Not rules:
                         # docs/development/loop-profile.yaml is left as it is (Decision 1)
security_boundary: none  # which program wf runs is still the profile's, at the trunk the wrapper
                         # reset to; no isolation boundary is reached
alters_relationships: false  # inside wf's and the native wrapper's existing roles
design_review: process-test  # FLOW-20: a process item touching none of the rules FLOW-20 reserves
                         # to Jeff (Program payoff; Reach, under Design)
native_validation:
  - {host: windows-hyperv, blocking: false, reason: "The faults are Windows-only and CI runs tools/workflow's tests on Linux only. A process item's native work is done in an attended native session or tracked (FLOW-09, last paragraph); tracked as backlog native-prepare-windows-exec-windows, which a windows-desktop session drains on the waiting branch before Jeff's merge and on main after it (Validation plan, a4)."}
tier2_gaps:
  - "windows-hyperv: go test ./... in tools/workflow on Windows, wf native -prepare and -check on windows-desktop, and the first scheduled run after the merge (backlog native-prepare-windows-exec-windows)"
rules: [FLOW-03, FLOW-04, FLOW-09, FLOW-14, FLOW-17, FLOW-19, FLOW-20, LOOP-01, LOOP-05, LOOP-06, LOOP-09, PROFILE-01, TEST-01, TEST-02, TEST-03, GLOBAL-09, GLOBAL-10, GLOBAL-11]
rule_changes: []         # no rule wording or enforcement change; tools/workflow/check/ untouched
concepts: [workflow, native-validation, native-prepare, scheduled-sessions, windows, git-bash, shebang, tests, pipe-deadlock, line-endings, autocrlf, queue-renumbering, digest]
related: [loop-repository.md, native-loop-fixes.md, wf-check-test-windows-eol.md, detached-prepare-windows-exe.md, native-host-loop.md]
---

# wf on Windows: native runs the profile's scripts and says why one failed; tools/workflow's tests pass

## Problem

Two faults on windows-desktop, both on `main` 2fcb53b0, reproduced in this
item's worktree on 2026-11-28 (go 1.26.3 windows/amd64, Git for Windows
2.56.0, `core.autocrlf=true` from Git's system config).

### 1. `wf native` cannot run a script on Windows, and hides why

`runIn` (`tools/workflow/cmd/wf/native.go:106-118`) runs a profile command
with `exec.Command(argv[0], argv[1:]...)`. The profile
(`docs/development/loop-profile.yaml:33-36`) names
`[[tools/relay-vm/hyperv/refresh-cache.sh]]` as windows-hyperv's
`native.prepare` and the same with `--check` as its `native.check`. Windows
has no `#!` exec, so `CreateProcess` refuses the file: `fork/exec
tools/relay-vm/hyperv/refresh-cache.sh: %1 is not a valid Win32
application.` (a ten-line `exec.Command` program; the script itself succeeds
under Git Bash). `nativePrepare` (`native.go:121-145`) drops `runIn`'s error
and prints only `stale<TAB>windows-hyperv<TAB>tools/relay-vm/hyperv/refresh-cache.sh
in buildwarden/buildwarden failed (native.prepare)`, though the command's
doc comment (`native.go:27-28`) promises `stale<TAB><host><TAB><why>`.
`installCheck.profile` (`native.go:259-272`) drops it too: `-check` prints a
bare `warn`.

Since loop-repository (#130, merged 2026-11-20T19:08Z) moved the prepare
into `wf native -prepare`, every scheduled windows-desktop run that reached
the prepare stage skipped windows-hyperv, whatever the cache held: 11 runs,
20261120T231002Z to 20261127T111001Z (`grep -l "skipping windows-hyperv"`
over the run logs in `~/.local/state/buildwarden-native/logs`; the other
runs of those eight days stopped idle at the gate). The wrapper told each
session only "native.prepare failed", so no digest could say why.

### 2. tools/workflow's tests fail on Windows

`make test` runs `cd tools/workflow && go test ./...` (`Makefile:39`), and
FLOW-17 has it pass before a push. On Windows, in the order they surface:

- **T1, `cmd/wf` hangs.** `TestStateBeforeRepositories`
  (`cmd/wf/fixture_test.go:101`) blocks for good in `wf status`'s
  `fmt.Print` (`cmd/wf/main.go:727`), writing 10 730 bytes into the pipe the
  test helper `wfAt` (`cmd/wf/main_test.go:39-55`) puts in place of
  `os.Stdout`. `wfAt` reads the pipe only after `run` returns. A Windows
  anonymous pipe holds about 4 KiB, a Linux one 64 KiB, so on Windows any
  `wf` command in a test that prints more than that deadlocks, and the
  package hits go test's 10-minute timeout (the goroutine dump at
  `-timeout 150s` shows the same write).
- With T1 fixed (tried here and reverted), `cmd/wf` finishes in 2m05s and
  two more failures show:
  - **T2, `TestNativeCommand`:** `-check` FAILs "the clone ... has origin
    C:\Users\...\o\specs.git": the fixture clones its origin by its OS path,
    and wf's clone check wants an origin that names `o/specs`, as every real
    origin URL does.
  - **T3, `TestCommitPositions/a_replayed_wf_new_keeps_its_place`:** on
    origin `m:1 x:1 y:2 n:3 z:5`, want `m:1 x:2 n:3 y:4 z:5`. With
    `GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.autocrlf
    GIT_CONFIG_VALUE_0=false` it passes. After a rejected push, `wf commit`
    resets to the remote and replays; git checks the queue files out with
    CRLF, and `stateGit.change` (`queue/commit.go:544-561`) compares the
    working bytes with `git show HEAD:<path>`'s LF text, calls the file
    `other`, and `settle` (`commit.go:516-541`) skips it, so x's new number
    is never written. **This is a production fault, not only a test's:** the
    workflow checkout on windows-desktop has CRLF working files (`git
    ls-files --eol` in `.dev/workflow`: `i/lf w/crlf` for `config.yaml`,
    `w/mixed` for a queue file), so a Windows session whose `wf commit`
    replays over another session's push leaves duplicate numbers on origin.
- **T4, `TestNativePushClone`** (`native/push_test.go:199`) and, the same
  fault, **`TestNativeTag`** (`native/tag_test.go`, not in the item's
  source): the fixtures clone o/r's origin by its OS path,
  `C:\Users\...\remote\o\r.git`. `native-push.sh:76-79` and `native-tag.sh`
  accept an origin only when it ends in `/o/r`, `:o/r`, `/o/r.git` or
  `:o/r.git`, and refuse it.
- **T5, `TestDigestPage`** (`queue/summary_test.go:354`): `State.Digest`
  (`queue/digest.go:54-82`) builds its repository-relative paths with
  `filepath.Join`, so on Windows it returns `digest\2026-11-15.md` where the
  test, `wf digest`'s output and the path list `commit.go:507-511` stages
  expect `digest/2026-11-15.md`.
- **`check` passes, slowly:** 377 s alone (`go test ./check -count=1`), its
  slowest tests 8-10 s each, every one of them git processes, which cost
  far more to start on Windows. With T1 to T5 fixed (tried here and
  reverted), `go test ./... -count=1` passes in 7m29s: `check` 448 s (75% of
  go test's 10-minute default, under the other packages' load), `cmd/wf`
  145 s, `native` 39 s, `queue` 9 s.

## Prior art

- **loop-repository** (#130) moved the profile's native commands into `wf
  native` and decided that a failed prepare stales only its host (its
  Defaults and overrides; kept). Its tests used `git` commands, which are
  Win32 programs, so `-prepare` on a script was never exercised on Windows.
- **detached-prepare-windows-exe** met Windows' `os/exec` rules from the
  other side (PATHEXT running `warden.exe` beside an extension-less file)
  and resolved it by naming exactly what runs; this design does the same for
  scripts by naming their interpreter.
- **wf-check-test-windows-eol** fixed a fixture that read the machine's
  `core.autocrlf`, on the principle used here for T2 and T4: the check was
  right, the fixture was not deterministic. T3 is the other case, where the
  code reads the machine's setting, and the code changes.
- **native-loop-fixes** set the precedent for this item's native
  validation: a process item's wrapper changes are tracked on the backlog
  and observed on the machine.
- The profile already writes macOS checks as `[sh, -c, "..."]`
  (`loop-profile.yaml:37,40`): an explicit interpreter, which stays valid.

## Decisions

1. **wf runs a script through the interpreter its `#!` line names, on
   Windows; the profile is not edited.** On Windows, when `argv[0]` names a
   file (relative to the command's directory) whose first line starts with
   `#!`, wf runs `<interpreter> [<one arg>] <argv...>`, the interpreter
   found on `PATH` by the base name of the line's program, `env` skipped:
   `#!/usr/bin/env bash` and `#!/bin/bash` give `bash`, `#!/bin/sh` gives
   `sh`. Everything else runs as now. This is what the kernel does on Linux
   and macOS, so a profile command means one thing on every machine.
   - *Rejected: edit `loop-profile.yaml` to `[bash, tools/...]`.* It fixes
     one profile and leaves the next script entry, here or in a second
     repository's profile, failing the same way, and still hides the cause;
     it also edits `docs/development/` (PROFILE-01) for a fault in wf.
   - *Rejected: a `.sh` suffix runs as `sh <argv...>`.* It ignores the
     script's own interpreter (`refresh-cache.sh` is `#!/usr/bin/env bash`,
     as are five of the repository's 21 scripts) and misses a script named
     without the suffix.
2. **The stale and warn lines carry the cause.** `stale<TAB><host><TAB><cmd>
   in <repo> failed (native.prepare): <cause>`, where `<cause>` is the exec
   error (`exit status 1`, or why it could not start), tabs and newlines
   flattened to spaces. `-check`'s warn line and a failed toolchain line
   end in `: <cause>` the same way. The text up to `failed` is unchanged, so
   the wrapper's awk on field 1 being `stale` and anything matching the old
   text still work.
3. **wf's stdout carries only its report lines.** `runIn` sends the
   command's stdout to wf's stderr. The wrapper captures `-prepare`'s
   stdout to find the `stale` lines (`native-tick.sh:596-599`), and today
   the refresh script's own output lands in that capture.
4. **The wrapper tells the session why a host is stale.** The skill asks for
   "which hosts were skipped and why" in the digest
   (`.claude/skills/workflow-native/SKILL.md:23-26`); the prompt's
   `Stale hosts:` sentence now names each host with its cause. The status
   stamp's reason is unchanged.
5. **Each test failure is fixed at its root; nothing is skipped.**
   - T1: `wfAt` reads the pipe in a goroutine while `run` runs and joins it
     after closing the write end, so no output size deadlocks.
   - T2, T4: the fixtures clone their origins by `filepath.ToSlash(path)`,
     which git on Windows accepts and which has the shape of every real
     origin. Neither wf's clone check nor the scripts' origin match is
     widened: they refuse to check, push or tag a repository the clone's
     origin does not name, and accepting backslashes would loosen a push and
     tag guard for a fixture's sake (question a5).
   - T3: `stateGit.change` compares the working file with CRLF line ends
     read as LF. Every queue file wf writes is LF; a CR before a newline in
     the workflow checkout comes only from git's checkout conversion. The
     comparison then agrees with git's own, which applies the same
     conversion (`git status` shows those files clean).
   - T5: `State.Digest` builds its repository-relative paths with
     `path.Join` and reaches the files with `filepath.Join(s.Dir,
     filepath.FromSlash(p))`, as `queue.go` already does for queue files.
   - `check` is not changed: it passes within the default timeout (see
     Problem), and `tools/workflow/check/` is the rules' enforcement path.
     Its wall time is recorded in the native gap so a slide toward the limit
     is seen.
6. **`wf check`'s fast gate keeps its runner.** `checker.command`
   (`check/repos.go:192-210`) runs a profile's `fast_gate` with the same bare
   `exec.Command`, but no profile names a script there (`[make, lint]`,
   `[make, test]`), and `check/` is enforcement (`loop-profile.yaml`
   `rules.paths`). Question a3.

## Questions

### Blocking

None.

### Assumed

- **a1. wf, not the profile (Decision 1).** Proceeding with (A): on Windows,
  wf runs a script through the interpreter its `#!` line names;
  `loop-profile.yaml` unchanged. Options: (A) as stated; (B) edit the
  profile to name `bash` for both windows-hyperv entries, and print the
  cause; (C) both. Recommended (A). Confirm.
- **a2. The `#!` line, not the `.sh` suffix (Decision 1).** Proceeding with
  (A): the interpreter by the base name of the `#!` program on PATH, `env`
  skipped, at most one argument kept; a file with no `#!` line runs as now
  and fails with its cause printed; an interpreter not on PATH is an error
  naming it. Options: (A) as stated; (B) a `.sh` suffix runs as `sh
  <argv...>`; (C) `bash` for every argv[0] that is not an `.exe`.
  Recommended (A). Confirm.
- **a3. The fast gate keeps its runner (Decision 6).** Proceeding with (A):
  `check/repos.go` unchanged; a profile that one day names a script in
  `fast_gate` gets the same treatment in its own process item. Options: (A)
  as stated; (B) put the runner in `check/` and use it in both, an
  enforcement edit the tier-1 enforcement check then runs on. Recommended
  (A). Confirm.
- **a4. Tracked native validation (Validation plan).** Proceeding with (A):
  `blocking: false`, backlog gap `native-prepare-windows-exec-windows`,
  drained by a windows-desktop session on the waiting branch before Jeff's
  merge and on main after it; the merge stays Jeff's (FLOW-08). Options:
  (A) as stated; (B) Jeff runs the cases himself in an attended session
  before he merges, with no backlog entry. Recommended (A). Confirm.
- **a5. The fixtures change, not the guards (Decision 5).** Proceeding with
  (A): the fixtures give their origins as slash paths; wf's clone check,
  `native-push.sh` and `native-tag.sh` are unchanged. Options: (A) as
  stated; (B) the guards also accept a backslash before `o/r` or
  `o/r.git`. Recommended (A): (B) loosens a guard on pushing and tagging,
  a rule FLOW-20 reserves to Jeff. Confirm.
- **a6. CRLF read as LF in `change` (Decision 5, T3).** Proceeding with (A):
  `change` reads CRLF as LF before comparing; the workflow branch gets no
  `.gitattributes`. Options: (A) as stated; (B) a `* -text` or `* text
  eol=lf` `.gitattributes` on the workflow branch, a state step only Jeff
  records (FLOW-03), plus a renormalizing checkout on every machine; (C)
  wf runs its state git with `-c core.autocrlf=false`, which makes the
  already-CRLF files of existing checkouts read as modified. Recommended
  (A). Confirm.
- **a7. The prompt carries the cause (Decision 4).** Proceeding with (A):
  the stale-host sentence names each host's cause; the status stamp's
  reason is unchanged. Options: (A) as stated; (B) only wf's line changes,
  and the session reads the cause from the run log, which an unattended
  session cannot read (backlog native-loop-fixes-windows, 2026-11-26).
  Recommended (A). Confirm.

## Design

### wf native runs scripts on Windows (`cmd/wf/native.go`)

```
interpreter(goos, dir, argv) -> (argv', error)
    if goos != "windows": return argv
    read the first line of dir/argv[0]; not a readable file, or no "#!": return argv
    fields = the line after "#!", split on spaces
    if base(fields[0]) == "env": fields = fields[1:]
    path = LookPath(base(fields[0]))   // not found: "<argv[0]>: its interpreter <name> is not on PATH"
    return [path] + fields[1:2] + argv

runIn(dir, argv) -> error
    argv' = interpreter(runtime.GOOS, dir, argv)
    cmd = exec.Command(argv'...); cmd.Dir = dir
    cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr         // Decision 3
    failure: an error whose text is the cause, one line   // Decision 2
```

`nativePrepare` prints the stale line with `: <cause>`; `installCheck.profile`
appends `: <cause>` to the warn line and to a failed toolchain line. The doc
comment's `stale<TAB><host><TAB><why>` becomes true.

### The wrapper's prompt (`native/native-tick.sh`)

Beside `stale` (field 2 of each stale line), the native assets stage
collects `<host>: <cause>` from fields 2 and 3, and the prompt's sentence
reads `Stale hosts: <hosts> (native.prepare failed: <host>: <cause>; ...);
skip their steps and gaps this run and say why in the digest.` Nothing else
in the wrapper changes.

### The tests and the two code faults they found

- `cmd/wf/main_test.go` `wfAt`: the pipe is read in a goroutine (T1).
- `cmd/wf/native_test.go` `TestNativeCommand`, `native/push_test.go`
  `withClone`, `native/tag_test.go` `newTagRepo`: origins cloned by
  `filepath.ToSlash` (T2, T4).
- `queue/commit.go` `change`: CRLF read as LF (T3), with a test in `queue`
  that commits a file, rewrites it with CRLF ends and gets `none`, and with
  a changed priority line gets `priority`, on every platform.
- `queue/digest.go`: slash paths (T5).
- New in `cmd/wf/native_test.go`: `TestNativeInterpreter`, the table for
  `interpreter` (windows: `#!/usr/bin/env bash`, `#!/bin/sh -e`, no `#!`, a
  missing file, `git`; linux: all unchanged), and `TestNativeScript`, a
  profile whose `native.prepare` is a `#!/bin/sh` script that writes a file
  and another that exits 3: `prepared` for the first, a stale line ending in
  `exit status 3` for the second, on every platform (the kernel runs it on
  Linux and macOS, `interpreter` on Windows). `TestNativeCommand`'s
  expectations gain the cause.

No other repository is reached (`repos` is empty).

### Reach

Every rule, machinery path and configuration key this change reaches:

- Machinery: `tools/workflow/cmd/wf/native.go`, `native_test.go`,
  `main_test.go`; `tools/workflow/queue/commit.go`, `digest.go` and a test
  beside them; `tools/workflow/native/native-tick.sh`, `push_test.go`,
  `tag_test.go`. Not reached: `tools/workflow/check/`, `.claude/`,
  `native-push.sh`, `native-tag.sh`, `native-run.sh`, the installers,
  `tools/tier1/`, `docs/development/`.
- Configuration keys: none. The profile's `native.prepare` and
  `native.check` (PROFILE-01) are read as before; `config.yaml`,
  `hosts.yaml` and `.claude/settings*.json` are unchanged.
- Rules relied on, none changed: LOOP-01 and PROFILE-01 (the profile's
  commands), LOOP-05 (the install check), LOOP-06 (the digest), FLOW-04 and
  FLOW-09 (host steps, a stale host's steps skipped, native validation),
  FLOW-17 (`make test` before a push; the push and tag guards untouched),
  FLOW-03 and FLOW-14 (process item), FLOW-20 (process test), TEST-01 to
  TEST-03, GLOBAL-09 to GLOBAL-11.
- By effect (FLOW-20's reserved rules): the loop takes no step, merge, push,
  tag, filing or decision it could not take before. A windows-hyperv step a
  scheduled run takes after this was always the run's to take (FLOW-04,
  FLOW-09, loop-repository's wrapper); a bug kept it from running. No gate
  of Jeff's, no check that stops the loop, no limit, budget or permission
  and no rule about security, merging, pushing or tags changes: a host whose
  prepare fails is still stale, and the push, tag and clone guards are
  unchanged.

## Program payoff

FLOW-20's bar: the human interactions it removes that decide nothing, per
week, or the program time it saves against its cost.

**What is off today.** Unattended windows-hyperv validation. A scheduled
windows-desktop run is the only unattended path for a `host:windows-hyperv`
step or gap (attended `workflow-native` sessions are Jeff's), and all 11
runs since 2026-11-20 that reached the prepare stage skipped the host
(Problem). The two open windows-hyperv backlog gaps
(`loop-native-lead-windows-wrapper`, `loop-native-lead-cleanup`) sat
through all 11 unworked.

**What the program needs from it.** FLOW-09 makes windows-hyperv blocking
for an item that reaches `driver/hyperv` or the shared driver tree. In the
program's phase table (`componentization.md`, Phases) that is at least S3
(each driver declares its build-link class and passes the suite), K2 (each
VM driver becomes a binary), K3 (the Hyper-V pilot, whose done-when is
"passes native validation there"), K4 and M6's Hyper-V adoption: five
items, each with at least one `f6-validate-windows-hyperv` step, and each
return to Implement adds a run (driver-contract's windows-hyperv step ran
twice). While the host is stale, each of those waits for an attended
session of Jeff's: a step only the human may complete with nothing to
judge, FLOW-20's first kind. Counted: five program items' steps, plus the
two open gaps and the gaps those items file, over the weeks the driver
phases run. At K1's pace (driver-contract and loop-repository took about a
week each), **about one such sitting a week is removed, two in a week with
a return**, each at least 30 minutes of Jeff's (a build, a VM, the
evidence), for the driver phases' duration.

The test half removes another kind: `make test` on Windows hangs ten
minutes and fails (FLOW-17), so every push from windows-desktop (a led
step's branch through `native-push.sh`, an attended fix) either goes out
untested or asks Jeff whether to push anyway, a confirmation with one
answer. T3 also stops a Windows session from leaving duplicate numbers on
origin, which a later session or Jeff has to notice and repair.

**Cost.** One process item: about 120 changed lines of Go, 10 of shell, and
their tests; four steps (x1-design, x2-process-test, x2-implement,
x3-merge) and Jeff's merge; one backlog gap a windows-desktop session
drains in one run.

## Defaults and overrides

- **New default: on Windows, a script runs through its `#!` interpreter.**
  The obvious choice (GLOBAL-09): it is what the same command means on Linux
  and macOS, and the only reading under which the profile's entries work on
  every machine it names. Override, used exclusively (GLOBAL-10): a profile
  command that names its interpreter (`[bash, script]`, `[sh, -c, ...]`)
  has a program as `argv[0]`, and the rule does not apply. No fallback
  (GLOBAL-11): the choice is made from the file's first line before
  anything runs, never by trying the file and then an interpreter; an
  interpreter not on PATH is an error naming it, not a retry with `sh`.
- **New default: `change` reads CRLF as LF.** Obvious: it is how git itself
  compares those files under the machine's `core.autocrlf`. No override; a
  CR wf did not write is not queue content.
- **Kept: a failed prepare stales only its host** (loop-repository's
  Defaults and overrides). How it shows changes: the stale line and the
  session's prompt now say why.
- No other default, override, merge or fallback.

## Cross-driver impact

No driver's code changes. Hyper-V's refresh script runs again where the
wrapper meant it to. The macOS `native.check` entries already name `sh` and
behave as before on every platform.

## Validation plan

- **Tier 0 (TEST-02):** `TestNativeInterpreter` (every platform, GOOS
  given), `TestNativeScript` and the amended `TestNativeCommand`; the new
  `change` test in `queue`; `wfAt`'s goroutine under every `cmd/wf` test;
  `TestStateBeforeRepositories`, `TestCommitPositions`,
  `TestNativePushClone`, `TestNativeTag` and `TestDigestPage` passing on
  Windows with what they assert unchanged.
- **Tier 1:** `make lint` and `make test` in CI on Linux. No build-tagged
  file is added: the Windows branch is a `goos` value, linted everywhere.
- **Tier 2, tracked (FLOW-09, a4), backlog
  `native-prepare-windows-exec-windows`, windows-hyperv on windows-desktop**,
  on the waiting branch: (1) `cd tools/workflow && go test ./... -count=1`
  under Git Bash passes, with each package's time recorded (`check`'s
  against the 10-minute default); (2) `wf native -state .dev/workflow -repo
  . -machine windows-desktop -prepare` prints `prepared<TAB>windows-hyperv`
  for the refresh script; (3) `wf native ... -check` prints `ok` for
  windows-hyperv's `--check`, or a `warn` that ends in its cause. On main
  after the merge: (4) the first scheduled run that reaches the prepare
  stage logs `prepared<TAB>windows-hyperv` and does not skip the host.
- **Deferred gaps:** none beyond that entry.

## Implementation plan

Written after the process test (FLOW-20). Outline, in order:

1. `cmd/wf/main_test.go`: `wfAt` reads concurrently (T1, TEST-01).
2. `queue/commit.go`: `change` reads CRLF as LF, with its test (T3).
3. `queue/digest.go`: slash paths (T5, LOOP-06).
4. The three fixtures: slash origins (T2, T4; the guards unchanged).
5. `cmd/wf/native.go`: `interpreter`, `runIn`, the cause in the stale, warn
   and toolchain lines, the command's stdout to stderr (Decisions 1-3;
   LOOP-05, GLOBAL-10, GLOBAL-11), with `TestNativeInterpreter`,
   `TestNativeScript` and `TestNativeCommand`'s cause.
6. `native/native-tick.sh`: the causes in the prompt (Decision 4).
7. `make lint` and `make test`; push; the PR to `main`; the backlog gap's
   cases on windows-desktop before Jeff's merge.

## Design review

- r1, 2026-11-28: process test passed at b4a863e8 (FLOW-20). Judged by a
  wf-review session that did not write the design (worker
  cloud/20261128T185447Z-b's x2-process-test).
  - **P1, payoff shown.** Checked, not taken on the design's word: 11 of the
    114 run logs in `~/.local/state/buildwarden-native/logs` contain
    "skipping windows-hyperv", the first 20261120T231002Z and the last
    20261127T111001Z, as Problem says; `backlog/native-gaps.yaml` holds both
    windows-hyperv gaps it names (`loop-native-lead-windows-wrapper`,
    `loop-native-lead-cleanup`), each `status: open`; `componentization.md`
    row K3's done-when is native validation, and the Hyper-V pilot (K3)
    and the drivers' build-link classes (S3) are program rows. While the
    host is stale every `host:windows-hyperv` step or gap waits for an
    attended sitting of Jeff's with nothing to judge, FLOW-20's third kind;
    the figure, about one such sitting a week (two with a return), at least
    30 minutes each, through the driver phases, is reached from K1's pace
    and shown. The test half removes the FLOW-17 push confirmation with one
    answer on windows-desktop. Cost: one process item of four steps. Met.
  - **P2, no reserved rule touched.** Read by effect. The paths reached
    (`tools/workflow/cmd/wf/native.go` and its tests,
    `tools/workflow/queue/commit.go`, `digest.go`,
    `tools/workflow/native/native-tick.sh`, `push_test.go`, `tag_test.go`)
    are machinery, none in the profile's `rules.paths`
    (`docs/development/`, `tools/tier1/`, `tools/workflow/check/`,
    `docs/design/TEMPLATE.md`); `rule_changes` is empty; `.claude/`,
    `config.yaml`, `hosts.yaml` and the settings allow lists are untouched,
    so no limit, budget or permission rises. The restored windows-hyperv
    prepare is not new authority: before #130 (480e205c) the wrapper ran
    `tools/relay-vm/hyperv/refresh-cache.sh` itself unattended
    (`native-tick.sh:339` at 480e205c^), and the profile still names that
    command; Decision 1 only makes the command mean on Windows what it
    means on Linux and macOS. A failed prepare still stales its host. The
    push and tag guards (`native-push.sh:75-78`, `native-tag.sh`) and wf's
    clone check are unchanged; only the fixtures' origin spelling changes,
    to a form the guards already accept, and the refusal cases still
    refuse. `stateGit.change` (T3) decides only whether `settle` rewrites a
    renumbered file; it gates nothing of Jeff's and stops no loop, and
    reading CRLF as LF narrows "other" only for a CR-only difference, which
    git itself reports clean. The tests that stop the loop (`make test`)
    keep what they assert; T1 and the fixtures make them deterministic, T3
    and T5 fix the code they found. The prompt change in `native-tick.sh`
    adds the cause to the stale-host sentence and keeps "skip their steps
    and gaps this run". No rule about security, merging, pushing or tags
    changes; `security_boundary: none` holds.
  - **P3.** Agreed on P1 and P2.
  - Notes for Implement, not findings: on Windows `LookPath("bash")` can
    resolve to WSL's `C:\Windows\System32\bash.exe` when Git's `usr/bin`
    is not ahead of it on `PATH`; Tier 2 case (2) should run under the
    scheduled task's `PATH`. `TestNativeInterpreter` could add a `#!` line
    with CRLF ends, as checkouts under `core.autocrlf=true` may carry them.

## Consolidation

Branched from `origin/main` at `2fcb53b0` (#145). By Publish `main` was at
`e4f809fe` (#149), whose two commits (`84173480` and its merge) are empty:
they restore #93's `Tier1-Allow` trailer and change no file. The branch
merged it (a merge commit, no conflicts, no tree change), so nothing landed
to reconcile.

- **FLOW-15 sweep:** loop machinery only. `overview.md` describes the
  product components, not `tools/workflow`, and is unchanged. No
  user-facing surface (`surfaces: []`), so no reference docs (UX-01).
- **Review notes taken:** `TestNativeInterpreter` has a `#!` line with CRLF
  ends; `interpreter`'s comment names the WSL `bash.exe` that a PATH with
  `C:\Windows\System32` first finds, and Tier 2 case (2) runs under the
  scheduled task's PATH.
- **Gates:** `make lint` (GOOS=linux and GOOS=darwin too) and `make test`
  green on Windows at `1d4741f1`; `cd tools/workflow && go test ./...
  -count=1` passes there in 7m26s (`check` 444.9s, about 74% of go test's
  10-minute default: the slide the native gap records).

## Rollback notes

Revert the PR's merge commit on `main`. Nothing on the `workflow` branch
depends on it: no queue schema, stamp or digest format changes. After a
revert, `wf native -prepare` on windows-desktop stales windows-hyperv again
on every run (the fault in Problem), and a Windows `wf commit` replay can
again leave duplicate positions on origin.

## Archive summary

Process item (FLOW-20 process test r1 passed at `b4a863e8`), implemented
2026-11-28 on `feat/native-prepare-windows-exec`, its scope widened on
Jeff's word to the `tools/workflow` tests that failed on Windows.

- **Built.**
  - `cmd/wf/native.go`: on Windows, a profile command whose `argv[0]` is a
    file starting `#!` runs through that line's interpreter, found on PATH
    by base name (`env` skipped, at most one argument kept, CRLF ends
    read); an interpreter not on PATH is an error naming it. The stale,
    `-check` warn and toolchain lines end in `: <cause>`; the command's
    stdout goes to wf's stderr, so `-prepare`'s stdout holds only report
    lines.
  - `native/native-tick.sh`: the prompt's `Stale hosts:` sentence names
    each host with its cause.
  - `queue/commit.go`: `stateGit.change` reads CRLF as LF. This fixes a
    production fault: under `core.autocrlf=true` a replayed `wf commit`
    called every file "other" and pushed duplicate positions;
    `TestCommitPositions` now reproduces it on every platform.
  - `queue/digest.go`: repository-relative paths by `path.Join`.
  - Tests: `wfAt` reads its pipe concurrently (the `cmd/wf` 10-minute hang);
    `TestNativeCommand`, `TestNativePushClone` and `TestNativeTag` clone
    their origins by `filepath.ToSlash`; `TestNativeInterpreter`,
    `TestNativeScript` and `TestChangeReadsCRLFAsLF` added.
- **Decisions taken:** fix wf, not the profile (a1); choose the interpreter
  from the `#!` line, not the `.sh` suffix (a2); `check/`'s fast-gate runner
  unchanged (a3); native validation tracked as backlog
  `native-prepare-windows-exec-windows` (a4); the fixtures change, never the
  push, tag and clone guards (a5); CRLF read as LF in `change`, no
  `.gitattributes` on the workflow branch (a6); the prompt carries the cause
  (a7).
- **Rejected:** `[bash, ...]` in `loop-profile.yaml`; a `.sh` suffix rule or
  `bash` for every non-`.exe`; guards that accept backslash origins; a
  workflow-branch `.gitattributes`, or `-c core.autocrlf=false` on wf's
  state git; a longer `go test` timeout for `check`.
- **For a future design touching `native-prepare`, `windows`, `shebang`,
  `line-endings` or `tests`:** on Windows `os/exec` runs only Win32
  programs, so a profile command naming a script relies on `interpreter`;
  another runner (`check/`'s fast gate, should a profile ever name a script
  there) needs the same treatment. wf code that compares a state
  checkout's bytes with git's must read CRLF as LF, as git does. A test
  fixture's origin is a slash path. `check`'s tests use about 70-74% of go
  test's default timeout on Windows, and CI runs `tools/workflow`'s tests on
  Linux only, so a Windows-only break shows first in windows-desktop's
  `make test`.
