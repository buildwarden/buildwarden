package queue

import (
	"slices"
	"strings"
	"testing"
)

const commit = "4c1d9e2"

// declaration is what a design declares: the areas, with review "required"
// and no seam, rule change or repository of its own.
func declaration(areas ...string) Declaration {
	no := false
	d := Declaration{Commit: commit, Alters: &no, DesignReview: "required"}
	if areas != nil {
		d.Areas = &areas
	}
	return d
}

// designing is a feature in Design that intake recorded the areas for.
func designing(name string, prio int, areas ...string) *Feature {
	f := working(name, prio, 1, areas...)
	f.DesignReview = ""
	return f
}

// wantDeclared asserts that the declaration is accepted for the worker, and
// that the queue file then records it.
func wantDeclared(t *testing.T, s *State, f *Feature, d Declaration, worker string) {
	t.Helper()
	if err := s.Declare(f, d, worker, now); err != nil {
		t.Fatalf("%s: wf declare by %s: %v", f.Feature, worker, err)
	}
	if f.Declared != d.Commit || !sameAreas(f.Areas, d.Areas) {
		t.Fatalf("%s: declared %q, areas %v", f.Feature, f.Declared, f.Areas)
	}
	wantValidate(t, s)
}

// wantUndeclared asserts that the declaration is refused with the message
// and that nothing changed.
func wantUndeclared(t *testing.T, s *State, f *Feature, d Declaration, worker, why string) {
	t.Helper()
	before := *f
	history := len(f.History)
	err := s.Declare(f, d, worker, now)
	if err == nil || !strings.Contains(err.Error(), why) {
		t.Fatalf("%s: wf declare by %s: %v, want %q", f.Feature, worker, err, why)
	}
	if f.Declared != before.Declared || !sameAreas(f.Areas, before.Areas) ||
		!slices.Equal(f.Repos, before.Repos) || !slices.Equal(f.Seams, before.Seams) ||
		len(f.History) != history {
		t.Fatalf("%s: a refused wf declare changed the item: %+v", f.Feature, f)
	}
}

func lastLog(f *Feature) string { return f.History[len(f.History)-1].Event }

// TestDeclare: wf declare copies what the design declares into the queue
// file, and what it accepts depends on where the item is and who asks
// (FLOW-02, FLOW-06, FLOW-19): each row of the design's table.
func TestDeclare(t *testing.T) {
	t.Run("in Design", declareInDesign)
	t.Run("in Plan", declareInPlan)
	t.Run("widening", declareWidening)
	t.Run("over a limit", declareOverLimit)
	t.Run("a human", declareByHuman)
	t.Run("other items", declareOtherItems)
}

