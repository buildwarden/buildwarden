---
feature: container-subnet-cross-home-race
status: archived
drivers: [container, qemu, vz, hyperv, firecracker]
                         # container: the only caller of the network allocation, which moves
                         # into driver/container (Decision 4). The other four are declared
                         # conservatively (FLOW-02, the TEST-02 caveat): the move deletes
                         # AllocateNetwork and Subnet from driver/subnet.go, a driver/*.go file
                         # tier 1 counts as shared by every driver. No code of theirs changes
                         # and none of them calls what is removed (Cross-driver impact)
seams: []                # the driver contract's wire and requirements are unchanged; the build
                         # network is driver-internal (the build-link contract, seam 7, is not
                         # yet written, specs/driver-contract/v1.md) and DRV-55's lock directory
                         # is untouched
surfaces: [output]       # output: a [warden] line when a build gives up a /29 another build
                         # created at the same time (Decision 3), and the allocation's errors
repos: []                # this repository only
merge_first: []
areas: [driver-core, driver/container, book, designs]
                         # driver-core: driver/subnet.go loses AllocateNetwork and Subnet (the
                         # constants and RandAlphaNum stay), and subnet_test.go any case of them;
                         # driver/container: network.go (the allocation, its post-create check,
                         # the per-runtime subnet listing), network_test.go, container.go's call
                         # and field type; book: overview.md's container pseudocode (FLOW-15),
                         # architecture.md's container driver outline and contributing/structure.md's
                         # allocation line; designs: this design
security_boundary: env-relay
                         # declared conservatively: the per-build network is the container
                         # build's only path to its relay, and the defect let two builds share
                         # one, so the host's claim and tunnel reached the other build's relay
                         # (refused by its claim token). The fix restores one network per build;
                         # it adds no path (Security note, question a5)
alters_relationships: false
                         # inside the container driver's existing role: it already owns its
                         # build network; no component's role or interaction changes
design_review: required  # security_boundary env-relay, blocking native validation and assumed
                         # questions, flagged ones among them, rule out skip (FLOW-19);
                         # return r2's delta (Decision 5's retry, flagged a9) is re-reviewed
native_validation:
  - {host: macos-finch, blocking: true, reason: "the race is finch's own: its network create refuses an overlapping /29 in sequence but not when two creates race (4 of 5 trials), and two HOMEs on one finch VM reproduce the failure (3 of 4 trials). No fake runtime in tier 0 shows nerdctl's real interleaving, that a completed create is visible to the next network inspect, or finch's inspect output; the fix is shown only by the case-6 concurrency script passing on a real VM"}
  - {host: container-any, blocking: true, reason: "podman's subnet listing is its own (network inspect's .Subnets, not docker's and nerdctl's .IPAM.Config), so a wrong template fails every podman build; tier 1 CI runs docker only and tier 0 fakes the runtime. Needs a machine with podman (windows-desktop's podman-machine-default); question a7"}
tier2_gaps: []
rules: [GLOBAL-06, GLOBAL-07, GLOBAL-09, GLOBAL-10, GLOBAL-11, GLOBAL-12, ORCH-01, UX-01, UX-04,
        TEST-01, TEST-02, TEST-03, TEST-08, FLOW-01, FLOW-02, FLOW-05, FLOW-06, FLOW-07, FLOW-09,
        FLOW-12, FLOW-15, FLOW-19, DRV-27, DRV-55]
rule_changes: []
concepts: [container-network, subnet-allocation, network-create-race, host-lock, lock-dir,
           shared-runtime, multi-user, finch, finch-vm, nerdctl, podman, docker, network-inspect,
           optimistic-allocation, relay-ip, claim-token, vanished-network, bounded-retry]
related: [driver-contract.md, finch-version-starts-vm.md, build-link-subnet.md,
          hyperv-relay-per-build-channel.md, firecracker-driver.md]
---

# Container builds under two HOMEs sharing one runtime can get the same subnet

## Problem

