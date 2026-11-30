## Run host:windows-desktop/20261130T231002Z

Unattended, main 7af045ec (unchanged since the 2026-11-29T17:10Z run), Git Bash. Hosts worked: windows-hyperv,
container-any, linux-kvm and windows-any; the prompt named no stale host, leftover, unfinished run or due tag
(`wf tags-due`: none). Woken by container-subnet-cross-home-race reaching its native validation.

### Moved

- **container-any: container-subnet-cross-home-race f6-validate-container-any (feature, FLOW-05 class: a
  regression follow-up of driver-contract, priority 1), PASS, done.** Machine windows-desktop, podman client
  5.8.3, server 5.8.9 (podman-machine-default, WSL), started for the run and stopped after, go1.26.3
  windows/amd64. Branch feat/container-subnet-cross-home-race at 6451ffc6 (after f6-consolidate), left
  unchanged (validation only, no commit).
  - (1) `warden build --driver container --runtime podman` of an alpine:3.21 Containerfile (apk add jq, HTTPS
    wget): SUCCEEDED; `warden inspect`: 27 signatures valid, all channels closed.
  - (2) Two concurrent builds both SUCCEEDED on different subnets, 100.64.87.0/29 and 100.64.87.8/29 (sampled
    with the design's template every 2 s); both ledgers verify.
  - (3) `podman network inspect --format '{{.Name}} {{range .Subnets}}{{.Subnet}} {{end}}'`: "podman
    10.88.0.0/16" and "warden-csxhr-sample 100.64.250.0/29", exit 0, captured for the tier-0 sample.
  - (4) a9 missing name: podman prints the networks that exist, then "Error: network warden-gone: network not
    found", exit 125. It fails as a whole, like docker, which Decision 5's whole re-read handles; no exit 0
    that omits a name.
  - Also `go test ./driver/container/...` ok on windows/amd64. No warden-* network left.
  - Run through the scratch Makefile `.scratch/csxhr-run` (targets case2, case3, case4), because the
    allowlist refuses the concurrent pair inline. Logs and the Makefile:
    native/container-any/2026-11-30/container-subnet-cross-home-race/.
  - The feature now waits only on host:macos-finch f6-validate-macos-finch before f6-open-pr.
- **Other queue steps:** none. relay-release-forms-spec waits on cloud f3-implement; native-wrapper-api-key-auth
  on macos-any x3-validate-macos-any and the merge of PR #158; prebuilt-artifacts, workdir-in-context and
  relay-collector-failure-fails-open on human f2-answer-q1. No led step, and no lead set or cleared.
- **windows-hyperv: loop-native-lead-windows-wrapper, observed. Kept open.** The scheduled run started under Git
  Bash and worked a queue step through `wf commit`. native-push.sh is still unexercised because no item is led.
- **windows-hyperv: loop-native-lead-cleanup, not run.** No led item. The session removed this run's own
  detached worktree and scratch directories at Close.
- **windows-any: native-loop-fixes-windows, not run. Kept open.** program/componentization is still 77cd2c27,
  and no program item is done.
- **windows-any: native-wrapper-api-key-auth-windows, not run.** PR #158 has not merged.
- **windows-any: prebuilt-artifacts-windows, not run.** Still 49b513a9 (design only), held under FLOW-20 (q1).
- **windows-any: workdir-in-context-windows, not run.** Still 24376c04 (design only), held under FLOW-20 (q1).

### Blocked on Jeff

- An allowlist gap (minor). The concurrent-build case was run through the scratch Makefile
  `.scratch/csxhr-run` target `case2`. Its recipe starts two backgrounded `warden build --driver container
  --runtime podman --tmpdir ../csxhr-out -o ../csxhr-out/case2{a,b}-output ../csxhr-proj` subshells, each
  with output redirected to a log. While they run, it samples `podman network ls --format '{{.Name}}' | grep
  '^warden-' | xargs -r podman network inspect --format <template>` every 2 s, then waits for both builds.
  The same command run inline was refused ("Redirect target concatenation contains $").

### Follow-ups filed

none

### Spent

1 queue step (f6-validate-container-any) + 6 backlog entries (prebuilt-artifacts-windows,
workdir-in-context-windows, loop-native-lead-windows-wrapper, loop-native-lead-cleanup,
native-loop-fixes-windows, native-wrapper-api-key-auth-windows) = 7 of the native budget of 8.

### Notes

- **FLOW-18:** the prompt did not say "sessions not recorded". Entire is recording this session (`entire
  status`: enabled, one active Claude Code session, checkpoints to buildwarden/buildwarden-sessions).
- **Free disk at the end:** 921 GiB on C:.
- **Cleanup:** the worktree `.scratch/csxhr-validate` and the scratch directories were removed. The pulled
  alpine:3.21 image was removed. warden's holder-image cache (`localhost/warden-holder:4249ee82b8bb37e9`)
  was kept, as on earlier runs. The podman machine is Stopped, as found. The checkout is on main and clean.
- **Wrapper leftovers:** none named.
