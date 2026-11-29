---
feature: finch-version-starts-vm
status: archived
drivers: [container]     # driver/container only; no other driver tree is reached
seams: []                # the driver contract's wire and requirements are unchanged: the new
                         # setting is a key of the container driver's own under
                         # [driver.container], which the contract allows a driver to declare,
                         # with no flag and no environment variable (DRV-C9)
surfaces: [config, output]
                         # config: [driver.container] start_finch_vm; output: finch's
                         # messages name `finch vm status`, the state and the setting, and a
                         # build prints the VM's start (UX-01)
repos: []                # this repository only
merge_first: []
areas: [driver/container, cli, book, designs]
                         # driver/container: settings.go, runtime.go, command.go and their
                         # tests; cli: cmd/warden/precedence_test.go, a case for the new
                         # config key (warden reads it from the driver's describe, so no
                         # cmd/warden code changes); book: the guide's configuration.md,
                         # drivers.md and cli.md, overview.md's container pseudocode
                         # (FLOW-15); designs: this design
security_boundary: none  # no isolation, relay or ledger code is reached: the change is which
                         # host commands the driver runs to see and start finch's VM
alters_relationships: false
design_review: required  # blocking native validation (macos-finch), a new default and its
                         # override, and assumed questions, flagged ones among them, rule out
                         # skip (FLOW-19)
native_validation:
  - {host: macos-finch, blocking: true, reason: "the defect and the fix are finch's own behaviour on macOS (its version query starts a stopped VM; vm status and vm start); no fake runtime in tier 0 shows what finch prints per state, that vm status leaves the VM stopped, how long a real start takes, or a build on a VM the driver started"}
tier2_gaps: []
rules: [GLOBAL-09, GLOBAL-10, GLOBAL-11, GLOBAL-12, UX-01, UX-03, UX-04, UX-08, UX-09, ORCH-01, TEST-01,
        TEST-02, TEST-04, FLOW-01, FLOW-02, FLOW-06, FLOW-07, FLOW-09, FLOW-12, FLOW-15,
        FLOW-19]
rule_changes: []
concepts: [container-runtime, runtime-detection, runtime-check, finch, finch-vm, finch-vm-start,
           start_finch_vm, doctor, probe]
related: [driver-contract.md, runtime-cli-project-path.md]
---

# The container runtime check starts a stopped finch VM and then reports it as failed

## Problem

