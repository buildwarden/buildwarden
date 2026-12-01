package queue

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Rounds is how much of an item's work was repeated: its steps, those that
// repeat an earlier one (an id ending -rN), and its returns to an earlier
// phase, which the history records as "back to design" and "back to
// implement" (Back). It is read from the item's file and changes nothing.
type Rounds struct {
	Feature, Kind, Status                 string
	Steps, Repeats, ToDesign, ToImplement int
}

// Rounds counts the item's steps, repeat steps and returns.
func (f *Feature) Rounds() Rounds {
	r := Rounds{Feature: f.Feature, Kind: cmp.Or(f.Kind, "feature"), Status: f.Status,
		Steps: len(f.Steps)}
	for i := range f.Steps {
		if retryRe.MatchString(f.Steps[i].ID) {
			r.Repeats++
		}
	}
	for _, e := range f.History {
		switch {
		case strings.HasPrefix(e.Event, "back to design"):
			r.ToDesign++
		case strings.HasPrefix(e.Event, "back to implement"):
			r.ToImplement++
		}
	}
	return r
}

// add sums o into r, for the totals.
func (r *Rounds) add(o Rounds) {
	r.Steps += o.Steps
	r.Repeats += o.Repeats
	r.ToDesign += o.ToDesign
	r.ToImplement += o.ToImplement
}

// RoundsOf returns every item's Rounds, the most repeated first: by repeat
// steps, then returns, then steps, then name.
func (s *State) RoundsOf() []Rounds {
	out := make([]Rounds, 0, len(s.Features))
	for _, f := range s.Features {
		out = append(out, f.Rounds())
	}
	slices.SortFunc(out, func(a, b Rounds) int {
		return cmp.Or(
			cmp.Compare(b.Repeats, a.Repeats),
			cmp.Compare(b.ToDesign+b.ToImplement, a.ToDesign+a.ToImplement),
			cmp.Compare(b.Steps, a.Steps),
			cmp.Compare(a.Feature, b.Feature))
	})
	return out
}

// RoundsLine is the totals across the done items on one line, for a digest.
func (s *State) RoundsLine() string {
	var t Rounds
	n := 0
	for _, r := range s.RoundsOf() {
		if r.Status == "done" {
			t.add(r)
			n++
		}
	}
	per := 0.0
	if n > 0 {
		per = float64(t.Steps) / float64(n)
	}
	return fmt.Sprintf("rounds: %d done items, %d steps (%.1f per item), "+
		"%d repeat steps, %d returns (%d to design, %d to implement)", n, t.Steps, per,
		t.Repeats, t.ToDesign+t.ToImplement, t.ToDesign, t.ToImplement)
}

// RoundsReport is one tab-separated line per item, the top most repeated
// ones or all of them when top is 0, under a header and above RoundsLine.
func (s *State) RoundsReport(top int) string {
	rs := s.RoundsOf()
	if top > 0 && top < len(rs) {
		rs = rs[:top]
	}
	var b strings.Builder
	b.WriteString("item\tkind\tstatus\tsteps\trepeats\tto-design\tto-implement\n")
	for _, r := range rs {
		fmt.Fprintf(&b, "%s\t%s\t%s\t%d\t%d\t%d\t%d\n", r.Feature, r.Kind, r.Status,
			r.Steps, r.Repeats, r.ToDesign, r.ToImplement)
	}
	b.WriteString(s.RoundsLine() + "\n")
	return b.String()
}
