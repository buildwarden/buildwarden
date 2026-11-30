---
feature: native-wrapper-api-key-auth
status: archived
drivers: []              # no driver code changes: the wrapper that starts the native session changes
seams: []                # no claim, collector, executor, ledger or driver-contract change
surfaces: []             # native-tick.sh and install-macos.sh are loop machinery, not the product's CLI
repos: []                # only buildwarden/buildwarden
merge_first: []
areas: [loop, designs]   # loop: tools/workflow/native/ (native-tick.sh, install-macos.sh,
                         # settings.native.json, native_test.go) and
                         # .claude/skills/workflow-native/SKILL.md; designs: this design
security_boundary: none  # GLOBAL-06's boundaries are a build's host, environment and relay; none is
                         # reached. The change is how the loop's own agent authenticates on Jeff's
                         # Mac, a credential of the loop's, handled under Design: The key's handling
alters_relationships: false  # the wrapper keeps its role (LOOP-05, FLOW-09); claude gets a credential
design_review: required  # FLOW-20: a doubt on P2, read by effect: a long-lived credential handed to
                         # unattended sessions (FLOW-18, a rule about security) and API billing in place
                         # of the subscription (the loop's spend). See Design: Reach
native_validation:
  - {host: macos-any, blocking: true, reason: "The keychain read runs only on Darwin and only under launchd does the scheduled run fail today; whether security(1) can read the item from a launchd job, without a dialog, and whether claude -p authenticates with the key and no OAuth login, are behaviours only the macbook shows. Step x3-validate-macos-any, attended, before Jeff's merge."}
  - {host: windows-any, blocking: false, reason: "Windows is not changed (a1): under Git Bash the wrapper's new code runs only its non-Darwin branch, which leaves claude's own login as today and logs one line; the next scheduled Windows run after the merge shows it (backlog native-wrapper-api-key-auth-windows)."}
tier2_gaps:
  - "macos-any: the first scheduled launchd run after the merge authenticates with the key from the login keychain (backlog native-wrapper-api-key-auth-macbook)"
  - "windows-any: the first scheduled Windows run after the merge starts claude with its own login, as before, and logs the auth line (backlog native-wrapper-api-key-auth-windows)"
rules: [FLOW-03, FLOW-04, FLOW-09, FLOW-14, FLOW-17, FLOW-18, FLOW-19, FLOW-20, LOOP-05, LOOP-09, GLOBAL-09, GLOBAL-10, GLOBAL-11, GLOBAL-12, UX-04, TEST-01, TEST-02, TEST-03]
rule_changes: []         # no rule wording or enforcement change; tools/workflow/check/ untouched
concepts: [native-session, scheduled-sessions, launchd, claude-auth, api-key, keychain, credential, oauth, install-check, secrets]
related: [native-host-loop.md, native-loop-fixes.md, native-loop-followups.md, install-check-finch-vm-stopped.md, loop-native-lead.md]
---

# The macOS native wrapper authenticates claude with an API key from the login keychain

## Problem

The macbook's scheduled native session (`native-tick.sh`, started by
launchd at 04:40 local) failed at claude's login on two nights running:

