package queue

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
)

// Pick is the step a worker should take next.
type Pick struct {
	Feature *Feature
	Step    *Step
	// Starts is true when taking the step starts a queued feature.
	Starts bool
}

// Blocked says why an item has no step for the worker: an in-progress item,
// a fix waiting on the item it follows, or a queued feature the waiting limit
// refuses.
type Blocked struct {
	Feature string
	Reason  string
}

// Satisfies reports whether a worker may take a step of the given affinity
// (FLOW-04). A worker is its kind (cloud, human, host:<name>), optionally
// followed by /<session> to tell its leases apart.
func Satisfies(worker, affinity string) bool { return Kind(worker) == affinity }

// MayComplete reports whether a worker may complete a step with wf done: one
// whose affinity it satisfies, or, for a human or host worker, a merge step
// or a merged-first confirmation. Those stay cloud and are never offered or
// claimed; their done-when check is the proof of the merge, so whoever runs
// it records the human's merge and never makes one (FLOW-04, FLOW-08).
func MayComplete(worker string, st *Step) bool {
	if Satisfies(worker, st.Affinity) {
		return true
	}
	k := Kind(worker)
	return (k == "human" || strings.HasPrefix(k, "host:")) &&
		(IsMerge(st) || isMergedFirst(st))
}

// Kind strips the /<session> suffix from a worker.
func Kind(worker string) string { return strings.SplitN(worker, "/", 2)[0] }

// Hold returns the in-progress process item, other than f, whose holds match
// the worker, or "" when the worker may take new steps of f (FLOW-05). One on
// hold holds no worker, and, while a program trunk is configured (when its
// Design is a cloud step, FLOW-20), nor does one still before Implement (in
// Design, or waiting for its design review or process test): neither has
// started the work its holds guard.
func (s *State) Hold(f *Feature, worker string) string {
	for _, o := range s.Features {
		if o == f || !o.IsProcess() || o.Status != "in_progress" || o.Held() ||
			(s.Config.HasProgramTrunk() && o.beforeImplement()) {
			continue
		}
		for _, h := range o.Holds {
			if ok, _ := path.Match(h, Kind(worker)); ok {
				return o.Feature
			}
		}
	}
	return ""
}

// beforeImplement reports whether a process item has not reached its
// implementing: it is in Design, or in phase 2 with its design review or
// process test still pending.
func (f *Feature) beforeImplement() bool {
	if f.Phase < 2 {
		return true
	}
	for i := range f.Steps {
		st := &f.Steps[i]
		if st.Phase == 2 && st.Status == "pending" &&
			(IsDesignReview(st) || IsProcessTest(st)) {
			return true
		}
	}
	return false
}

// Offered reports whether the feature has reached the step's phase, so a
// worker may be offered it (FLOW-04). A human step is offered early, so the
// human can prepare a later phase ahead of time; it never wakes a machine.
func Offered(f *Feature, st *Step) bool {
	return st.Phase <= f.Phase || st.Affinity == "human"
}

// Early returns the FLOW-04 refusal for claiming or completing a step whose
// phase the feature has not reached, or nil when the step is Offered.
func Early(f *Feature, st *Step) error {
	if Offered(f, st) {
		return nil
	}
	return fmt.Errorf("%s is a phase %d step; %s is in phase %d (FLOW-04); "+
		"release it with the evidence", st.ID, st.Phase, f.Feature, f.Phase)
}

// leasedTo returns the feature's offered pending step the worker already
// holds a live lease on: a hold never takes away a step already claimed.
func leasedTo(f *Feature, worker string, now time.Time) *Step {
	for i := range f.Steps {
		st := &f.Steps[i]
		if st.Status == "pending" && Offered(f, st) && st.Lease.Held(now) &&
			st.Lease.ClaimedBy == worker {
			return st
		}
	}
	return nil
}

