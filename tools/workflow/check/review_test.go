package check

import (
	"slices"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/tools/workflow/queue"
)

// TestApprovalsAreEntryScoped: a design's approvals are read one per review
// entry, the first design approval in a top-level bullet led by r<N>; a later
// mention of an older approval, in the entry or elsewhere, is not one
// (FLOW-19; merge-confirm-attended, a1).
func TestApprovalsAreEntryScoped(t *testing.T) {
	for _, tc := range []struct {
		name, review string
		want         []string
	}{
		{"an entry citing an older approval",
			"- **r1, 2026-11-17: approved at `b7619b5`**\n" +
				"- **r2, 2026-11-18: approved at `0c1cad5`**, read again; the\n" +
				"  design" +
				" approved at `b7619b5` declared drivers: [qemu].\n",
			[]string{"b7619b5", "0c1cad5"}},
		{"a bullet that is not an entry",
			"- r1: approved at `aaa1111`.\n" +
				"- **Decisions.** Kept as approved at `bbb2222`.\n",
			[]string{"aaa1111"}},
		{"a nested citation bullet",
			"- r1: approved at `aaa1111`.\n- r2: approved at `bbb2222`.\n" +
				"  - The design approved at `aaa1111` had no seams.\n" +
				"  - r3: approved at `ccc3333` in a draft.\n",
			[]string{"aaa1111", "bbb2222"}},
		{"the legacy head, wrapped",
			"- **r1, 2026-11-01: approved** after the sitting. Approved\n" +
				"  at `ddd4444`.\n",
			[]string{"ddd4444"}},
		{"a rule change's approval",
			"- r1 addendum: rule change TEST-09 approved at `eee5555`.\n", nil},
		{"a heading ends an entry",
			"- r1: changes requested.\n### Notes\n  approved at `fff6666`\n", nil},
		{"an unindented line ends an entry",
			"- r1: changes requested.\n" +
				"The draft was approved at `fff6666` once.\n", nil},
		{"a re-review",
			"- r1: approved at `aaa1111`.\n- Re-review r2: approved at `bbb2222`.\n",
			[]string{"aaa1111", "bbb2222"}},
		{"an entry with no approval citing an earlier one",
			"- **r1, 2026-11-17: approved at `b7619b5`**\n" +
				"- **r2, 2026-11-18: changes**; the design approved at\n" +
				"  `b7619b5` is kept until the redraft.\n",
			[]string{"b7619b5"}},
		{"a citation before the entry's own approval",
			"- r1: approved at `aaa1111`.\n" +
				"- r2: the design approved at `aaa1111`, changed, is\n" +
				"  approved at `bbb2222`.\n",
			[]string{"aaa1111", "bbb2222"}},
	} {
		d, err := ParseDesign(design+"\n## Design review\n\n"+tc.review, tmpl)
		if err != nil {
			t.Fatal(err)
		}
		if got := approvals(d, false); !slices.Equal(got, tc.want) {
			t.Errorf("%s: approvals = %v, want %v", tc.name, got, tc.want)
		}
		last, ok := baseline(d, &queue.Feature{})
		if want := len(tc.want) > 0; ok != want ||
			(ok && last != tc.want[len(tc.want)-1]) {
			t.Errorf("%s: baseline = %q, %v", tc.name, last, ok)
		}
	}
}

// TestReReviewCitingAnOlderApprovalIsNotApproved: a second review whose entry
// records no approval fails, though the section cites the first approval
// outside its entry (FLOW-19).
func TestReReviewCitingAnOlderApprovalIsNotApproved(t *testing.T) {
	req := strings.Replace(design, "design_review: skip", "design_review: required", 1)
	work := repo(t, req)
	env := here(work)
	f := demo(2)
	f.DesignReview = "required"
	f.Steps = []queue.Step{{ID: "f2-design-review", Phase: 2, Status: "done"},
		{ID: "f2-design-review-r2", Phase: 2}}
	approved := commit(t, work, req+"\n<!-- as approved -->\n")
	commit(t, work, req+"\n## Design review\n\n- r1: approved at `"+approved+"`.\n"+
		"- **Decisions.** The design approved at `"+approved+"` stands.\n"+
		"- r2: changes requested.\n")
	if got := failures(Review(env, f)); !strings.Contains(got, "1 approvals") {
		t.Fatalf("r2 citing r1's approval: %q", got)
	}
}