The container driver gives each build its own bridge network, a `/29` from
`100.64.87.0/24` (`driver.ContainerBaseCIDR`): the relay at `.2`, the build at
`.3`. `driver.AllocateNetwork` scans the 32 blocks and creates a network on
each in turn until the runtime accepts one, on the premise that the runtime
refuses a subnet that overlaps an existing network. That refusal is not
atomic, which `main` knows (the function's comment: "nerdctl, at least, lets
concurrent creates of the same subnet all succeed"), so the scan runs under
`driver.HostLock("network")`, a file lock in `driver.LockDir()`.

`LockDir()` is the user cache directory (`os.UserCacheDir()`, DRV-55's
directory): per HOME, per user. The runtime is not. Finch's VM, a docker
daemon, and a rootful podman are shared by every HOME and every user that
reaches them. Two builds under different HOMEs take the "network" lock in two
different files, so nothing serializes them, and the runtime's non-atomic
refusal is all that is left.

Found by the macbook's attended run of driver-contract's case 6
(host:macos-finch/macbook.attended-20261129T034957Z, Jeff present, `main`
09d5fa08, finch v1.19.0, arm64; logs on the `workflow` branch under
`native/macos-finch/2026-11-28/driver-contract-case6/`):

- finch's `network create` refused a second create of the same `/29` in
  sequence, and let both succeed in 4 of 5 trials of two creates started
  together (`concurrency/network-create-race.txt`);
- two concurrent builds, one with another HOME: 3 of 4 trials failed
  (`concurrency/xhome.log`), and 2 of 3 case-6 runs;
- one HOME: 12 of 12 concurrent builds succeeded (the lock works there).

Both builds get the same subnet and so the same relay IP. The host reaches a
relay through its port published on `127.0.0.1`, which the VM routes to the
relay's IP; with two bridges on one subnet that route reaches one of the two
relays. The other build fails with `relay at 127.0.0.1:<port> never accepted
the tunnel` or `claim rejected: tunnel HTTP 401: unauthorized`: it reached
the other build's relay, which refused its claim token. No build was seen
misrouted past the claim. The same holds for any two users sharing one
runtime: `sudo`, a shared docker daemon, rootful podman.

## Prior art

- **`driver.AllocateNetwork` and `HostLock` (`main`).** The scan, the
  runtime's refusal as the availability test, and the lock that makes it
  atomic on one HOME. This design keeps the scan and the lock and stops
  relying on the lock for correctness across HOMEs (Decisions 1 and 2).
- **driver-contract.md, Decision 25 (r4, Jeff, `q3`, 2026-11-21).** The same
  finding in another shape: "a runtime daemon is shared between users; a lock
  directory is not". `clean` there learned to see another user's running
  build by a process scan, since `keep_ids` cannot. This design applies the
  same reading to allocation: what is shared must be checked in the shared
  place (the runtime), not in a per-user directory. DRV-55 (the lock
  directory) and DRV-27 (`clean`) are relied on and unchanged.
- **finch-version-starts-vm.md (archived 2026-11-29).** Reused: a
  per-runtime command chosen by the resolved runtime (there `runtime.GOOS`
  and the runtime's name), "not a fallback"; blocking macos-finch validation
  because no fake shows finch's real behaviour; GLOBAL-09 to GLOBAL-11 laid
  out per default.
- **build-link-subnet.md (archived 2026-11-06).** The VM drivers' link, a
  fixed `/30` per build segment, has no allocation and so no race; its
  `disjoint_test.go` keeps `ContainerBaseCIDR` disjoint from the link, which
  this design leaves where it is. Not reused beyond that.
- **hyperv-relay-per-build-channel.md, firecracker-driver.md.** Hyper-V
  picks a relay address and slot under `HostLock("hyperv-network")`, and
  Firecracker takes slots by `TryHostLock`, both in the same per-user
  directory. Their shape is the same; whether their resources are shared
  across users and whether their creates refuse atomically is not known.
  Out of scope here (question a6).
- **GLOBAL-12.** Nothing here depends on BuildWarden's releases or records
  the system in ledger content; the change is the driver's own resource
  handling.

## Decisions

1. **The runtime is the shared truth: after a create succeeds, the driver
   checks the runtime's networks for an overlap.** Each attempt is: create
   `warden-<id>` on the block; if the runtime refuses, try the next block (as
   now); if it accepts, list the subnets of every network the runtime has
   (Decision 5) and look for another network whose subnet overlaps the new
   one. None: the block is the build's. One or more: the build yields the
   block (Decision 3).

   Why this is safe without any lock: say builds A and B both kept the same
   block. A's listing missed B's network, so B's create had not completed
   when A's listing started; A's create had completed before A's listing.
   So A's create completed before B's create did, and B's listing, after
   B's create, saw A's network and yielded. A contradiction: at most one
   keeps a block. It needs only that a create which has returned is seen
   by a listing started after it, which is far weaker than the atomic
   check-and-create the runtime lacks. Both may yield (each saw the other);
   that costs a block, never correctness, and Decision 3 bounds it.

   Alternatives: (b) **a lock every user shares**, a file in a fixed
   machine-wide directory (`/tmp/buildwarden/locks`, mode 1777): on macOS
   the temporary directory is per user (`$TMPDIR` under `/var/folders`), so
   it needs a fixed path outside the platform's conventions (GLOBAL-07);
   a shared, writable lock lets any local user stall every other user's
   builds by holding it; and it still misses runtimes on another machine
   or VM reached by `DOCKER_HOST`, a podman machine, or one finch VM used
   from two machines' users. (c) **a lock keyed to the runtime** (a name
   derived from the socket or finch's VM) in the per-user directory: still
   per user, so the same defect. (d) **a lock held inside the runtime** (a
   named container or volume as a mutex): its create has the same
   non-atomic check, and a crashed holder leaves it held. (e) **a random
   block instead of the first free**: makes a collision rarer, not
   impossible; the failure stays, only less reproducible (GLOBAL-11).

2. **The per-HOME lock stays.** `HostLock("network")` still serializes the
   builds of one HOME, so they never yield to each other, and only builds
   across HOMEs or users rely on the check. Its directory is unchanged
   (DRV-55's lock directory; Defaults and overrides). Alternative: drop it,
   since Decision 1 is correct alone: concurrent builds of one HOME would
   then race and yield in the common case, printing Decision 3's line for a
   situation that works today with none (question a2).

3. **A build that finds an overlap yields: it removes its network, says so,
   pauses, and tries the next block.** The line, on the driver's standard
   error with the other `[warden]` lines: `[warden] network 100.64.87.0/29
   was also created by warden-<other> at the same time; trying the next
   /29`. The pause is a random 0 to 100 ms, so two builds that both yielded
   do not meet again on the next block in step. The scan's bound is
   unchanged: each block is tried once, 32 in all, and the error when none
   is left is `main`'s, `no available /29 subnet in 100.64.87.0/24`, with a
   fix added (UX-04): run `warden clean` to remove leftover networks of
   builds that are no longer running. A removal that fails stops the build
   with the runtime's error and the same fix; it is not retried or skipped
   (GLOBAL-11). Alternatives: (b) restart the scan at block 0 after a yield,
   so a block both yielded is reused: more attempts for a case that costs
   one block; (c) the network with the smaller name keeps the block and the
   other yields: unsafe, since A may keep the block having seen nothing
   while B, with the smaller name, sees A and keeps it too; (d) no pause:
   two builds that both yielded meet again on the next block.

4. **The allocation moves into `driver/container`.** `AllocateNetwork` and
   `Subnet` have one caller, the container driver, and the check needs the
   resolved runtime to pick its listing (Decision 5), which the driver
   knows and `driver/` does not. They move to `driver/container/network.go`
   (unexported); `WardenBaseNet`, `ContainerBaseCIDR` and `RandAlphaNum`
   stay in `driver/subnet.go`, which `cmd/warden`, `driver/buildlink` and
   other drivers use. Alternative: keep it in `driver/` and pass the
   listing in as a function: a shared package keeps container-only code and
   takes an argument only one caller can fill (question a4).

5. **The subnets are read with `network ls` and one `network inspect`,
   with a template chosen by the resolved runtime.** docker and finch
   (nerdctl's docker-compatible inspect): `{{.Name}} {{range
   .IPAM.Config}}{{.Subnet}} {{end}}`; podman: `{{.Name}} {{range
   .Subnets}}{{.Subnet}} {{end}}`. The choice is by the runtime's name, as
   finch-version-starts-vm chose finch's check: not one template tried and
   then the other (GLOBAL-10, GLOBAL-11). Every network is read, not only
   `warden-*` ones (question a3): an overlap with any network breaks the
   host's route to the relay, and the cost is one call. A network with no
   IPv4 subnet (`host`, `none`) has nothing to overlap. A listing that fails
   or an output that does not parse stops the build, after removing the
   network just created, with the runtime's output quoted: the block is not
   kept unchecked. Alternative: decode the JSON of `network inspect` with
   both shapes' fields optional: one decoder for two schemas, whose
   mismatch with a third (a new runtime, a changed format) reads as "no
   subnets", which is the silent case this check exists to catch.

   **A reading that fails is read again, whole, up to five readings in all
   (return r2, question a9).** A network listed by `network ls` and removed
   before the `network inspect` (a yielding build's removal, another build's
   teardown, `warden clean`) makes docker's inspect fail as a whole: on
   docker 29.9.3, `network inspect` of `bridge`, `wtest-a` and a removed
   name prints the two that exist and exits 1 with `Error response from
   daemon: network wtest-gone not found`. Without a retry the very race this
   design handles fails a build. So when `network ls` or `network inspect`
   fails, the driver prints `[warden] reading the runtime's networks failed
   (<the runtime's error>); reading them again (<n> of 5)`, pauses a random
   0 to 100 ms (Decision 3's pause) and runs both calls again with the same
   arguments. The output of a failed reading is never used, not even the
   part it printed. A parse failure, an empty listing and an unknown runtime
   are not retried: no removal causes them, and a second reading would fail
   the same way. After five failed readings the build stops as before
   (removing its network, the runtime's last error quoted, with the count).

   Why it keeps Decision 1 safe: the reading that is used is a whole
   listing that started after the create returned, which is all Decision 1
   asks of it, and a reading that missed a network is never used. A network
   that vanished cannot be kept by anyone, so whether a reading sees it does
   not matter; what matters is that no network that exists is ever skipped,
   and a retry skips none. It is a bounded retry of the same operation with
   the same inputs, reported as it happens, so not another path (GLOBAL-11);
   its bound is in Defaults and overrides. It fails a build only when
   networks are removed during five readings in a row, about half a second
   of steady churn, or when the runtime is down, where the error is the
   runtime's own.

   Alternatives: (b) **inspect each name on its own and treat a not-found
   as gone**: safe only while "not found" is told apart from every other
   failure by matching three runtimes' error text (docker's `network <n> not
   found`, nerdctl's and podman's own); a misread error drops a network that
   exists from the check, the one way a check could let two builds keep one
   block. It is a named fallback (GLOBAL-10, GLOBAL-11) resting on text no
   runtime promises, and costs one runtime call per network per attempt,
   each a round trip into finch's VM. (c) **one call that cannot fail on a
   missing name**: podman's `network ls --format` takes `.Subnets`, but
   docker's `network ls` has no subnet field (`can't evaluate field Subnet
   in type *network.networkContext`, docker 29.9.3) and nerdctl's has none
   either, so docker and finch would still need (a) or (b), and two methods
   per runtime replace one. (d) **use what a failed inspect printed when
   every error is a not-found**: (b)'s text matching, plus reliance on each
   runtime printing the networks it found before failing, which nerdctl and
   podman are not known to do.

6. **Scope: the container driver.** The finding is the container driver's,
   and the case-6 script shows the fix. Hyper-V's and Firecracker's locks
   of the same shape are recorded here and in the archive summary, not
   changed (question a6).

## Questions

### Blocking

None. The finding, the evidence and `main`'s own comment settle what is
wrong; what follows are the choices of the fix.

### Assumed

- **a1. Check after create, and yield (Decisions 1 and 3).** Proceeding with
  (A): the runtime's network listing after each create is the availability
  test across HOMEs and users; the build that sees an overlap removes its
  network, prints the yield line, pauses up to 100 ms and tries the next
  block. Options: (A) as stated; (B) one lock file every user shares in a
  fixed machine-wide directory; (C) a lock keyed to the runtime in the
  per-user directory; (D) a random block, no check. Recommended: (A): the
  only option that holds for users who share no file system, and the one
  that needs nothing of the runtime but read-after-create. Flagged: it
  touches the env-relay boundary (the per-build network that carries the
  build's only path to its relay; Security note).
- **a2. The per-HOME lock stays (Decision 2).** Proceeding with (A): one
  HOME's builds stay serialized and never yield to each other. Options: (A)
  as stated; (B) drop the lock; the check alone. Recommended: (A); confirm.
- **a3. The check reads every network (Decision 5).** Proceeding with (A):
  an overlap with any network, warden's or not, makes the build yield.
  Options: (A) as stated; (B) only `warden-*` networks, leaving a
  concurrent create by another tool to the runtime's refusal as on `main`.
  Recommended: (A): the host's route to the relay breaks either way, and
  one inspect covers both; confirm.
- **a4. The allocation moves into `driver/container` (Decision 4).**
  Proceeding with (A). Options: (A) move `AllocateNetwork` and `Subnet`;
  (B) keep them in `driver/` with the listing passed in. Recommended: (A);
  confirm.
- **a5. `security_boundary: env-relay`, conservatively.** Proceeding with
  (A): declared, with a Security note that says the posture is restored,
  not changed, and what TEST-08 should exercise. Options: (A) `env-relay`;
  (B) `none`: the build's own traffic to its relay stays on its own bridge
  (layer 2, no route), only the host's claim and tunnel were misrouted, and
  the claim token refused them; (C) `host-env`: SEC-01 lists "reaching other
  builds" under build-env and host. Recommended: (A): the per-build network
  is the container build's only path to its relay, two builds shared one,
  and a security review of the restored invariant costs little. Flagged: a
  security boundary's classification.
- **a6. Hyper-V and Firecracker are out of scope (Decision 6).** Proceeding
  with (A): their per-user locks of the same shape are noted, not changed,
  and the archive summary names them for a future design. Options: (A) as
  stated; (B) file a fix item now for each to establish whether their
  resources are shared across users; (C) widen this item to them.
  Recommended: (A), with (B) as Jeff's call in the review: whether two
  users share one Hyper-V or Firecracker host's networks is a question of
  deployment, not shown by any run so far; confirm.
- **a7. Podman's validation blocks, on `container-any` (Validation plan).**
  Proceeding with (A): `f6-validate-container-any`, blocking, on a machine
  with podman (windows-desktop's `podman-machine-default`; the macbook has
  finch only and releases the step). Options: (A) as stated; (B) tracked:
  a native-gap entry, the full release matrix as backstop (TEST-03); (C) on
  `windows-any`, which only windows-desktop serves. Recommended: (A): a wrong
  template fails every podman build, and nothing else exercises podman's
  inspect; (C) would name a host for a platform the change does not depend
  on. Confirm.
- **a8. The yield's pause is a random 0 to 100 ms, with no override
  (Decision 3, Defaults and overrides).** Proceeding with (A). Options: (A)
  as stated; (B) no pause; (C) a configurable pause. Recommended: (A): long
  enough to break two yielders' step, too short to notice, and nothing a
  user would set; confirm.
- **a9. A network that vanishes during the check's reading (Decision 5,
  return r2).** Proceeding with (A): a failed `network ls` or `network
  inspect` is read again, whole, after the 0 to 100 ms pause, up to five
  readings in all, each retry reported with a `[warden]` line; the output of
  a failed reading is never used; after five the build stops as Decision 5
  says. Options: (A) as stated; (B) inspect each name on its own and treat
  a not-found as gone, a named fallback; (C) a per-runtime listing that
  cannot fail on a missing name (podman's `network ls` has subnets; docker
  and nerdctl have none, so they keep (A) or (B)); (D) the partial output of
  a failed inspect when every error is a not-found. Recommended: (A): it
  never drops a network that exists from the check, so Decision 1's
  argument stands as approved, it needs no runtime's error text, and it is a
  bounded retry, not a fallback (GLOBAL-11). Flagged: it changes how the
  check a1 approved reads the runtime, on the env-relay boundary.

## Design

One repository, this one (`repos: []`).

### The allocation (`driver/container/network.go`)

```
allocateNetwork(rt, name) -> subnet:
    unlock := driver.HostLock("network")          # one HOME's builds, as on main
    defer unlock
    for block in 0..31:
        sub := 100.64.87.<8*block>/29, relay .2, build .3
        if network create --driver bridge --subnet sub.CIDR name fails:
            continue                              # the runtime refused it: taken
        nets, err := subnets(rt, w)               # network ls + one network inspect,
                                                  # read again on a failed call, up
                                                  # to 5 readings (Decision 5, a9)
        if err:
            network rm name
            fail "checking the networks after creating <name>: <err>"
        others := every network in nets but name whose subnet overlaps sub.CIDR
        if others is empty:
            return sub
        network rm name                           # yield (Decision 3)
            or fail with the runtime's error and the warden clean fix
        print "[warden] network <cidr> was also created by <first other> at the
               same time; trying the next /29"
        sleep random 0..100 ms
    fail "no available /29 subnet in 100.64.87.0/24" + the warden clean fix
```

`subnets(rt)` runs `network ls --format {{.Name}}` (the listing `clean.go`
already has) and one `network inspect` of every name with the template of
Decision 5, on `ctrctl.Cli` as every other runtime call. When either call
fails it prints the retry line on `w`, pauses and runs both again, up to five
readings; a reading's output is used only when both calls succeeded. Overlap is IPv4
prefix containment either way (`net.ParseCIDR`); IPv6 subnets are ignored,
since the driver allocates IPv4 only. The functions that create, list and
remove are package variables, so tier 0 replaces them with a fake runtime
whose create does no overlap check during a race (Validation plan).

`container.go`'s `setup` calls `allocateNetwork` with the resolved runtime and `"warden-"+id`
in place of `driver.AllocateNetwork`, and `build.subnet` takes the moved
type. The teardown is unchanged: it removes `b.isolatedNetwork`, set only
after the allocation returns, and a failed allocation has removed what it
made.

### What does not change

The `/24`, the `/29` layout and the relay and build addresses; the claim
and the tunnel (a misrouted claim is still refused by the token); DRV-55's
lock directory and the build lock; `clean`, which already lists and removes
`warden-*` networks.

### The book

- `overview.md`, the container driver's pseudocode (FLOW-15): the line
  "start the relay container on a per-build network" gains the allocation:
  a free `/29` created, then checked against the runtime's networks, and
  yielded on an overlap.
- `architecture.md`'s container outline: "Create isolated Docker network
  (100.64.x.0/29)" names the check.
- `contributing/structure.md`'s allocation line: the allocation is in
  `driver/container`.

The user guide gains nothing: no key, flag or command changes, and the
yield line explains itself (UX-01 is met by the output reference where the
driver's `[warden]` lines are listed, if they are; Plan checks).

### Area map

The design needs no area or link the map lacks.

## Defaults and overrides

New:

- **The post-create check reads every network the runtime has** (Decision
  5, a3). Obvious: an overlap with any network breaks the host's route to
  the relay. No override: it is the allocation's correctness, not a
  preference.
- **The subnet listing's template, by the resolved runtime** (Decision 5).
  docker and finch: `.IPAM.Config`; podman: `.Subnets`. Overridden only by
  which runtime is used (`--runtime`, `[driver.container] cli` and
  `WARDEN_CTR_CLI` as today); not a fallback: one template per runtime,
  never one tried after the other.
- **The yield's pause: random 0 to 100 ms** (Decision 3, a8). No override.
- **The check's reading is retried up to five readings in all** (Decision
  5, a9, return r2), on a failed `network ls` or `network inspect`, each
  retry after the same random 0 to 100 ms pause and reported as `[warden]
  reading the runtime's networks failed (<error>); reading them again (<n>
  of 5)`. Obvious: a network removed mid-reading is the race this design
  handles, and five readings outlast any removal but steady churn. No
  override, like the pause. Not a fallback: the same calls with the same
  arguments, reported as they happen (GLOBAL-11). Not retried: a parse
  failure, an empty listing, an unknown runtime.

Unchanged, named because the finding is about them:

- **The network lock's directory**, `driver.LockDir()`: the user cache
  directory, `buildwarden/locks`, DRV-55's directory. Overridden as the
  platform's cache directory is: `XDG_CACHE_HOME` on Linux, HOME on macOS,
  `LocalAppData` on Windows. After this change its location decides only
  which builds yield-free serialization covers, not correctness.
  `LockDir()`'s use of the temporary directory when `os.UserCacheDir()`
  fails is `main`'s and is not touched here; it is a fallback GLOBAL-11
  would ask to be named, recorded for a future item.
- **The address range**, `100.64.87.0/24` in `/29` blocks, scanned from the
  first: no override, as on `main` (`ContainerBaseCIDR`; `warden`'s config
  refuses a VM link inside it).

Named fallbacks: **the yield** (Decision 3). Triggered when the check after
a successful create finds another network on an overlapping subnet; the
build removes its network and goes on to the next block, as it does when
the runtime refuses one. Seen as the `[warden] network ... was also created
by ... at the same time; trying the next /29` line. Dropped: retrying the
same block, and keeping a block whose check could not run (Decision 5);
and, at return r2, treating a network that `network inspect` reports not
found as gone, and using what a failed inspect printed (Decision 5's
alternatives (b) and (d), a9): each would rest on matching the runtimes'
error text, and a misread error would drop a live network from the check.

## Cross-driver impact

- **container**: the change (Design).
- **qemu, vz, hyperv, firecracker**: declared because `driver/subnet.go` is
  a shared `driver/*.go` file (tier 1's shared list). None calls
  `AllocateNetwork` or uses `Subnet`; the symbols they use from that file
  (`RandAlphaNum`; `ContainerBaseCIDR` through `cmd/warden` and
  `driver/buildlink`) stay. Hyper-V's `HostLock("hyperv-network")` and
  Firecracker's slot locks have the same per-user shape and are not
  changed (Decision 6, a6).

## Security note

**Boundary.** Build environment and relay (GLOBAL-06), declared
conservatively (a5). For the container driver the per-build bridge network
is the build's only path to its relay; the netns rules send 53, 80 and 443
to the relay's IP and drop the rest.

**Posture.** Restored, not changed. With the defect two builds' bridges had
one subnet in one runtime. Each build's own traffic stayed on its own
bridge (the relay's IP is on the same layer-2 segment, with no route
involved), so no build was seen reaching the other's relay; the host's
claim and tunnel, which go through the published port and the runtime's
routing, reached the wrong relay and were refused by its claim token. With
the fix no two live builds' networks overlap, whatever HOME or user
started them. The check adds no network path and no privilege: it reads the
runtime's network list with the runtime the build already uses. Nothing
else in isolation, the relay or the ledger changes.

**TEST-08.** The suite should exercise: (1) two container builds started
together under two HOMEs on one runtime get disjoint `/29`s and relay IPs;
(2) a build environment cannot reach another concurrent build's relay IP
or published claim port (Class 1, "reaching other builds"); (3) a claim sent
to the wrong relay is refused (the token, unchanged). Container coverage is
best-effort under SEC-01.

## Validation plan

**Tier 0** (`go test ./driver/container/...`, every platform, TEST-01): a
fake runtime (package variables for create, list and remove) with a
network store whose create can be made to skip its overlap check, as
finch's does in a race:

- no overlap after create: the block is kept, no yield line;
- the interleaving of Decision 1: A creates, B creates, A lists and sees
  B, so A yields and takes the next block; B lists after A's removal and
  keeps the first; the two subnets differ;
- both yield (each saw the other): both move on, take different blocks, two
  yield lines;
- an overlap with a non-warden network makes the build yield (a3);
- the refusal path (`create` fails) tries the next block with no listing;
- a listing failure or an unparseable output: the build's network is
  removed and the error quotes the runtime;
- a network removed between `network ls` and `network inspect` (the fake's
  inspect fails as a whole on a name it no longer has, as docker's does):
  one retry line, the second reading is used, the build goes on; a reading
  that fails five times stops the build with the count and the last error,
  its network removed; a parse failure is not retried (a9);
- the race test's fake removes yielded networks between other builds'
  `ls` and `inspect`, so the retry runs under the race;
- a removal failure on a yield stops with the runtime's error and the
  `warden clean` fix; all 32 blocks taken: `main`'s error with the fix;
- the per-runtime template: docker and finch use `.IPAM.Config`, podman
  `.Subnets`; each parses a captured sample of that runtime's output (the
  native runs below capture finch's and podman's; docker's from tier 1);
- a race test with real goroutines on the fake store (`-race`), 50
  allocations in two groups with two lock directories: no two kept subnets
  overlap.

**Tier 1** (the `integration` workflow, docker on a hosted Ubuntu runner):
runs because `driver/container/` and the `driver/` root change; every build
there runs the check with docker's template. No new integration case: a
race on docker's daemon would test the daemon, and the check is shown by
tier 0 and finch.

**Tier 2, blocking** (FLOW-09), seeded as Publish steps:

- `f6-validate-macos-finch`: on the macbook, finch v1.19.0 or later, the
  branch after consolidation. (1) `concurrency/xhome.sh` from the case-6
  logs: two builds, one with another HOME, 4 trials: all 8 succeed, the
  logs show different subnets, and a yield line appears in at least one
  trial or the trial's networks show no overlap. (2) The same with three
  builds over two HOMEs, 4 trials: all succeed. (3) One HOME, 3 concurrent
  builds, 4 trials: all succeed and no yield line (the lock still
  serializes, a2). (4) Driver-contract's case 6 (clean keeps another HOME's
  running build) passes. (5) Capture `finch network inspect` with the
  template for the tier-0 sample. (6) `go test ./driver/container/...` on
  macOS. (7) Capture how nerdctl fails on a missing name (return r2, a9):
  `finch network inspect --format <template> bridge <a warden-* network>
  warden-gone`, its exit code, standard output and standard error; a run
  that exits 0 while omitting the missing name is recorded too (safe: the
  name is gone), one that exits 0 and omits a network that exists is a
  finding. Leave no `warden-*` network behind (`finch network ls`).
- `f6-validate-container-any`: on a machine with podman (windows-desktop's
  `podman-machine-default`, started for the run and stopped after, as its
  earlier runs did). (1) `warden build --driver container --runtime podman`
  of a small project succeeds and its ledger verifies. (2) Two concurrent
  builds succeed with different subnets. (3) Capture `podman network
  inspect` with the template for the tier-0 sample. (4) The same capture of
  a missing name as macos-finch's case 7, with `podman network inspect`
  (a9). A machine without podman releases the step.

Docker's behaviour on a missing name is known (Decision 5: rc 1, the found
networks printed, `network <n> not found`); the design does not depend on
any runtime's, only on a failed call exiting non-zero, and the captures
make the tier-0 fake's failure match each runtime's.

No tracked gaps: docker is tier 1's; Linux finch (no VM) shares nerdctl's
template with macOS finch, and the full release matrix covers it.

## Implementation plan

Planned from the design as approved at da4f95c (Design review r2, the
re-review of return r2's delta; r1, approved at 8c9c573, stands for the
rest). No rule changes (`rule_changes: []`), so no rule-change task. TEST-08
runs at the release, not here; the Security note is its input. Decision 6
changes no code: Hyper-V's and Firecracker's locks, and `LockDir()`'s
temporary-directory fallback (Defaults and overrides), are named in the
Archive summary at Publish (FLOW-12), not here.

**Status at re-entry (f2-plan-r2).** Tasks 1 to 4 are done at e64bcfb
(planned at 7341fd8 from the r1 approval). Return r2 (from f3-implement,
2026-11-29: a network removed between `network ls` and `network inspect`
fails docker's inspect as a whole, so the check itself failed a build)
changes Decision 5 only, by the retried reading (a9). Reconciled against
da4f95c (FLOW-06): task 1 is reworked by the new task 1a, its template,
parsing and overlap helper standing; task 2 is reworked by 1a's signature
only, in the same commit as 1a (`overlapping` and `subnets` take `w`, and
the check's error after five readings carries the count); tasks 3 and 4
stand unchanged, done; task 5 (not started) gains the a9 cases of the
Validation plan's tier 0 and a fake inspect that fails as a whole on a
missing name; task 6 (not started) stands, the book's lines not naming the
reading; task 7 runs again after 1a and 5; and for task 8 the kept
`f6-validate-macos-finch` and `f6-validate-container-any` steps carry the
missing-name captures (cases 7 and 4) in their notes, no step added or
removed.

Remaining, in order: 1a, 5, 6, 7 (8 is phase 6's).

1. **Done (a31d250, e64bcfb).** **Add `driver/container/network.go`: the
   moved type and the runtime calls (Decisions 4 and 5; GLOBAL-10,
   GLOBAL-11, GLOBAL-07, ORCH-01).** An unexported `subnet` type with the
   fields of `main`'s `driver.Subnet` (`CIDR`, `RelayIP`, `BuildIP`).
   Package variables for the runtime calls, so tier 0 can replace them:
   create (`ctrctl.NetworkCreate` with driver `bridge` and the block's
   subnet), remove (`ctrctl.NetworkRm`), and the listing; and one for the
   pause, so tier 0 records it instead of sleeping. `subnets(rt)` runs
   clean.go's `listNetworks` through `listNames`, then one `network inspect
   --format <template>` of every listed name on `ctrctl.Cli`, the template
   chosen by `rt` as Decision 5 gives it: `finch` and `docker` `{{.Name}}
   {{range .IPAM.Config}}{{.Subnet}} {{end}}`, `podman` `{{.Name}} {{range
   .Subnets}}{{.Subnet}} {{end}}`, and any other name an error, not a
   default (GLOBAL-10). It returns each network's name with its IPv4
   subnets, parsed by `net.ParseCIDR`; IPv6 entries are skipped, a network
   with none (`host`, `none`) has nothing to overlap, and a line or subnet
   that does not parse is an error that quotes the runtime's output
   (GLOBAL-11). An overlap helper: two IPv4 prefixes overlap when either
   contains the other's network address.

1a. **Rework `subnets` in `driver/container/network.go` (Decision 5, a9;
   Defaults and overrides; GLOBAL-09, GLOBAL-11, UX-04; FLOW-06 rework of
   tasks 1 and 2).** `subnets(rt, w)` takes the template first:
   `inspectTemplate`'s error (an unknown runtime) returns at once, before
   any call. Then a reading is `networkNames` and, when it succeeds,
   `networkInspect` of every listed name, with the same arguments each time.
   When either call returns an error and fewer than five readings have run,
   it prints `[warden] reading the runtime's networks failed (<err>);
   reading them again (<n> of 5)` on `w`, where `<n>` is the reading about
   to run (2 to 5), calls `yieldPause(rand.N(maxYieldPause))` (Decision 3's
   pause, no override) and reads again. A constant `maxReadings = 5` sits
   beside `maxYieldPause`, with a comment naming it as Defaults and
   overrides' bound. The output of a failed reading is discarded, not
   parsed, not even what a failed inspect printed (Decision 5's dropped
   alternatives (b) and (d)). An empty listing and a `parseSubnets` error
   are returned at once, not retried. After the fifth failed reading it
   returns an error naming the count and quoting the last call's error
   (`reading the networks failed 5 times: <last err>`), which `scanBlocks`
   wraps as today ("checking the networks after creating <name>: ...")
   after removing the network it created. `overlapping(rt, name, cidr, w)`
   takes `w` and passes it; `scanBlocks` passes its `w`, so the retry
   lines go to the driver's standard error with the yield line. Nothing
   else in `scanBlocks` or `allocateNetwork` changes.

2. **Done (d3bcde0, e64bcfb); its signature reworked by 1a.** **Add
   `allocateNetwork(rt, name, w)` in `network.go` (Decisions 1, 2 and 3;
   GLOBAL-09, GLOBAL-11, UX-04, DRV-55).** As Design's pseudocode, with the
   comment carrying Decision 1's argument in place of `main`'s comment on
   `AllocateNetwork`. It takes `driver.HostLock("network")` as on `main`
   (DRV-55's directory, unchanged); scans blocks 0 to 31 once each; a refused
   create goes to the next block with no listing; after an accepted create it
   calls `subnets(rt, w)` (through `overlapping`): on an error it removes
   `name` and fails with "checking the networks after creating <name>:
   <err>", a failed removal named in the same message, not dropped
   (Decision 3's removal rule); with no other network on an overlapping
   subnet it returns the block; otherwise it removes `name` (a failure stops
   the build with the runtime's error and the fix "run `warden clean` to
   remove leftover networks of builds that are no longer running", through
   `driver.Fixable`, not retried), prints `[warden] network <cidr> was also
   created by <first other> at the same time; trying the next /29`, pauses
   a random 0 to 100 ms (`math/rand/v2`; no override, a8) and goes on. With
   every block used: `no available /29 subnet in 100.64.87.0/24` with the
   same `warden clean` fix, through `driver.Fixable` (UX-04). The line goes
   to the driver's standard error with the other `[warden]` lines, so the
   function takes that writer `w` (`req.Stderr`, or `os.Stderr` when it is
   nil, as `logInfo` picks).

3. **Done (c134f6f).** **Rework `driver/container/container.go` (Design,
   "The allocation"; ORCH-01).** `setup` calls `allocateNetwork(b.d.runtime,
   "warden-"+b.buildID, <the request's writer>)` in place of
   `driver.AllocateNetwork`; `build.subnet` is the `subnet` type. The
   "Allocating network..." line, the teardown and `b.isolatedNetwork`'s
   assignment after the call are unchanged. `run_test.go`'s
   `driver.Subnet{RelayIP: ...}` becomes `subnet{RelayIP: ...}`; any other
   use the compiler finds is changed the same way.

4. **Done (294e7b8).** **Rework `driver/subnet.go` (Decision 4; ORCH-01,
   FLOW-15).** Remove `Subnet` and `AllocateNetwork` and the imports only
   they used (`fmt`, `ctrctl`); keep `WardenBaseNet`, `ContainerBaseCIDR`,
   `anumRunes` and `RandAlphaNum` with their comments. `driver/subnet_test.go`
   has cases of `RandAlphaNum` only, so nothing moves or is dropped. Confirm
   with `go build ./...` and `grep -rn 'AllocateNetwork\|driver\.Subnet'`
   that nothing in `cmd/`, `driver/`, `conformance/` or `tools/` still names
   them (qemu, vz, hyperv and firecracker do not, Cross-driver impact).

5. **Tier 0 tests in `driver/container/network_test.go` (Validation plan,
   tier 0; TEST-01, TEST-02 tier 0, GLOBAL-07, GLOBAL-11).** Pure Go, no
   runtime, so they run on every platform. A fake runtime replaces the
   package variables of task 1: an in-memory network store whose create
   refuses an overlapping subnet unless told to skip the check (as finch's
   create does in a race), whose inspect fails as a whole, with a non-zero
   error naming the missing network, when a name it is given is no longer
   in the store (as docker's does, Decision 5), and with hooks that order
   calls between two allocations; the pause is recorded, not slept. One
   case per bullet of the Validation plan's tier 0:
   - no overlap (kept, no yield line);
   - the Decision 1 interleaving (A creates, B creates, A lists and yields,
     B lists after A's removal and keeps the first block; the subnets
     differ);
   - both yield (two yield lines, different blocks);
   - an overlap with a non-warden network yields (a3);
   - a refused create tries the next block with no listing;
   - a listing failure and an unparseable output (the network removed, the
     error quotes the runtime);
   - a9: a network removed between `network ls` and `network inspect`:
     one retry line (`reading them again (2 of 5)`), one pause, the second
     reading is used and the build goes on; a reading that fails five times
     stops the build with the count and the last error, four retry lines,
     its network removed; a parse failure, an empty listing and an unknown
     runtime are not retried (no retry line, one reading);
   - a removal failure on a yield (the runtime's error and the
     `warden clean` fix); all 32 blocks taken (`main`'s message with the
     fix);
   - the per-runtime template: `finch` and `docker` select `.IPAM.Config`,
     `podman` `.Subnets`, another name errors; each parses a sample in
     `driver/container/testdata/` (`network-inspect-docker.txt`,
     `-finch.txt`, `-podman.txt`), seeded from the runtime's own output
     where Implement can run it (docker) and otherwise from its documented
     format, and compared with the native captures in task 8;
   - the race case: 50 allocations on real goroutines in two groups, each
     group serialized by its own lock standing in for one HOME's lock file
     (a `sync.Mutex` per group; the file lock itself is
     `driver/hostlock_test.go`'s), against one fake store whose create
     skips its check and whose yielded networks are removed between other
     allocations' `ls` and `inspect`, so the retry runs under the race; no
     two kept subnets overlap.

   Run `go test -race ./driver/container/...`.

6. **The book (Design, "The book"; FLOW-15, UX-01).** `concepts/overview.md`,
   the container driver's pseudocode: "start the relay container on a
   per-build network" gains the allocation (a free `/29` created, checked
   against the runtime's networks, yielded on an overlap).
   `concepts/architecture.md`'s container outline: "Create isolated Docker
   network (100.64.x.0/29)" names the check. `contributing/structure.md`:
   `driver/subnet.go`'s line ("Subnet allocation, utilities") becomes the
   address constants and utilities; the container tree gains
   `network.go  # The per-build network: allocation and its check`; and
   "Dynamic subnet allocation" says the allocation is in `driver/container`
   and is checked after create. UX-01 checked: no guide page lists the
   driver's `[warden]` progress lines (`guide/output.md` documents the output
   directory, `guide/drivers.md` names the isolated network only), and no
   key, flag or command changes, so no reference doc is owed; the retry line
   of 1a, like the yield line, is a progress line no page lists.

7. **The fast gate and the checkpoint (TEST-01, TEST-02 tier 0, FLOW-17).**
   After 1a, 5 and 6: `make test` and `make lint` green, `GOOS=darwin make
   lint` and `GOOS=windows make lint` too (`driver/` root and
   `driver/container` build on all three, GLOBAL-07); then push the branch.
   Tier 1 (TEST-02 tier 1, the `integration` workflow on docker) runs on the
   PR because `driver/container/` and the `driver/` root change: every build
   there runs the check with docker's template, no new case (Validation
   plan).

8. **Native validation (TEST-02 tier 2, FLOW-09, TEST-03; Validation plan).**
   Not Implement's: the blocking `f6-validate-macos-finch` and
   `f6-validate-container-any` steps Design seeded run on the branch after
   consolidation, with the cases their notes give. Their captures of
   `finch network inspect` and `podman network inspect` with the template
   (macos-finch case 5, container-any case 3) are compared with task 5's
   `testdata/` samples; their missing-name captures (macos-finch case 7,
   container-any case 4, a9) are compared with task 5's fake inspect: a
   runtime whose inspect of a missing name exits 0 and omits it is safe and
   recorded, one that exits 0 and omits a network that exists is a finding.
   A sample that differs in shape, or a fake whose failure does not match
   the runtime's, is a finding of the step and returns the feature to
   Implement (FLOW-06). No step is added or removed.

## Design review

- r1, 2026-11-29: approved at 8c9c573. Jeff reviewed the design in the
  attended session (workflow-human).
  - a1 (A), check and yield, on Jeff's rule: a random block with limited
    retries if a collision only needs a retry and fails gracefully without
    affecting the other build, otherwise check and yield. The evidence:
    a collision shows only at the claim, after the network and relay are
    up, with a misleading error, and the other build's relay receives the
    stranger's claim; so check and yield.
  - a5 (A) `env-relay`; a6 (A) out of scope, noted.
  - a2, a3, a4, a7, a8 as recommended (batch).
  - Nothing was folded in.
  - sitting: 14:12-14:25 UTC, asks: 5 (1 a batch covering a2, a3, a4, a7 and a8)
- Return r2, 2026-11-29, from f3-implement (FLOW-06), awaiting re-review of
  the delta from 8c9c573: Decision 5 gains the bounded, reported retry of
  the check's reading and its alternatives; question a9 (flagged); Defaults
  and overrides names the bound and the dropped not-found fallback; the
  Validation plan gains the a9 tier-0 cases and the native missing-name
  captures; the Implementation plan gains task 1a and the reconciliation.
  Nothing else changed.
- r2, 2026-11-30: approved at da4f95c. Jeff re-reviewed return r2's delta
  (Decision 5's re-read, a9) in the attended session (workflow-human); r1,
  approved at 8c9c573, stands for everything else.
  - a9 (A): a failed reading is read again, whole, up to five readings, each
    retry reported; a failed reading's output is never used.
  - Nothing was folded in.
  - sitting: 18:54-19:00 UTC, asks: 2

## Consolidation

Filled at Publish, 2026-11-30 (FLOW-10, FLOW-15), on the branch at
`ef06eac`, after `f6-merge-main` merged `origin/main` at `7af045e`
(`6980962`). Review's report is `c319489815fa` (tier 2, pass: MUST 0,
SHOULD 1).

**Landed on `main` since the fork.** The branch forked from `8fafdf2`.
Since then: #155 `install-check-finch-vm-stopped` (`install-macos.sh`
asks `finch vm status` and never starts finch's VM; its design; its
tests in `tools/workflow/native/`) and #156 `fix/goreleaser-before-hook`
(`.goreleaser.yaml`, CI's release-config job). Neither touches a path of
this branch; the merge was clean. One term in common: #155's `finch vm
status` and its `Running` state, which `f6-validate-macos-finch` uses
("leave the VM Running, as found"); the wording agrees. No abstraction or
seam to reconcile (`seams: []`, so no **Specification changes** section,
LOOP-02).

**Items in flight on the same ground.** None. Of the queue's items with a
remote branch (`native-wrapper-api-key-auth`, `prebuilt-artifacts`,
`relay-collector-failure-fails-open`, `relay-release-forms-spec` on
`program/componentization`, `workdir-in-context`), none changes
`driver/container/`, `driver/subnet.go` or the book pages this branch
edits, and `git merge-tree` of each with this head is clean, as is
`program/componentization` with this head.

**Review's finding and notes, taken.**

- *Finding 1 (TEST-06, SHOULD): fixed.* `TestScanBlocksRace` fails when
  more than 5 of its 50 allocations stop after five failed readings
  (measured 0 or 1 per run). While measuring, the old test also failed its
  own `retries == 0` check at `-cpu 8` in 6 of 500 runs: the two groups
  never met, so nothing yielded and nothing was retried. Its store,
  `raceStore`, now makes the two groups' first creates meet on one block
  (the first create waits, up to 10 s, for a second) and removes a network
  outside the range after each of the first three listings, so every run
  yields and retries; the test asserts a yield and 3 or more retries.
  Under `-race`: 300 runs each at `-cpu 1, 2, 4, 8` and 500 each at `-cpu
  1, 2, 4, 8, 16`, all pass; at most one stop per run (0 at `-cpu 1`; 2,
  6 and 10 runs of 300 with one stop at 2, 4 and 8), at least one yield in
  every run. Test-only, within plan task 5.
- *FLOW-15, informational: taken.* `overview.md`'s allocation now says a
  failed reading is read again, whole, after the pause, up to 5 readings,
  each retry reported, and the fifth failure removes ours and fails.
- *Implement's departures, accepted by Review (items 4 to 6):* the fake's
  churn model (`deferRm`: a removed network stays listed until the next
  inspect drops it, as docker's inspect fails whole on a missing name;
  teardown drops at once); the retry line's error prefixed with the call
  that failed (`listing networks: ` or `inspecting networks: `), the
  runtime's error still quoted whole (UX-04, no new path, GLOBAL-11); the
  fake's name, `fakeNetworks`. Item 3, the race test accepting a stop that
  kept nothing and left no network, matches Decision 5 and is now bounded
  (above).
- *Tier-1 hints, dismissed by Review (items 1 and 2), for the PR body:*
  GLOBAL-04 on `driver/`: the change there is the removal of `Subnet` and
  `AllocateNetwork` (Decision 4, a4), which `main` never tested;
  `subnet_test.go` covers `RandAlphaNum`, unchanged, and the moved code is
  tested in `driver/container/network_test.go`. BOOT-07 on
  `container.go`: the allocation call, the field's type and
  `stderrOfReq` change; the bootstrap diagram, BOOT-01 to BOOT-06, the
  per-driver mapping and the deviation register do not, so no model
  change.
- *Security reading:* within the Security note; no posture change
  (Review's `security-note -ref diff` record at `c319489815fa`).

**Sweep (FLOW-15).**

- *Dead code.* `make deadcode` lists what it lists on `main` at `7af045e`
  (17 on Linux, 20 on macOS, 26 on Windows; compared line for line,
  positions aside).
- *Duplication.* `networkNames` repeated `runCLI`'s three lines that add a
  runtime command's standard error to its error; both now call
  `withStderr` in `container.go`, behaviour unchanged. The listing reuses
  `clean.go`'s `listNetworks` and `listNames`. `overlaps` is the only
  prefix-overlap test in the tree.
- *Overview.* `overview.md`'s container pseudocode carries the allocation,
  its check, the yield and the re-read; `architecture.md` and
  `contributing/structure.md` agree with `network.go`. No doc names
  `driver.AllocateNetwork` or `driver.Subnet` any more.
- *Terminology.* The code, the guide (`drivers.md`, "Concurrent builds on
  one runtime"), the book and this design use "reading" for one `network
  ls` and `network inspect`, "yield" for giving up a block, and "the yield
  line" and "the retry line" for the two `[warden]` lines, with their text
  as `network.go` prints it.
- Noticed, not this branch's: `gofmt -l` lists `driver/vz/network.go`
  (field alignment in `NetworkSubnet`) on `main`; no gate runs `gofmt -l`
  on it and nothing fails, so nothing is filed.

**Rules proposed:** none. **Follow-ups filed:** none. **Regressions
`main` already has:** none found.

**`dist/wf check`**, its trial-merge lines: it printed none at
`ef06eac`.

**Gates** at `ef06eac`: `make test` passes; `go test -race -count=1
./driver/container/ ./driver/` passes; `make lint` passes for Linux,
macOS and Windows (`GOOS=darwin`, `GOOS=windows`; tier 1 against
`origin/main`: 0 MUST, 0 MUST-review, 0 SHOULD, the 2 hints above).
Native validation (`f6-validate-macos-finch`, `f6-validate-container-any`)
runs next, on this branch.

**2026-11-30, at `f6-open-pr`** (FLOW-10, FLOW-15). `origin/main` had moved
to `6942cc7` (#158 `native-wrapper-api-key-auth`: `tools/workflow/native/`,
`docs/design/native-wrapper-api-key-auth.md`); merged at `e60154c`, clean,
no path, term or seam of this branch's. Native validation compared with the
tier-0 samples (plan task 8):

- *Inspect output (macos-finch case 5, container-any case 3).* The shape is
  the samples' (a name, then each subnet followed by a space, one network a
  line), so nothing returns to Implement. Their content was not real: the
  finch and podman samples carried lines neither runtime printed (`host`,
  `none`, a dual-stack network). Fixed at `af580b7`: each sample is now the
  capture itself (finch v1.19.0's `bridge 10.4.0.0/24` and podman 5.8.9's
  `podman 10.88.0.0/16`, each with `warden-csxhr-sample
  100.64.250.0/29`), `TestNetworkTemplates` expects them, and the
  dual-stack parse keeps its own case, `TestParseSubnetsDualStack`.
- *A missing name (macos-finch case 7, container-any case 4, a9).*
  podman 5.8.9 prints the networks it found and exits 125 with `Error:
  network warden-gone: network not found`: it fails as a whole, as the
  fake (docker's) does. finch v1.19.0 prints the networks it found, logs
  `no network found matching: warden-gone` and exits 0: it omits only the
  missing name, which is safe and recorded (the name is gone); no network
  that exists was omitted. No finding.

Gates at `af580b7`: `make test`, `go test -race ./driver/container/...`,
`make lint` for Linux, macOS and Windows: pass. Follow-ups filed: none.

## Rollback notes

None: nothing validated was found wanting or reverted.

## Archive summary

Designed 2026-11-29 (r1, approved at `8c9c573`), returned once from
Implement (r2: a vanished network during the check's reading), re-approved
at `da4f95c`, reviewed by tier 2 at `c319489815fa` (0 MUST, 1 SHOULD,
TEST-06, fixed in consolidation at `ef06eac`), validated on macos-finch
(finch v1.19.0, macbook) and container-any (podman 5.8.9,
windows-desktop), published 2026-11-30.

- **Built.** The container driver's per-build `/29` allocation moved from
  `driver/subnet.go` (`AllocateNetwork`, `Subnet`) into
  `driver/container/network.go` (`allocateNetwork`, unexported). After each
  `network create` the runtime accepts, the driver reads every network the
  runtime has (`network ls`, then one `network inspect` with a template by
  runtime: `.IPAM.Config` for docker and finch, `.Subnets` for podman) and,
  on any other network overlapping its block, yields: removes its network,
  prints `[warden] network <cidr> was also created by <other> at the same
  time; trying the next /29`, pauses a random 0 to 100 ms and tries the
  next block. A failed reading is read again, whole, up to five readings,
  each retry reported; a failed reading's output is never used. The per-HOME
  `HostLock("network")` stays. The scan's bound (32 blocks) and `main`'s
  exhaustion error stay, with a `warden clean` fix added.
- **Decisions taken:** check after create and yield, no shared lock (a1);
  keep the per-HOME lock so one HOME's builds never yield (a2); read every
  network, not only `warden-*` (a3); the allocation in `driver/container`
  (a4); `security_boundary: env-relay`, declared conservatively, posture
  restored and not changed (a5); one template per runtime, chosen by name;
  a random 0 to 100 ms pause, no override (a8); the whole reading retried,
  bounded at five (a9).
- **Rejected:** a lock every user shares in a fixed machine-wide directory
  (per-user temporary directories on macOS, a local denial of service, and
  it misses runtimes reached remotely); a lock keyed to the runtime in the
  per-user directory (same defect); a mutex inside the runtime; a random
  block with no check (rarer, not impossible); the smaller name keeping the
  block (unsafe); per-name inspect treating not-found as gone, and using a
  failed inspect's partial output (both rest on runtimes' error text, and
  a misread error drops a live network from the check); a JSON decoder
  with both runtimes' fields optional.
- **For a future design on these concepts.** Correctness rests on one
  property of the runtime: a create that has returned is seen by a listing
  started after it (Decision 1's argument); a runtime without it breaks
  the check. The runtimes differ on inspecting a missing name: docker
  (29.9.3) exits 1 and podman (5.8.9) exits 125, both printing what they
  found; finch (nerdctl, v1.19.0) exits 0 and omits the missing name. The
  design relies only on a failed call exiting non-zero and never on that
  partial output. finch's `network create` refuses an overlapping subnet in
  sequence but not when two creates race. Hyper-V's
  `HostLock("hyperv-network")` and Firecracker's slot locks have the same
  per-user shape and are out of scope (a6), as is `driver.LockDir()`'s
  unnamed fallback to the temporary directory (GLOBAL-11).