// Next picks the worker's next step in FLOW-05 order (Ordered): by class,
// in-progress before queued within a class, then priority. An in-progress
// item gives its first ready step. A queued item starts only when every item
// ahead of it is blocked: never under a hold, only when the limits allow the
// claim (Guard), and for a fix only once the item it follows is done. A human
// may take a queued item's step of its affinity without starting it, unless
// it is a process item. A worker an in-progress process item holds gets only
// the steps it already has leased. No worker is offered a merge step
// (IsMerge): an item waiting on the human's merge is blocked like one waiting
// on a human step, and the walk goes on (FLOW-05, FLOW-08); wf done completes
// it, run by the tick or an attended session (MayComplete). No worker is
// offered a step whose claim a limit refuses; only a claim that takes a limit
// the item does not hold is asked, so a holder is never stopped by one. It
// also returns why each item it passed over is blocked, for the digest: an
// in-progress item, a fix waiting on its parent, and a queued feature the
// waiting limit refuses, and, for the cloud, a queued led feature, which only
// its lead's machines start (FLOW-04). A queued feature the in-progress limit
// refuses is passed over without a line, as it always was. An item with a pending
// refresh step is in class 1, so open PRs are refreshed before anything new
// starts; while main.yaml records main red its line is that, and the walk
// goes on to the fix (FLOW-10).
func (s *State) Next(worker string, now time.Time) (*Pick, []Blocked) {
	var blocked []Blocked
	held := s.Hold(nil, worker) != ""
	for _, f := range s.Ordered() {
		var st *Step
		why := ""
		switch {
		case f.Status == "in_progress":
			st, why = s.inProgressStep(f, worker, now)
		case f.Status != "queued" || held:
			continue
		case s.waitsForParent(f):
			why = "follows " + f.Follows + ", not yet done (FLOW-05)"
		default:
			var reported bool
			st, why, reported = s.offer(f, worker, now)
			// The cloud reports a queued led item, which it cannot start, so
			// the digest lists it as waiting on a host.
			reported = reported || f.Lead != "" && Kind(worker) == "cloud"
			if st == nil && !reported {
				continue
			}
		}
		if st != nil {
			return &Pick{Feature: f, Step: st, Starts: s.Starts(f, worker)}, blocked
		}
		blocked = append(blocked, Blocked{f.Feature, why})
	}
	return nil, blocked
}

// Starts reports whether the worker's claim of a step of the item sets it in
// progress: on a queued feature, a claim by a worker that serves its lead
// when it is led and a cloud claim when it is not; and any claim on a queued
// process item or tracked item, whose steps are all human (FLOW-04).
func (s *State) Starts(f *Feature, worker string) bool {
	switch {
	case f.Status != "queued":
		return false
	case f.IsProcess() || s.Tracked(f):
		return true
	case f.Lead != "":
		return Kind(worker) == f.Lead
	}
	return Kind(worker) == "cloud"
}

// inProgressStep is the in-progress item's step for the worker, or why there
// is none: under a hold, only a step the worker already has leased.
func (s *State) inProgressStep(f *Feature, worker string, now time.Time) (*Step, string) {
	if h := s.Hold(f, worker); h != "" {
		if st := leasedTo(f, worker, now); st != nil {
			return st, ""
		}
		return nil, "held by process item " + h
	}
	st, why, _ := s.offer(f, worker, now)
	return st, why
}

// waitsForParent reports whether a queued fix follows an item still open, so
// it is never built on a main that lacks that item. A process item's follows
// is only a record.
func (s *State) waitsForParent(f *Feature) bool {
	if f.Follows == "" || f.IsProcess() {
		return false
	}
	p, err := s.Find(f.Follows)
	return err == nil && p.Status != "done"
}

// offer returns the feature's first step the worker can take now, or why
// there is none. A step of a later phase is skipped without adding to the
// reasons: the current phase's steps already say why the feature waits. A
// merge step is skipped for every worker, whatever its affinity: only wf done
// completes it, in the tick's merge confirmation or an attended session's
// (MayComplete, FLOW-08). A step whose claim
// a limit refuses is skipped for every worker (Guard). For a queued feature
// that refusal is the whole reason, since every step of it waits on the
// start; reported says it is the waiting limit's, the one such refusal wf
// next prints for a queued item. For an item whose refresh waits for a red
// main, that is the whole reason too: its other waits end only after the
// refresh (FLOW-10).
func (s *State) offer(f *Feature, worker string, now time.Time) (
	st *Step, why string, reported bool,
) {
	done := map[string]bool{}
	for _, st := range f.Steps {
		if st.Status == "done" {
			done[st.ID] = true
		}
	}
	var waits []string
	red := ""
	for i := range f.Steps {
		st := &f.Steps[i]
		if st.Status != "pending" || !Offered(f, st) || !allDone(st.Needs, done) {
			continue
		}
		wait, refused := s.wait(f, st, worker, now)
		if refused.why != "" && f.Status == "queued" {
			return nil, refused.why, refused.waiting
		}
		if wait == "" {
			return st, "", false
		}
		if refused.red {
			red = wait
		}
		waits = append(waits, wait)
	}
	if red != "" {
		return nil, red, false
	}
	if len(waits) == 0 {
		return nil, "no pending step (phase done-when not yet advanced?)", false
	}
	return nil, "waiting on " + strings.Join(waits, ", "), false
}

