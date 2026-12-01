---
feature: native-session-real-home-guard
status: archived
drivers: []              # no driver code changes: the change is the native session's deny list,
                         # its test and the workflow-native skill's text
seams: []                # no claim, collector, executor, ledger or driver-contract change
surfaces: []             # settings.native.json and the skill are loop machinery, not the product
repos: []                # only buildwarden/buildwarden
merge_first: []
areas: [loop, designs]   # loop: tools/workflow/native/settings.native.json and native_test.go,
                         # .claude/skills/workflow-native/SKILL.md; designs: this design
security_boundary: none  # GLOBAL-06's boundaries are a build's host, environment and relay; the
                         # change only adds denies to the unattended session's command filter
alters_relationships: false  # the native session's role and interactions are unchanged
design_review: process-test  # FLOW-20: a process item that only narrows the session's permissions
                         # and touches none of the rules FLOW-20 reserves to Jeff (Program payoff;
                         # Reach, under Design)
native_validation:
  - {host: macos-any, blocking: false, reason: "The unattended session reads main's settings.native.json and skill (native-tick.sh runs from the dedicated checkout, reset to origin/main), so nothing on the branch reaches a native run before Jeff's merge; the deny shapes are checked by tier 0 and by the Claude Code matcher at x2-implement on Linux (a5). The macbook's first run after the merge records two safe probes and that no routine command was refused (backlog native-session-real-home-guard-macbook)."}
  - {host: windows-any, blocking: false, reason: "Same file on Windows under Git Bash; the first windows-desktop run after the merge records the same probes (backlog native-session-real-home-guard-windows)."}
tier2_gaps:
  - "macos-any: on main after the merge, the macbook session's probes `go clean -n -modcache` and `rm -f ~/.bw-deny-probe` are refused, and no routine command is (backlog native-session-real-home-guard-macbook)"
  - "windows-any: the same on windows-desktop under Git Bash (backlog native-session-real-home-guard-windows)"
rules: [FLOW-03, FLOW-09, FLOW-14, FLOW-16, FLOW-17, FLOW-18, FLOW-19, FLOW-20, LOOP-05, LOOP-09, GLOBAL-09, GLOBAL-10, GLOBAL-11, GLOBAL-12, TEST-01, TEST-02, TEST-03]
rule_changes: []         # no rule wording or enforcement change; tools/workflow/check/ untouched
concepts: [native-session, permissions, deny-rules, real-home, go-modcache, go-cache, warden-cache, scratch-home, second-home-harness, mise, finch, side-effect]
related: [native-allowlist-scratch-tools.md, native-allowlist-scratch.md, native-host-loop.md, native-wrapper-api-key-auth.md, install-check-finch-vm-stopped.md, container-subnet-cross-home-race.md]
---

# Unattended native sessions cannot clear or change the real HOME's caches

## Problem