driver-contract's Decision 26 (r4, CI repair, Jeff 2026-11-22) made the
container runtime check the runtime's server-version query: `docker version
--format '{{.Server.Version}}'`, the same for `podman`, and `finch version`
bare. Detection gives each candidate 3 s; a named runtime's first engine call
in a build, and `warden doctor`'s check of a named runtime and its re-ask of
each candidate, give it 10 s, and a candidate that answers only in the second
window gets doctor's slow hint. For finch the decision rests on a premise
written from finch's source: "finch's own `version` asks nerdctl in its VM and
fails when the VM is not running" (`versionQuery`'s comment in
`driver/container/runtime.go`).

On finch v1.19.0 that premise does not hold. The macbook's native run of
`driver-contract-runtime-check-finch` on `main` `c52926d`
(host:macos-finch/macbook.20261123T220740Z, log
`native/macos-finch/2026-11-23/runtime-check.log` on the `workflow` branch)
found:

- `finch version` with the VM stopped **starts the VM** and exits 0 once it is
  up, after 11.8 s (`finch info` does the same).
- `warden build --runtime finch` with the VM stopped kills the query at 10 s
  and fails with "container runtime finch is installed but not running
  (`finch version` failed)". The VM finishes starting anyway; the next build
  passes.
- `warden doctor --runtime finch` is blocked the same way after 10 s, and
  `warden doctor` with nothing named after 4.5 s (detection's 3 s, then the
  re-ask cut short); both leave the VM Running.
- No slow hint is seen: the VM's start takes longer than either window.

So the check has a side effect nobody chose (it starts the VM), its error is
wrong after the fact (the runtime it calls "not running" is starting), and its
result depends on how fast the VM boots.

**Jeff's decisions.** 2026-11-23 (attended macbook session, recorded in the
queue item's `source`): the check uses `finch vm status` as its confirmation
that the finch binary works and the VM is available, in place of `finch
version`. 2026-11-28 (design review r1, changes): no attended or unattended
distinction, which violates the principle of least surprise; instead a
configuration setting decides whether a stopped finch VM is started
automatically when found not running, with a documented default of true.
Doctor never starts the VM and reports it stopped with the start hint and the
setting's name. With the setting false, Decision 26 stands. Detection prefers
a runtime already up, and starts finch's VM only when nothing else is up and
the setting is true. Linux finch keeps `finch version`. The start's time
limit is settled again here. This design implements those decisions; its
assumed questions are the details they do not settle.

## Prior art

- **driver-contract** (archived), Decision 26, Behaviour 20, question a28 and
  the **Defaults and overrides** rows on the container runtime: the check,
  its windows (3 s detection, 10 s for a named runtime and doctor's re-ask),
  the slow hint, the "installed but not running" error with the start hint,
  the refusal to try detection in a named runtime's place, and "the probe
  makes no engine call; a named runtime whose engine is down fails at the
  build's first engine call, leaving the output directory". This design
  keeps all of them for docker and podman, and for finch replaces the version
  query with `finch vm status` (macOS, Windows) and adds the start under the
  setting. It keeps Decision 26's placement for finch too, with the setting
  true or false: the probe asks a named finch nothing, and the build's first
  engine call is where a stopped VM is started or refused (Decision 4). It
  corrects Decision 26's premise about `finch version`, which the native run
  disproved.
- **driver-contract**, the Configuration section of
  `specs/driver-contract/v1.md`: a driver declares keys of its own under
  `[driver.<name>]` (`driver/drivercmd.Setting`), read by the kit in the
  contract's precedence; DRV-C9 forbids a driver new environment variables.
  The new key follows `cli` and `relay_image` in `driver/container/settings.go`
  and needs no change to the contract (Decision 3).
- **runtime-cli-project-path** (archived): the supported runtimes and their
  values, unchanged. The detection order (finch, podman, docker) is
  driver-contract's Behaviour 21, unchanged.
- No other design in `docs/design/` has `finch`, `runtime-check`,
  `runtime-detection` or a VM start among its concepts; driver-contract
  already has front-matter (FLOW-12). Nothing in the repository starts a
  runtime's VM or machine today: podman's machine and Docker Desktop are only
  named in start hints, and stay so.

## Decisions

1. **finch's check is `finch vm status`, in place of `finch version`** (Jeff,
   2026-11-23). On macOS and Windows the container driver asks finch `vm
   status` wherever it asked `finch version`: in detection (3 s), in a build's
   first engine call on a named finch, and in doctor (10 s). Its trimmed
   stdout decides: `Running` is up; `Stopped` is down, and the one state that
   can be started (Decision 4); `Nonexistent` is down, with the hint `finch
   vm init`; a failure, a timeout or any other output is down too, and the
   error quotes what finch printed (Decision 5). The status query never
   starts the VM. docker and podman keep their version query. Alternatives:
   - (b) **ask `vm status` first and then `finch version` for a Running VM**,
     so the engine inside is still asked: Jeff's decision puts the status
     query in place of the version query, and a Running VM whose nerdctl does
     not answer fails at the build's first container call with the runtime's
     own error, which is clear enough. Rejected.
   - (c) **lengthen finch's windows** so its version query can finish
     starting the VM: departs from the 3 s and 10 s, and starts the VM
     whatever the setting says. Rejected.
2. **On Linux, finch keeps its version query** (Jeff, r1; a2). Linux finch
   runs without a VM and has no `vm` command, so there the check is `finch
   version` as on `main`, no VM is ever started, and the setting has nothing
   to do. The choice is by the host's platform (`runtime.GOOS`), fixed at
   build time, not a fallback taken when `vm status` fails. Alternative: try
   `vm status` everywhere and fall back to `finch version` when it fails or
   prints an unknown state; a fallback that, on macOS, runs the very query
   that starts the VM. Rejected.
3. **The setting is `[driver.container] start_finch_vm`, a boolean, default
   `true`** (Jeff, r1; the name is a7). It is a key of the container
   driver's own, declared in `driver/container/settings.go` beside `cli` and
   `relay_image` (`Type: drivercmd.Bool`, `Commands: run, doctor`), so it is
   in the driver's `describe`, read by the kit, and its source is printable
   (`Settings.Source`). It has no flag (a `Bool` flag in the kit is a switch
   that can only turn a value on, and the override that matters is `false`)
   and no environment variable (DRV-C9). Set, it is used exclusively
   (GLOBAL-10): `true` starts a stopped finch VM, `false` never does; unset is
   `true`. It applies to finch on macOS and Windows only; docker, podman and
   Linux finch do not read it. Alternatives:
   - (b) **an attended or unattended test** (a controlling terminal, or
     warden's isatty passed in `run`'s request): what r2's predecessor chose;
     Jeff rejected it as surprising (r1). Withdrawn with a1.
   - (c) **a general `start_vm` for every runtime with a VM** (podman's
     machine, Docker Desktop): nothing found them wrong, and starting them is
     a decision of its own. Not chosen; a7 names it.
4. **A stopped finch is started, or refused, at the build's first engine
   call** (Jeff, r1: Decision 26 stands with the setting false; a9 for the
   setting true). For a **named** finch the probe asks nothing, as Decision
   26 says, with the setting true or false. `run` writes the state file as
   today, and its first engine call (`checkEngine`) asks `finch vm status`
   (10 s):
   - `Running`: the build goes on.
   - `Stopped` and the setting `true` (or unset): `run` prints one line on
     the driver's standard error, which `warden` shows: "finch's VM is
     stopped; starting it (finch vm start), as [driver.container]
     start_finch_vm is true (the default)" (or "(in <file>)" when the file
     sets it), runs `finch vm start` with its output on the same stream, and
     asks `vm status` again: `Running` goes on with the build; anything else,
     or `finch vm start` failing, fails it with Decision 5's error and the
     start hint. The VM is left running after the build, as `finch vm start`
     by hand leaves it.
   - `Stopped` and the setting `false`: the build fails with Decision 5's
     error, which names the setting, and the output directory `warden` made
     is left, as after any failed build (Decision 26).
   - `Nonexistent`, unknown or failed: never started (`finch vm init`
     creates a VM, which is setup, not a start); the build fails with
     Decision 5's error.
   A **detected** finch: Decision 7.
   Alternative: (b) **ask in the probe** and start or refuse there, before
   any output directory: the start can outlast the probe's 30 s limit, and
   Decision 26 keeps engine calls out of the probe; Jeff's r1 withdrew a4,
   which proposed it. Rejected.
5. **The messages name `finch vm status`, the state and the setting.**
   - `Stopped`, setting false (a build, or doctor): "container runtime finch
     is installed but its VM is not running (`finch vm status`: Stopped)",
     fix "start its VM: finch vm start; a build starts it itself when
     [driver.container] start_finch_vm is true, and it is false in <file>".
   - `Stopped` after a start that did not bring it up: "container runtime
     finch's VM did not start (`finch vm start` <exit status, or: then
     `finch vm status`: <state>>)", fix "start it by hand and see finch's
     error: finch vm start".
   - `Nonexistent`: "container runtime finch is installed but has no VM
     (`finch vm status`: Nonexistent)", fix "create it: finch vm init".
   - A failed or unknown status: "container runtime finch is installed but
     `finch vm status` failed: <its first line, quoted>", fix "check finch:
     finch vm status".
   A named finch says where it was named, as today (`namedRuntimeFix`).
6. **Doctor never starts the VM** (Jeff, r1; a3). It is the health check
   (UX-04): it asks `finch vm status` (named: 10 s; detected: 3 s, as the
   build does) and reports a stopped VM with the start hint and the setting's
   name. What that report does to doctor's verdict is a8: with the setting
   true, a stopped finch is the runtime a build would use and start, so
   doctor prints `container runtime: finch` and the line "finch's VM is
   stopped; a build starts it ([driver.container] start_finch_vm is true,
   the default); to start it now: finch vm start", and is not blocked; with
   the setting false it is blocked with Decision 5's error, as a build would
   fail. `Nonexistent` or an unknown state blocks it either way. The re-ask
   with 10 s after detection finds none up is not made for finch on macOS and
   Windows when its 3 s `vm status` gave a state: a stopped VM is not slow.
   It is made, once, when that query timed out.
7. **Detection with nothing named prefers a runtime that is up** (Jeff, r1;
   a5). Detection asks finch, podman, docker in order, each 3 s; a stopped
   finch is passed over like any runtime that is down, and the first that is
   up is used. Only when none is up, finch is installed with its VM
   `Stopped`, and the setting is true, is finch the runtime: the probe
   passes, and `run` starts its VM at its first engine call as Decision 4
   does for a named finch. With the setting false, detection's error names
   finch's state and the setting, in the probe, before any output directory,
   as detection's error is today. `clean`, `reap` and `attach` detect or read
   the state file without starting anything, as today.
8. **The start has no time limit of warden's own** (a6, settled again under
   the setting). `finch vm start` runs until it ends: it returns when lima
   reports the VM up or gives up waiting itself, and killing it at a limit of
   ours would leave the VM starting behind an error that calls it not
   running, the defect this design removes. `warden`'s signal handling stops
   the driver, and with it the start, as for any build. The native run
   records how long the start takes and what `finch vm start --help` offers.
   Alternatives: (b) a fixed limit, such as 120 s, killing the start and
   failing; (c) the same with a key to change it. a6 names them.

## Questions

### Blocking

None. Jeff's decisions of 2026-11-23 and of r1 (2026-11-28) settle the
check, the setting and its default, doctor, Decision 26's placement with the
setting false, detection and Linux; the questions below are their details.
a1 and a4 are withdrawn (r1).

### Assumed

- **a2. Linux finch keeps `finch version` (Decision 2).** Proceeding with
  (A): by `runtime.GOOS`, Linux finch is checked with its version query as on
  `main`, never started, and does not read the setting. Options: (A) as
  stated; (B) `vm status` on every host, falling back to `finch version`
  when it fails. Recommended: (A), as Jeff said at r1; confirm.
- **a3. Doctor never starts the VM (Decision 6).** Proceeding with (A), as
  Jeff said at r1: doctor asks `vm status` only. Options: (A) as stated; (B)
  doctor starts it when the setting is true. Recommended: (A); confirm.
- **a5. Detection prefers a runtime that is up (Decision 7).** Proceeding
  with (A), as Jeff said at r1: a stopped finch is started only when no
  runtime is up and the setting is true. Options: (A) as stated; (B) finch
  first means finch: its VM is started even when podman or docker is up; (C)
  detection never starts a VM, only a named finch is started. Recommended:
  (A); confirm.
- **a6. The start has no time limit of warden's own (Decision 8).**
  Proceeding with (A): `finch vm start` runs until it ends, bounded by
  finch's and lima's own wait; a signal to `warden` stops it. Options: (A) as
  stated; (B) a fixed 120 s, a new default with no override, the start
  killed and the build failed; (C) (B) with a key, such as
  `[driver.container] finch_vm_start_timeout`. Recommended: (A): a limit of
  ours that kills the start recreates the defect (a VM left starting, an
  error that says it is not), and a build has no overall limit either.
- **a7. The setting's name and shape (Decision 3).** Proceeding with (A):
  `[driver.container] start_finch_vm = true`, a boolean key of the container
  driver's own, no flag, no environment variable, read by `run` and
  `doctor`. Options: (A) as stated; (B) `[driver.container] finch_vm =
  "start" | "require"`, a string with room for more; (C) a general
  `[driver.container] start_vm` for every runtime with a VM or machine
  (finch now; podman's machine later). Recommended: (A): it says what it does
  and to which runtime, in the style of `cli` and `relay_image`, and the
  kit's `Bool` type takes it as it is. Flagged: Jeff asked for the name to be
  put to him, and it is a new user-facing key (UX-01, UX-03).
- **a8. Doctor is not blocked by a stopped finch while the setting is true
  (Decision 6).** Proceeding with (A): doctor reports the VM stopped, with
  the start hint and the setting's name, prints `ok`, and exits 0, since the
  build it vouches for would start the VM; with the setting false it is
  blocked. Options: (A) as stated; (B) blocked whatever the setting says,
  since the VM is not running now; (C) not blocked, and no line either.
  Recommended: (A): doctor answers "would a build work?", and the line says
  what the build will do first. Flagged: it reads Jeff's r1 "reports it
  stopped", which does not say whether the report blocks.
- **a9. With the setting true, the start is at the build's first engine
  call, not in the probe (Decision 4).** Proceeding with (A): a named finch
  is asked nothing in the probe whatever the setting says, and `run` starts
  it after the state file and output directory exist, so a start that fails
  leaves the output directory, as any failed build does. Options: (A) as
  stated; (B) the probe asks `vm status`, and `run` starts it before writing
  the state file. Recommended: (A): one placement for both values of the
  setting, Decision 26's, and no engine call in the probe.

## Design

The code is in `driver/container`, with one test in `cmd/warden`, and the
rest in the book.

- **`settings.go`.** A third `drivercmd.Setting`: `Name: "start-finch-vm",
  Type: drivercmd.Bool, Key: "driver.container.start_finch_vm", Commands:
  run, doctor, Usage: "start a stopped finch VM for a build (default
  true)"`. No `Flag`, no `Env`. `startFinchVM(set)` reads it: the value when
  set, else `true`, with `set.Source` for the messages.