// wait returns what the worker waits on before it can take the offered step,
// or "", with Guard's refusal when that is the reason.
func (s *State) wait(f *Feature, st *Step, worker string, now time.Time) (string, refusal) {
	loop := s.LoopMerges(f, st)
	switch {
	case IsMerge(st) && !loop:
		return mergeWait(f), refusal{}
	case isMergedFirst(st) && !loop:
		return mergedFirstWait(f, st), refusal{}
	case !Satisfies(worker, st.Affinity):
		return fmt.Sprintf("%s step %s", st.Affinity, st.ID), refusal{}
	case st.Lease.Held(now) && st.Lease.ClaimedBy != worker:
		return fmt.Sprintf("step %s leased to %s", st.ID, st.Lease.ClaimedBy), refusal{}
	}
	if why := s.machineRefuses(f, st, worker); why != "" {
		return why, refusal{}
	}
	if loop {
		if why := s.mergeBusy(f, st, now); why != "" {
			return why, refusal{}
		}
		if why := s.gateWait(f, st); why != "" {
			return why, refusal{}
		}
	}
	if Kind(worker) != "human" {
		if why, red := s.unattendedHold(f, st); why != "" {
			return why, refusal{red: red}
		}
	}
	r := s.guard(f, st, worker)
	return r.why, r
}

// LoopMerges reports whether the loop merges what the merge step or
// f6-merged-<n> waits for: every repository the step covers is one where the
// item works against a program trunk (FLOW-08, FLOW-20). The merge step
// covers each repository the item has a branch in; an f6-merged-<n> its work
// entry's. Every other merge step is the human's.
func (s *State) LoopMerges(f *Feature, st *Step) bool {
	repos := s.MergeRepos(f, st)
	if len(repos) == 0 {
		return false
	}
	for _, r := range repos {
		if !s.OnProgramTrunk(r, f) {
			return false
		}
	}
	return true
}

// MergeRepos are the repositories a merge step or f6-merged-<n> covers, or
// nil for any other step.
func (s *State) MergeRepos(f *Feature, st *Step) []string {
	if n, ok := MergedFirst(st); ok {
		if n > len(f.Work) {
			return nil
		}
		return []string{f.Work[n-1].Repo}
	}
	if !IsMerge(st) || f.Round != "feature" {
		return nil
	}
	repos := []string{s.ReposOf(f)[0]}
	for _, w := range f.Work {
		repos = append(repos, w.Repo)
	}
	return repos
}

// gateWait is what a loop merge waits on: the merge gate in each repository
// the step covers that has not merged yet, or "" once MergeGate passes for
// all of them. With no MergeGate set it waits: the gate is never assumed.
func (s *State) gateWait(f *Feature, st *Step) string {
	var waits []string
	for _, r := range s.Unmerged(f, st) {
		if s.MergeGate == nil || !s.MergeGate(f, r) {
			waits = append(waits, r)
		}
	}
	if len(waits) == 0 {
		return ""
	}
	return fmt.Sprintf("the merge gate in %s (wf check -step %s, FLOW-08)",
		strings.Join(waits, ", "), st.ID)
}

// Unmerged are the repositories a merge step or f6-merged-<n> covers whose
// merge the queue has not recorded: a work entry's merged, or the home's
// pr.merged. It is the list the merge gate, its wait and the human's hold
// iterate; a merge detected but not recorded yet reaches them through
// MergeGate, which passes for it (FLOW-03, FLOW-08).
func (s *State) Unmerged(f *Feature, st *Step) []string {
	var out []string
	for _, r := range s.MergeRepos(f, st) {
		if s.recordedMerge(f, r) == "" {
			out = append(out, r)
		}
	}
	return out
}

// recordedMerge is the merge commit the queue records for the item's pull
// request in repo, "" when it records none.
func (s *State) recordedMerge(f *Feature, repo string) string {
	if w := s.workEntry(f, repo); w != nil {
		return w.Merged
	}
	if repo == s.ReposOf(f)[0] && f.PR != nil {
		return f.PR.Merged
	}
	return ""
}