func declareInDesign(t *testing.T) {
	f := designing("a", 1, "relay")
	s := mapped(t, f)
	d := declaration("relay", "book")
	d.Seams, d.RulesChanged = []string{"relay-claim"}, []string{"GLOBAL-08"}
	d.Repos = []string{"buildwarden/buildwarden", "buildwarden/buildwarden-specs"}
	yes := true
	d.Alters = &yes
	wantDeclared(t, s, f, d, "cloud/run")
	if !slices.Equal(f.Seams, d.Seams) || !slices.Equal(f.RulesChanged, d.RulesChanged) ||
		!slices.Equal(f.Repos, d.Repos) || !f.alters() || f.DesignReview != "required" {
		t.Fatalf("the queue file after wf declare: %+v", f)
	}
	const logged = "declared at 4c1d9e2: repos +buildwarden/buildwarden-specs; " +
		"areas +book; seams +relay-claim; rules_changed +GLOBAL-08; " +
		"alters_relationships unset -> true; design_review unset -> required; " +
		"work +buildwarden/buildwarden-specs"
	if got := lastLog(f); got != logged {
		t.Fatalf("history %q, want %q", got, logged)
	}

	// Any value, a narrowing too, while the review is required; an area the
	// map lacks is recorded, and the item is undeclared until the map has it.
	wantDeclared(t, s, f, declaration("relay", "telemetry"), "host:macos-vz/run")
	if got := lastLog(f); !strings.Contains(got, "areas +telemetry -book") ||
		!strings.Contains(got, "repos -buildwarden/buildwarden-specs") {
		t.Fatalf("history %q", got)
	}
	if !s.Undeclared(f) {
		t.Fatal("an item that declares an area the map lacks is not undeclared")
	}
	// Declared again with nothing changed, the history says so.
	wantDeclared(t, s, f, declaration("relay", "telemetry"), "cloud/run")
	if got := lastLog(f); got != "declared at 4c1d9e2: nothing changed" {
		t.Fatalf("history %q", got)
	}

	// With design_review: skip, a change that narrows is refused, for every
	// worker: removing an area or a repository the queue has, or declaring
	// areas where the queue has none.
	const narrowing = "narrowing needs the design review (FLOW-19)"
	for name, tc := range map[string]struct {
		queue  *Feature
		design Declaration
	}{
		"an area removed":   {designing("b", 2, "relay", "book"), declaration("relay")},
		"areas where none":  {designing("b", 2), declaration("relay")},
		"an empty list":     {designing("b", 2), declaration([]string{}...)},
		"a repository gone": {designing("b", 2, "relay"), declaration("relay")},
	} {
		if name == "a repository gone" {
			tc.queue.Repos = []string{"buildwarden/buildwarden", "o/specs"}
		}
		if name == "an empty list" {
			tc.design.Areas = &[]string{}
		}
		tc.design.DesignReview = "skip"
		for _, w := range []string{"cloud/run", "human/jeff"} {
			wantUndeclared(t, mapped(t, tc.queue), tc.queue, tc.design, w, narrowing)
		}
		tc.design.DesignReview = "required"
		wantDeclared(t, mapped(t, tc.queue), tc.queue, tc.design, "cloud/run")
	}
	// A skip that widens, or leaves the areas undeclared, is accepted.
	g := designing("g", 3, "relay")
	skip := declaration("relay", "book")
	skip.DesignReview = "skip"
	wantDeclared(t, mapped(t, g), g, skip, "cloud/run")
	skip.Areas = nil
	wantDeclared(t, mapped(t, g), g, skip, "cloud/run")
}

// declareInPlan: Plan is held to the rule of every phase after Design. An
// agent adds an area; what is Jeff's is refused; a human declares any value.
func declareInPlan(t *testing.T) {
	f := working("a", 1, 2, "relay")
	f.Declared, f.DesignReview = "0a1b2c3", "required"
	no := false
	f.AltersRelationships = &no
	s := mapped(t, f)
	wantDeclared(t, s, f, declaration("relay", "book"), "cloud/run")
	if got := lastLog(f); got != "declared at 4c1d9e2: areas +book" {
		t.Fatalf("history %q", got)
	}
	seam := declaration("relay", "book")
	seam.Seams = []string{"relay-claim"}
	for _, w := range []string{"cloud/run", "host:macos-vz/run"} {
		wantUndeclared(t, s, f, seam, w, "seams +relay-claim: Jeff's to change")
	}
	wantDeclared(t, s, f, seam, "human/jeff")
}

// within is the approved design an added driver's area is judged in.
func within(areas []string, drivers []string) Within {
	return Within{Commit: "9f8e7d6", Areas: &areas, Drivers: drivers}
}