- `native/macos-any/2026-11-29/nightly-20261129T124005Z.log` and
  `native/macos-any/2026-11-30/nightly-20261130T124005Z.log` on the
  `workflow` branch: `Failed to authenticate: OAuth session expired and
  could not be refreshed`, `claude exited 1`, status `failed` ("session
  ended unfinished: no digest file on origin/workflow; claude exited 1").
- Jeff, attended on 2026-11-30 (the item's `source`): from a shell with
  `ANTHROPIC_API_KEY` unset, as under launchd, `claude -p` authenticates
  only after an interactive session has refreshed the login held in the
  keychain. The attended run `20261130T190152Z` then worked
  (`digest/2026-11-30/20261130T190152Z-host-macbook.md`, which lists "a
  long-lived credential for the launchd job" under Blocked on Jeff).

So an unattended run fails whenever the stored OAuth token expired since
Jeff last used claude interactively on the Mac, and only Jeff can recover
it. The 11-29 and 11-30 failures followed three days without a run that
reached claude (11-26 idle, 11-27 and 11-28 on battery).

**Jeff's direction** (the item's `source`, 2026-11-30): an API key, not a
long-lived setup-token. `native-tick.sh` exports `ANTHROPIC_API_KEY` to the
claude it starts, read at run time from the macOS login keychain (a generic
password Jeff adds with `security add-generic-password`); the key is never
written to the plist, the checkout, the workflow branch, a log or a prompt;
`install-macos.sh check` reports whether the item exists (never its value)
and warns when it is missing; the wrapper stops with a clear reason when it
cannot read it. Left to the design: whether Windows needs the same, and
whether a missing key falls back to the OAuth login.

## Prior art

- **native-host-loop** (archived): the scheduled per-machine session, its
  wrapper and its launchd job. This design keeps the wrapper's shape: one
  `claude -p` per run, after the gate, with a fixed one-line reason on
  every stop.
- **native-loop-followups** and **native-loop-fixes** (archived): the
  status file (`native/status/<machine>.yaml`, a one-line reason, no logs,
  FLOW-18), `stop`/`skip`, fix 10 (no pipe into `grep -q` under
  `pipefail`, `TestNoPipeIntoGrepQ`), and the PATH launchd needs. Kept.
- **install-check-finch-vm-stopped** (archived): the install check's
  `ok`/`warn`/`FAIL` shape, `install` refusing only on a FAIL, the
  sourced-or-run guard that lets a test call one check, and the fake-on-PATH
  test style (`TestInstallMacosFinch`). This design adds a check and its
  test the same way.
- **loop-native-lead** (archived): `settings.native.json`'s deny list is the
  native session's permission boundary; this design adds denies only.
- FLOW-18: "a session does not handle secrets in its prompts". The key is
  never in a prompt; Design: The key's handling says where else it can and
  cannot reach.
- No design in `docs/design/` has `claude-auth`, `api-key` or `keychain`
  among its concepts; none has dealt with the loop's own credentials.

## Decisions

1. **On macOS the wrapper reads an API key from the login keychain and gives
   it to the claude it starts, as `ANTHROPIC_API_KEY`** (Jeff). It reads the
   key once, right before claude starts (after the gate, so an idle night
   reads nothing), with `security find-generic-password -s <service> -a
   <account> -w`, into a shell variable that is never exported; it passes it
   as an environment assignment on the claude command alone, then unsets
   the variable.
   - *Rejected: a long-lived `claude setup-token` OAuth token* (Jeff's
     choice; the item's `source`).
   - *Rejected: Claude Code's `apiKeyHelper` setting* (a script claude runs
     for the key, so the key is in no process environment). The wrapper's
     settings file `settings.native.json` is shared with Windows, where the
     helper would find no keychain and would replace claude's working login
     there; a per-platform settings file duplicates the permission lists;
     and the helper is a script under `tools/workflow/`, which the session's
     `Bash(tools/workflow/*)` allow rule lets it run and print. Question a3.
2. **No fallback to the OAuth login.** A key the wrapper cannot read stops
   the run before claude starts, with a reason that names the item and the
   fix (GLOBAL-11, UX-04). Question a2.
3. **Windows is not changed.** Question a1.
4. **The install check reads the item into `/dev/null`**: present and
   readable by `security` without a dialog is `ok`; otherwise a `warn` that
   names the fix. The value is never printed. Question a5.
5. **The native session's settings deny reading keychain secrets**, and the
   skill tells an unattended session not to print its environment. Both are
   narrowings. Question a6.

## Questions

### Blocking

None.

### Assumed

- **a1. Windows keeps claude's own login (Decision 3).** Proceeding with
  (A): the wrapper's key read runs only when `uname -s` is `Darwin`;
  elsewhere it does nothing about authentication, as today, and logs
  `auth: claude's own login (not macOS)`. `install-windows.ps1` is
  unchanged. Options: (A) as stated; (B) the same for Windows, the key read
  from the Windows Credential Manager and passed into Git Bash (`cmdkey`
  cannot print a stored secret, so this needs a PowerShell module or
  P/Invoke); (C) one cross-platform
  source, a key file under `$BW_STATE_DIR` readable only by Jeff.
  Recommended (A): no Windows run has failed at login. Its status history
  (`native/status/windows-desktop.yaml`, 2026-11-20 to 2026-11-29) shows
  unattended sessions working after gaps of up to two and a half days
  (11-22T11:10Z to 11-24T23:10Z) with no auth failure; the one failed run
  (11-28T21:24Z) is "session ended unfinished", fixed by the next. Claude
  Code on Windows keeps its login in a file under the user's profile
  (`.claude/.credentials.json`), which the scheduled session refreshes in
  place, where on macOS it is in the login keychain, whose refresh the
  launchd run could not complete. (B) adds a module or P/Invoke
  to the loop's Windows setup for a failure not seen, and (C) puts a
  long-lived key in a plain file, which Jeff's direction avoids. A Windows
  failure at login is its own item. Confirm.
- **a2. A missing or unreadable key stops the run; no fallback (Decision
  2).** Proceeding with (A): `stop "cannot read the Anthropic API key from
  the login keychain (service <s>, account <a>; security exit <n>): add it
  with security add-generic-password -s <s> -a <a> -w"`, outcome `failed`,
  before claude starts and after the gate (an idle night needs no key).
  Options: (A) as stated; (B) a named fallback: start claude with its own
  login and say so in the reason; (C) no key read at all when the item is
  absent, as if not configured. Recommended (A): (B) is the path that
  failed on 11-29 and 11-30 and fails again whenever the token expired, so
  it would hide a missing key behind a failure that names OAuth, and it
  bills the run to whichever account happens to work (GLOBAL-11: predictable
  over resilient). (C) is (B) without the name. Jeff's direction says the
  wrapper stops. Confirm.
- **a3. Flagged: the key reaches the session's subprocesses (Decision 1; a
  credential handled by unattended sessions, FLOW-18).** Proceeding with
  (A), Jeff's proposal: the key is in claude's environment, so every process
  the session starts inherits it (the Bash tool's commands, Entire's hooks,
  builds and tests). It is never in a prompt, an argument, a file the
  wrapper writes, the plist, the status file or the run log; Decision 5
  narrows how a session could print it. Options: (A) as stated; (B)
  `apiKeyHelper` (Decision 1, rejected): in no environment, but it changes
  the settings file Windows shares and is a script the session may run; (C)
  (A) plus `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB=1`, Claude Code's switch that
  strips its credentials from subprocess environments. Its strings in
  claude 2.1.332 tie it to the subprocess sandbox (on Linux it requires
  bubblewrap and "subprocess isolation"), which the native session does not
  run today, so it changes how every native command runs, not only the
  key. Recommended (A): it is Jeff's direction, and the exposure is a
  session that prints its own environment, which Decision 5 denies where a
  rule can and the skill forbids; a key that leaks into a transcript goes
  only to the private sessions repository (FLOW-18) and is revoked at the
  Anthropic console. (C) is a follow-up item once the scrub is checked on
  macOS without the sandbox. Confirm.
- **a4. The keychain item's names (Defaults and overrides).** Proceeding
  with (A): service `com.buildwarden.native-tick` (the launchd job's label),
  account `anthropic-api-key`; `BW_KEYCHAIN_SERVICE` and
  `BW_KEYCHAIN_ACCOUNT` override each, used exclusively; `install-macos.sh
  install` writes either into the plist's `EnvironmentVariables` when it is
  set at install time, so launchd's run reads the same item as the check.
  Options: (A) as stated; (B) account `$USER`, the usual convention, which
  ties the item to the login name; (C) no override. Recommended (A): the
  label names what the item is for in Keychain Access, the account names
  what it holds, and an override covers a second checkout or a renamed
  item without a code change (GLOBAL-09, GLOBAL-10). Confirm.
- **a5. Flagged: the install check reads the value into `/dev/null`
  (Decision 4; departs from the wording of Jeff's direction, "reports
  whether that keychain item exists").** Proceeding with (A): `security
  find-generic-password -s <s> -a <a> -w >/dev/null 2>&1`: success is `ok
  "API key in the login keychain (service <s>, account <a>)"`; failure is
  `warn` naming the fix, and `install` is not refused (a warn). Options:
  (A) as stated; (B) existence only, without `-w`, as worded. Recommended
  (A): an item that exists but whose access list does not include
  `security` (made in Keychain Access, say) passes (B) and then raises a
  keychain dialog at the scheduled run, which no one answers at 04:40;
  (A) raises that dialog during the attended check, where Jeff can allow it.
  The value goes to `/dev/null` and is in no variable, line or file. A warn
  and not a FAIL keeps Jeff's direction. Confirm.
- **a6. The session may not read keychain secrets or print its
  environment (Decision 5).** Proceeding with (A): `settings.native.json`
  denies `Bash(security find-generic-password:*)`,
  `Bash(security find-internet-password:*)`, `Bash(security
  dump-keychain:*)`, `Bash(printenv:*)` and `Bash(env)` (bare `env`, which
  prints; `env VAR=x cmd` stays allowed as its own shape); the
  workflow-native skill's **Never (unattended)** gains "never print the
  environment or a credential: the wrapper's API key is in it (FLOW-18)".
  Options: (A) as stated; (B) the skill line only; (C) nothing. Recommended
  (A): deny rules are shape checks, not a sandbox (native-allowlist-scratch
  -tools), but they stop the plain forms, and every entry narrows what the
  loop may do. No native step uses `security` from the session's shell
  (the repository's `security` calls run inside build guests). Confirm.
- **a7. An `ANTHROPIC_API_KEY` already in the wrapper's environment is used
  as given (Defaults and overrides).** Proceeding with (A): set and not
  empty, it is passed to claude as it is and the keychain is not read; the
  log says `auth: ANTHROPIC_API_KEY from the environment`. launchd never
  sets it (the plist names no such variable); a manual `BW_FORCE=1` run
  from a shell that exports it does. Options: (A) as stated; (B) the
  keychain always, and a set variable overwritten. Recommended (A):
  claude would use an inherited key anyway, so (B) would only make a value
  the person provided silently lose (GLOBAL-10). Confirm.
- **a8. Native validation: blocking on macos-any, attended (Validation
  plan).** Proceeding with (A): a step `x3-validate-macos-any`
  (`host:macos-any`), offered once Implement has opened the PR, run from a
  branch worktree with Jeff present (he adds the keychain item first),
  before his merge; plus two tracked gaps for the first scheduled runs on
  main after the merge, one per machine. Options: (A) as stated; (B)
  tracked only, the first scheduled run after the merge the only check;
  (C) a lead on `host:macos-any` from Implement. Recommended (A): the
  failure is launchd's and macOS's alone (FLOW-09's blocking test: behaviour
  only that host exercises), and a merge that fails the same way would
  cost another night and another attended recovery; the wrapper resets its
  checkout to main, so the branch is validated by running its pieces under
  a one-shot launchd job, not the wrapper. (C) makes the whole
  implementation the macbook's for a change CI can test with fakes.
  Confirm.

## Design

### `tools/workflow/native/native-tick.sh`

A function, `api_key`, beside the others; its caller, right after `command
-v claude` and before `stage="claude"`:

```
api_key()                                   # sets key; never echoes it
    if ANTHROPIC_API_KEY is set and not empty:      # a7, an override
        key = $ANTHROPIC_API_KEY
        echo "auth: ANTHROPIC_API_KEY from the environment"; return 0
    if uname -s != Darwin:                          # a1
        key = ""; echo "auth: claude's own login (not macOS)"; return 0
    svc = ${BW_KEYCHAIN_SERVICE:-com.buildwarden.native-tick}
    acct = ${BW_KEYCHAIN_ACCOUNT:-anthropic-api-key}
    key = $(security find-generic-password -s "$svc" -a "$acct" -w </dev/null 2>/dev/null)
    rc = $?
    if rc != 0 or key is empty:
        stop "cannot read the Anthropic API key from the login keychain (service $svc,
              account $acct; security exit $rc): add it with
              security add-generic-password -s $svc -a $acct -w"      # one line; a2
    echo "auth: API key from the login keychain (service $svc, account $acct)"

stage="auth"
api_key
stage="claude"
...
if key is not empty:
    ANTHROPIC_API_KEY="$key" BW_NATIVE_SESSION="$machine.$run" claude -p "..." ...
else:
    BW_NATIVE_SESSION="$machine.$run" claude -p "..." ...      # as today
rc=$?
unset key
```

`security`'s stdout is captured, its stderr discarded (an error line names
no value, but the reason already names the item and the exit code); stdin
is `/dev/null`, so it cannot wait on a terminal. The captured value has
`security -w`'s trailing newline stripped by `$(...)`. The script never
runs with `set -x` (it does not today; the implementation keeps it so and
a test asserts it). The prompt text is unchanged: it never names the key.
The key is in no argument (an environment assignment on the command is not
in `ps`'s argument list; `ps -E`/`eww` shows it to Jeff's own user and to
root, who can read the keychain item anyway). The header's environment list
gains `BW_KEYCHAIN_SERVICE`, `BW_KEYCHAIN_ACCOUNT` and `ANTHROPIC_API_KEY`
(a7), and a paragraph on how the run authenticates on macOS and elsewhere.

### `tools/workflow/native/install-macos.sh`

`check` gains, after the `claude auth status` lines (kept: an attended
claude on the Mac still uses the login):

```
api_key_check()
    svc, acct as in native-tick.sh (same defaults, same overrides)
    if security find-generic-password -s "$svc" -a "$acct" -w >/dev/null 2>&1 </dev/null:
        ok "API key in the login keychain (service $svc, account $acct)"
    else:
        warn "no readable API key in the login keychain (service $svc, account $acct):
              scheduled runs stop before claude starts; add it with
              security add-generic-password -s $svc -a $acct -w"
```

`install` writes, when `BW_KEYCHAIN_SERVICE` or `BW_KEYCHAIN_ACCOUNT` is set
in its environment, an `EnvironmentVariables` dict into the plist holding
those set (names of a keychain item, not secrets); unset, the plist is as
today. It writes `ANTHROPIC_API_KEY` never, whatever its environment holds.
The `install` message gains the `security add-generic-password` line when
the check warned. `-w` last makes `security` prompt for the value twice, so
it is in no shell history and no process argument.

### `tools/workflow/native/settings.native.json` and the skill

Deny entries of a6. `.claude/skills/workflow-native/SKILL.md` **Never
(unattended)**: the line of a6.

### The test (`tools/workflow/native/native_test.go`)

`TestNativeTickAPIKey` extracts `api_key` from `native-tick.sh` by its
`^api_key\(\) \{ ... ^\}` span (as `TestNativeTickTagsDue` extracts
`tags_due`), with `stop` defined by the harness to print its reason and
exit 1, and runs it under bash with `PATH` holding only a fake `security`
(and a fake `uname`, so Linux CI can exercise the Darwin branch). The fake
records its arguments and, per case, prints a known test value
(`sk-ant-test-not-a-key`) and exits 0, or exits 44 with an error on stderr.
Cases:

1. Darwin, item present: `key` is the test value; the printed line names
   the service and account and does not contain the value; the fake was
   called with `find-generic-password -s com.buildwarden.native-tick -a
   anthropic-api-key -w`.
2. Darwin, overrides set: the fake was called with the override names.
3. Darwin, item missing (exit 44): exit 1, the reason names the service,
   account, `security exit 44` and `security add-generic-password`, and is
   one line.
4. Darwin, fake prints nothing and exits 0: stopped as in 3.
5. Not Darwin: `key` empty, the fake not called, the line says claude's own
   login.
6. `ANTHROPIC_API_KEY` set: `key` is it, the fake not called.

`TestInstallMacosAPIKey` sources `install-macos.sh` (the guard exists) and
runs `api_key_check` against the same fake: present is the `ok` line,
missing the `warn` line with the fix, neither prints the value, no `FAIL`.
A static test reads `native-tick.sh` and `install-macos.sh` and fails on
`set -x`, `set -o xtrace`, or `ANTHROPIC_API_KEY` in the plist heredoc. A
case of `TestNativeSettingsRules` asserts the a6 denies. The tests skip
where bash is missing and on Windows (POSIX `PATH` fakes), as
`TestInstallMacosFinch` does.

No other repository is reached (`repos` is empty).

### The key's handling

Where the key is: the login keychain (encrypted, unlocked while Jeff is
logged in, which is when a LaunchAgent runs); for the length of one run, a
shell variable in the wrapper, never exported; claude's environment and its
subprocesses' (a3). Where it never is: the plist, the checkout, the
`workflow` branch, the status file, the run log (`$BW_STATE_DIR/logs/`,
which the wrapper writes with `exec >>"$log" 2>&1`, so the function prints
only names), a process argument, the prompt, this design, the queue, a
commit. Revoking: delete the key at the Anthropic console and the item
with `security delete-generic-password -s <s> -a <a>`; the next run stops
with a2's reason.

Billing: with `ANTHROPIC_API_KEY` set, claude uses it in place of Jeff's
subscription login, so the macbook's scheduled sessions bill to the API
account of the key. The run's cost stays bounded as today by
`BW_MAX_TURNS` (default 400) and the native budget of the skill (8 per
run); nothing raises either. This is one reason the review is Jeff's
(Reach).

### Reach

Every rule, machinery path and configuration key this change reaches:

- Machinery: `tools/workflow/native/native-tick.sh` (`api_key`, the claude
  command, the header), `tools/workflow/native/install-macos.sh`
  (`api_key_check`, `install`'s plist and message),
  `tools/workflow/native/settings.native.json` (denies only),
  `tools/workflow/native/native_test.go` (new tests, one case added), and
  `.claude/skills/workflow-native/SKILL.md` (one Never line). Not reached:
  `tools/workflow/check/`, `cmd/wf`, `queue/`, `native-run.sh`,
  `native-push.sh`, `native-tag.sh`, `install-windows.ps1`,
  `.claude/settings.json`, `tools/tier1/`, `docs/development/`.
- Configuration keys: new environment variables `BW_KEYCHAIN_SERVICE` and
  `BW_KEYCHAIN_ACCOUNT` (the wrapper and the install script), and the
  wrapper's reading of `ANTHROPIC_API_KEY` (a7); the plist's optional
  `EnvironmentVariables`. `config.yaml`, `hosts.yaml`, `loop-profile.yaml`
  unchanged.
- Rules relied on, none changed: FLOW-09 (native validation, the status
  file), FLOW-18 (no secret in prompts; recording), LOOP-05 (the install
  check), FLOW-03, FLOW-14, FLOW-19, FLOW-20, LOOP-09 (a process item),
  FLOW-17, GLOBAL-09 to GLOBAL-11, UX-04, TEST-01 to TEST-03. GLOBAL-12:
  the key authenticates the loop's agent on Jeff's machine; it reaches no
  ledger content, release, component or build.
- By effect (FLOW-20's reserved rules), honestly in doubt on two counts,
  so `design_review: required`:
  - The loop takes no step, merge, push, tag, filing or decision it could
    not take before; no gate of Jeff's narrows; no check that stops the
    loop is relaxed (a new stop is added, a2); every permission change is a
    deny.
  - *Security*: the change gives the unattended native session a
    long-lived credential in its environment (a3). No rule's wording
    changes, but FLOW-18's "a session does not handle secrets" is a rule
    about security that this reaches by effect.
  - *Limits and budgets*: billing moves from Jeff's subscription to an API
    key's account. No limit, budget or turn cap of the loop's rises, but
    the subscription's own usage ceiling no longer bounds the scheduled
    session's spend; the key's account limits do.

## Program payoff

FLOW-20's bar: the human interactions it removes that decide nothing, per
week, or the program time it saves before the program ends against its
cost.

**What it removes.** A failed run at login is recovered only by Jeff:
open claude interactively on the Mac so it refreshes the keychain login,
then re-run or wait a night. That is a step only he completes with nothing
to judge. Figures, from `native/status/macbook.yaml`'s history on the
`workflow` branch, 2026-11-17 to 2026-11-30: the 12:40Z scheduled slot
started claude on 9 of 14 days (11-17, 18, 19, 20, 22, 23, 25, 29, 30;
the others idle, on battery, or unrecorded); the two that followed a gap
without one (11-29 and 11-30, after 11-26 idle and 11-27 and 11-28 on
battery) both failed at login, and one attended recovery (11-30T19:01Z)
was needed. Counted: about one recovery a week whenever the Mac goes a few
days without an interactive claude, each a few minutes of Jeff's at the
machine plus a lost native night; two in the last seven days. After the
change, none: the key does not expire overnight.

**What the program gets.** The macbook serves `macos-vz`, `macos-finch`,
`macos-qemu`, `qemu-any`, `container-any` and `macos-any`, the hosts of
program items' native steps (prebuilt-artifacts has `f6-validate-macos-vz`
and `-macos-finch`; container-subnet-cross-home-race `-macos-finch` and
`-container-any`). Each failed night delays every such step by a day; two
nights in a row did so this week.

**Cost.** One process item: about 40 lines of shell and 150 of Go test;
five steps (x1-design, x2-design-review, x2-implement,
x3-validate-macos-any, x3-merge) plus Jeff's review and merge, and his one
`security add-generic-password` at the Mac, which the validation needs
anyway. The API billing of the scheduled sessions is a running cost Jeff
chose over the setup-token.

## Defaults and overrides

- **New: the key's source on macOS is the login keychain item, service
  `com.buildwarden.native-tick`, account `anthropic-api-key`.** Obvious
  (GLOBAL-09): the login keychain is macOS's store for a user's secrets,
  unlocked when a LaunchAgent can run; the service is the job's label.
  Overrides (GLOBAL-10), each used exclusively: `BW_KEYCHAIN_SERVICE`,
  `BW_KEYCHAIN_ACCOUNT` (a4); and `ANTHROPIC_API_KEY` set in the wrapper's
  environment, which replaces the keychain read entirely (a7). An override
  naming an item that cannot be read stops the run with a2's reason naming
  that item, and the default is not tried.
- **New: off macOS the wrapper does not authenticate claude**; claude uses
  its own login, as today. A platform branch, not a fallback: it is chosen
  by `uname -s` before anything is tried, and the log says which (a1).
- **Fallback: none.** A key that cannot be read stops the run (a2). The
  OAuth login is not tried after a keychain failure; the rejected fallback
  is (B) of a2.
- **Unchanged:** `BW_MAX_TURNS`, `BW_STATE_DIR`, the gate, the status file.

## Cross-driver impact

No driver's code changes. The native session's work on every host is
unchanged; only how its claude authenticates on macOS.

## Validation plan

- **Tier 0 (TEST-02):** `TestNativeTickAPIKey`, `TestInstallMacosAPIKey`,
  the static no-xtrace and no-key-in-plist test, the a6 case of
  `TestNativeSettingsRules`, and `TestNoPipeIntoGrepQ` over the edited
  scripts; on every platform with bash, CI's Linux included (the fake
  `uname` covers Darwin).
- **Tier 1:** `make lint` and `make test` (FLOW-17); `shellcheck` clean on
  both scripts. No build-tagged file is touched.
- **Tier 2, blocking (FLOW-09, a8): `x3-validate-macos-any`** on the
  macbook, attended (Jeff adds the item; the step's note lists the cases),
  from a worktree of the branch at `.scratch/native-wrapper-api-key-auth`,
  after the PR is open and before Jeff's merge:
  1. `install-macos.sh check` from the worktree with no item: the warn with
     the `security add-generic-password` line, no FAIL. Jeff adds the item
     with that command; the check prints the `ok` line. Neither run's
     output holds the value.
  2. With `BW_KEYCHAIN_SERVICE=bw-test-missing`, the check warns naming
     `bw-test-missing`.
  3. Under launchd: a one-shot job (`launchctl submit -l
     com.buildwarden.native-keytest -o <log> -e <log> -- /bin/bash -c
     '...'`, removed after with `launchctl remove`) that sources the
     extracted `api_key` from the worktree's `native-tick.sh` and runs
     `ANTHROPIC_API_KEY="$key" CLAUDE_CONFIG_DIR=<empty temporary
     directory> claude -p "Reply with the single word ok" --max-turns 1`:
     it prints `ok`, so the key authenticated with no OAuth login
     reachable, the keychain read raised no dialog, and the job's log holds
     the `auth:` line and no value.
  4. The same job with `BW_KEYCHAIN_ACCOUNT=bw-test-missing`: it stops with
     the a2 reason, and claude does not start.
  5. The key appears in none of the job logs, `$BW_STATE_DIR/logs/`, the
     worktree or the session's evidence: `security find-generic-password
     -s <s> -a <a> -w | grep -rFc -f - <paths>` counts matches with the
     value on a pipe, never on a command line or a screen, and every count
     is 0.
  Evidence under `native/macos-any/<date>/` with no value in it.
- **Tracked (FLOW-09):** backlog `native-wrapper-api-key-auth-macbook`
  (macos-any): the first scheduled run on main after the merge logs `auth:
  API key from the login keychain` and ends `worked` or `idle`, not failed
  at login; and `native-wrapper-api-key-auth-windows` (windows-any): the
  first scheduled Windows run that starts claude after the merge logs
  `auth: claude's own login (not macOS)` and authenticates as before.
- **Deferred:** a3's (C), the subprocess scrub, as a follow-up if Jeff
  wants it.

## Implementation plan

Written after the design review. Outline, in order:

1. `native-tick.sh`: `api_key`, its call and the two claude command forms,
   `unset key`, the header (FLOW-09, FLOW-18, GLOBAL-10, GLOBAL-11, UX-04;
   no `set -x`; no pipe into `grep -q`).
2. `install-macos.sh`: `api_key_check` in `check`; `install`'s optional
   `EnvironmentVariables` and message (LOOP-05).
3. `settings.native.json` denies and the skill's Never line (a6; FLOW-14:
   `.claude/` through this process item).
4. `native_test.go`: the tests of the Design (TEST-01, TEST-02).
5. `make lint`, `make test`; archive this design with its summary; push
   and open the PR (FLOW-17, FLOW-12).
6. `x3-validate-macos-any` on the macbook with Jeff, before his merge.

## Design review

- r1, 2026-11-30: approved at 0a93ec8. Jeff reviewed the design in the
  attended session (workflow-human).
  - a3 (A): the key in claude's environment, as proposed (flagged, FLOW-18).
  - a5 (A): the install check reads the value into /dev/null (flagged).
  - a1, a2, a4, a6, a7, a8 as recommended (batch).
  - Nothing was folded in.
  - sitting: 22:26-22:28 UTC, asks: 4 (1 a batch covering a1, a2, a4, a6, a7 and a8)

## Consolidation

Implement and publish, 2026-11-30 (FLOW-10, FLOW-15), on
`feat/native-wrapper-api-key-auth` at `af2ebfb`, approved at `0a93ec8`
(r1). `main` had not moved since the branch was cut, so nothing landed to
reconcile and no merge of `main` was needed.

- **Departures from the Design, none of them a decision:**
  - `TestInstallMacosPlistEnv`, a test the Design did not name, runs
    `install-macos.sh`'s `plist_env` (the `EnvironmentVariables` entry
    `install` writes): with neither override set it prints nothing, even
    with `ANTHROPIC_API_KEY` in its environment; with both set it prints
    their names and escaped values, never the key.
    The Design's static test covers the heredoc; this covers the function
    the heredoc calls.
  - `xml_escape`, a helper in `install-macos.sh` the Design did not name:
    `plist_env` escapes `&`, `<` and `>` in an override's value so an
    override cannot break the plist's XML. Overrides are item names, not
    secrets.
  - `TestNativeEnvDeny` is split out of the a6 case of
    `TestNativeSettingsRules`: the a6 denies are asserted there as the
    Design says, and `TestNativeEnvDeny` checks that `Bash(env)` refuses
    only bare `env`, so the `env GOOS=windows go vet ./...` form the
    session already runs stays allowed.
  - The claude command's prompt is built once into a `prompt` variable,
    since the Design's two command forms (with and without the key) would
    otherwise repeat it. The prompt's text is unchanged and never names the
    key.
  No decision changes; nothing goes back to Design.