// mergeBusy returns why a loop merge waits for another, or "": the loop
// merges into a program trunk one pull request at a time per repository, so
// no loop merge step is offered or claimed while another loop merge step in
// one of its repositories, not merged there yet, holds a live lease
// (FLOW-08). The claim is a state commit on the workflow branch, so two
// workers that race for it are serialized by its push.
func (s *State) mergeBusy(f *Feature, st *Step, now time.Time) string {
	mine := s.Unmerged(f, st)
	for _, o := range s.Features {
		for _, other := range s.leasedLoopMerges(o, now) {
			if other == st {
				continue
			}
			for _, r := range s.Unmerged(o, other) {
				if !slices.Contains(mine, r) {
					continue
				}
				return fmt.Sprintf("the loop merge %s %s in %s, leased to %s: "+
					"one merge into a program trunk at a time (FLOW-08)",
					o.Feature, other.ID, r, other.Lease.ClaimedBy)
			}
		}
	}
	return ""
}

// leasedLoopMerges are the in-progress item's pending loop merge steps that
// hold a live lease.
func (s *State) leasedLoopMerges(f *Feature, now time.Time) []*Step {
	var out []*Step
	if f.Status != "in_progress" {
		return nil
	}
	for i := range f.Steps {
		st := &f.Steps[i]
		if st.Status == "pending" && st.Lease.Held(now) &&
			(IsMerge(st) || isMergedFirst(st)) && s.LoopMerges(f, st) {
			out = append(out, st)
		}
	}
	return out
}

// isMergedFirst reports whether the step is an f6-merged-<n>.
func isMergedFirst(st *Step) bool {
	_, ok := MergedFirst(st)
	return ok
}

// mergedFirstWait is what an f6-merged-<n> waits on: the human's merge of
// that work entry's pull request.
func mergedFirstWait(f *Feature, st *Step) string {
	n, _ := MergedFirst(st)
	if n > len(f.Work) {
		return fmt.Sprintf("the human's merge (%s names no work entry %d, FLOW-08)",
			st.ID, n)
	}
	w := f.Work[n-1]
	if w.PR != nil && w.PR.Number > 0 {
		return fmt.Sprintf("the human's merge of %s PR #%d (FLOW-08)", w.Repo, w.PR.Number)
	}
	return fmt.Sprintf("the human's merge in %s (no PR recorded, FLOW-08)", w.Repo)
}

func mergeWait(f *Feature) string {
	if f.PR != nil && f.PR.Number > 0 {
		return fmt.Sprintf("the human's merge of PR #%d (FLOW-08)", f.PR.Number)
	}
	return "the human's merge (no PR recorded, FLOW-08)"
}

// unattendedHold returns why an unattended worker, any but a human, must not
// take the item's step yet: an open blocking question (FLOW-07), a spent
// runaway budget for a step it counts (Budgeted, FLOW-13), or, for a
// refresh step, a main that main.yaml records red (FLOW-10), which red
// reports; a refresh is cloud, so only the cloud meets the last. These are
// not limits; the limits are Guard's, for every worker.
//
// A refresh onto a red main fails on main's failure and is released, and a
// released step is the first one wf next offers again, ahead of the fix: so
// none is offered until main is recorded green or at another head whose
// result is not red. The refresh of the item main.yaml names as the fix is
// exempt: its PR, too, must contain main before it can merge, and it is the
// PR that makes main green.
func (s *State) unattendedHold(f *Feature, st *Step) (why string, red bool) {
	if q := f.OpenBlocking(); len(q) > 0 {
		return fmt.Sprintf("blocking question %s", q[0].ID), false
	}
	if s.Runaway(f) && Budgeted(f, st) {
		return fmt.Sprintf("runaway budget (%d of %d estimated steps spent; "+
			"escalate to human, FLOW-13)",
			f.Budget.Spent.Steps, f.Budget.Estimate.Steps), false
	}
	if !IsRefresh(st) {
		return "", false
	}
	for _, repo := range s.ReposOf(f) {
		m := s.TrunkRecord(repo, f)
		if m == nil || m.CI != "red" || m.Followup == f.Feature {
			continue
		}
		if s.OnProgramTrunk(repo, f) {
			return fmt.Sprintf("the program trunk of %s is red at %s: no refresh "+
				"until it is green (FLOW-10, FLOW-20)", repo, m.SHA), true
		}
		if repo == s.Config.Repository || repo == "" {
			return fmt.Sprintf("main is red at %s: no refresh until it is green "+
				"(FLOW-10)", m.SHA), true
		}
		return fmt.Sprintf("the trunk of %s is red at %s: no refresh until it is green "+
			"(FLOW-10)", repo, m.SHA), true
	}
	return "", false
}