func declareWidening(t *testing.T) {
	const change = "Jeff's to change: ask with wf declare -ask, and the item stays " +
		"in its phase (FLOW-06)"
	const back = "a design change: back to Design (FLOW-06)"
	implementing := func(areas ...string) (*State, *Feature) {
		f := working("a", 1, 3, areas...)
		f.Declared, f.DesignReview = "0a1b2c3", "required"
		no := false
		f.AltersRelationships = &no
		return mapped(t, f), f
	}
	widen := func(w Within, areas ...string) Declaration {
		d := declaration(areas...)
		d.Within = w
		return d
	}

	// A driver in the approved design's drivers, with no shared area
	// declared.
	s, f := implementing("driver/hyperv")
	hv := within([]string{"driver/hyperv"}, []string{"hyperv", "vz"})
	wantDeclared(t, s, f, widen(hv, "driver/hyperv", "driver/vz"), "cloud/run")
	if got := lastLog(f); got !=
		"declared at 4c1d9e2: areas +driver/vz (within drivers: vz)" {
		t.Fatalf("history %q", got)
	}
	// Any other area of the map is added in place, whatever the approved
	// design's surfaces and rule_changes imply.
	wantDeclared(t, s, f, widen(hv, "driver/hyperv", "driver/vz", "cli", "rules"),
		"host:windows-hyperv/run")
	if got := lastLog(f); got != "declared at 4c1d9e2: areas +cli +rules" {
		t.Fatalf("history %q", got)
	}

	// The driver was added to drivers on the branch: the approved design
	// does not have it.
	s, f = implementing("driver/hyperv")
	wantUndeclared(t, s, f, widen(hv, "driver/hyperv", "driver/qemu"), "cloud/run",
		"area driver/qemu is outside the approved design (at 9f8e7d6): it is the "+
			"tree of the driver qemu, which that design does not list")
	wantUndeclared(t, s, f, widen(hv, "driver/hyperv", "driver/qemu"), "cloud/run", change)
	// A design that declares a shared area lists every driver and edits
	// none of their trees.
	s, f = implementing("relay", "book")
	shared := within([]string{"relay", "book"},
		[]string{"container", "qemu", "vz", "hyperv", "firecracker"})
	wantUndeclared(t, s, f, widen(shared, "relay", "book", "driver/hyperv"), "cloud/run",
		"area driver/hyperv is outside the approved design (at 9f8e7d6): it declares "+
			"the shared area relay")
	// An area the map lacks.
	wantUndeclared(t, s, f, widen(shared, "relay", "book", "telemetry"), "cloud/run",
		"area telemetry is not in the area map: use an area of the map (wf areas -list)")
	if err := s.Declare(f, widen(shared, "relay", "book", "telemetry"), "cloud/run",
		now); err == nil || strings.Contains(err.Error(), "-ask") {
		t.Fatalf("an area the map lacks is no question for Jeff: %v", err)
	}

	// A shared area is added in place: the diff reached a shared package.
	wantDeclared(t, s, f, widen(shared, "relay", "book", "ledger"), "cloud/run")

	// A new rule change or repository is a design change, for a return to
	// Design; every other difference is Jeff's, for one question.
	s, f = implementing("driver/hyperv", "book")
	type refusal struct {
		d    Declaration
		then string
	}
	for name, tc := range map[string]refusal{
		"an area removed": {widen(hv, "driver/hyperv"), change},
		"undeclared":      {widen(hv), change},
		"a seam": func() refusal {
			d := widen(hv, "driver/hyperv", "book")
			d.Seams = []string{"relay-claim"}
			return refusal{d, change}
		}(),
		"a rule change": func() refusal {
			d := widen(hv, "driver/hyperv", "book")
			d.RulesChanged = []string{"GLOBAL-08"}
			return refusal{d, back}
		}(),
		"a repository": func() refusal {
			d := widen(hv, "driver/hyperv", "book")
			d.Repos = []string{"buildwarden/buildwarden", "o/specs"}
			return refusal{d, back}
		}(),
		"a seam and a repository": func() refusal {
			d := widen(hv, "driver/hyperv", "book")
			d.Seams = []string{"relay-claim"}
			d.Repos = []string{"buildwarden/buildwarden", "o/specs"}
			return refusal{d, back}
		}(),
		"alters_relationships": func() refusal {
			d := widen(hv, "driver/hyperv", "book")
			yes := true
			d.Alters = &yes
			return refusal{d, change}
		}(),
		"design_review": func() refusal {
			d := widen(hv, "driver/hyperv", "book")
			d.DesignReview = "skip"
			return refusal{d, change}
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			wantUndeclared(t, s, f, tc.d, "cloud/run", tc.then)
		})
	}
	// No difference: the commit is recorded.
	wantDeclared(t, s, f, widen(hv, "driver/hyperv", "book"), "cloud/run")

	// A skipped review has no approved commit: the design is read on the
	// branch, and the history says so.
	s, f = implementing("driver/hyperv")
	f.DesignReview = "skip"
	branch := Within{OnBranch: true, Areas: &[]string{"driver/hyperv"},
		Drivers: []string{"hyperv", "vz"}}
	d := widen(branch, "driver/hyperv", "driver/vz")
	d.DesignReview = "skip"
	wantDeclared(t, s, f, d, "cloud/run")
	if got := lastLog(f); got != "declared at 4c1d9e2: areas +driver/vz (within "+
		"drivers: vz) (design on the branch: review skipped)" {
		t.Fatalf("history %q", got)
	}
	// With neither an approval nor a skip there is nothing to judge a
	// driver's area in; any other area needs no approved design.
	s, f = implementing("driver/hyperv")
	wantUndeclared(t, s, f, widen(Within{}, "driver/hyperv", "driver/vz"), "cloud/run",
		"there is no approved design to judge it in")
	wantDeclared(t, s, f, widen(Within{}, "driver/hyperv", "cli"), "cloud/run")
}

