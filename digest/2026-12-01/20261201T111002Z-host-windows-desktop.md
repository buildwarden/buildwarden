## Run host:windows-desktop/20261201T111002Z

This was an unattended run on main 9795dbe7 under Git Bash. It served all four hosts (windows-hyperv, container-any, linux-kvm, windows-any). No host was stale and no tag was due. No queue step was offered. Two backlog entries are done and four stay open.

### Moved

- **Tags:** none due.
- **Queue steps:** none. `wf next` offered nothing to any of the four hosts. native-cleanup-done-items waits on cloud step x1-design. prebuilt-artifacts, workdir-in-context and relay-collector-failure-fails-open wait on human step f2-answer-q1. No lead was set or cleared.
- **windows-any: native-wrapper-api-key-auth-windows passed and is done.** This is the first scheduled run from the merged wrapper. Its log (`logs/20261201T111002Z.log` line 10) reads "auth: claude's own login (not macOS)", and claude authenticated on its own login. `api_key` returns at the uname check before it reaches `security` (`native-tick.sh` lines 504-511).
- **windows-any: native-loop-fixes-windows passed and is done.** The gone-program-branch case staged by the 06:22Z attended session was cleaned by this run's wrapper. Log line 3 reads "cleanup: removed .scratch/buildwarden/buildwarden-specs/relay-release-forms-spec (feat/relay-release-forms-spec in buildwarden/buildwarden-specs)", followed by git's "Deleted branch feat/relay-release-forms-spec (was 4c1bd65)". No leftover branch was named. Every case of the entry has now been shown.
- **Backlog entries kept open:**
  - **loop-native-lead-windows-wrapper:** the wrapper ran under Git Bash and prepared windows-hyperv. `native-push.sh` is still unused because no item is led.
  - **loop-native-lead-cleanup:** not shown. The branch removed above was deleted by `git branch -d` with a warning, not refused, and the worktree was clean. So neither of this entry's cases (a dirty worktree, a refused branch) came up.
  - **prebuilt-artifacts-windows** and **workdir-in-context-windows:** not run. Both are still design-only (49b513a9 and 24376c04) and held under FLOW-20.
- Workflow commit: the backlog changes were pushed through `wf commit`.

### Blocked on Jeff

None.

### Follow-ups filed

none

### Spent

6 backlog entries and 0 queue steps, 6 of the native budget of 8.

### Notes

- **FLOW-18:** ok. The wrapper's log line 2 names buildwarden/buildwarden-sessions, and line 11 shows Entire recording this session ("recorded 55d6eb55f08c12c4"). The prompt did not say "sessions not recorded".
- **Disk:** 921 GiB free on C: at the end.
- **Cleanup:** no VM, image, container or worktree was created. `.scratch/` holds an empty `leftover/` and the empty `buildwarden/buildwarden-specs/` directory left by the wrapper's cleanup. The checkout is on main and clean.
- **Wrapper leftovers:** none named. No Unfinished run was named.
