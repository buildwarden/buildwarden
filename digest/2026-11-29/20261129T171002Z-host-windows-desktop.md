## Run host:windows-desktop/20261129T171002Z

Unattended, main 7af045ec (#156 since the 11:10Z run), Git Bash. Hosts worked: windows-hyperv,
container-any, linux-kvm and windows-any; the prompt named no stale host. Woken by a due tag.

### Moved

- **Tag created:** buildwarden/buildwarden **v0.7.0-dev.3** at 77cd2c27
  (77cd2c276c9cd80424b3c1af66d78c798ab8479e, program trunk program/componentization, due since
  2026-11-29T15:08:25Z), by `tools/workflow/native/native-tag.sh` ("* [new tag] v0.7.0-dev.3 ->
  v0.7.0-dev.3"); recorded with `wf record -kind tag` in program/records.yaml and pushed through `wf commit`.
  The push starts the repository's release workflow.
- **Queue steps:** none. `wf next` offered no step to any of the four hosts:
  - container-subnet-cross-home-race waits on human f2-design-review-r2;
  - relay-release-forms-spec waits on human f2-design-review;
  - prebuilt-artifacts, workdir-in-context and relay-collector-failure-fails-open wait on human
    f2-answer-q1.

  No led step, and no lead set or cleared.
- **Branches:** nothing tested. main moved to 7af045ec (#156, `.goreleaser.yaml` and
  `.github/workflows/main.yml` only), program/componentization to 77cd2c27 (#157, the sync of #156);
  feat/prebuilt-artifacts (49b513a9) and feat/workdir-in-context (24376c04) have not moved.
- **windows-hyperv: loop-native-lead-windows-wrapper, observed. Kept open.** The scheduled run started under
  Git Bash with no stale host, and native-tag.sh created the due tag. native-push.sh is still unexercised
  because no item is led.
- **windows-hyperv: loop-native-lead-cleanup, not run.** Nothing to clean: no led item, `.scratch/` holds only
  an empty `leftover/`.
- **windows-any: native-loop-fixes-windows, not run. Kept open** for the cleanup of a gone program branch (no
  program item is done).
- **windows-any: prebuilt-artifacts-windows, not run.** Design-only, held under FLOW-20 (q1).
- **windows-any: workdir-in-context-windows, not run.** Design-only, held under FLOW-20 (q1).

### Blocked on Jeff

none

### Follow-ups filed

none

### Spent

0 queue steps + 5 backlog entries (prebuilt-artifacts-windows, workdir-in-context-windows,
loop-native-lead-windows-wrapper, loop-native-lead-cleanup, native-loop-fixes-windows) = 5 of the native
budget of 8. The tag is outside the budget (FLOW-13).

### Notes

- **FLOW-18:** this prompt didn't say "sessions not recorded". Entire is recording this session
  (`entire status`: enabled, one active Claude Code session, checkpoints to buildwarden/buildwarden-sessions).
- **Free disk at the end:** 908 GiB on C:.
- **Cleanup:** no containers, VMs or images were created. The checkout is on main.
- **Wrapper leftovers:** none named.