// TestAsk: wf declare -ask raises one blocking question for an amendment
// that is Jeff's, with its answer step, and the item stays in its phase
// (FLOW-06).
func TestAsk(t *testing.T) {
	f := working("a", 1, 3, "relay")
	s := mapped(t, f)
	phase, steps := f.Phase, len(f.Steps)
	id, err := f.Ask("drivers +vz adds the host macos-vz: validate there?", nil, "cloud/run", now)
	if err != nil {
		t.Fatal(err)
	}
	q := f.OpenBlocking()
	if id != "q1" || len(q) != 1 || q[0].ID != id || q[0].Recommended != "yes" ||
		q[0].Resumes != "" {
		t.Fatalf("question %q, open %+v", id, q)
	}
	if f.Phase != phase || len(f.Steps) != steps+1 || f.Steps[0].ID != "f3-answer-q1" ||
		f.Steps[0].Affinity != "human" || f.Held() {
		t.Fatalf("after wf declare -ask: phase %d, steps %+v", f.Phase, f.Steps)
	}
	if got := lastLog(f); got != "asked q1 (f3-answer-q1), no phase change: drivers +vz "+
		"adds the host macos-vz: validate there?" {
		t.Fatalf("history %q", got)
	}
	wantValidate(t, s)
	// A second question is its own.
	// A second question is its own, with the options it offers, the first
	// recommended.
	id, err = f.Ask("the oversize project file: cap or refuse?",
		[]string{"cap at 1 MiB", "refuse", "redesign"}, "cloud/run", now)
	if q := f.OpenBlocking(); err != nil || id != "q2" || len(q) != 2 ||
		q[1].Recommended != "cap at 1 MiB" || len(q[1].Options) != 3 {
		t.Fatalf("second question %q: %v, %+v", id, err, q)
	}
	wantValidate(t, s)
	if _, err := f.Ask("x", []string{"a", " "}, "cloud/run", now); err == nil {
		t.Fatal("an empty option was accepted")
	}

	for name, tc := range map[string]struct {
		f            *Feature
		text, worker string
	}{
		"no worker":   {working("b", 1, 3), "x", ""},
		"no question": {working("b", 1, 3), " ", "cloud/run"},
		"queued":      {queuedItem("b", 1), "x", "cloud/run"},
	} {
		if _, err := tc.f.Ask(tc.text, nil, tc.worker, now); err == nil ||
			len(tc.f.Questions) != 0 {
			t.Errorf("%s: err %v, questions %v", name, err, tc.f.Questions)
		}
	}
}

