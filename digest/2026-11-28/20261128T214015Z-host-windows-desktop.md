## Run host:windows-desktop/20261128T214015Z

Unattended, main 09d5fa08 (moved since the last run: #149 to #152, including native-prepare-windows-exec),
Git Bash. All four hosts were worked: windows-hyperv, container-any, linux-kvm and windows-any. **windows-hyperv
is no longer stale.** With #152 merged, the wrapper's native.prepare logged "prepared windows-hyperv". No tags
were due (`wf tags-due` printed nothing).

### Moved

- **Queue steps:** none. `wf next` offered no step to any of the four hosts because every candidate is
  blocked:
  - finch-version-starts-vm waits on cloud f1-design-r2;
  - relay-release-forms-spec waits on cloud f1-design-r3;
  - prebuilt-artifacts, workdir-in-context and relay-collector-failure-fails-open wait on human
    f2-answer-q1.

  No led step, and no lead set or cleared.
- **Branches:** feat/prebuilt-artifacts (49b513a9) and feat/workdir-in-context (24376c04) haven't moved and
  are still design-only. The only tests run were the workflow tools' tests on main.
- **windows-hyperv: native-prepare-windows-exec-windows, PASS. Done.** Ran on main 09d5fa08 with go 1.26.3.
  - (1) `go -C tools/workflow test ./... -count=1 -timeout 20m` passed: check 369.0 s (about 62% of the
    10-minute default), cmd/wf 135.2 s, native 33.5 s, queue 8.8 s.
  - (2) `wf native -prepare`, with stderr discarded, printed only the `prepared<TAB>windows-hyperv<TAB>...` line.
  - (3) `wf native -check` printed ok for `refresh-cache.sh --check`, and all eight clones and their Entire
    hooks were ok.
  - (4) The scheduled runs 20261128T212409Z and 20261128T214015Z both logged
    `prepared<TAB>windows-hyperv` and did not mark the host stale.
- **windows-hyperv: loop-native-lead-windows-wrapper, observed. Kept open.** The wrapper ran under Git Bash
  and prepared windows-hyperv, and this session pushed through `wf commit`. native-push.sh is still
  unexercised because no item is led.
- **windows-hyperv: loop-native-lead-cleanup, not run.** No done led item has left anything to clean up.
  `.scratch/` is empty, and the only local branches are main and workflow.
- **windows-any: native-loop-fixes-windows, the two staged cleanup cases PASS. Kept open.**
  - Log 20261128T212409Z.log lines 2-3 show "cleanup: removed detached worktree .scratch/nlf-detached-check"
    and "cleanup: removed .scratch/nlf-plain-check (not a worktree, unchanged for 7 days)".
  - That run's session also ended unfinished (OAuth session expired, claude exited 1). The wrapper recorded
    it correctly: "session ended unfinished: no digest file on origin/workflow", status pushed failed.
  - Still open: the cleanup of a gone program branch, because no program item is done yet.
- **windows-any: prebuilt-artifacts-windows, not run.** The branch is design-only, held under FLOW-20 (q1).
- **windows-any: workdir-in-context-windows, not run.** Same reason: design-only, held under FLOW-20 (q1).

### Blocked on Jeff

- The 20261128T212409Z run failed on "OAuth session expired and could not be refreshed". This run
  authenticated, so nothing is needed unless it happens again.

### Follow-ups filed

none

### Spent

0 queue steps + 6 backlog entries (prebuilt-artifacts-windows, workdir-in-context-windows,
loop-native-lead-windows-wrapper, loop-native-lead-cleanup, native-loop-fixes-windows,
native-prepare-windows-exec-windows) = 6 of the native budget of 8.

### Notes

- **FLOW-18:** the wrapper's check passed ("ok", log line 2), and this prompt didn't say "sessions not
  recorded". Entire is enabled for this repository (`gh/buildwarden/buildwarden`, from the session hook);
  `wf native -check` shows Entire's hooks in the checkout and all eight clones.
- **Free disk at the end:** 910 GiB on C:.
- **Cleanup:** no containers, VMs or images were created. The checkout is on main.
- **Wrapper leftovers:** none named. The unfinished 21:24Z run saved nothing, since it made no changes.
