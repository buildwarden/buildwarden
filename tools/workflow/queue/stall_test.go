package queue

import (
	"strings"
	"testing"
	"time"
)

// answerStall answers the item's open blocking question as wf answer does.
func answerStall(t *testing.T, f *Feature) {
	t.Helper()
	q := f.OpenBlocking()
	if len(q) != 1 {
		t.Fatalf("%d open blocking questions, want 1", len(q))
	}
	for i := range f.Questions {
		if f.Questions[i].ID == q[0].ID {
			f.Questions[i].Status = "answered"
		}
	}
	st, err := f.Step("f3-answer-" + q[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	Complete(f, st, "human/jeff", now)
}

// released claims the item's f3-implement as worker and releases it at head.
func released(t *testing.T, s *State, f *Feature, worker, head string) bool {
	t.Helper()
	st, err := f.Step("f3-implement")
	if err != nil {
		t.Fatal(err)
	}
	s.Claim(f, st, worker, now)
	return s.ReleaseAt(f, st, worker, head, "waits on another item", now)
}

// TestStallOnSecondReleaseAtOneHead: a step released by two claims in a row
// with the branch head unchanged stalls. A blocking question names why, the
// step needs its answer, no unattended worker is offered the item, and the
// human is. Answered, the count starts again.
func TestStallOnSecondReleaseAtOneHead(t *testing.T) {
	f := working("a", 1, 3)
	s := state(f)
	if released(t, s, f, "cloud/r1", "216ce36") {
		t.Fatal("the first release stalled the step")
	}
	wantOffer(t, s, "a", "f3-implement")
	if !released(t, s, f, "cloud/r2", "216ce36") {
		t.Fatal("the second release at the same head did not stall the step")
	}
	q := f.OpenBlocking()
	if len(q) != 1 || !strings.Contains(q[0].Question, "f3-implement ended twice in a "+
		"row with the branch head unchanged at 216ce36") ||
		!strings.Contains(q[0].Question, "released: waits on another item") {
		t.Fatalf("questions = %+v", q)
	}
	st, _ := f.Step("f3-implement")
	if len(st.Needs) == 0 || st.Needs[len(st.Needs)-1] != "f3-answer-q1" {
		t.Fatalf("f3-implement needs %v, want the answer", st.Needs)
	}
	wantOffer(t, s, "a", "waiting on human step f3-answer-q1")
	if got := next(t, s, "cloud/r3"); got != "none" {
		t.Fatalf("next = %s, want none while the step is stalled", got)
	}
	wantOfferTo(t, s, "a", "human/jeff", "f3-answer-q1")
	if errs := s.Validate(); len(errs) != 0 {
		t.Fatalf("the stalled item does not validate: %v", errs)
	}

	answerStall(t, f)
	wantOffer(t, s, "a", "f3-implement")
	if released(t, s, f, "cloud/r3", "216ce36") {
		t.Fatal("the first release after the answer stalled the step again")
	}
	if !released(t, s, f, "cloud/r4", "216ce36") {
		t.Fatal("two releases after the answer did not stall the step")
	}
}

// TestNoStall: releases at different heads, a human's release, a release
// that names no head, and one whose claim follows a human's never stall a
// step.
func TestNoStall(t *testing.T) {
	for name, heads := range map[string][][2]string{
		"a new commit":   {{"cloud/r1", "a1"}, {"cloud/r2", "b2"}, {"cloud/r3", "c3"}},
		"a human":        {{"human/jeff", "a1"}, {"human/jeff", "a1"}},
		"no head":        {{"cloud/r1", ""}, {"cloud/r2", ""}, {"cloud/r3", ""}},
		"human's turn":   {{"cloud/r1", "a1"}, {"human/jeff", "a1"}, {"cloud/r2", "a1"}},
		"back to a head": {{"cloud/r1", "a1"}, {"cloud/r2", "b2"}, {"cloud/r3", "a1"}},
	} {
		f := working("a", 1, 3)
		s := state(f)
		for _, h := range heads {
			if released(t, s, f, h[0], h[1]) {
				t.Errorf("%s: the release by %s at %q stalled", name, h[0], h[1])
			}
		}
		if len(f.Questions) != 0 {
			t.Errorf("%s: questions = %+v", name, f.Questions)
		}
	}
}

// TestStallOnFailedDoneWhen: a done-when failure is recorded once for a
// claim and a head, and only under the worker's lease; the failure of the
// next claim at that head stalls the step, and the question names the failed
// check. A release after the stall raises no second question, and after the
// answer the step has two tries again.
func TestStallOnFailedDoneWhen(t *testing.T) {
	f := working("a", 1, 3)
	s := state(f)
	st, _ := f.Step("f3-implement")
	const check = "the fast gate (LOOP-01)"
	if rec, _ := s.FailedAt(f, st, "cloud/r1", "216ce36", check, now); rec {
		t.Fatal("a failure with no lease was recorded")
	}
	s.Claim(f, st, "cloud/r1", now)
	rec, stalled := s.FailedAt(f, st, "cloud/r1", "216ce36", check, now)
	if !rec || stalled {
		t.Fatalf("first failure: recorded %v, stalled %v", rec, stalled)
	}
	if rec, _ := s.FailedAt(f, st, "cloud/r1", "216ce36", check, now); rec {
		t.Fatal("the same claim's second failure at the head was recorded")
	}
	if rec, _ := s.FailedAt(f, st, "cloud/r1", "", check, now); rec {
		t.Fatal("a failure at no head was recorded")
	}
	// The lease runs out; the next run claims the step and fails the same way.
	later := now.Add(3 * time.Hour)
	s.Claim(f, st, "cloud/r2", later)
	rec, stalled = s.FailedAt(f, st, "cloud/r2", "216ce36", check, later)
	if !rec || !stalled {
		t.Fatalf("second claim's failure: recorded %v, stalled %v", rec, stalled)
	}
	q := f.OpenBlocking()
	if len(q) != 1 || !strings.Contains(q[0].Question, "done-when failed: "+check) {
		t.Fatalf("questions = %+v", q)
	}
	st, _ = f.Step("f3-implement")
	if rec, _ := s.FailedAt(f, st, "cloud/r2", "216ce36", check, later); rec {
		t.Fatal("a failure after the stall, in the claim that stalled, was recorded")
	}
	if s.ReleaseAt(f, st, "cloud/r2", "216ce36", "stalled", later) ||
		len(f.OpenBlocking()) != 1 {
		t.Fatal("the release after the stall raised a second question")
	}

	// The answer gives the step two tries again: the release that followed
	// the stall, in the claim that stalled, does not count as the first.
	answerStall(t, f)
	st, _ = f.Step("f3-implement")
	s.Claim(f, st, "cloud/r3", later)
	rec, stalled = s.FailedAt(f, st, "cloud/r3", "216ce36", check, later)
	if !rec || stalled {
		t.Fatalf("first failure after the answer: recorded %v, stalled %v", rec, stalled)
	}
	if s.ReleaseAt(f, st, "cloud/r3", "216ce36", check, later) {
		t.Fatal("the release of the first claim after the answer stalled the step")
	}
	s.Claim(f, st, "cloud/r4", later)
	if _, stalled = s.FailedAt(f, st, "cloud/r4", "216ce36", check, later); !stalled {
		t.Fatal("the second failure after the answer did not stall the step")
	}
}

// TestNoStallWhileAQuestionIsOpen: a release that waits on Jeff's answer to
// an open blocking question is no bad end. Two of them at one head raise no
// stall beside the question, and neither counts toward a later one
// (FLOW-06).
func TestNoStallWhileAQuestionIsOpen(t *testing.T) {
	f := working("a", 1, 3)
	s := state(f)
	for _, worker := range []string{"cloud/r1", "cloud/r2"} {
		if _, err := f.Ask("keep the fallback?", nil, worker, now); err != nil {
			t.Fatal(err)
		}
		if released(t, s, f, worker, "216ce36") {
			t.Fatalf("%s: a release that waits on a question stalled the step", worker)
		}
		answerStall(t, f)
	}
	if n := len(f.Questions); n != 2 {
		t.Fatalf("%d questions, want the two asked", n)
	}
	if released(t, s, f, "cloud/r3", "216ce36") {
		t.Fatal("the first release with no question open stalled the step")
	}
	if !released(t, s, f, "cloud/r4", "216ce36") {
		t.Fatal("the second release with no question open did not stall the step")
	}
}