// declareOverLimit is cases 14 and 15: a widening that relates the item to a
// holder is accepted while the item holds nothing, and refused, changing
// nothing, when two colliding items would then hold the PR slot.
func declareOverLimit(t *testing.T) {
	hv := within([]string{"driver/hyperv"}, []string{"hyperv", "vz"})
	widened := declaration("driver/hyperv", "driver/vz")
	widened.Within = hv
	holder := openPR("vz", 2, 8, "driver/vz")
	holder.Declared = "0a1b2c3"

	// Case 14: in Review, while a vz item holds the PR slot.
	no := false
	a := working("a", 1, 4, "driver/hyperv")
	a.Declared, a.DesignReview, a.AltersRelationships = "0a1b2c3", "required", &no
	s := mapped(t, a, holder)
	wantDeclared(t, s, a, widened, "cloud/run")

	// Case 15: with its own PR open, at its refresh.
	b := openPR("b", 1, 7, "driver/hyperv")
	b.Declared, b.DesignReview, b.AltersRelationships = "0a1b2c3", "required", &no
	refresh(t, b)
	s = mapped(t, b, holder)
	wantUndeclared(t, s, b, widened, "cloud/run", "limit: b holds the PR slot with vz "+
		"(colliding: area driver/vz), limit 1 (FLOW-05)")
	wantUndeclared(t, s, b, widened, "cloud/run", "wf declare changed nothing: "+jeffs)
	wantValidate(t, s)
	// A human's declaration is held to the limits too.
	wantUndeclared(t, s, b, widened, "human/jeff", "limit: b holds the PR slot with vz")

	// In Design the refusal is for a blocking question: a redesign that
	// declares alters_relationships past the limit.
	h := alter("h", 1, "relay")
	c := alter("c", 2, "relay")
	s = mapped(t, h, c)
	take(t, s, h)
	finishPlan(t, s, h)
	c.AltersRelationships = &no
	take(t, s, c)
	finishPlan(t, s, c)
	Back(c, "cloud/run", now, "the design must change", 1)
	yes := true
	d := declaration("relay")
	d.Alters = &yes
	wantUndeclared(t, s, c, d, "cloud/run", "limit: 2 features hold an "+
		"alters_relationships slot, limit 1 (FLOW-05): h, c")
	wantUndeclared(t, s, c, d, "cloud/run", "raise a blocking question (FLOW-07)")
}

func declareByHuman(t *testing.T) {
	// After Design a human may give any value: this is how the review
	// narrows, and how an item that finished Design before wf declare is
	// declared, with or without areas.
	f := working("a", 1, 3, "driver/hyperv", "book")
	s := mapped(t, f)
	d := declaration("book")
	d.Seams, d.RulesChanged = []string{"relay-claim"}, []string{"GLOBAL-08"}
	wantDeclared(t, s, f, d, "human/jeff")
	if got := lastLog(f); !strings.Contains(got, "areas -driver/hyperv") {
		t.Fatalf("history %q", got)
	}
	d.Areas = nil
	wantDeclared(t, s, f, d, "human/jeff")
	if f.Areas != nil || !slices.Equal(f.Seams, d.Seams) {
		t.Fatalf("a human's undeclared declaration left %+v", f)
	}
}

