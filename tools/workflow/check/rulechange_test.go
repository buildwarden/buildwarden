package check

import (
	"strings"
	"testing"
)

// ruled is design with one rule change declared, its review required.
var ruled = strings.Replace(strings.Replace(design, "design_review: skip",
	"design_review: required", 1), "rules: [ORCH-02]\n", "rules: [ORCH-02, TEST-09]\n"+
	"rule_changes:\n  - {rule: TEST-09, change: add, paths: [docs/development/testing.md]}\n",
	1) + "\n## Rule changes\n\nTEST-09 is new: ...\n"

func TestRuleChangeProblems(t *testing.T) {
	text := strings.Replace(ruled, "  - {rule: TEST-09",
		"  - {rule: nope, change: edit, paths: []}\n"+
			"  - {rule: TEST-09", 1)
	d, err := ParseDesign(text, tmpl)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Front.RuleChanges) != 2 || d.Front.RuleChanges[1].Paths[0] !=
		"docs/development/testing.md" {
		t.Fatalf("rule_changes = %+v", d.Front.RuleChanges)
	}
	got := strings.Join(d.Front.Problems("demo", hereProfile(t)), "; ")
	for _, want := range []string{`entry 1: rule "nope"`, `change "edit"`,
		"entry 1: paths is empty"} {
		if !strings.Contains(got, want) {
			t.Errorf("problems %q lack %q", got, want)
		}
	}
	if strings.Contains(got, "TEST-09") {
		t.Errorf("a valid entry has problems: %q", got)
	}
	d, _ = ParseDesign(design, tmpl)
	if p := d.Front.Problems("demo", hereProfile(t)); len(p) != 0 {
		t.Errorf("a design without rule_changes: %v", p)
	}
}

func TestSkipRefusedWithRuleChanges(t *testing.T) {
	skip := strings.Replace(ruled, "design_review: required", "design_review: skip", 1)
	env := here(repo(t, skip))
	if got := failures(Phase(env, demo(1))); !strings.Contains(got, "1 rule_changes") {
		t.Errorf("skip with a rule change: %q", got)
	}
	env = here(repo(t, strings.Replace(ruled, "TEST-09 is new: ...", "", 1)))
	f := demo(1)
	f.DesignReview = "required"
	if got := failures(Phase(env, f)); !strings.Contains(got, "section filled: Rule changes") {
		t.Errorf("rule change without its section: %q", got)
	}
}

// TestRuleChangeApprovalIsNotADesignApproval: an older design's rule change
// line in the Design review section does not count as the design's own
// approval.
func TestRuleChangeApprovalIsNotADesignApproval(t *testing.T) {
	d, err := ParseDesign(ruled+"\n## Design review\n\n- r1: rule change TEST-09\n"+
		"  approved at `abc1234`.\n", tmpl)
	if err != nil {
		t.Fatal(err)
	}
	if got := approvals(d, false); len(got) != 0 {
		t.Fatalf("approvals = %v, want none", got)
	}
}