- **Terminology:** the scripts, their comments, the tests and this design
  use the same words: the login keychain item, service
  `com.buildwarden.native-tick` and account `anthropic-api-key`; the `auth:`
  log line and its three sources (the environment, the login keychain,
  claude's own login); `security add-generic-password ... -w` as the named
  fix.
- **FLOW-15 sweep:** loop machinery only. `make deadcode`: no Go outside a
  test changes, so its list is `main`'s. Duplication: `api_key` and
  `api_key_check` share the item's defaults by value (two scripts, one
  sourced by tests only); the tests' fakes follow `TestNativeTickTagsDue`'s
  extraction and `TestInstallMacosFinch`'s fake `PATH` and repeat no helper.
  `docs/book/src/concepts/overview.md` describes product components, not
  `tools/workflow`, and is unchanged. No user-facing surface
  (`surfaces: []`), so no reference docs (UX-01).
- **FLOW-18:** no secret is in the diff, a commit, the queue or this
  design; the tests use obviously fake values (`sk-ant-test-not-a-key`
  from the fake `security`, `sk-ant-test-from-env` for a set variable).
- **Seams:** `seams: []`, so no **Specification changes** section (LOOP-02).
- **Rules proposed:** none (`rule_changes: []`). **Follow-ups filed:**
  none; a3's (C), the subprocess scrub, stays deferred until Jeff asks.
  **Regressions `main` already has:** none found.