func declareOtherItems(t *testing.T) {
	// A process item is outside the relations: its repos are recorded, and
	// nothing else of its design.
	x := process("x", 1, "in_progress")
	s := mapped(t, x)
	d := declaration("loop")
	d.Repos = []string{"buildwarden/buildwarden", "o/specs"}
	d.Seams, d.RulesChanged = []string{"relay-claim"}, []string{"FLOW-05"}
	if err := s.Declare(x, d, "human/jeff", now); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(x.Repos, d.Repos) || x.Declared != commit || x.Areas != nil ||
		x.Seams != nil || x.RulesChanged != nil || x.AltersRelationships != nil {
		t.Fatalf("a process item after wf declare: %+v", x)
	}
	wantValidate(t, s)

	tracked := feature("m1", 2, "queued")
	tracked.Repos, tracked.Round = []string{"o/relay"}, "tracked"
	done := feature("d", 3, "done")
	s = mapped(t, tracked, done)
	wantUndeclared(t, s, tracked, declaration("relay"), "human/jeff",
		"m1 is tracked: wf cannot read its design in o/relay")
	wantUndeclared(t, s, done, declaration("relay"), "human/jeff", "d is done")
	wantUndeclared(t, s, designing("e", 4), Declaration{}, "", "wf declare needs -worker")
}

// TestRelate: only a human names a collision the area map does not show, and
// not one that would put a limit over (FLOW-05).
func TestRelate(t *testing.T) {
	a, b := openPR("a", 1, 7, "relay"), working("b", 2, 4, "driver/vz")
	s := mapped(t, a, b)
	if got := s.Relation(a, b).Kind; got != Disjoint {
		t.Fatalf("a and b are %s, want disjoint", got)
	}
	refused := func(with string, clear bool, worker, why string) {
		t.Helper()
		err := s.Relate(a, with, clear, worker, now)
		if err == nil || !strings.Contains(err.Error(), why) {
			t.Fatalf("wf relate -with %s by %q: %v, want %q", with, worker, err, why)
		}
	}
	for _, w := range []string{"cloud/run", "host:macos-vz/run", ""} {
		refused("b", false, w, "only a human names a collision (FLOW-05)")
	}
	if err := s.Relate(a, "b", false, "human/jeff", now); err != nil {
		t.Fatal(err)
	}
	if got := s.Relation(b, a); got.Kind != Colliding || got.Reason != "named by the human" {
		t.Fatalf("after wf relate: %s", got)
	}
	if !slices.Equal(a.CollidesWith, []string{"b"}) ||
		lastLog(a) != "collides with b: named by the human (FLOW-05)" {
		t.Fatalf("collides_with %v, history %q", a.CollidesWith, lastLog(a))
	}
	wantValidate(t, s)
	refused("b", false, "human/jeff", "a already names b in collides_with")
	refused("a", false, "human/jeff", "a cannot collide with itself")
	refused("z", false, "human/jeff", `no feature "z"`)
	refused("b", true, "cloud/run", "only a human names a collision (FLOW-05)")
	if err := s.Relate(a, "b", true, "human/jeff", now); err != nil {
		t.Fatal(err)
	}
	if len(a.CollidesWith) != 0 || s.Relation(a, b).Kind != Disjoint ||
		lastLog(a) != "no longer collides with b by the human's word (FLOW-05)" {
		t.Fatalf("after -clear: %v, %q", a.CollidesWith, lastLog(a))
	}
	refused("b", true, "human/jeff", "a does not name b in collides_with")
}

// TestRelateOverLimit: a collision that would put two holders of the PR slot
// in one set is refused and changes nothing (FLOW-05).
func TestRelateOverLimit(t *testing.T) {
	a, c := openPR("a", 1, 7, "relay"), openPR("c", 3, 9, "driver/qemu")
	s := mapped(t, a, c)
	err := s.Relate(a, "c", false, "human/jeff", now)
	if err == nil || !strings.Contains(err.Error(),
		"limit: a holds the PR slot with c (colliding: named by the human), limit 1") {
		t.Fatalf("wf relate over the PR slot: %v", err)
	}
	if len(a.CollidesWith) != 0 {
		t.Fatalf("a refused wf relate wrote %v", a.CollidesWith)
	}
	wantValidate(t, s)
}
