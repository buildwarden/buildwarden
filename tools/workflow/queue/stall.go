package queue

import (
	"fmt"
	"strings"
	"time"
)

// A step stalls when two claims of it in a row end badly at the same head
// of the item's branch: an unattended worker released it, or its done-when
// failed under the worker's lease, and nothing was committed in between.
// The stalled step then waits for a blocking question that names what
// failed, so wf next offers the item to no unattended worker until the
// human answers (FLOW-07). The only state is the history: the head each
// release or failure names, and the line a stall writes: the claim that
// stalled and those before it are not counted again.

// ReleaseAt is Release by a worker that names the head of the item's branch.
// It reports whether the release stalled the step. A release while the item
// has an open blocking question names no head and stalls nothing: the step
// already waits on Jeff (FLOW-06).
func (s *State) ReleaseAt(
	f *Feature, st *Step, worker, head, why string, now time.Time,
) bool {
	if head == "" || len(f.OpenBlocking()) > 0 {
		s.Release(f, st, worker, now, why)
		return false
	}
	stalls := f.endedBadlyAt(st, head)
	st.Lease = Lease{}
	f.Log(now, worker, "released %s at %s: %s", st.ID, head, why)
	return stalls && f.stall(st, worker, head, "released: "+why, now)
}

// FailedAt records that the step's done-when failed under the worker's
// lease at the head of the item's branch, once for a claim and a head, and
// reports whether the failure stalled the step. A failure with no lease of
// the worker's (a merge confirmation, which takes none), or with no head, is
// not recorded.
func (s *State) FailedAt(
	f *Feature, st *Step, worker, head, failed string, now time.Time,
) (recorded, stalled bool) {
	if head == "" || st.Lease.ClaimedBy != worker || !st.Lease.Held(now) {
		return false, false
	}
	if got, _ := f.lastEnd(st, 0); got == head {
		return false, false
	}
	stalls := f.endedBadlyAt(st, head)
	f.Log(now, worker, "failed %s at %s: done-when %s", st.ID, head, failed)
	return true, stalls && f.stall(st, worker, head, "done-when failed: "+failed, now)
}

// endedBadlyAt reports whether the claim of the step before its newest one
// ended in a release or a failure at head. A claim that stalled, or one
// before the step's last stall, does not count: the count starts again
// with the claim that follows the answer.
func (f *Feature) endedBadlyAt(st *Step, head string) bool {
	got, stalled := f.lastEnd(st, 1)
	return !stalled && got != "" && got == head
}

// lastEnd returns the head the last release or done-when failure by an
// unattended worker names in one claim of the step, its newest claim (back
// 0) or the one before (back 1), "" when the claim has none; and whether the
// step stalled in that claim or after it.
func (f *Feature) lastEnd(st *Step, back int) (head string, stalled bool) {
	claimed := "claimed " + st.ID + " until "
	for i := len(f.History) - 1; i >= 0; i-- {
		e := f.History[i]
		switch {
		case strings.HasPrefix(e.Event, "stalled "+st.ID+" at "):
			stalled = true
		case strings.HasPrefix(e.Event, claimed):
			if back--; back < 0 {
				return head, stalled
			}
		case back == 0 && head == "" && Kind(e.By) != "human":
			for _, verb := range []string{"released ", "failed "} {
				if rest, ok := strings.CutPrefix(e.Event, verb+st.ID+" at "); ok {
					head, _, _ = strings.Cut(rest, ":")
				}
			}
		}
	}
	return "", stalled
}

// stall raises the stalled step's blocking question and the human step that
// answers it, which the step needs, and logs the stall. A human's release
// stalls nothing.
func (f *Feature) stall(st *Step, worker, head, what string, now time.Time) bool {
	if Kind(worker) == "human" {
		return false
	}
	id := f.nextQuestionID()
	answer := Step{ID: StepID(f.Round, st.Phase, "answer-"+id), Phase: st.Phase,
		Affinity: "human", Status: "pending"}
	if f.hasStep(answer.ID) {
		return false
	}
	const retry = "retry it as it is"
	stepID := st.ID
	st.Needs = addNeeds(st.Needs, answer.ID)
	f.Questions = append(f.Questions, Question{ID: id, Kind: "blocking", Status: "open",
		Question: fmt.Sprintf("%s ended twice in a row with the branch head unchanged "+
			"at %s; the last time, %s. What changes before it is tried again?",
			stepID, head, what),
		Options: []string{retry}, Recommended: retry})
	// st points into f.Steps: nothing reads it after the insert.
	f.Steps = append([]Step{answer}, f.Steps...)
	f.Log(now, worker, "stalled %s at %s: raised blocking %s (%s)", stepID, head, id,
		answer.ID)
	return true
}