- **`dist/wf check`**, its trial-merge lines: it printed none (no other
  item's branch to trial-merge).
- **Gates:** `make lint` and `make test` pass at the archive commit.

## Rollback notes

Revert the PR's merge commit on `main`. Nothing on the `workflow` branch
depends on it: no queue schema, stamp or digest format changes. After a
revert the macbook's scheduled runs start claude with its own OAuth login
again and fail at login whenever that token has expired overnight (the
fault in Problem). The keychain item can stay; nothing reads it. To retire
the key as well, revoke it at the Anthropic console and run `security
delete-generic-password -s com.buildwarden.native-tick -a
anthropic-api-key`. A plist written with an override keeps its
`EnvironmentVariables`, which nothing then reads; `install-macos.sh
install` from the reverted `main` rewrites it without them.

## Archive summary

Process item, design approved by Jeff at `0a93ec8` (r1), implemented
2026-11-30 on `feat/native-wrapper-api-key-auth`.

- **Built.**
  - `tools/workflow/native/native-tick.sh`: `api_key`, run after the gate
    and before claude starts (stage `auth`). An `ANTHROPIC_API_KEY` already
    set is used as given; off Darwin nothing is read and claude keeps its
    own login; on Darwin `security find-generic-password -s <svc> -a <acct>
    -w` (stdin `/dev/null`, stderr dropped) reads the key into an
    unexported variable, and a failure or empty value stops the run with
    one line naming the item, `security`'s exit and the add command. The
    key reaches claude only as an assignment on its command, is `unset`
    after, and is in no log line, argument, prompt or file; the log gets
    an `auth:` line naming the source.
  - `tools/workflow/native/install-macos.sh`: `api_key_check` in `check`
    reads the same item into `/dev/null`: `ok`, or a `warn` naming the fix,
    never a FAIL or the value. `install` writes `BW_KEYCHAIN_SERVICE` and
    `BW_KEYCHAIN_ACCOUNT`, when set, into the plist's `EnvironmentVariables`
    (`plist_env`, `xml_escape`), never `ANTHROPIC_API_KEY`, and repeats the
    fix when the check warned.
  - `tools/workflow/native/settings.native.json` denies `security
    find-generic-password`, `find-internet-password`, `dump-keychain`,
    `printenv` and bare `env`; the `workflow-native` skill's Never
    (unattended) says never to print the environment or a credential.
  - `tools/workflow/native/native_test.go`: `TestNativeTickAPIKey` (six
    cases on fake `security` and `uname`), `TestInstallMacosAPIKey`,
    `TestInstallMacosPlistEnv`, `TestNoXtraceNoKeyInPlist`, the a6 case of
    `TestNativeSettingsRules` and `TestNativeEnvDeny`.
- **Decisions taken:** the key from the macOS login keychain into claude's
  environment (Jeff's proposal; a3 (A), flagged FLOW-18); no fallback to
  the OAuth login, a stop with a named reason (a2, GLOBAL-11); Windows
  unchanged (a1); item `com.buildwarden.native-tick` / `anthropic-api-key`
  with two exclusive overrides (a4); the install check reads the value into
  `/dev/null` so a dialog shows attended (a5); the session's denies and
  skill line (a6); a provided `ANTHROPIC_API_KEY` used exclusively (a7);
  blocking attended validation on the macbook plus two tracked gaps (a8).
- **Rejected:** a long-lived `claude setup-token` (Jeff chose the API
  key); a fallback to the OAuth login, named or not; the Windows Credential
  Manager or a cross-platform key file; Claude Code's `apiKeyHelper`;
  `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB` now (deferred); an existence-only
  check without `-w`; fixed item names; overwriting a set
  `ANTHROPIC_API_KEY` with the keychain's.
- **For a future design touching `claude-auth`, `api-key`, `keychain`,
  `credential` or `native-session`:** under launchd claude cannot refresh
  an expired OAuth login, so an unattended macOS run needs a credential
  that does not expire overnight. With the key set the macbook's sessions
  bill to the key's API account, bounded by `BW_MAX_TURNS` and the skill's
  native budget. The key is in claude's environment and so in every
  subprocess's: keep the session's denies on reading keychain secrets and
  printing the environment, and never add `set -x` to either script (a
  test fails on it). The install check is report-only and must stay so.
  Validation on the macbook (`x3-validate-macos-any`) and the tracked gaps
  `native-wrapper-api-key-auth-macbook` and
  `native-wrapper-api-key-auth-windows` show what only the hosts can.