// TestLatestApprovalIsTheLastEntrys: the Plan gate and the declaration take
// the newest entry's approval as the approved design, when that entry also
// cites the older one (FLOW-19).
func TestLatestApprovalIsTheLastEntrys(t *testing.T) {
	work := repo(t, ruled)
	env := here(work)
	f := demo(2)
	f.DesignReview = "required"
	f.Steps = []queue.Step{{ID: "f2-design-review", Phase: 2, Status: "done"},
		{ID: "f2-design-review-r2", Phase: 2, Status: "done"},
		{ID: "f2-plan", Phase: 2, Needs: []string{"f2-design-review-r2"}}}
	first := commit(t, work, ruled+"\n<!-- as approved -->\n")
	review := "\n## Design review\n\n- r1: approved at `" + first + "`.\n"
	seams := strings.Replace(ruled, "seams: []", "seams: [relay-claim]", 1)
	second := commit(t, work, seams+review)
	commit(t, work, seams+review+"- r2: approved at `"+second+"`; the design approved at `"+
		first+"` had no seams.\n")
	f.RulesChanged, f.Seams = []string{"TEST-09"}, []string{"relay-claim"}
	if rs := Phase(env, f); !OK(rs) {
		t.Errorf("the Plan gate against r2: %s", failures(rs))
	}
	d, err := Declarations(env, f)
	if err != nil {
		t.Fatal(err)
	}
	if d.Within.Commit != second {
		t.Errorf("the declaration's approved design: %q, want r2's %q", d.Within.Commit,
			second)
	}
}

// TestAmendmentMovesTheBaseline: an Amendment bullet of Jeff's that carries
// `approved at <sha>` moves the commit the design is compared with, only
// after the newest approving review, and is not an approval a seeded review
// counts (FLOW-06, FLOW-19).
func TestAmendmentMovesTheBaseline(t *testing.T) {
	for _, tc := range []struct {
		name, review, want string
		approvals          int
	}{
		{"an agent's amendment names no commit",
			"- r1: approved at `aaa1111`.\n- Amendment, 2026-12-01: areas +cli.\n",
			"aaa1111", 1},
		{"Jeff's amendment",
			"- r1: approved at `aaa1111`.\n" +
				"- Amendment, 2026-12-01: seams +relay-claim (q3), approved at\n" +
				"  `bbb2222`.\n", "bbb2222", 1},
		{"the last amendment",
			"- r1: approved at `aaa1111`.\n" +
				"- **Amendment, 2026-12-01:** q3, approved at `bbb2222`.\n" +
				"- Amendment, 2026-12-02: q4, approved at `ccc3333`.\n", "ccc3333", 1},
		{"a later review",
			"- r1: approved at `aaa1111`.\n" +
				"- Amendment, 2026-12-01: q3, approved at `bbb2222`.\n" +
				"- r2: approved at `ccc3333`.\n", "ccc3333", 2},
		{"a later review that approves nothing",
			"- r1: approved at `aaa1111`.\n" +
				"- Amendment, 2026-12-01: q3, approved at `bbb2222`.\n" +
				"- r2: changes requested.\n", "bbb2222", 1},
		{"no review", "- Amendment, 2026-12-01: q3, approved at `bbb2222`.\n", "", 0},
		{"an agent's amendment that cites the approval moves nothing back",
			"- r1: approved at `aaa1111`.\n" +
				"- Amendment, 2026-12-01: q3, approved at `bbb2222`.\n" +
				"- Amendment, 2026-12-02: areas +relay (q3), which the design\n" +
				"  approved at `aaa1111` did not declare.\n", "bbb2222", 1},
		{"an amendment that names no question is not Jeff's",
			"- r1: approved at `aaa1111`.\n" +
				"- Amendment, 2026-12-01: approved at `bbb2222`.\n", "aaa1111", 1},
		{"nor is one whose question is open, or is not blocking",
			"- r1: approved at `aaa1111`.\n" +
				"- Amendment, 2026-12-01: q5, approved at `bbb2222`.\n" +
				"- Amendment, 2026-12-01: q6, approved at `ccc3333`.\n" +
				"- Amendment, 2026-12-01: q7, approved at `ddd4444`.\n", "aaa1111", 1},
		{"a process test's line is not Jeff's",
			"- r1: approved at `aaa1111`.\n" +
				"- Amendment: process test passed at `bbb2222`.\n", "aaa1111", 1},
	} {
		d, err := ParseDesign(design+"\n## Design review\n\n"+tc.review, tmpl)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := baseline(d, &queue.Feature{Questions: []queue.Question{
			{ID: "q3", Kind: "blocking", Status: "answered"},
			{ID: "q4", Kind: "blocking", Status: "answered"},
			{ID: "q5", Kind: "blocking", Status: "open"},
			{ID: "q6", Kind: "assumed", Status: "confirmed"},
		}})
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("%s: baseline = %q, %v, want %q", tc.name, got, ok, tc.want)
		}
		if n := len(approvals(d, false)); n != tc.approvals {
			t.Errorf("%s: %d approvals, want %d", tc.name, n, tc.approvals)
		}
	}
}