// NextFor is Next restricted to one feature, for an attended run on it. The
// limits apply as they do in Next (Guard), and the reason a start is refused
// is returned whichever limit it is. It does not wait for the item a fix
// follows: naming the item is the human's explicit word.
func (s *State) NextFor(name, worker string, now time.Time) (*Pick, []Blocked) {
	f, err := s.Find(name)
	if err != nil {
		return nil, []Blocked{{name, err.Error()}}
	}
	if h := s.Hold(f, worker); h != "" {
		if st := leasedTo(f, worker, now); st != nil {
			return &Pick{Feature: f, Step: st}, nil
		}
		return nil, []Blocked{{name, "held by process item " + h}}
	}
	st, why, _ := s.offer(f, worker, now)
	if st == nil {
		return nil, []Blocked{{name, why}}
	}
	return &Pick{Feature: f, Step: st, Starts: s.Starts(f, worker)}, nil
}

func allDone(ids []string, done map[string]bool) bool {
	for _, id := range ids {
		if !done[id] {
			return false
		}
	}
	return true
}

// leaseLength is how long the worker's claim or renewal holds a step: a
// machine's host_lease_minutes, 1200 when unset, and lease_minutes, 120 when
// unset, for every other worker (FLOW-04).
func (s *State) leaseLength(worker string) time.Duration {
	mins, fallback := s.Config.LeaseMinutes, 120
	if strings.HasPrefix(Kind(worker), "host:") {
		mins, fallback = s.Config.HostLeaseMinutes, 1200
	}
	if mins <= 0 {
		mins = fallback
	}
	return time.Duration(mins) * time.Minute
}

// Claim leases the step to worker for its lease length (leaseLength) and,
// for a step Budgeted counts, counts it against the feature's budget: a step
// before the item's Merge phase, not an f6-merged-<n>, and not the first
// claim of a refresh (FLOW-13). It counts a run when the claim is the first
// of its run on the feature (newRun). A claim that starts the item (Starts) sets it in
// progress and logs the start. When that start is a marked feature's past the
// waiting limit, the history line says so, and Claim returns it for wf claim
// to print; otherwise it returns "".
func (s *State) Claim(
	f *Feature, st *Step, worker string, now time.Time,
) string {
	exp := now.Add(s.leaseLength(worker)).UTC()
	st.Lease = Lease{ClaimedBy: worker, Expires: &exp}
	past := ""
	if s.Starts(f, worker) {
		// Read before the item is in progress and could itself wait.
		past = s.startedPast(f)
		f.Status = "in_progress"
		if past == "" {
			f.Log(now, worker, "started (FLOW-05)")
		} else {
			f.Log(now, worker, "%s", past)
		}
	}
	if Budgeted(f, st) {
		f.Budget.Spent.Steps++
	}
	if f.newRun(worker) {
		f.Budget.Spent.Runs++
	}
	f.Log(now, worker, "claimed %s until %s", st.ID, exp.Format(time.RFC3339))
	return past
}

// newRun reports whether a claim by worker is the first of its run on the
// item. A human's claim is never a run. Otherwise the run is the worker's
// kind and the text after its first "/", so one native session's claims of
// two host steps (host:macos-vz/S, host:macos-qemu/S) are one run, while
// cloud/S and host:x/S are two.
func (f *Feature) newRun(worker string) bool {
	if strings.HasPrefix(worker, "human/") {
		return false
	}
	run := runOf(worker)
	return !slices.ContainsFunc(f.History, func(e Event) bool {
		return strings.HasPrefix(e.Event, "claimed ") && runOf(e.By) == run
	})
}

// runOf names a worker's run: its kind, up to the first ":" or "/", and the
// text after its first "/".
func runOf(worker string) [2]string {
	kind := worker
	if i := strings.IndexAny(worker, ":/"); i >= 0 {
		kind = worker[:i]
	}
	_, id, _ := strings.Cut(worker, "/")
	return [2]string{kind, id}
}

// claimedBefore reports whether the item's history has a claim of the step.
func (f *Feature) claimedBefore(st *Step) bool {
	prefix := "claimed " + st.ID + " until "
	return slices.ContainsFunc(f.History, func(e Event) bool {
		return strings.HasPrefix(e.Event, prefix)
	})
}

// Release drops a lease without completing the step.
func (s *State) Release(f *Feature, st *Step, worker string, now time.Time, why string) {
	st.Lease = Lease{}
	f.Log(now, worker, "released %s: %s", st.ID, why)
}
