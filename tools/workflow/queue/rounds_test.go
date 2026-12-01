package queue

import (
	"strings"
	"testing"
)

// rounded is an item with the given step ids and history events.
func rounded(name, status string, ids, events []string) *Feature {
	f := &Feature{Feature: name, Status: status}
	for _, id := range ids {
		f.Steps = append(f.Steps, Step{ID: id, Status: "done"})
	}
	for _, e := range events {
		f.History = append(f.History, Event{Event: e})
	}
	return f
}

func TestRoundsCountsRepeatsAndReturns(t *testing.T) {
	f := rounded("a", "done",
		[]string{"f1-design", "f1-design-r2", "f3-implement", "f3-implement-r12",
			"f5-validate-macos-vz", "f1-answer-q1", "f3-refresh-r2"},
		[]string{"back to design: Jeff", "back to implement: f5-consolidate",
			"back to design: again", "design_review back to skip (Jeff)",
			"done f1-design-r2"})
	f.Kind = "process"
	got := f.Rounds()
	want := Rounds{Feature: "a", Kind: "process", Status: "done", Steps: 7, Repeats: 3,
		ToDesign: 2, ToImplement: 1}
	if got != want {
		t.Errorf("Rounds() = %+v, want %+v", got, want)
	}
}

func TestRoundsBackIsCounted(t *testing.T) {
	f := feature("a", 1, "in_progress")
	Back(f, "cloud", now, "a finding", 1)
	Back(f, "cloud", now, "plan covers it", 3)
	if r := f.Rounds(); r.ToDesign != 1 || r.ToImplement != 1 || r.Kind != "feature" {
		t.Errorf("Rounds() after wf back to 1 and to 3 = %+v", r)
	}
}

func TestRoundsReport(t *testing.T) {
	s := &State{Features: []*Feature{
		rounded("plain", "done", []string{"x1-design", "x2-implement"}, nil),
		rounded("open", "in_progress", []string{"f1-design", "f1-design-r2",
			"f1-design-r3"}, []string{"back to design: one", "back to design: two"}),
		rounded("churned", "done", []string{"f1-design", "f1-design-r2", "f3-implement"},
			[]string{"back to implement: one"}),
	}}
	want := "item\tkind\tstatus\tsteps\trepeats\tto-design\tto-implement\n" +
		"open\tfeature\tin_progress\t3\t2\t2\t0\n" +
		"churned\tfeature\tdone\t3\t1\t0\t1\n" +
		"plain\tfeature\tdone\t2\t0\t0\t0\n" +
		"rounds: 2 done items, 5 steps (2.5 per item), 1 repeat steps, " +
		"1 returns (0 to design, 1 to implement)\n"
	if got := s.RoundsReport(0); got != want {
		t.Errorf("RoundsReport(0) =\n%s\nwant\n%s", got, want)
	}
	top := s.RoundsReport(1)
	if strings.Count(top, "\n") != 3 || !strings.Contains(top, "\nopen\t") ||
		!strings.HasSuffix(top, s.RoundsLine()+"\n") {
		t.Errorf("RoundsReport(1) =\n%s", top)
	}
}

func TestRoundsLineOfNoItems(t *testing.T) {
	want := "rounds: 0 done items, 0 steps (0.0 per item), 0 repeat steps, " +
		"0 returns (0 to design, 0 to implement)"
	if got := (&State{}).RoundsLine(); got != want {
		t.Errorf("RoundsLine() = %q, want %q", got, want)
	}
}