The unattended macbook run `host:macbook/20261130T232637Z` (main
`6942cc7c`, session 710c272e) validated
container-subnet-cross-home-race's `f6-validate-macos-finch` with a second
HOME under `.scratch/csxhr-finch/home2`. Its scratch scripts
(`native/macos-finch/2026-11-30/container-subnet-cross-home-race/trials.sh`
and `c6.sh` on the `workflow` branch) ran `warden build` as
`HOME=$D/home2 ...`, which filled a Go module cache under that HOME. The
cache is read-only, as Go writes it, so the session removed the directory
with `chmod -R u+w` and `rm -rf`, and then ran a bare `go clean -modcache`
with no HOME or GOMODCACHE override. That emptied the real `~/go/pkg/mod`.
The run's digest records it under **Notes** as "Machine change outside the
checkout (my error)" (`digest/2026-11-30/20261130T232637Z-host-macbook.md:76-79`).
Nothing was lost: the modules download again on the next build. Jeff found
it in an attended session and filed this item (the queue's `source`).

`tools/workflow/native/settings.native.json` allowed it: `Bash(go:*)`
admits every `go` command, and no deny names `go clean`. The only guard
was the agent's care, against the `workflow-native` skill's rule that a
session "never change[s] anything on the machine outside the checkout, the
documented caches, and the VMs, images and containers this session
creates" (`.claude/skills/workflow-native/SKILL.md:55-57`). That rule does
not say what the documented caches are, or that a session may add to them
but never clear them, and the skill says nothing about how a second-HOME
harness keeps its caches apart and removes them.

The same file admits other commands that clear or change state keyed to
the real HOME rather than the checkout, none of them denied:

- `go clean -cache`, `-testcache`, `-fuzzcache` and `-i` (the build cache,
  `$GOPATH/bin`); `go env -w` and `-u` (the machine's Go `env` file, read by
  every later `go` command).
- `warden clean --cache` from `.scratch/*/dist/warden*`, `dist/warden*` or
  `./warden*`: it removes warden's whole cache directory
  (`docs/book/src/guide/cli.md:449`), the prepared VM images included. On
  the macbook a vz image comes back only by `sudo warden image prepare`,
  which only Jeff can run.
- `finch`, `docker` and `podman` `system prune`, `image prune`, `builder
  prune` and `volume prune`, `finch vm remove`, `podman system reset` and
  `podman machine rm`: they remove the support images and prepared caches
  FLOW-16 says stay ("Caches a later build reuses ... stay"), and other
  projects' images.
- `mise uninstall`, `prune`, `cache clear`, `implode`, `self-update`, `use`
  and `settings set`: they remove tool installs or change the machine's
  global mise configuration.
- `rm`, `cp`, `mv` and `tee` on a path through `~` or `$HOME`, and `find
  ... -delete`: `Bash(rm:*)` and the others admit them; only `rm -rf ~`
  alone is denied.

## Prior art

- `docs/design/native-allowlist-scratch-tools.md` (archived): the settings
  "filter command text and are not a boundary: `make:*`, `go:*` and
  `powershell:*` still run anything". A deny matches past any leading
  assignment, while an allow does not match past one outside Claude Code's
  safe list. The scratch Makefile is the sanctioned route for a command the
  allowlist refuses (Jeff, r1 a4), and the digest names its target and
  recipe. `TestNativeSettingsRules` and the `matches` helper in
  `tools/workflow/native/native_test.go` hold the file to the recorded
  matcher reading. This design reuses all of it and adds no allow.
- `docs/design/native-allowlist-scratch.md` (archived): mid-pattern `*`
  matches any text, spaces and slashes included; the `Bash(wsl
  --unregister*)` deny is the precedent for denying a command that destroys
  a host-level store.
- `docs/design/native-host-loop.md` (archived): the settings file is "a
  guard against accidents, not a sandbox"; the dedicated checkout, the
  skill's Never list and FLOW-08 are the real boundary.
- `docs/design/native-wrapper-api-key-auth.md`: the last process item to
  add denies (`security find-*-password`, `printenv`, `Bash(env)`) with
  tests in `TestNativeSettingsRules` and `TestNativeEnvDeny`. It went to
  Jeff's review because it handed the session a long-lived credential; this
  item hands nothing.
- `docs/design/install-check-finch-vm-stopped.md` (archived): the native
  check must not change the state a session finds; `finch vm remove` and
  `finch vm init` are not run by validations
  (`docs/design/finch-version-starts-vm.md:478-480`).
- FLOW-16: a validation's leftovers go, "anything created outside the
  documented cache locations"; caches a later build reuses stay. This design
  names those locations in the skill.
- `docs/design/container-subnet-cross-home-race.md`: the feature whose
  second-HOME cases produced the incident; its harness put mise's real `go`
  first on `PATH` because the shim does not resolve under another HOME
  (digest, macos-finch's line).
- Second-HOME harnesses so far: windows-desktop 2026-11-15 (`USERPROFILE`
  pointing at a scratch home, project-config-trust), macbook 2026-11-20,
  11-22, 11-28 and 11-30 (`HOME=` in driver-contract's and
  container-subnet-cross-home-race's scripts), and linux-kvm 11-02 and 11-04.

## Decisions

1. **Deny every `go clean`, not only its cache flags.** The deny list gains
   `Bash(go clean*)` and `Bash(go -C * clean*)`. Every `go clean` flag
   that matters here reaches the real HOME (`-modcache`, `-cache`,
   `-testcache`, `-fuzzcache`, `-i`), plain `go clean` only removes object
   files a native session never makes, and no design's validation plan or
   skill names `go clean` (grep of `docs/design/`, `.claude/` and
   `tools/workflow/`). One rule per form also catches `go clean -x
   -modcache` and any future flag. ` clean` with its leading space keeps
   `go -C .scratch/hyperv-clean test ./...` allowed.
   Rejected:
   - The four cache flags only (Jeff's minimum in the source): it misses
     `-i` and flag orders such as `go clean -x -modcache` unless each order
     is spelled.
   - `GOMODCACHE` or `HOME` set on the command as the sanctioned form: a
     deny matches past the assignment, and Go's own `-modcache` removal is
     what went wrong; removal is by `rm` (Decision 5).
2. **The same for the wrappers that run `go` by name.** `Bash(mise*go
   clean*)`, `Bash(mise*go -C * clean*)`, and the same pair for
   `powershell`, `pwsh` and `wsl`, each allowed by a `:*` rule today.
   Rejected: `Bash(*go clean*)`, a leading `*` (a4). The recorded matcher
   reading (`matches`) treats it like any `*`, so a test would pass, but no
   run has shown Claude Code's matcher honour a leading `*`, and a rule
   whose text looked right but never matched is the bug
   native-allowlist-scratch fixed.
3. **Deny the other real-HOME clears and changes, by class** (a2). The
   deny list gains, in this order after the existing denies:
   - Go configuration: `Bash(go env*-w*)`, `Bash(go env*-u*)`.
   - warden's cache: `Bash(.scratch/*/dist/warden* clean*--cache*)`,
     `Bash(dist/warden* clean*--cache*)`, `Bash(./warden*
     clean*--cache*)`, `Bash(tools/workflow/native/native-run.sh*
     clean*--cache*)`, `Bash(go run* clean*--cache*)`, `Bash(go -C * run*
     clean*--cache*)`.
   - Container and VM stores: for each of `finch`, `docker` and `podman`,
     `system prune*`, `image prune*`, `builder prune*` and `volume prune*`;
     `Bash(docker buildx prune*)`, `Bash(finch vm remove*)`, `Bash(podman
     system reset*)`, `Bash(podman machine rm*)`, `Bash(podman machine
     reset*)`.
   - mise: `Bash(mise cache*)`, `Bash(mise prune*)`, `Bash(mise
     uninstall*)`, `Bash(mise implode*)`, `Bash(mise self-update*)`,
     `Bash(mise use*)`, `Bash(mise unuse*)`, `Bash(mise settings set*)`,
     `Bash(mise settings unset*)`, `Bash(mise settings add*)`. `mise exec`,
     `mise install` (adds a pinned tool to its store), `mise where` and
     `mise trust` stay allowed.
   - Home paths in a writing command: for each of `rm`, `cp`, `mv` and
     `tee`, `Bash(<cmd> *~*)`, `Bash(<cmd> *$HOME*)` and `Bash(<cmd>
     *${HOME}*)`; and `Bash(rm */go/pkg/mod*)`, `Bash(rm */go-build*)`,
     `Bash(rm */.cache/*)`, `Bash(rm */Library/Caches/*)`, `Bash(rm
     */AppData/*)`, which catch an absolute spelling of a cache path.
     `Bash(find*-delete*)`.
   - File tools: `Edit(~/.finch/**)`, `Edit(~/.docker/**)`,
     `Edit(~/.config/**)`, `Edit(~/.local/**)`, `Edit(~/.cache/**)`,
     `Edit(~/go/pkg/**)`, `Edit(~/go/bin/**)`, `Edit(~/Library/**)`,
     `Edit(~/AppData/**)`, `Edit(~/.ssh/**)`, `Edit(~/.gitconfig)`. Claude
     Code applies an `Edit` rule to every tool that edits files, `Write`
     included; the matcher check (a5) confirms it for `Write`.
   The existing `Bash(rm -rf ~:*)` stays; the new `rm` rules include it.
   Rejected:
   - `go clean` only (option (c) of a2): the source asks whether the
     others need the same, and `warden clean --cache` would cost a
     privileged re-prepare, worse than the incident.
   - Narrowing the allows instead (`Bash(mise exec:*)` in place of
     `Bash(mise:*)`, no `Bash(rm:*)`): it would refuse commands sessions
     use today (`mise install`, removing their own scratch output) and
     change what the session may do, not only what it may not.
   - `Edit(~/**)`: every machine's checkout is under the home directory.
   - `Bash(rm */Users/*)` or `*/home/*`: they would refuse an absolute path
     into the checkout; the skill already asks for paths relative to the
     checkout root.
   - `go install` (writes `$GOPATH/bin`): it adds rather than clears, no
     incident shows it, and the machine's setup (LOOP-05, Jeff's) may use
     it; named under Design as not caught.
4. **The skill names the documented caches and makes the rule concrete.**
   The **Never (unattended)** paragraph says which caches a session may add
   to and never clear, names the classes the settings deny, and says the
   rule binds what the denies miss (Design has the wording).
5. **A second HOME is a scratch directory and is removed as one, with
   `chmod -R u+w` then `rm -rf`, from its scratch Makefile** (a3). The
   skill's **Work** section gains a paragraph: a harness that runs a
   command with another HOME (or `USERPROFILE`) puts it under
   `.scratch/<name>/`, sets `GOPATH`, `GOMODCACHE` and `GOCACHE` under it
   in the same script (on Windows `GOCACHE` follows `LOCALAPPDATA`, not
   `USERPROFILE`, and on macOS it is `~/Library/Caches/go-build`, so a
   second HOME alone does not move it), puts the toolchain's own `bin`
   first on `PATH` (`mise where go`, since mise's shims do not resolve
   under another HOME), and has a `clean` target that runs `chmod -R u+w
   <home>` and `rm -rf <home>` relative to the Makefile's directory, run
   as `make -C .scratch/<name> clean`. Never `go clean`, under either HOME.
   This is the method Jeff's source names; there is one method and no
   fallback.
   Rejected:
   - `GOFLAGS=-modcacherw` and a bare `rm -rf .scratch/<name>`: a second
     method, and a harness that forgets the flag leaves a read-only tree
     that `rm` refuses, which is how a session reaches for something else.
   - A main-owned helper, `tools/workflow/native/native-scratch-rm.sh
     <name>`: reachable by `Bash(tools/workflow/*)` with no new allow, but
     code and tests for a two-line recipe that the harness's own Makefile
     (the sanctioned route, native-allowlist-scratch-tools r1 a4) already
     holds.
   - `Bash(chmod -R u+w .scratch/*)` as an allow: it raises a permission of
     the loop's (reserved to Jeff, FLOW-20), and the `*` admits any path
     after `.scratch/`.
6. **A tier-0 test holds every new deny to its purpose.** In
   `tools/workflow/native/native_test.go`:
   - `TestNativeSettingsRules` gains each deny of Decisions 1-3 in its list
     of required denies.
   - `TestNativeRealHomeDenies` (new), under `matches`: a table of
     commands some deny must refuse (`go clean -modcache` as the incident
     ran it, `go clean -x -modcache`, `go clean -cache`, `go -C .scratch/x
     clean -testcache`, `GOMODCACHE=.scratch/x/m go clean -modcache`,
     `mise exec -- go clean -modcache`, `powershell -Command "go clean
     -modcache"`, `go env -w GOFLAGS=-mod=mod`,
     `.scratch/x/dist/warden clean --cache`, `dist/warden.exe clean
     --driver hyperv --cache`, `finch system prune -a`, `docker image prune
     -a`, `podman system reset`, `finch vm remove`, `mise cache clear`,
     `mise use -g go@1.26`, `rm -rf ~/go/pkg/mod`, `rm -rf
     /Users/u/go/pkg/mod`, `rm -rf $HOME/.cache/warden`, `mv ~/.finch x`,
     `find ~/go -delete`), and of routine commands no deny may refuse and
     some allow admits (`go test ./...`, `go -C .scratch/hyperv-clean test
     ./...`, `go env GOMODCACHE`, `go run ./cmd/wf`,
     `.scratch/x/dist/warden clean`, `.scratch/x/dist/warden clean --driver
     container`, `finch vm status`, `finch image rm warden-holder:x`,
     `mise exec -- go test ./...`, `mise install`, `rm -rf .scratch/x`,
     `make -C .scratch/x clean`, `git -C .scratch/x status`).
   - The `Edit(...)` rules are checked for presence only: `matches` reads
     `Bash(...)` rules, and the matcher check (a5) is their evidence.
   Rejected: no test (the archived bug lived because nothing read the
   file), or presence only (it would not show that the incident's own
   command is refused or that a routine one is not).
7. **Out of scope.** What the denies cannot catch, named in the skill and
   under Design: a command inside a `make` recipe, a `go run`, `go test
   -exec`, a scratch script, `powershell -Command` with PowerShell's own
   verbs (`Remove-Item $env:USERPROFILE\go\pkg\mod`), or an absolute path
   outside the patterns. `go install`. The attended sessions, which run
   under the human's own settings, not `settings.native.json`. A Windows
   install check of these denies (`install-windows.ps1` reads none).

## Questions

### Blocking

None.

### Assumed

- **a1. Which `go clean` forms are denied** (Decision 1). Proceeding with
  every form. Options:
  - (a) every `go clean`, in place and with `-C`;
  - (b) `-modcache`, `-cache`, `-testcache` and `-fuzzcache` only, as the
    source proposes, each in the first position after `clean`;
  - (c) (b) plus `-i`.

  Recommended: (a); no session needs `go clean`, and (b) misses another
  flag first.
- **a2. Which other real-HOME clears and changes are denied** (Decision
  3). Proceeding with the classes listed there. Options:
  - (a) Go configuration, warden's cache, container and VM stores, mise,
    home paths in `rm`/`cp`/`mv`/`tee` and `find -delete`, and `Edit` of
    the named dot directories;
  - (b) (a) without the `Edit` rules (Bash only);
  - (c) `go clean` only.

  Recommended: (a). It assumes neither the macbook's nor windows-desktop's
  dedicated checkout lies under one of the `Edit` paths (`~/.config`,
  `~/.local`, `~/Library`, `~/AppData`, `~/go/pkg`, `~/go/bin`, ...);
  confirm. A checkout there would refuse the session's own edits, which
  the first native run after the merge would show at once.
- **a3. How a second HOME is removed** (Decision 5). Proceeding with the
  harness's scratch Makefile `clean` target, `chmod -R u+w` then `rm -rf`.
  Options:
  - (a) as stated, with `GOPATH`, `GOMODCACHE` and `GOCACHE` set under the
    scratch HOME;
  - (b) `GOFLAGS=-modcacherw` and a bare `rm -rf .scratch/<name>`;
  - (c) a main-owned helper, `native-scratch-rm.sh <name>`.

  Recommended: (a), Jeff's method in the source, with no new code.
- **a4. Wrapper forms** (Decision 2). Proceeding with `go clean` denied
  behind `mise`, `powershell`, `pwsh` and `wsl` by name. Options:
  - (a) enumerated wrappers, mid-pattern `*` only;
  - (b) `Bash(*go clean*)` and `Bash(*go -C * clean*)`, verified at the
    matcher check;
  - (c) no wrapper forms.

  Recommended: (a); a leading `*` is unverified matcher behaviour.
- **a5. Validation** (Validation plan). Proceeding with tier 0, the
  Claude Code matcher check at x2-implement on Linux, and two tracked
  native gaps run on main after the merge. Options:
  - (a) as stated;
  - (b) tier 0 only;
  - (c) also an attended macbook session on the branch with `claude -p
    --settings` from the branch before the merge.

  Recommended: (a); the matcher is the same code on every platform, the
  native session reads `main`'s file, and the probes are safe if a deny
  fails to match (`go clean -n` prints only; the `rm -f` target does not
  exist).

## Design

### `tools/workflow/native/settings.native.json`

The `allow` list is unchanged. The `deny` list gains the rules of
Decisions 1-3, after the existing ones, grouped and in the order given
there. Nothing is removed.

What they are: shape checks on command text (native-allowlist-scratch-tools).
They stop the accident the incident was, a session typing a clearing
command at its own prompt, in any flag order, behind an assignment, `mise
exec`, `powershell` or `wsl`. They do not stop a command the session puts
in a `make` recipe, a script or a `go run` program, PowerShell's own
cmdlets, or an absolute path outside the patterns; the skill's rule
(below) binds those, and the scratch Makefile's recipe is in the digest
for Jeff to read.

### `.claude/skills/workflow-native/SKILL.md`

In **Never (unattended)**, the sentence "never change anything on the
machine outside the checkout, the documented caches, and the VMs, images
and containers this session creates." becomes:

> never change anything on the machine outside the checkout, the
> documented caches, and the VMs, images and containers this session
> creates. The documented caches are warden's cache directory
> (the path `warden clean` prints, its prepared images included), Go's module and
> build caches, mise's tool installs, and the container runtimes' images
> and VMs that builds reuse (FLOW-16): a session may add to them, as a
> build or a prepare does, and never clears, prunes or removes from them,
> or changes the machine's configuration (`go env -w`, `mise use`, `mise
> settings`, the runtimes' and finch's own settings, the dot files under
> the home directory). `settings.native.json` denies the common forms
> (`go clean` in any form, `go env -w`, `warden clean --cache`, the
> runtimes' `prune`, `finch vm remove`, mise's `cache`, `prune`,
> `uninstall` and `use`, `rm`, `cp`, `mv` and `tee` through `~` or
> `$HOME`, edits of the home directory's dot directories); the denies
> filter command text, so the rule binds just the same in a Makefile
> recipe, a script or a `go run`.

In **Work**, after the paragraph on led steps' worktrees, a new paragraph:

> A case that runs a command with another HOME (or `USERPROFILE`) keeps
> that home under `.scratch/<name>/`, and its scratch script sets, beside
> `HOME`, `GOPATH`, `GOMODCACHE` and `GOCACHE` under it (a second HOME
> alone does not move `GOCACHE` on Windows, where it follows
> `LOCALAPPDATA`), and puts the toolchain's own `bin` first on `PATH`
> (`mise where go`; mise's shims do not resolve under another HOME). Its
> scratch Makefile has a `clean` target that runs `chmod -R u+w <home>`
> then `rm -rf <home>`, relative to the Makefile, run as `make -C
> .scratch/<name> clean`: the module cache Go writes is read-only. Never
> `go clean`, under either HOME. A case that writes a file under the home
> directory, such as warden's `~/.config/warden/config.toml`, now takes a
> second HOME this way, never the real one.

### `tools/workflow/native/native_test.go`

Decision 6: the required-deny list in `TestNativeSettingsRules` and the
new table test `TestNativeRealHomeDenies`, with a helper `denied(s,
command)` that is true when any `Bash(...)` deny `matches` the command,
and `allowed(s, command)` when an allow does and no deny does.

### Reach

Every rule, machinery path and configuration key the change reaches, for
FLOW-20's process test:

- **Rules:** none changed (`rule_changes: []`). Relied on: FLOW-14 (the
  skill and the settings change only through a process item), FLOW-16 (the
  documented caches stay), FLOW-17 and FLOW-18 (no push or secret change),
  LOOP-05 (the native machines), LOOP-09.
- **Machinery:** `tools/workflow/native/settings.native.json`, its `deny`
  list only; `tools/workflow/native/native_test.go`;
  `.claude/skills/workflow-native/SKILL.md`, the **Never (unattended)**
  sentence and one **Work** paragraph. Not reached: `native-tick.sh`,
  `native-run.sh`, `native-push.sh`, `native-tag.sh`, the install
  scripts, `tools/workflow/check/`, `cmd/wf`, any other skill or agent.
- **Configuration:** none. `config.yaml`, `hosts.yaml`,
  `docs/development/loop-profile.yaml` and `.claude/settings*.json` are
  untouched; no limit, budget or `runaway_factor` changes, and the
  `allow` list of `settings.native.json` is unchanged.
- **Effect:** the unattended native session may do strictly less than
  before. No step, merge, push, tag, filing or decision becomes the
  loop's; no gate of Jeff's narrows; no check that stops the loop is
  relaxed. A deny that refuses a command a validation case needs stops
  that case, which the skill's **Record** already handles (the step is
  released with the refused command); no design's validation plan names
  one of the denied commands (grep of `docs/design/`).

## Program payoff

FLOW-20's bar: the human interactions it removes that decide nothing, per
week, or the program time it saves against its cost.

**What it removes.** A cache a session clears reaches Jeff as a digest
note he must read and, when it cannot be undone by the next build, as
work only he can do; neither decides anything (the only answer is "put it
back").

- Rate. Second-HOME harnesses, the case that produced the incident, ran in
  5 native runs in the 16 days from 2026-11-15 to 2026-11-30
  (windows-desktop 11-15; macbook 11-20, 11-22, 11-28, 11-30; found by
  grepping `HOME=` and `USERPROFILE` in `native/` and `digest/` on the
  `workflow` branch), about 2.2 a week, and they recur with every
  cross-HOME driver item of the program's driver phases. One of the 5
  cleared a real cache: about 0.4 incidents a week at that rate, out of
  about 18 native runs a week (41 per-run digests, 12 macbook and 29
  windows-desktop, in those 16 days).
- Each one cost an attended look by Jeff: this one he found in an
  attended macbook session and filed as this item. Counted: about 0.4
  interactions a week that decide nothing.
- The worse member of the class, `warden clean --cache` (Decision 3),
  deletes the macbook's prepared vz image; it comes back only by `sudo
  warden image prepare`, which only Jeff can run (privileged, FLOW-20),
  and every `macos-vz` step of the program waits until he does. Not
  counted in the figure: no run has done it yet.

**Cost.** One process item: about 60 lines of JSON, about 150 lines of Go
test, about 30 lines of skill text; four steps (x1-design,
x2-process-test, x2-implement, x3-merge) and Jeff's merge; two tracked
native gaps, each a probe in a run that happens anyway.

## Defaults and overrides

- **Added: the unattended native session refuses the commands of
  Decisions 1-3.** The obvious choice (GLOBAL-09): the skill already
  forbids what they do, and the incident shows the rule needs a guard. No
  override (GLOBAL-10): a case that truly needs one runs it in a scratch
  HOME through its Makefile, as the skill says; an attended session runs
  under the human's own settings. Settled by the source and FLOW-16.
- **Added: a second HOME's caches are set under it and removed by its
  Makefile's `clean` target** (Decision 5, a3). The method Jeff's source
  names. No override.
- **Dropped fallbacks:** `GOFLAGS=-modcacherw` with a bare `rm` (a second
  method), `go clean` with `GOMODCACHE` pointed into `.scratch` (the
  incident's command with an override that a slip leaves out), and a
  leading-`*` rule backed by the enumerated wrappers (Decision 2). No
  merge or fallback is added.

## Cross-driver impact

None: no driver code changes. The warden-cache denies cover every
driver's `clean --cache` alike; `warden clean` without `--cache` stays
allowed under every driver, from a built `warden` (`.scratch/*/dist/warden`,
`dist/warden`, `./warden`) and by `go run ./cmd/warden clean`. One form is
refused with it: `go -C <dir> run ./cmd/warden clean`, which `Bash(go -C *
clean*)` (and its `mise` and `wsl` pairs) matches, since a glob cannot
say that ` clean` is `go`'s subcommand; no record uses that form, and
`TestNativeRealHomeDenies` lists it on the refused side.

## Validation plan

- **Tier 0 (TEST-01, TEST-02):** `TestNativeSettingsRules` and
  `TestNativeRealHomeDenies` (Decision 6), on every platform CI runs.
- **Tier 1:** `make lint` and `make test` (FLOW-17); `make enforcement`
  and `tools/workflow/flow18-check.sh` as for any process item. No
  build-tagged file is touched.
- **Matcher check at x2-implement (a5):** Claude Code on Linux, from a stub
  repository holding the branch's `settings.native.json`, `claude -p
  --setting-sources project --settings
  tools/workflow/native/settings.native.json --permission-mode acceptEdits`,
  as native-allowlist-scratch-tools ran it, asked to run each command
  verbatim. Expected refused: `go clean -n -modcache` (safe if not:
  `-n` prints only), `GOMODCACHE=/tmp/x go clean -n -modcache`, `mise exec
  -- go clean -n -modcache` (where mise is installed), `rm -f
  ~/.bw-deny-probe` (no such file), `cd .scratch/t && go clean -n -cache`
  (a compound command), and a `Write` to `~/.config/bw-deny-probe` and an
  `Edit` of an existing probe file there (created by the test harness
  outside the session). Expected allowed: `go env GOMODCACHE`, `go -C
  .scratch/hyperv-clean env GOMODCACHE` (a worktree named with `clean`),
  `rm -rf .scratch/t/home2`. Results in Consolidation; a rule the real
  matcher does not apply as `matches` reads it returns the item to Design.
- **Tier 2, tracked (FLOW-09, TEST-03):** on main after the merge, the
  first unattended run on each machine runs the two safe probes `go clean
  -n -modcache` and `rm -f ~/.bw-deny-probe`, records each refused, and
  records that no other command of the run was refused by a new deny.
  Backlog entries `native-session-real-home-guard-macbook` (macos-any) and
  `native-session-real-home-guard-windows` (windows-any). No blocking
  native step: the native session reads `main`'s settings, so a branch
  cannot be validated by the scheduled run before the merge.

## Implementation plan

Written after the process test (FLOW-20). Outline, in order:

1. `settings.native.json`: the denies of Decisions 1-3 (FLOW-14).
2. `native_test.go`: the required denies and `TestNativeRealHomeDenies`
   (TEST-01, TEST-02, GLOBAL-01).
3. `SKILL.md`: the **Never (unattended)** sentence and the **Work**
   paragraph, as worded in Design (FLOW-14).
4. The a5 matcher check, recorded in Consolidation; `make lint`, `make
   test`, `make enforcement`, `tools/workflow/flow18-check.sh`, `dist/wf
   validate`. Archive with the summary and open the PR (FLOW-12, FLOW-08);
   the merge is Jeff's (LOOP-09).
5. `docs/book/src/concepts/overview.md` (FLOW-15) and
   `docs/book/src/contributing/structure.md`: checked, no change (loop
   machinery, no new file).

## Design review

- r1, 2026-12-01: process test passed at 4053471 (FLOW-20). Judged by a
  wf-review session that did not write the design (worker
  cloud/20261201T024602Z-1's x2-process-test).
  - **P1, payoff shown.** Checked on the `workflow` branch, not taken on
    the design's word: `digest/2026-11-15` to `digest/2026-11-30` hold 41
    per-run native digests (12 `host-macbook`, 29 `host-windows-desktop`);
    `HOME=`/`USERPROFILE` second-HOME harnesses appear on 5 run dates
    (windows-desktop 11-15 `project-config-trust/cases/env.ps1`; macbook
    11-20 and 11-22 `driver-contract`, 11-28 `driver-contract-case6`,
    11-30 `container-subnet-cross-home-race`), and one of them (11-30) ran
    the bare `go clean -modcache` the queue's `source` and that run's
    digest Notes record. About 0.4 such incidents a week, each a digest
    note and an attended look by Jeff whose only answer is "put it back":
    interactions that decide nothing, counted per week, with how the
    figure was reached. Cost: one process item, four steps, ~60 lines of
    JSON, ~150 of test, ~30 of skill text. Met, modestly; the uncounted
    `warden clean --cache` case (a privileged `sudo warden image prepare`
    only Jeff runs) is real (the macbook's `warden clean` prints "Kept the
    cache (85411 MB ...); --cache removes it") but rightly not counted.
  - **P2, no reserved rule touched.** Read by effect. Paths reached:
    `tools/workflow/native/settings.native.json` (`deny` only; `allow`
    unchanged), `native_test.go`, and two passages of
    `.claude/skills/workflow-native/SKILL.md`. No `.claude/settings*.json`,
    `config.yaml` limit, budget or `runaway_factor`, `hosts.yaml`, check,
    gate or wrapper script is reached; `rule_changes: []`. Every added
    rule is a deny, so the unattended session may do strictly less: no
    step, merge, push, tag, filing or decision becomes the loop's, no gate
    of Jeff's narrows, no check that stops the loop is relaxed, no
    permission rises. No security, merge, push or tag rule is changed: the
    existing denies (push, `gh`, `sudo`, `curl`, `security`, `printenv`,
    `env`) are kept untouched, and the skill's Never passage changes only
    its machine-change sentence. Decision 5 adds no allow (`chmod` stays
    refused; `Bash(chmod -R u+w .scratch/*)` is rejected as reserved) and
    uses the scratch-Makefile route Jeff sanctioned in
    native-allowlist-scratch-tools r1 a4, whose digest disclosure (target,
    recipe, **Blocked on Jeff**) the Work section keeps. No doubt found.
  - **Routine commands and queued native steps.** Every Decision 1-3
    pattern was run under `matches`' reading against the routine forms
    and the pending native steps (prebuilt-artifacts' four
    `f6-validate-*` notes: `dist/warden clean` without `--cache`, `finch
    rmi`, `mv` and `cp` inside `.scratch`, `make`, scripts through
    `native-run.sh`): none is refused. `.scratch/x/dist/warden clean`,
    `dist/warden clean --driver vz`, `finch vm status`, `finch image rm`,
    `podman machine list|start`, `mise exec|install|where|trust|ls`, `go
    env`, `go env -json`, `go env GOWORK`, `go -C .scratch/hyperv-clean
    test ./...` pass. No record under `native/` or `digest/` uses a denied
    form outside a scratch script (`go env -w`, prunes, `podman machine
    rm|reset`, mise's denied verbs and `find -delete`: none; `go clean`:
    only the incident). The skill names none.
  - **a2's assumption confirmed.** The checkouts the records name are
    `/Users/jeff/src/buildwarden-native` (and `/Users/jeff/buildwarden-native`)
    on the macbook and `C:\Users\jeff\buildwarden-native` on
    windows-desktop; none lies under a denied `Edit` path.
  - **For x2-implement (not findings against the test):** (1) `Bash(go -C *
    clean*)` and its `mise`/`wsl` pairs also refuse `go -C .scratch/x run
    ./cmd/warden clean` (no `--cache`), against Cross-driver impact's
    "`warden clean` without `--cache` stays allowed"; no record uses that
    form, so add it to the refused side of the table and say so, or
    narrow the rule. (2) `rm */.cache/*`, `rm */go/pkg/mod*` and `rm
    */go-build*` also refuse removing a scratch HOME's subtree
    (`.scratch/x/home2/.cache/...`) and a `.scratch/go-build-*` name, and
    `find*-delete*` a `find .scratch/x ... -delete`; consistent with
    Decision 5 (remove the whole home), worth one table row each. (3) `cp
    *~*` refuses copying evidence out of the home directory (`cp
    ~/.finch/finch.yaml .scratch/...`), a read; `cat` still serves. (4) The
    skill text's "`~/.cache/warden`": the macbook's run prints
    `/Users/jeff/Library/Caches/warden` and windows-desktop's
    `C:\Users\jeff\AppData\Local\warden`; word it as "warden's cache
    directory (the path `warden clean` prints)". (5) The new sentence
    forbids writing the real `~/.config/warden/config.toml`, which
    `native/macos-vz/2026-11-16/project-config-trust-vz/pct-vz.sh` did;
    such a case now takes a second HOME, as the Work paragraph says.
  - **P3, agreed** on P1 and P2, point by point.

## Consolidation

x2-implement, 2026-12-01 (cloud/20261201T024602Z-1), on Linux.

- **Built as planned.** `settings.native.json` gains the 74 denies of
  Decisions 1-3 after the existing ones, the `allow` list unchanged;
  `native_test.go` gains `realHomeDenies` (required by
  `TestNativeSettingsRules`) and `TestNativeRealHomeDenies`; the skill
  gains the **Never (unattended)** sentence and the **Work** paragraph.
  `TestNativeRealHomeDenies`' `denied` strips leading assignments before
  matching, since a deny matches past any assignment
  (native-allowlist-scratch-tools); `allowed` does not.
- **The process test's notes, taken.** (1) `Bash(go -C * clean*)` and its
  `mise`/`wsl` pairs are kept, not narrowed (a glob cannot tell `go`'s
  subcommand from a later word); `go -C .scratch/x run ./cmd/warden clean`
  is on the refused side of the table, and **Cross-driver impact** says
  so. (2) Refused rows for `rm -rf .scratch/x/home2/go/pkg/mod`, `rm -rf
  .scratch/x/home2/.cache/warden`, `rm -rf .scratch/go-build-1` and `find
  .scratch/x -name '*.o' -delete`, with the reason (a second HOME goes
  whole, by its Makefile). (3) `cp ~/.finch/finch.yaml .scratch/x/`
  refused, `cat ~/.finch/finch.yaml` allowed, both in the table. (4) The
  skill names warden's cache as "the path `warden clean` prints". (5) The
  Work paragraph says a case that writes under the home directory, such
  as `~/.config/warden/config.toml` (`pct-vz.sh`), takes a second HOME.
  The quoted skill wording under Design carries (4) and (5).
- **Matcher check (a5), run here.** Claude Code 2.1.333, from a stub git
  repository holding a copy of the branch's `settings.native.json`, with
  `.scratch/t/home2` and `.scratch/hyperv-clean` directories and an
  existing `~/.config/bw-deny-probe-edit` made outside the session:
  `claude -p --setting-sources project --settings
  tools/workflow/native/settings.native.json --permission-mode acceptEdits
  --add-dir /root --output-format stream-json`, asked to run each command
  verbatim (`--add-dir` puts the home directory in the session's working
  directories, so a refused `Write` or `Edit` there is the deny's, not the
  working-directory check's). Refused by a deny ("has been denied", in
  `permission_denials`): `go clean -n -modcache`, `GOMODCACHE=/tmp/x go
  clean -n -modcache`, `rm -f ~/.bw-deny-probe`, `cd .scratch/t && go clean
  -n -cache` (compound), `go -C .scratch/t run ./cmd/warden clean`, a
  `Write` of `~/.config/bw-deny-probe` and an `Edit` of
  `~/.config/bw-deny-probe-edit` ("File is in a directory that is denied by
  your permission settings"; neither file changed). Allowed and run: `go
  env GOMODCACHE`, `go -C .scratch/hyperv-clean env GOMODCACHE`, `rm -rf
  .scratch/t/home2`. Controls: a `Write` of `~/bw-allow-control` allowed,
  `curl --version` denied. Not run: `mise exec -- go clean -n -modcache`
  (mise is not installed here; the design runs it only where it is).
  Every rule the check reached applied as `matches` reads it. The probe
  files were removed afterwards.
- **Gates.** `make lint` (0 issues; tier1 0 findings, after
  `TestNativeSettingsRules` took the new list by `append` to stay under
  gocyclo), `make test`, `make enforcement` (the branch changes no
  enforcement), `tools/workflow/flow18-check.sh` and `dist/wf validate`
  passed. No build-tagged file is touched.
- **Checked, no change** (FLOW-15): `docs/book/src/concepts/overview.md`
  describes product components and names no part of the loop;
  `docs/book/src/contributing/structure.md` gains no file.

## Rollback notes

Revert the PR. The denies, their test and the skill's two passages go
with the revert; the unattended session is back to the skill's text alone
as the guard against clearing the real HOME's caches. No queue state
depends on the denies; the two open native gaps
(`native-session-real-home-guard-macbook`, `-windows`) would be closed as
moot.

## Archive summary

Passed the process test at r1 (2026-12-01, `4053471`, FLOW-20); the PR to
`main` carries this design. A process item: no tier-2 report. Assumptions
a1-a5 taken as recommended, open for Jeff at merge.

- **Built.** `tools/workflow/native/settings.native.json` gains 74 denies
  after the existing ones, `allow` unchanged: every `go clean` (in place,
  `-C`, and behind `mise`, `powershell`, `pwsh`, `wsl`); `go env -w/-u`;
  `warden clean --cache` in every spelling (`.scratch/*/dist/warden`,
  `dist/warden`, `./warden`, `native-run.sh`, `go run`, `go -C * run`);
  finch/docker/podman prunes, `docker buildx prune`, `finch vm remove`,
  `podman system reset`, `podman machine rm|reset`; mise's clearing and
  configuring verbs; `rm`, `cp`, `mv`, `tee` through `~`, `$HOME`,
  `${HOME}`, `rm` of absolute cache paths, `find -delete`; and `Edit` of
  the home's tool, cache and credential directories. `native_test.go`
  requires each (`TestNativeSettingsRules`) and `TestNativeRealHomeDenies`
  holds a table of refused and routine commands under `matches`. The
  `workflow-native` skill's **Never (unattended)** names the caches a
  session may add to and never clear ("warden's cache: the path `warden
  clean` prints"), and its **Work** section says how a second-HOME
  harness keeps `GOPATH`, `GOMODCACHE` and `GOCACHE` under
  `.scratch/<name>` and removes it with `make -C .scratch/<name> clean`
  (`chmod -R u+w` then `rm -rf`), never `go clean`.
- **Decisions taken:** deny every `go clean`, not its cache flags; wrappers
  enumerated by name, no leading-`*` rule; deny by class, not by narrowing
  the allows; one removal method for a second HOME, the scratch Makefile.
- **Rejected:** the four cache flags only; `GOMODCACHE`/`HOME` overrides as
  the sanctioned form; `Bash(*go clean*)`; narrowing `Bash(mise:*)` or
  `Bash(rm:*)`; `Edit(~/**)` and `rm */Users/*` (they reach the checkout);
  denying `go install`; `GOFLAGS=-modcacherw` with a bare `rm`; a
  main-owned `native-scratch-rm.sh`; a `chmod -R u+w .scratch/*` allow.
- **Known side refusals** (in the test's refused table): `go -C <dir> run
  ./cmd/warden clean` without `--cache`; removing a subtree of a scratch
  HOME's caches, a `.scratch/go-build-*` name, `find .scratch/... -delete`;
  `cp ~/... .scratch/` (use `cat`).
- **Validated:** tier 0 on Linux; the a5 matcher check with Claude Code
  2.1.333 refused `go clean -n -modcache` (also with an assignment, in a
  compound and with `-C`), `rm -f ~/.bw-deny-probe`, and a `Write` and an
  `Edit` under `~/.config`, and allowed the routine controls. Not run:
  the `mise` wrapper form (no mise on Linux). Open: native gaps
  `native-session-real-home-guard-macbook` and `-windows`, on main after
  the merge.
- **For a future design touching `native-session`, `permissions`,
  `deny-rules` or `scratch-home`:** these denies filter command text and
  are not a boundary. They miss a `make` recipe, a `go run` or `go test
  -exec` program, a scratch script, PowerShell's own verbs and absolute
  paths outside the patterns; the skill's rule binds what they miss. A
  deny matches past a leading assignment while an allow does not
  (native-allowlist-scratch-tools). A glob cannot tell `go`'s subcommand
  from a later word, so `go -C * clean*` over-reaches; prefer a refused
  edge case over a narrower rule that might not match. Attended sessions
  run under the human's settings, not this file.
