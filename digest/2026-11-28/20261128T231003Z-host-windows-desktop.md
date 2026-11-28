## Run host:windows-desktop/20261128T231003Z

Unattended, main 09d5fa08 (unchanged since the 21:40Z run), Git Bash. Hosts worked: windows-hyperv,
container-any, linux-kvm and windows-any; the prompt named no stale host. The gate woke on
feat/finch-version-starts-vm moving to d582f328 (design only, docs/design/finch-version-starts-vm.md), a
macos-finch item. No tags were due (`wf tags-due` printed nothing).

### Moved

- **Queue steps:** none. `wf next` offered no step to any of the four hosts:
  - finch-version-starts-vm waits on cloud f2-plan;
  - relay-release-forms-spec waits on cloud f1-design-r3;
  - prebuilt-artifacts, workdir-in-context and relay-collector-failure-fails-open wait on human
    f2-answer-q1.

  No led step, and no lead set or cleared.
- **Branches:** nothing tested. main, program/componentization (d88e25fe), feat/prebuilt-artifacts (49b513a9)
  and feat/workdir-in-context (24376c04) have not moved since the 21:40Z run.
- **windows-hyperv: loop-native-lead-windows-wrapper, observed. Kept open.** The scheduled run started under
  Git Bash with no stale host, after the 21:40Z run stamped "outcome: worked". native-push.sh is still
  unexercised because no item is led.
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
budget of 8.

### Notes

- **FLOW-18:** this prompt didn't say "sessions not recorded". Entire is enabled for this repository
  (`gh/buildwarden/buildwarden`, from the session hook).
- **Free disk at the end:** 910 GiB on C:.
- **Cleanup:** no containers, VMs or images were created. The checkout is on main.
- **Wrapper leftovers:** none named.