// TestPlanGateAfterJeffsAmendment: the Plan gate compares the design with
// the commit Jeff's amendment names, so a seam his answer added in place
// passes it, and a seam added after it does not (FLOW-06, FLOW-19).
func TestPlanGateAfterJeffsAmendment(t *testing.T) {
	work := repo(t, ruled)
	env := here(work)
	f := demo(2)
	f.DesignReview = "required"
	f.Steps = []queue.Step{{ID: "f2-design-review", Phase: 2, Status: "done"},
		{ID: "f2-plan", Phase: 2, Needs: []string{"f2-design-review"}}}
	first := commit(t, work, ruled+"\n<!-- as approved -->\n")
	review := "\n## Design review\n\n- r1: approved at `" + first + "`.\n"
	seams := strings.Replace(ruled, "seams: []", "seams: [relay-claim]", 1)
	amended := commit(t, work, seams+review)
	f.RulesChanged, f.Seams = []string{"TEST-09"}, []string{"relay-claim"}
	if got := failures(Phase(env, f)); !strings.Contains(got, "seams [] -> [relay-claim]") {
		t.Fatalf("a seam added with no amendment: %q", got)
	}
	review += "- Amendment, 2026-12-01: seams +relay-claim (q1), approved at `" + amended +
		"`.\n"
	commit(t, work, seams+review)
	if got := failures(Phase(env, f)); !strings.Contains(got, "seams [] -> [relay-claim]") {
		t.Fatalf("an amendment whose question the queue does not hold as answered: %q", got)
	}
	f.Questions = []queue.Question{{ID: "q1", Kind: "blocking", Status: "answered",
		Question: "seams +relay-claim?", Options: []string{"yes", "no"}, Recommended: "yes",
		Answer: "yes"}}
	if rs := Phase(env, f); !OK(rs) {
		t.Fatalf("the Plan gate after Jeff's amendment: %s", failures(rs))
	}
	d, err := Declarations(env, f)
	if err != nil || d.Within.Commit != amended {
		t.Fatalf("the declaration's approved design: %+v, %v", d.Within, err)
	}
	commit(t, work, strings.Replace(seams, "[relay-claim]", "[relay-claim, collector]", 1)+
		review)
	if got := failures(Phase(env, f)); !strings.Contains(got,
		"changed since the approval at "+amended) {
		t.Fatalf("a seam added after the amendment: %q", got)
	}
}