- **`runtime.go`.** A new `finchVMState(timeout)` runs `finch vm status`
  under a context with `WaitDelay` 1 s, as the version query does, and
  returns `Running`, `Stopped`, `Nonexistent` or "unknown" (a timeout
  apart), with the first line of what finch printed. `runtimeAnswers(name,
  timeout)`, for finch on macOS and Windows, is `finchVMState(timeout) ==
  Running`; elsewhere it is as today. `versionQuery` and `versionCommand`
  stay for docker, podman and Linux finch, and their comment drops the
  disproved premise and says what finch v1.19.0 does. `detect` keeps its
  order and returns, beside the runtime that answered and the installed
  list, finch's VM state when finch was asked. `resolveRuntime` with nothing
  named returns finch when none is up, finch's VM is `Stopped` and
  `startFinchVM` is true (Decision 7); otherwise detection's error, which for
  a stopped finch is Decision 5's. `doctorRuntime` follows Decision 6, and
  skips the 10 s re-ask for a finch whose state is known.
- **`command.go`.** `checkEngine` becomes the first engine call of a named
  or a start-pending detected finch on macOS and Windows: `finchVMState`
  (10 s), then Decision 4's branches; `startFinchVMNow(w)` prints the line,
  runs `finch vm start` with stdout and stderr on the driver's standard
  error, with no deadline of its own but the build's context, and asks the
  state again. `preflight` is unchanged: for a named runtime it checks only
  that it is on `PATH`. `doctor` prints Decision 6's line under `container
  runtime: finch` when the VM is stopped and the setting true. `reap`,
  `clean` and `attach` never start it.
- **`cmd/warden/precedence_test.go`** (area `cli`). `warden` takes the key
  from the container driver's `describe` and reads it from the config file
  in the contract's precedence, as it does `cli` and `relay_image`, so no
  code in `cmd/warden` changes. The table gains a case for
  `[driver.container] start_finch_vm`: default `true`, and the file's
  `start_finch_vm = false` reaching the container driver's `run` (through
  `driverSetting`), so the `config` surface is tested end to end; a
  non-boolean value is refused as for any `Bool` key.
- **Docs (UX-01, FLOW-15).**
  - `docs/book/src/guide/configuration.md`, the config reference: the key
    `start_finch_vm = true` under `[driver.container]` in **Full Reference**,
    with its comment; in **The container runtime**, Detection's finch
    sentence (`finch vm status`, not `finch version`), and in **A runtime
    that is not installed or not running** a paragraph on the start ("a build
    whose runtime is finch starts its stopped VM, says so, and shows finch's
    output; `start_finch_vm = false` turns that off, and the build then fails
    at its first call to finch, as for any runtime that is down") with the
    new example errors; Linux finch is checked with `finch version` and has
    no VM.
  - `docs/book/src/guide/drivers.md`, the container driver's guide: under
    **Choosing the runtime**, that a stopped finch VM is started by a build
    unless `[driver.container] start_finch_vm = false`, that a runtime that
    is already up is chosen over starting finch, and that doctor reports a
    stopped VM without starting it.
  - `docs/book/src/guide/cli.md`, doctor: finch is checked with `finch vm
    status` (macOS, Windows), doctor never starts the VM, and a stopped VM
    with the setting true is reported, not blocking.
  - `docs/book/src/concepts/overview.md`: the container driver's pseudocode
    (detection, probe, build's first engine call with the start, doctor).

The area map has what this needs (`driver/container`, `cli`, `book`,
`designs`); nothing is missing from it. There is no other repository.

**GLOBAL-12.** The change reaches no ledger content, release, digest, key or
verification: it decides which host commands the driver runs to see and
start finch's VM. Nothing is recorded about finch or its VM in the ledger,
and nothing is checked of it beyond its own `vm status` answer.

## Defaults and overrides

- **New default: a build starts a stopped finch VM** (Jeff, r1; Decision 3,
  4). Why obvious: the user asked for a build on finch, or has only finch up
  to be had, and `finch vm start` is what they would type next; the build
  says it is doing so. Override: `[driver.container] start_finch_vm =
  false`, used exclusively: the VM is never started, and the build fails at
  its first engine call with the fix (Decision 26). No flag, no variable
  (Decision 3). Naming another runtime (`--runtime`, `WARDEN_CTR_CLI`,
  `[driver.container] cli`) avoids finch altogether. How the user sees it:
  the line naming the setting and where its value came from, then finch's
  own output. Docker, podman and Linux finch ignore the key; on those it
  changes nothing and prints nothing.
- **Changed: finch's check on macOS and Windows** is `finch vm status` in
  the same windows (3 s, 10 s), in place of `finch version`. The windows and
  the slow hint are unchanged for docker and podman. No override changes:
  `--runtime`, `WARDEN_CTR_CLI` and `[driver.container] cli` are used
  exclusively, and a named runtime is never replaced by detection.
- **Changed: detection with nothing named** may now choose a finch whose VM
  is stopped, when nothing else is up and the setting is true (Decision 7).
  It is not a fallback: detection's order and rule are unchanged ("the first
  that is up"), and the start of the one installed runtime that can be
  started is what the setting asks for; it is reported by the start line.
- **Changed: doctor's report of a stopped finch** (Decision 6, a8): not
  blocking with the setting true, blocking with it false.
- **No time limit on the start** of warden's own (Decision 8, a6); the
  windows of the status queries are unchanged.
- **Fallbacks: none.** Linux finch keeps its version query by platform, not
  as a fallback (Decision 2). A `vm status` that fails or prints an unknown
  state is an error, never followed by `finch version` (which would start
  the VM) or by a start. A start that fails is an error, not retried. The
  fallbacks dropped: a2's option (B), and a1's attended test (r1).

## Cross-driver impact

- **container**: finch's runtime check, the setting and the start, as above.
  docker and podman are unchanged.
- **qemu, vz, hyperv, firecracker**: unaffected; none runs a container
  runtime, and nothing in `driver/` outside `driver/container` is reached.
  The key is the container driver's own, so the other drivers do not read
  it (the contract's per-driver tables).

## Validation plan

- **Tier 0** (`make test`, every platform; TEST-02, TEST-04): the fake finch
  in `driver/container`'s tests answers `vm status` from its fixture
  (Running, Stopped, Nonexistent, an unknown word, a failure, a sleep past
  the deadline) and `vm start` (changes the fixture to Running, leaves it
  Stopped, or fails), and records each call; the setting is set through the
  kit's settings as a config file would. Tests: finch's `version` is never
  run on macOS and Windows; each state's message and fix (Decision 5), the
  setting's name and source in them; the probe makes no call to a named
  finch, with the setting true and false; setting unset or true, a stopped
  named finch: `run` prints the line naming the default, runs `vm start`
  once, asks the state again and goes on, or fails with the start hint when
  the start fails or the state is not Running after it; setting false: `run`
  never runs `vm start` and fails at `checkEngine` with the error naming the
  file; a Nonexistent or unknown finch is never started; detection with
  podman up and finch stopped chooses podman and starts nothing (a5); with
  none up and finch stopped, setting true: the probe passes and `run` starts
  finch; setting false: the probe fails with detection's error naming the
  setting; doctor never runs `vm start`, prints the line and is not blocked
  with the setting true, and is blocked with it false (a8); doctor's re-ask
  skips a finch whose state is known; `TestDoctorAsksEachRuntimeAtMostTwice`
  and the slow-hint tests still pass; `describe` lists the new key;
  `cmd/warden`'s precedence table resolves `[driver.container]
  start_finch_vm` to `true` unset and to the file's `false`; on Linux
  the existing finch version-query tests still pass and the key is not read
  (a2).
- **Tier 1**: unchanged checks; the surface check (UX-03) sees the new key
  in `settings.go` and in `configuration.md`.
- **Tier 2, native**: **macos-finch, blocking** (FLOW-09). Cases, in the
  queue step `f6-validate-macos-finch`, with the setting true (unset) and
  false (`start_finch_vm = false` under `[driver.container]` in a file given
  with `--config`):
  1. VM Running: `finch vm status` prints `Running` (record exit code and
     time); `warden doctor --runtime finch` and `warden doctor` print
     `container runtime: finch` and `ok`; a default build succeeds and its
     ledger verifies.
  2. `finch vm stop`; `finch vm status` prints `Stopped` (exit code, time);
     run three times, the VM is still `Stopped`. Record `finch vm start
     --help`.
  3. Setting true (unset), VM stopped: `time warden build --runtime finch`
     prints the start line naming `[driver.container] start_finch_vm` and
     the default, then finch's output; the VM is `Running`; the build
     succeeds and its ledger verifies. Record the start's duration. Stop the
     VM and repeat with nothing named (`warden build`), recording which other
     runtimes are installed and up; then once more from a shell with no
     controlling terminal (the session's own), with the same result: there
     is no attended distinction.
  4. Setting false, VM stopped: `time warden build --config <file> --runtime
     finch` fails within about 12 s with "its VM is not running (`finch vm
     status`: Stopped)" and the fix naming the setting and the file, leaves
     its output directory, and the VM is still `Stopped`; with nothing named,
     it is refused before any output directory with the same state and
     setting named, and the VM is still `Stopped`.
  5. Doctor, VM stopped: setting true, `warden doctor --runtime finch` and
     `warden doctor` each print `container runtime: finch`, the line naming
     the setting and `finch vm start`, and `ok`, exit 0, within 12 s, and the
     VM is still `Stopped`; setting false, each is blocked with the error
     naming the setting, exit 1 with no `ok`, and the VM is still `Stopped`.
  6. Detection's preference, where podman or docker can be up on the
     machine: with it up and finch stopped, `warden build` with nothing named
     uses it and finch stays `Stopped`. Where neither is installed, record
     that and leave the case to tier 0.
  7. `go test ./driver/container/...` passes on macOS.
  Evidence under `native/macos-finch/<date>/`. `finch vm remove` and `finch
  vm init` are not run (`Nonexistent` is tier 0 only). The VM is left
  Running, as found.
- **Not covered natively, no gap filed**: Windows finch (WSL2) and Linux
  finch. No native host has either; Linux finch's path is today's version
  query, and both are covered by tier 0 on their platforms in CI.

## Implementation plan

Code (`driver/container`; nothing in `driver/` outside it, and no code in
`cmd/warden`, changes: ORCH-01):

1. `driver/container/settings.go`: a third `drivercmd.Setting`,
   `start-finch-vm`, `Type: drivercmd.Bool`, `Key:
   "driver.container.start_finch_vm"`, `Commands: run, doctor`, the Usage
   the **Design** gives, no `Flag`, no `Env`; and `startFinchVM(set)`,
   returning the value when set, else `true`, with `set.Source` for the
   messages ("the default" or "in <file>") (Decision 3; GLOBAL-09,
   GLOBAL-10, UX-03, UX-08).
2. `driver/container/runtime.go`: `finchVMState(timeout)` runs `finch vm
   status` under a context with `WaitDelay` 1 s, as the version query does,
   and returns `Running`, `Stopped`, `Nonexistent`, unknown or a timeout,
   with the first line finch printed; it never starts the VM. The choice of
   check for finch is by `runtime.GOOS` (macOS and Windows: `vm status`;
   Linux: `finch version`), never a fallback (Decisions 1, 2; GLOBAL-11).
3. `driver/container/runtime.go`, rework of Decision 26's finch query
   (FLOW-06): `runtimeAnswers(name, timeout)` for finch on macOS and Windows
   is `finchVMState(timeout) == Running`, else as on `main`;
   `versionQuery` and `versionCommand` stay for docker, podman and Linux
   finch, and `versionQuery`'s comment drops the disproved premise and says
   what finch v1.19.0 does (Decisions 1, 2; GLOBAL-11).
4. `driver/container/runtime.go`: Decision 5's four errors and fixes
   (stopped with the setting false, naming the setting and its source; did
   not start; `Nonexistent` with `finch vm init`; failed or unknown status,
   quoting its first line), a named finch's saying where it was named
   through `namedRuntimeFix` (Decision 5; UX-04, UX-08).
5. `driver/container/runtime.go`: `detect` keeps its order and its 3 s, and
   returns finch's VM state when finch was asked; `resolveRuntime` with
   nothing named returns finch only when none is up, finch is `Stopped` and
   `startFinchVM` is true, marked as a start pending for `run`; with the
   setting false, detection's error is Decision 5's for the stopped finch,
   in the probe. `clean`, `reap` and `attach` detect or read the state file
   without starting anything (Decision 7; GLOBAL-09, GLOBAL-10, GLOBAL-11,
   UX-04).
6. `driver/container/runtime.go`: `doctorRuntime` per Decision 6: `vm
   status` only (named: 10 s; detected: 3 s); a stopped finch with the
   setting true is returned as doctor's runtime with its stopped state;
   with the setting false, Decision 5's error; `Nonexistent` or unknown
   blocks either way; the 10 s re-ask is skipped for a finch whose 3 s
   query gave a state and made once when it timed out (Decision 6, a3, a8;
   UX-04, UX-09).
7. `driver/container/command.go`: `checkEngine` is the first engine call of
   a named finch, and of a detected finch whose start is pending, on macOS
   and Windows: `finchVMState` (10 s), then Decision 4's branches;
   `startFinchVMNow(w)` prints the start line naming the setting and its
   source, runs `finch vm start` with stdout and stderr on the driver's
   standard error under the build's context and no deadline of its own,
   asks the state again, and fails with Decision 5's error when the start
   fails or the state is not `Running`. The VM is left running. docker,
   podman and Linux finch keep today's `checkEngine`; `preflight` is
   unchanged; nothing about finch or its VM reaches the ledger (Decisions 4,
   8, a6, a9; GLOBAL-09, GLOBAL-10, GLOBAL-11, GLOBAL-12, UX-04).
8. `driver/container/command.go`: `doctor` prints Decision 6's line under
   `container runtime: finch` when the VM is stopped and the setting true,
   then `ok` and exit 0; it never runs `vm start`. `reap`, `clean` and
   `attach` never start the VM (Decision 6, a8; UX-04, UX-09).

Tests (tier 0, `make test` on every platform; TEST-01, TEST-02, TEST-04:
deterministic, with the fake's sleep past a test-sized deadline, no real
finch):

9. Tier 0: the fake finch in `driver/container`'s tests answers `vm status`
   from a fixture (Running, Stopped, Nonexistent, an unknown word, a
   failure, a sleep past the deadline) and `vm start` (sets the fixture to
   Running, leaves it Stopped, or fails), records each call, and the setting
   is set through the kit's settings as a config file would set it
   (TEST-01, TEST-02, TEST-04).
10. Tier 0, rework (FLOW-06): the existing finch expectations in
    `runtime_answers_test.go`, `runtime_test.go` and `runtime_named_test.go`
    are updated to `vm status` on macOS and Windows; on Linux the existing
    finch version-query tests still pass and the key is not read (a2)
    (TEST-01, TEST-02).
11. Tier 0, the check and messages: `finch version` is never run on macOS
    and Windows; each state's message and fix, with the setting's name and
    source in them (Decisions 1, 5; UX-04, UX-08, TEST-02).
12. Tier 0, a named finch: the probe makes no call to it, setting true and
    false; setting unset or true and VM stopped: `run` prints the line naming
    the default (or the file), runs `vm start` once, asks the state again
    and goes on, or fails with the start hint when the start fails or the
    state after it is not `Running`; setting false: `run` never runs `vm
    start` and fails at `checkEngine` with the error naming the file; a
    `Nonexistent` or unknown finch is never started (Decisions 4, 8;
    GLOBAL-10, TEST-02).
13. Tier 0, detection: podman up and finch stopped chooses podman and starts
    nothing (a5); none up and finch stopped, setting true: the probe passes
    and `run` starts finch; setting false: the probe fails with detection's
    error naming the setting (Decision 7; GLOBAL-09, TEST-02).
14. Tier 0, doctor: never runs `vm start`; prints the line and is not
    blocked with the setting true, blocked with it false (a8); its re-ask
    skips a finch whose state is known; `TestDoctorAsksEachRuntimeAtMostTwice`
    and the slow-hint tests still pass; `describe` lists the new key
    (Decision 6; UX-04, UX-09, TEST-02).
15. Tier 0, `cmd/warden/precedence_test.go` (area `cli`): a case for
    `[driver.container] start_finch_vm`, resolving to `""` unset (the kit
    gives an unset `Bool` no value; the default `true` is applied in the
    driver, by `startFinchVM`, and tested in `driver/container`) and the
    file's `false` reaching the container driver's `run` through
    `driverSetting`; a non-boolean value is refused as for any `Bool` key
    (GLOBAL-10, UX-08, TEST-02).

Docs (UX-01, FLOW-15):

16. `docs/book/src/guide/configuration.md`: `start_finch_vm = true` with its
    comment under `[driver.container]` in **Full Reference**; in **The
    container runtime**, Detection's finch sentence (`finch vm status`, and
    Linux finch's `finch version` with no VM); in **A runtime that is not
    installed or not running**, the paragraph on the start and the new
    example errors, as the **Design** gives them (UX-01, UX-03).
17. `docs/book/src/guide/drivers.md`, **Choosing the runtime** under
    **Container Driver**: a build starts a stopped finch VM unless
    `start_finch_vm = false`, a runtime already up is chosen over starting
    finch, and doctor reports a stopped VM without starting it (UX-01).
18. `docs/book/src/guide/cli.md`, **warden doctor**: finch is checked with
    `finch vm status` on macOS and Windows, doctor never starts the VM, and a
    stopped VM with the setting true is reported, not blocking (UX-01,
    UX-04).
19. `docs/book/src/concepts/overview.md`, **Container driver** pseudocode:
    detection with finch's state, the probe, the build's first engine call
    with the start, and doctor (FLOW-15).

Gates:

20. Tier 1 (TEST-02): `make lint`'s surface check sees the new key in
    `settings.go` and in `configuration.md` (UX-03); the other tier-1 checks
    are unchanged.
21. `make test`, and `make lint` with `GOOS` linux, darwin and windows, since
    the finch branches are by platform, before each push (TEST-01, FLOW-17).

Native validation is the queue's `f6-validate-macos-finch`, blocking
(FLOW-09), with the cases of **Validation plan**; this plan adds none.

## Design review

- r1, 2026-11-28: changes. Read at e6ef4a7, in the attended session
  (workflow-human).
  Jeff, 2026-11-28 review r1 (changes): drop the attended/unattended
  distinction, which violates the principle of least surprise. Instead a
  configuration setting decides whether a stopped finch VM is started
  automatically when found not running, with a documented default of true
  (GLOBAL-09 to GLOBAL-11: a named default with its override). So a1 and a4
  are withdrawn. Details: doctor never starts the VM and reports it stopped
  with the start hint and the setting's name; with the setting false, a
  build keeps Decision 26: the probe makes no engine call and the build
  fails at its first engine call; detection prefers a runtime that is
  already up and starts finch's VM only when nothing else is up and the
  setting is true. Linux finch keeps finch version (a2 as recommended). The
  start's time limit (a6) is for Design to settle again under the setting.
  - sitting: 18:37-18:52 UTC, asks: 6
  - f1-design-r2 (2026-11-28), what the finding changed: the attended test
    (old Decision 3, a1) and the probe's refusal (old a4) are gone; the
    setting `[driver.container] start_finch_vm`, default true, is Decision 3
    (its name a7); the start and the refusal are both at the build's first
    engine call, Decision 26's placement (Decision 4, a9); doctor's verdict
    under the setting is a8 (flagged); the start's time limit is settled
    again as none of warden's own (Decision 8, a6); the Validation plan's
    native cases cover the setting true and false; the docs add the config
    reference and the container driver guide.
  - f1-design-r2, second attempt (2026-11-28): the done-when check found
    the `config` surface implies area `cli`; `cli` is declared, with the
    precedence test it covers (**Design**, Implementation plan step 4).
    Re-checked against `main`'s rules, GLOBAL-12 among them (no finding:
    **Design**) and GLOBAL-09 to GLOBAL-11 (**Defaults and overrides**
    unchanged). The Questions are as they stood: a7 and a8 flagged; a2, a3
    and a5 to confirm; a6 and a9 for Jeff to decide.
- r2, 2026-11-28: approved at c09989b, read at c09989b. Jeff re-reviewed
  r1's delta in the attended session (workflow-human): the setting in place
  of the attended test, its placement, doctor's verdict, the start's limit.
  - a7 (A): `[driver.container] start_finch_vm`, a boolean, default true.
  - a8 (A): doctor reports a stopped finch and is not blocked with the
    setting true; blocked with it false.
  - a6 (A): no time limit of warden's own on `finch vm start`.
  - a9 (A): the start is at the build's first engine call.
  - a2, a3, a5 (A), confirmed (batch).
  - Nothing was folded in.
  - sitting: 2026-11-28, asks: 6 (1 a batch covering a2, a3 and a5)

## Consolidation

Publish, 2026-11-29 (FLOW-10, FLOW-15), on the branch after `415a539`
(`f6-merge-main`, which merged `origin/main` at `09d5fa0`). Forked from
`main` at `2fcb53b`.

- **What landed on `main` since the fork.** Four pull requests: #149
  (`fix/http-body-trailer`), #150 (`release-gate-squash-trailers`), #151
  (`reference-implementation`, GLOBAL-12) and #152
  (`native-prepare-windows-exec`): 28 files in `.claude/`, `.github/`,
  `docs/development/`, `docs/design/`, `AGENTS.md`, `CONTRIBUTING.md` and
  `tools/workflow/`, none in this branch's paths; the merge was clean.
  GLOBAL-12, checked against this branch: nothing about finch, its VM or
  the setting reaches signed ledger content, a release or verification;
  the start line and finch's output go to the driver's standard error
  only. No other change bears on the container driver.
- **Review's departures, carried in** (f4-review report at `f7f0dc8`):
  - Plan step 15's wording: the precedence test's unset row expects `""`,
    since the kit gives an unset `Bool` no value; the default `true` is
    `startFinchVM`'s, in the driver, and tested there. Step 15 now says so.
  - Accepted as they are, wording only: the start line carries the
    `[warden] ` prefix every driver progress line has (Decision 4's text
    follows it; `configuration.md` shows it); detection's error with finch
    stopped and the setting false adds "; also installed, not running:
    <others>", keeping what `main`'s detection error named; `reap` and
    `clean` name `finch vm status` in their not-running error on macOS and
    Windows, the check Decision 1 made theirs.
  - The SHOULD (UX-04, `runtime.go` `doctorDetect`): a detected finch whose
    3 s `finch vm status` timed out and whose 10 s re-ask then said
    `Stopped`, with `start_finch_vm` true, made doctor print `ok`, though a
    build that names nothing passes that finch over (its 3 s query times
    out there too). Fixed in code, within plan step 6: Decision 6 makes the
    re-ask once when the query timed out and says nothing of the verdict
    after it; Decision 26's rule is that a runtime only the re-ask hears is
    one builds skip, blocked with the fix to name it. A `Stopped` from the
    re-ask with the setting true is now that case (`stoppedSlowly`: "container
    runtime finch answered `finch vm status` (Stopped) after more than 3 s,
    so builds skip it", fix naming finch at each level, "a build that names
    it starts its VM"); `Running` from the re-ask keeps `answeredSlowly`;
    `Stopped` with the setting false keeps Decision 5's error naming the
    setting. Tier-0 `TestDoctorBlocksAFinchStoppedOnlyOnTheReask` (a fake
    whose first `vm status` hangs and whose second says `Stopped`; setting
    unset, true and false) fails before the fix and passes after it.
    `configuration.md` (**finch's VM**, with the error), `cli.md` (**warden
    doctor**) and `overview.md`'s container pseudocode say so. No approved
    decision changes; nothing goes back to Design.
- **Terminology and wording.** The design, the guide and the code use the
  same words: `finch vm status` and its states `Running`, `Stopped`,
  `Nonexistent`; "start_finch_vm is true (the default)" or "(in <file>)";
  "builds skip it" for a runtime only doctor's re-ask hears. No term
  differs from `driver-contract`'s (Decision 26's probe, first engine
  call, slow hint).
- **FLOW-15 sweep.**
  - `make deadcode`: 63 unreachable functions, the same list before and
    after this pass; none in `driver/container`; the one in `cmd/warden`
    (`fakeSession.close`, `buildseq_test.go`) is `main`'s and untouched
    here.
  - Duplication: the "name it" fix that `answeredSlowly` built is now
    `nameItFix`, shared with `stoppedSlowly`. The new test reuses
    `installFinch`, `shortTimeouts`, `newRuntimeTest`, `finchSettingFile`
    and `callContainer`; the fake's one-off hang is a fixture state
    (`vmHangsOnce`) beside `vmHangs`.
  - `docs/book/src/concepts/overview.md`: the container driver's doctor
    pseudocode gives the re-ask's verdict for finch (above); the rest was
    updated by plan step 19.
- **Seams.** `seams: []`; the driver contract's wire is unchanged (the key
  is the driver's own, DRV-C9), so no **Specification changes** section
  (LOOP-02).
- **Rules proposed:** none. **Follow-ups filed:** none. **Regressions
  `main` already has:** none found.
- **`dist/wf check`**, its trial-merge lines: it printed none (no other
  item's branch to trial-merge); its merge line:

  ```
  ok   current main merged: origin/main is an ancestor of feat/finch-version-starts-vm
  ```

- **Gates:** `make test` and `make lint` pass on the consolidation commits;
  `golangci-lint` on `driver/container` and `cmd/warden` with `GOOS`
  darwin and windows: 0 issues; tier 1's one hint is BOOT-07 on
  `container.go`, dismissed at review (not a model change).

## Rollback notes

None.

## Archive summary

Filed 2026-11-23 from the macbook's native run of driver-contract's
`runtime-check-finch` on `main` `c52926d`. Designed 2026-11-28: review r1
(changes) dropped the first draft's attended/unattended test for a
configuration setting; r2 approved at `c09989b` (Jeff). Planned (21 steps)
and implemented 2026-11-29; tier 2 at `f7f0dc8d3e10`: 0 MUST, 0
MUST-review, 1 SHOULD (UX-04), fixed in consolidation at `3856832`.
`main` moved once since the fork (#149 to #152, merged clean at
`415a539`). Native validation on macos-finch passed on `8df453a`
(cases 1 to 5 and 7; case 6 left to tier 0, with no podman or docker on
the macbook). Published 2026-11-29 (FLOW-12).

- **The defect.** driver-contract's Decision 26 checked finch with `finch
  version`, on the premise that it fails with the VM stopped. On finch
  v1.19.0 it starts the VM and exits 0 after about 12 s, so a build or
  doctor killed it at 10 s, called finch "not running" and left the VM
  starting.
- **Built** (`driver/container`; a precedence case in `cmd/warden`; the
  book). On macOS and Windows finch's check is `finch vm status` (3 s in
  detection, 10 s at a named finch's first engine call and in doctor):
  `Running` is up; `Stopped` can be started; `Nonexistent`, a failure, a
  timeout or another output is down, with the error quoting finch. It never
  starts the VM. Linux finch, docker and podman keep their version query
  (by `runtime.GOOS`, not a fallback). The new key `[driver.container]
  start_finch_vm` (`settings.go`, `drivercmd.Bool`, no flag, no
  environment variable, default `true` applied by `startFinchVM`) decides
  whether a build starts a stopped VM: at the build's first engine call
  (`checkEngine`, `command.go`), never in the probe, with a `[warden]` line
  naming the setting and its source, `finch vm start`'s output on the
  driver's standard error, no time limit of warden's own, and a re-ask of
  `vm status` after. With the setting false the build fails there with the
  fix naming the setting and the file. Detection with nothing named
  prefers a runtime that is up, and takes a stopped finch only when none is
  up and the setting is true. Doctor never starts the VM: a stopped finch is
  reported, not blocking, with the setting true; blocking with it false. A
  finch whose 3 s query timed out and whose 10 s re-ask then says `Stopped`
  is one builds skip, so doctor blocks it with the "name it" fix
  (`stoppedSlowly`, sharing `nameItFix` with `answeredSlowly`). `clean`,
  `reap` and `attach` start nothing. `container.go` gains only the private
  `startFinchVM` field on `runner` (tier 1's BOOT-07 hint, dismissed: not a
  bootstrap model change).
- **Decisions rejected.** Asking `vm status` then `finch version` for a
  Running VM; lengthening finch's windows; trying `vm status` everywhere
  with a `finch version` fallback (it starts the VM); an attended test
  (a controlling terminal), withdrawn at r1 as surprising; a general
  `start_vm` for podman's machine and Docker Desktop (not chosen; nothing
  found them wrong); starting or refusing in the probe (the start can
  outlast its 30 s, and Decision 26 keeps engine calls out of it); a fixed
  or configurable limit on `finch vm start`.
- **For a future design touching these concepts.** `finch version` and
  `finch info` start a stopped VM on macOS; no check may run them there.
  The only state warden starts is `Stopped`; `finch vm init` is setup and
  never run. A runtime only doctor's 10 s re-ask hears is one builds skip,
  whatever it answers. `start_finch_vm` is read only for finch on macOS and
  Windows; a general VM-start setting for other runtimes would be a
  decision of its own (Decision 3's alternative c). The tooling's own
  `install-macos.sh check` still runs `finch info`; that is
  `install-check-finch-vm-stopped`, filed separately, not this item's.
