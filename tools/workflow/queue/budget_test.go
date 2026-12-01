package queue

import "testing"

// TestBudgeted: only a step before the item's Merge phase counts, other
// than an f6-merged-<n> and a refresh's first claim; a feature's merge and
// Close, and a process item's, do not (FLOW-13).
func TestBudgeted(t *testing.T) {
	f := feature("f", 1, "in_progress")
	p := process("p", 2, "in_progress")
	for _, c := range []struct {
		f    *Feature
		st   Step
		want bool
	}{
		{f, Step{ID: "f3-implement", Phase: 3}, true},
		{f, Step{ID: "f6-open-pr", Phase: 6}, true},
		{f, Step{ID: "f6-merged-1", Phase: 6}, false},
		{f, Step{ID: "f6-refresh", Phase: 6}, false},
		{f, Step{ID: "f7-merge", Phase: 7}, false},
		{f, Step{ID: "f8-close", Phase: 8}, false},
		{f, Step{ID: "f8-escalate-branch", Phase: 8}, false},
		{p, Step{ID: "x2-implement", Phase: 2}, true},
		{p, Step{ID: "x3-merge", Phase: 3}, false},
		{p, Step{ID: "x4-state", Phase: 4}, false},
		{p, Step{ID: "x4-close", Phase: 4}, false},
	} {
		if got := Budgeted(c.f, &c.st); got != c.want {
			t.Errorf("Budgeted(%s, %s) = %v, want %v", c.f.Feature, c.st.ID, got,
				c.want)
		}
	}
	f.Log(now, "cloud/run", "claimed f6-refresh until %s", now.Format("2006"))
	if !Budgeted(f, &Step{ID: "f6-refresh", Phase: 6}) {
		t.Error("a refresh claimed again does not count")
	}
}

// TestSpendStopsNothing: an item's spend is a number wf reports. Whatever it
// is against an estimate its file still carries, the item's next step is
// offered and a claim of a counted step adds to it (FLOW-13).
func TestSpendStopsNothing(t *testing.T) {
	g := toPhase("g", 2, 3)
	g.Budget = Budget{Estimate: Count{Steps: 7}, Spent: Count{Steps: 70}}
	s := state(g)
	if got := next(t, s, "cloud/run"); got != "g f3-implement" {
		t.Fatalf("next = %s, want the step offered whatever was spent", got)
	}
	if n := len(s.WaitsOnHuman()); n != 0 {
		t.Fatalf("%d items wait on the human for a spend", n)
	}
	st, _ := g.Step("f3-implement")
	s.Claim(g, st, "cloud/run", now)
	if g.Budget.Spent.Steps != 71 {
		t.Fatalf("Implement not counted: %d steps spent", g.Budget.Spent.Steps)
	}
	f := toPhase("f", 1, 8)
	f.Budget.Spent.Steps = 16
	st, _ = f.Step("f8-close")
	state(f).Claim(f, st, "cloud/run", now)
	if f.Budget.Spent.Steps != 16 {
		t.Fatalf("Close counted: %d steps spent", f.Budget.Spent.Steps)
	}
}
