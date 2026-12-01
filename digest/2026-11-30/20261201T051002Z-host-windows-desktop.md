## Run host:windows-desktop/20261201T051002Z

This was an unattended run on main 24782959 under Git Bash. It served all four hosts (windows-hyperv, container-any, linux-kvm, windows-any). No host was stale. One tag was due and is now created. No queue step was offered. One backlog entry is done and six stay open.

### Moved

- **Tag created: buildwarden/buildwarden `v0.7.0-dev.4` at e2df460a** (program/componentization, the sync #161). `native-tag.sh` pushed it create-only ("[new tag]"). It is recorded through `wf record` and `wf commit` (7ce85c0b).
- **Queue steps:** none. `wf next` offered nothing to any of the four hosts. loop-merged-pr-progress waits on cloud step x2-implement. prebuilt-artifacts, workdir-in-context and relay-collector-failure-fails-open wait on human step f2-answer-q1. No lead was set or cleared.
- **windows-any: native-session-real-home-guard-windows passed and is done.** This is the first unattended run since #162 merged, and its claude read #162's `settings.native.json`. Both probes were refused by the new denies:
  - `go clean -n -modcache`
  - `rm -f ~/.bw-deny-probe`

  No other command of the run hit a deny.
- **Backlog entries kept open:**
  - **native-wrapper-api-key-auth-windows:** not observable yet. #158 merged at 23:22Z. The checkout's main only moved 7af045ec → 24782959 at 05:10:04Z, two seconds after this run's wrapper started, according to `git reflog`. Bash kept running 7af045ec's script, which has no `api_key`. So this run's log has no `auth:` line and claude used its own login as before. The 11:10Z run starts on the new wrapper and should log "auth: claude's own login (not macOS)".
  - **native-loop-fixes-windows:** a program item is now done (relay-release-forms-spec, #160), and its branch is gone from origin. This machine never had a local branch or worktree of it, though, so it has nothing to clean. Only a machine that worked that item's branch can show this case.
  - **loop-native-lead-windows-wrapper:** the wrapper ran under Git Bash, prepared windows-hyperv and created the tag. `native-push.sh` is still unused because no item is led.
  - **loop-native-lead-cleanup:** not run; no led item.
  - **prebuilt-artifacts-windows** and **workdir-in-context-windows:** not run. Both are still design-only (49b513a9 and 24376c04) and held under FLOW-20.

### Blocked on Jeff

None.

### Follow-ups filed

none

### Spent

7 backlog entries and 0 queue steps, 7 of the native budget of 8. The tag is outside the budget.

### Notes

- **FLOW-18:** ok. The wrapper's log line 2 names buildwarden/buildwarden-sessions, and Entire is recording this session (it pushed a checkpoint ref alongside the tag). The prompt did not say "sessions not recorded".
- **Disk:** 921 GiB free on C: at the end.
- **Cleanup:** no VM, image, container or worktree was created. `.scratch/` holds only an empty `leftover/`. The checkout is on main and clean.
- **Wrapper leftovers:** none named. No Unfinished run was named.
- **Wrapper self-update:** the wrapper resets main after it has started, so each wrapper change takes effect one run late on this machine. That is expected and noted here only because it delayed the auth check.
