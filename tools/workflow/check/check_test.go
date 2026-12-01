package check

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/tools/workflow/queue"
)

const tmpl = `---
feature: <feature-slug>
---

# <Feature title>

## Problem

What is wrong or missing, for whom, and why now.

## Design

The behavior and structure of the change.

## Defaults and overrides

Each default this design adds or changes, why it is the obvious choice
(GLOBAL-09), and what overrides it, used exclusively (GLOBAL-10). Each merge or
fallback, named, with what triggers it and how the user sees it (GLOBAL-10,
GLOBAL-11). "None" when the design adds or changes no default, override, merge
or fallback.

## Implementation plan

Ordered tasks, each citing the rules it must satisfy.
`

const design = `---
feature: demo
status: draft
design_review: skip
drivers: [container]
seams: []
surfaces: [output]
security_boundary: none
alters_relationships: false
native_validation: []
tier2_gaps: []
rules: [ORCH-02]
concepts: [inputs]
---

# Demo

## Problem

Inputs are not recorded.

## Prior art

None.

## Decisions

Record them.

## Questions

None.

## Design

Write inputs/.

## Defaults and overrides

None.

## Cross-driver impact

All drivers share it.

## Validation plan

Unit tests.

## Implementation plan

1. Write inputs/ (ORCH-02).
2. Update the output guide
   (UX-01).
`

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := gitCmd(dir, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// gitCmd is the helper's git command, for a test that expects it to fail: it
// carries the identity, so the command does not depend on the machine's git
// configuration (CI has no user.name).
func gitCmd(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		// Tests edit checked-out files by their text, so the repositories must
		// hold the bytes written whatever the machine's core.autocrlf says.
		"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.autocrlf", "GIT_CONFIG_VALUE_0=false")
	return cmd
}

// TestGitHelperIgnoresAutoCRLF: with core.autocrlf=true in the global config
// (the Windows default), a file the helper's repository checks out again keeps
// its LF line endings.
func TestGitHelperIgnoresAutoCRLF(t *testing.T) {
	global := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(global, []byte("[core]\n\tautocrlf = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	p, want := filepath.Join(dir, "f.txt"), "one\ntwo\n"
	if err := os.WriteFile(p, []byte(want), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "f.txt")
	git(t, dir, "commit", "-q", "-m", "f")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "checkout", "--", "f.txt")
	if got, _ := os.ReadFile(p); string(got) != want {
		t.Errorf("checked-out bytes %q, want %q", got, want)
	}
}

// commit writes the design on feat/demo, commits and pushes it, and returns
// the commit.
func commit(t *testing.T, work, designText string) string {
	t.Helper()
	_ = os.WriteFile(filepath.Join(work, "docs", "design", "demo.md"), []byte(designText),
		0o644)
	git(t, work, "commit", "-q", "-am", "design")
	git(t, work, "push", "-q", "origin", "feat/demo")
	git(t, work, "fetch", "-q", "origin")
	out, err := exec.Command("git", "-C", work, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// archived is design as Publish leaves it: consolidated and archived.
var archived = strings.Replace(design, "status: draft", "status: archived", 1) + `
## Consolidation

Nothing landed that overlaps.

## Archive summary

Built inputs/.
`

// repo returns a checkout whose branch feat/demo carries the design and is
// pushed to a bare origin.
func repo(t *testing.T, designText string) string {
	t.Helper()
	return repoWith(t, tmpl, designText)
}

// repoWith is repo with the given TEMPLATE.md in place of tmpl.
func repoWith(t *testing.T, template, designText string) string {
	t.Helper()
	root := t.TempDir()
	origin, work := filepath.Join(root, "origin.git"), filepath.Join(root, "work")
	git(t, root, "init", "-q", "--bare", "-b", "main", origin)
	git(t, root, "clone", "-q", origin, work)
	git(t, work, "checkout", "-q", "-b", "main")
	_ = os.MkdirAll(filepath.Join(work, "docs", "design"), 0o755)
	_ = os.WriteFile(filepath.Join(work, "docs", "design", "TEMPLATE.md"), []byte(template),
		0o644)
	writeProfile(t, work)
	git(t, work, "add", ".")
	git(t, work, "commit", "-q", "-m", "template")
	git(t, work, "push", "-q", "origin", "main")
	git(t, work, "checkout", "-q", "-b", "feat/demo")
	_ = os.WriteFile(filepath.Join(work, "docs", "design", "demo.md"), []byte(designText),
		0o644)
	git(t, work, "add", ".")
	git(t, work, "commit", "-q", "-m", "design")
	git(t, work, "push", "-q", "origin", "feat/demo")
	git(t, work, "fetch", "-q", "origin")
	return work
}

// hereRepo is the queue's own repository in the tests' states.
const hereRepo = "o/here"

// profilePath is where the tests' repositories keep their profile file, as
// this repository does.
const profilePath = "docs/development/loop-profile.yaml"

// writeProfile writes this repository's own profile file into the checkout
// at profilePath.
func writeProfile(t *testing.T, work string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(profilePath)))
	if err != nil {
		t.Fatal(err)
	}
	full := filepath.Join(work, filepath.FromSlash(profilePath))
	_ = os.MkdirAll(filepath.Dir(full), 0o755)
	if err := os.WriteFile(full, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// hereState is a queue state whose own repository is hereRepo, adopted, with
// trunk main.
func hereState(fs ...*queue.Feature) *queue.State {
	s := &queue.State{Features: fs}
	s.Config.Repository = hereRepo
	s.Config.Repositories = []queue.RepositoryEntry{{Name: hereRepo, Trunk: "main",
		Profile: profilePath}}
	return s
}

// here is the environment of a checkout of the queue's own repository.
func here(work string) Env { return Env{Repo: work, State: hereState()} }

func demo(phase int) *queue.Feature {
	no := false
	return &queue.Feature{Feature: "demo", Round: "feature", Phase: phase,
		Branch: "feat/demo", DesignReview: "skip", Declared: "0a1b2c3",
		Design: "docs/design/demo.md", AltersRelationships: &no}
}

func failures(rs []Result) string {
	var out []string
	for _, r := range rs {
		if !r.OK {
			out = append(out, r.Name+": "+r.Info)
		}
	}
	return strings.Join(out, "; ")
}

func TestDesignAndPlanPass(t *testing.T) {
	env := here(repo(t, design))
	for _, phase := range []int{0, 1, 2} {
		if rs := Phase(env, demo(phase)); !OK(rs) {
			t.Errorf("phase %d: %s", phase, failures(rs))
		}
	}
}

func TestDesignFailures(t *testing.T) {
	bad := strings.Replace(design, "Write inputs/.",
		"The behavior and structure of the change.", 1)
	bad = strings.Replace(bad, "## Defaults and overrides\n\nNone.",
		"## Defaults and overrides\n\n"+tmplDefaults, 1)
	bad = strings.Replace(bad, "security_boundary: none", "security_boundary: env-beyond", 1)
	bad = strings.Replace(bad, "concepts: [inputs]\n", "", 1)
	bad = strings.Replace(bad, "   (UX-01).", "   and the getting-started page.", 1)
	env := here(repo(t, bad))
	f := demo(1)
	f.Questions = []queue.Question{{ID: "q1", Kind: "blocking", Status: "open"}}
	got := failures(Phase(env, f))
	for _, want := range []string{"section filled: Design", "section filled: Security note",
		"section filled: Defaults and overrides", "missing concepts", "1 open"} {
		if !strings.Contains(got, want) {
			t.Errorf("phase 1 failures %q lack %q", got, want)
		}
	}
	if got := failures(Phase(env, demo(2))); !strings.Contains(got, "task 2") {
		t.Errorf("phase 2 failures %q, want task 2 citing no rule", got)
	}
}

// tmplDefaults is tmpl's Defaults and overrides text.
var tmplDefaults = strings.TrimSpace(strings.SplitN(strings.SplitN(tmpl,
	"## Defaults and overrides\n", 2)[1], "\n## ", 2)[0])

// withoutDefaults is text with its Defaults and overrides section removed.
func withoutDefaults(t *testing.T, text string) string {
	t.Helper()
	start := strings.Index(text, "## Defaults and overrides\n")
	if start < 0 {
		t.Fatal("no Defaults and overrides section")
	}
	end := strings.Index(text[start+3:], "\n## ") + start + 4
	return text[:start] + text[end:]
}

// TestDefaultsSectionOnOlderTemplate: a feature branch cut before the
// template had Defaults and overrides still needs the section at phase 1.
func TestDefaultsSectionOnOlderTemplate(t *testing.T) {
	env := here(repoWith(t, withoutDefaults(t, tmpl), withoutDefaults(t, design)))
	got := failures(Phase(env, demo(1)))
	if !strings.Contains(got, "section filled: Defaults and overrides") {
		t.Errorf("phase 1 failures %q lack the Defaults and overrides section", got)
	}
}

func TestMakeSkippedWithoutRun(t *testing.T) {
	env := here(repo(t, design))
	if rs := Phase(env, demo(3)); OK(rs) || !strings.Contains(failures(rs), "skipped") {
		t.Fatalf("phase 3 without -run: %s", failures(rs))
	}
	if rs := Phase(env, demo(5)); OK(rs) {
		t.Fatalf("phase 5 (surfaces [output], no guide change): want fail")
	}
}

func TestPublishArchivesOnTheBranch(t *testing.T) {
	work := repo(t, design)
	env := here(work)
	f := demo(6)
	f.PR = greenPR(t, work, 5)
	got := failures(Phase(env, f))
	for _, want := range []string{"Consolidation", "design archived", "Archive summary"} {
		if !strings.Contains(got, want) {
			t.Errorf("phase 6 failures %q lack %q", got, want)
		}
	}
	commit(t, work, archived)
	f.PR = greenPR(t, work, 5)
	if rs := Phase(env, f); !OK(rs) {
		t.Errorf("phase 6: %s", failures(rs))
	}
}

func TestMergedByPRAfterBranchDeleted(t *testing.T) {
	work := repo(t, design)
	env := here(work)
	f := demo(7)
	f.Branch, f.PR = "feat/gone", &queue.PR{Number: 5, CI: "green"}
	if rs := Phase(env, f); OK(rs) {
		t.Fatal("merge passed with no merge on main")
	}
	git(t, work, "checkout", "-q", "main")
	git(t, work, "commit", "-q", "--allow-empty", "-m",
		"Merge pull request #5 from o/feat/gone")
	git(t, work, "push", "-q", "origin", "main")
	git(t, work, "fetch", "-q", "origin")
	if rs := Phase(env, f); !OK(rs) {
		t.Errorf("phase 7: %s", failures(rs))
	}
	f.PR.Number = 50
	if rs := Phase(env, f); OK(rs) {
		t.Error("PR #50 matched the merge of #5")
	}
}

func TestDesignReviewRequired(t *testing.T) {
	req := strings.Replace(design, "design_review: skip", "design_review: required", 1)
	work := repo(t, req)
	env := here(work)
	f := demo(2)
	f.DesignReview = "required"
	f.Steps = []queue.Step{{ID: "f2-design-review", Phase: 2}}
	if got := failures(Phase(env, f)); !strings.Contains(got, "0 approvals") {
		t.Fatalf("phase 2 without an approval: %q", got)
	}
	if got := failures(Review(env, f)); !strings.Contains(got, "0 approvals") {
		t.Fatalf("the review's own check without an approval: %q", got)
	}
	approved := commit(t, work, req+"\n<!-- as approved -->\n")
	commit(t, work, req+"\n## Design review\n\n- r1: approved at `"+approved+"`.\n")
	if rs := Review(env, f); !OK(rs) {
		t.Errorf("the review's own check, approved: %s", failures(rs))
	}
	if rs := Phase(env, f); !OK(rs) {
		t.Errorf("phase 2 approved: %s", failures(rs))
	}
	f.Steps = append(f.Steps, queue.Step{ID: "f2-design-review-r2", Phase: 2})
	if rs := Phase(env, f); OK(rs) {
		t.Error("a second review passed on the first approval")
	}
}

// TestPlanGateGuardsTheApprovedDesign: Plan may not change the design's
// impact fields or rule_changes past its approval; a rule change approved on
// its own line, at a commit that has it, passes (FLOW-19).
func TestPlanGateGuardsTheApprovedDesign(t *testing.T) {
	work := repo(t, ruled)
	env := here(work)
	f := demo(2)
	f.DesignReview = "required"
	f.Steps = []queue.Step{{ID: "f2-design-review", Phase: 2, Status: "done"},
		{ID: "f2-plan", Phase: 2, Needs: []string{"f2-design-review"}}}
	approved := commit(t, work, ruled+"\n<!-- as approved -->\n")
	review := "\n## Design review\n\n- r1: approved at `" + approved + "`.\n"
	commit(t, work, ruled+review)
	// The queue records what each design below declares, as wf declare
	// leaves it.
	f.RulesChanged = []string{"TEST-09"}
	if rs := Phase(env, f); !OK(rs) {
		t.Fatalf("plan as approved: %s", failures(rs))
	}
	for _, c := range []struct{ from, to, want string }{
		{"seams: []", "seams: [relay-claim]", "seams [] -> [relay-claim]"},
		{"alters_relationships: false", "alters_relationships: true",
			"alters_relationships false -> true"},
		{"security_boundary: none", "security_boundary: env-relay",
			"security_boundary none -> env-relay"},
		{"native_validation: []",
			"native_validation:\n  - {host: macos-vz, blocking: true, reason: r}",
			"blocking hosts [] -> [macos-vz]"},
		{"  - {rule: TEST-09, change: add, paths: [docs/development/testing.md]}",
			"  - {rule: TEST-09, change: add, paths: [docs/development/global.md]}",
			"rule_changes TEST-09 added or changed"},
		{"rule_changes:\n  - {rule: TEST-09, change: add, paths: " +
			"[docs/development/testing.md]}\n", "", "rule_changes TEST-09 dropped"},
	} {
		commit(t, work, strings.Replace(ruled, c.from, c.to, 1)+review)
		if got := failures(Phase(env, f)); !strings.Contains(got, c.want) {
			t.Errorf("%s: failures %q lack %q", c.to, got, c.want)
		}
	}
	late := strings.Replace(ruled, "rule_changes:\n", "rule_changes:\n"+
		"  - {rule: TEST-10, change: add, paths: [docs/development/global.md]}\n", 1)
	commit(t, work, late+review)
	if got := failures(Phase(env, f)); !strings.Contains(got,
		"rule_changes TEST-10 added or changed") {
		t.Errorf("a rule change added after the approval: %q", got)
	}
	commit(t, work, late+review+"- r1 addendum: rule change TEST-10 approved at `"+
		approved+"`.\n")
	if got := failures(Phase(env, f)); !strings.Contains(got, "TEST-10") {
		t.Errorf("an own approval at a commit without the entry passed: %q", got)
	}
	added := commit(t, work, late+review)
	commit(t, work, late+review+"- r1 addendum: rule change TEST-10 approved at `"+
		added+"`.\n")
	f.RulesChanged = []string{"TEST-10", "TEST-09"}
	if rs := Phase(env, f); !OK(rs) {
		t.Errorf("a rule change with its own approval: %s", failures(rs))
	}
	// A re-review approved a changed impact field: the guard compares
	// against the last approval, not the first.
	seams := strings.Replace(ruled, "seams: []", "seams: [relay-claim]", 1)
	second := commit(t, work, seams+review)
	commit(t, work, seams+review+"- r2: approved at `"+second+"`.\n")
	f.RulesChanged, f.Seams = []string{"TEST-09"}, []string{"relay-claim"}
	if rs := Phase(env, f); !OK(rs) {
		t.Errorf("a design as its last approval left it: %s", failures(rs))
	}
}

func TestSkipCriteria(t *testing.T) {
	seams := strings.Replace(design, "seams: []", "seams: [relay-claim]", 1)
	env := here(repo(t, seams))
	if got := failures(Phase(env, demo(1))); !strings.Contains(got, "seams") {
		t.Errorf("skip with seams: %q", got)
	}
	env = here(repo(t, design))
	f := demo(1)
	f.Questions = []queue.Question{{ID: "a1", Kind: "assumed", Status: "open"}}
	if got := failures(Phase(env, f)); !strings.Contains(got, "a1") {
		t.Errorf("skip with an assumption: %q", got)
	}
	f.DesignReview = "required"
	if got := failures(Phase(env, f)); !strings.Contains(got, "recorded in queue") {
		t.Errorf("queue and design disagree: %q", got)
	}
}

// TestReReviewJudgesTheDeltaFromTheApproval: a design that needed review,
// back in Design, may skip the re-review when it barely changed since its
// approval, and may not when its impact changed.
func TestReReviewJudgesTheDeltaFromTheApproval(t *testing.T) {
	req := strings.Replace(design, "seams: []", "seams: [relay-claim]", 1)
	req = strings.Replace(req, "design_review: skip", "design_review: required", 1)
	work := repo(t, req)
	env := here(work)
	approved := commit(t, work, req+"\n<!-- reviewed -->\n")
	review := "\n## Design review\n\n- r1: approved at `" + approved + "`.\n"
	skip := strings.Replace(req, "design_review: required", "design_review: skip", 1)
	commit(t, work, strings.Replace(skip, "Write inputs/.", "Write inputs/ first.", 1)+review)
	f := demo(1)
	f.Seams = []string{"relay-claim"}
	if rs := Phase(env, f); !OK(rs) {
		t.Errorf("minimal change after approval: %s", failures(rs))
	}
	commit(t, work, strings.Replace(skip, "security_boundary: none",
		"security_boundary: env-relay", 1)+"\n## Security note\n\nNew.\n"+review)
	got := failures(Phase(env, f))
	if !strings.Contains(got, "security_boundary none -> env-relay") {
		t.Errorf("impact change after approval: %q", got)
	}
}

func TestProcessChecks(t *testing.T) {
	work := repo(t, design+"\n## Design review\n\n- r1: approved at `abc1234`.\n")
	env := here(work)
	f := demo(1)
	f.Kind, f.Round = "process", "process"
	if rs := Phase(env, f); !OK(rs) {
		t.Errorf("x1: %s", failures(rs))
	}
	f.Phase, f.PR = 2, greenPR(t, work, 5)
	if got := failures(Phase(env, f)); !strings.Contains(got, "design archived") {
		t.Errorf("x2 before the archive: %q", got)
	}
	commit(t, work, archived)
	f.PR = greenPR(t, work, 5)
	if rs := Phase(env, f); !OK(rs) {
		t.Errorf("x2: %s", failures(rs))
	}
	f.Phase = 3
	if rs := Phase(env, f); OK(rs) || !strings.Contains(failures(rs), "merged") {
		t.Errorf("x3 before merge: %s, want the merge check failing", failures(rs))
	}
	commit(t, work, withoutDefaults(t, design)+
		"\n## Design review\n\n- r1: approved at `abc1234`.\n")
	f.Phase, f.PR = 1, nil
	if rs := Phase(env, f); !OK(rs) {
		t.Errorf("x1 without Defaults and overrides: %s", failures(rs))
	}
	f.Design = "docs/design/missing.md"
	if rs := Phase(env, f); OK(rs) {
		t.Error("x1 passed without a design file")
	}
}

// TestArchivedDesignNeedsNoDesignReview: design_review decides a gate before
// implementation, so a design archived without it, as every design archived
// before FLOW-19 is, still passes; a draft without it does not.
func TestArchivedDesignNeedsNoDesignReview(t *testing.T) {
	for status, wantMissing := range map[string]bool{"archived": false, "draft": true} {
		text := strings.Replace(design, "design_review: skip\n", "", 1)
		text = strings.Replace(text, "status: draft", "status: "+status, 1)
		d, err := ParseDesign(text, tmpl)
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Join(d.Front.Problems("demo", hereProfile(t)), "; ")
		if strings.Contains(got, "missing design_review") != wantMissing {
			t.Errorf("status %s: problems %q", status, got)
		}
	}
}

// TestApprovalMayWrap: a Design review entry's "approved at <sha>" may break
// across lines, as Markdown reflow leaves it (FLOW-19).
func TestApprovalMayWrap(t *testing.T) {
	entry := "\n## Design review\n\n- r1: approved\n  at `abc1234`.\n"
	d, err := ParseDesign(design+entry, tmpl)
	if err != nil {
		t.Fatal(err)
	}
	if got := approvals(d, false); len(got) != 1 || got[0] != "abc1234" {
		t.Fatalf("approvals = %v", got)
	}
}

// TestPublishPassesOnAnEarlyMerge: the human merged the PR before Publish's
// step was recorded, and GitHub deleted the branch. Publish then passes on the
// merge plus the design archived on main; before the merge it still needs the
// push, main and a green PR (FLOW-08, FLOW-12).
func TestPublishPassesOnAnEarlyMerge(t *testing.T) {
	work := repo(t, design)
	commit(t, work, archived)
	env := here(work)
	f := demo(6)
	f.PR = &queue.PR{Number: 7, CI: "pending"}
	if got := failures(Phase(env, f)); !strings.Contains(got, "PR open with CI green") {
		t.Fatalf("phase 6 before the merge: %q, want the PR check", got)
	}
	git(t, work, "checkout", "-q", "main")
	git(t, work, "merge", "-q", "--no-ff", "-m",
		"Merge pull request #7 from o/feat/demo", "feat/demo")
	git(t, work, "push", "-q", "origin", "main", ":feat/demo")
	git(t, work, "branch", "-q", "-D", "feat/demo")
	git(t, work, "fetch", "-q", "--prune", "origin")
	if rs := Phase(env, f); !OK(rs) {
		t.Errorf("phase 6 after an early merge: %s", failures(rs))
	}
	p := demo(2)
	p.Kind, p.Round, p.PR = "process", "process", &queue.PR{Number: 7}
	if rs := Phase(env, p); !OK(rs) {
		t.Errorf("x2 after an early merge: %s", failures(rs))
	}
}

// squash squash-merges feat/demo into main as GitHub does, with the PR number
// in the subject, and pushes main.
func squash(t *testing.T, work string, pr string) {
	t.Helper()
	git(t, work, "checkout", "-q", "main")
	git(t, work, "merge", "-q", "--squash", "feat/demo")
	git(t, work, "commit", "-q", "-m", "Demo ("+pr+")")
	git(t, work, "push", "-q", "origin", "main")
	git(t, work, "fetch", "-q", "origin")
}

// TestMergedBySquash: a squash merge never makes the branch head an ancestor
// of main, so it counts as merged only when main carries a commit naming the
// PR whose tree is the head's tree (FLOW-08, FLOW-16).
func TestMergedBySquash(t *testing.T) {
	work := repo(t, design)
	env := here(work)
	f := demo(7)
	f.PR = &queue.PR{Number: 9, CI: "green"}
	squash(t, work, "#9")
	if rs := Phase(env, f); !OK(rs) || !strings.Contains(rs[0].Info, "squash-merged") {
		t.Fatalf("squash with the local and remote refs present: %s", failures(rs))
	}
	f.PR.Number = 90
	if rs := Phase(env, f); OK(rs) {
		t.Error("PR #90 matched the squash of #9")
	}
	f.PR = nil
	if rs := Phase(env, f); OK(rs) {
		t.Error("a squashed branch passed with no PR recorded")
	}
	f.PR = &queue.PR{Number: 9, CI: "green"}
	git(t, work, "checkout", "-q", "feat/demo")
	_ = os.WriteFile(filepath.Join(work, "late.txt"), []byte("late\n"), 0o644)
	git(t, work, "add", "late.txt")
	git(t, work, "commit", "-q", "-m", "pushed after the squash")
	if got := failures(Phase(env, f)); !strings.Contains(got, "refs/heads/feat/demo") ||
		!strings.Contains(got, "no PR commit has its tree") {
		t.Errorf("local head past the squash: %q, want it named as unmerged", got)
	}
	git(t, work, "push", "-q", "origin", "feat/demo")
	git(t, work, "fetch", "-q", "origin")
	git(t, work, "checkout", "-q", "main")
	git(t, work, "branch", "-q", "-D", "feat/demo")
	got := failures(Phase(env, f))
	if !strings.Contains(got, "refs/remotes/origin/feat/demo") {
		t.Errorf("remote head past the squash: %q, want it named as unmerged", got)
	}
}

// commitEdit rewrites the file at path in work with fn and commits it as msg.
func commitEdit(t *testing.T, work, path, msg string, fn func(string) string) {
	t.Helper()
	p := filepath.Join(work, path)
	b, _ := os.ReadFile(p)
	_ = os.WriteFile(p, []byte(fn(string(b))), 0o644)
	git(t, work, "add", path)
	git(t, work, "commit", "-q", "-m", msg)
}

const shared = "docs/design/TEMPLATE.md"

// mainMoved builds design-principles' #104 up to its squash: feat/demo also
// edits the end of a file, and main then adds a line at that file's top and
// a file of its own, so the branch's hunk sits at a different offset on main
// and its tree lacks main's commit. It leaves main checked out.
func mainMoved(t *testing.T) string {
	t.Helper()
	work := repo(t, design)
	commitEdit(t, work, shared, "feature edits the end", func(s string) string {
		return s + "Feature line.\n"
	})
	git(t, work, "push", "-q", "origin", "feat/demo")
	git(t, work, "checkout", "-q", "main")
	commitEdit(t, work, shared, "another feature", func(s string) string {
		return "Another feature's line.\n" + s
	})
	_ = os.WriteFile(filepath.Join(work, "other.txt"), []byte("other\n"), 0o644)
	git(t, work, "add", "other.txt")
	git(t, work, "commit", "-q", "-m", "another feature's file")
	git(t, work, "push", "-q", "origin", "main")
	git(t, work, "fetch", "-q", "origin")
	return work
}

func x3(pr int) *queue.Feature {
	p := demo(3)
	p.Kind, p.Round, p.PR = "process", "process", &queue.PR{Number: pr}
	return p
}

// proof is the merge-tree proof the check makes for ref and PR commit sha.
func proof(work, ref, sha string) (string, bool) {
	return (&checker{env: here(work)}).mergeTreeProof(ref, sha)
}

// TestSquashAfterMainMoved: main moved under the branch before the squash,
// as with design-principles' #104, so the squash's tree is not the branch's.
// Merging either ref onto the squash's parent still writes the squash's tree,
// so both count as merged by the merge-tree proof, and the info says so
// (FLOW-08, GLOBAL-11).
func TestSquashAfterMainMoved(t *testing.T) {
	work := mainMoved(t)
	squash(t, work, "#9")
	rs := Phase(here(work), x3(9))
	if !OK(rs) {
		t.Fatalf("x3 on a squash made after main moved: %s", failures(rs))
	}
	for _, ref := range []string{"refs/heads/feat/demo", "refs/remotes/origin/feat/demo"} {
		re := regexp.MustCompile(regexp.QuoteMeta(ref) + ` squash-merged as [0-9a-f]+ ` +
			`after main moved \(merged onto [0-9a-f]+\^ from base [0-9a-f]{7} ` +
			`writes tree [0-9a-f]{7}\)`)
		if !re.MatchString(rs[0].Info) {
			t.Errorf("info %q, want %s named with its merge-tree proof",
				rs[0].Info, ref)
		}
	}
}

// TestSquashWithADifferentChangeFails: a human resolved a conflict, or edited
// the change, while squashing. The check fails, names both trees and the
// command to repeat the merge, and prints the deletion commands for the human;
// the remote-tracking one only once GitHub has deleted the branch.
func TestSquashWithADifferentChangeFails(t *testing.T) {
	work := mainMoved(t)
	git(t, work, "merge", "-q", "--squash", "feat/demo")
	_ = os.WriteFile(filepath.Join(work, "resolved.txt"), []byte("resolved\n"), 0o644)
	git(t, work, "add", "resolved.txt")
	git(t, work, "commit", "-q", "-m", "Demo (#9)")
	git(t, work, "push", "-q", "origin", "main")
	git(t, work, "fetch", "-q", "origin")
	got := failures(Phase(here(work), x3(9)))
	ids := regexp.MustCompile(`tree ([0-9a-f]{7})`).FindAllStringSubmatch(got, -1)
	if len(ids) != 3 || ids[1][1] == ids[2][1] {
		t.Errorf("detail %q, want the squash's tree and a different merged tree", got)
	}
	for _, want := range []string{
		"no PR commit has its tree or is its merge",
		"repeat: git merge-tree --write-tree --merge-base=",
		"^ refs/heads/feat/demo)",
		"after comparing, a human may delete: git branch -D feat/demo",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("detail %q, want %q", got, want)
		}
	}
	const drop = "git update-ref -d refs/remotes/origin/feat/demo"
	if strings.Contains(got, drop) {
		t.Errorf("detail %q names %q while the remote branch exists", got, drop)
	}
	git(t, work, "push", "-q", "origin", ":feat/demo")
	if got := failures(Phase(here(work), x3(9))); !strings.Contains(got, drop) {
		t.Errorf("detail %q, want %q once the remote branch is gone", got, drop)
	}
}

// TestPushedPastASquashAfterMainMovedFails: a head pushed past a squash made
// after main moved has a change the squash lacks, so it is not merged.
func TestPushedPastASquashAfterMainMovedFails(t *testing.T) {
	work := mainMoved(t)
	squash(t, work, "#9")
	git(t, work, "checkout", "-q", "feat/demo")
	commitEdit(t, work, "late.txt", "pushed after the squash", func(string) string {
		return "late\n"
	})
	got := failures(Phase(here(work), x3(9)))
	if !strings.Contains(got, "refs/heads/feat/demo (tree ") ||
		!strings.Contains(got, "no PR commit has its tree or is its merge") {
		t.Errorf("head past the squash: %q, want it named as unmerged", got)
	}
}

// TestTwoParentPRCommitNotCompared: a merge commit naming the PR is not a
// squash, so its first-parent change is not compared even when it equals
// the branch's.
func TestTwoParentPRCommitNotCompared(t *testing.T) {
	work := mainMoved(t)
	git(t, work, "checkout", "-q", "-b", "side")
	git(t, work, "merge", "-q", "--squash", "feat/demo")
	git(t, work, "commit", "-q", "-m", "side")
	git(t, work, "checkout", "-q", "main")
	git(t, work, "merge", "-q", "--no-ff", "-m", "Merge pull request #9 from o/side", "side")
	git(t, work, "push", "-q", "origin", "main")
	git(t, work, "fetch", "-q", "origin")
	if info, ok := proof(work, "refs/heads/feat/demo", fullHead(t, work, "side")); !ok {
		t.Fatalf("the squash on side is not proven (%s): the case needs it proven", info)
	}
	got := failures(Phase(here(work), x3(9)))
	if !strings.Contains(got, "(2 parents, not compared)") {
		t.Errorf("x3 on a two-parent PR commit: %q, want it not compared", got)
	}
}

// TestWhitespaceOnlyDifferenceFails: the trees compare bytes, so a squash
// that changed only a line's whitespace is not the ref's merge.
func TestWhitespaceOnlyDifferenceFails(t *testing.T) {
	work := mainMoved(t)
	git(t, work, "merge", "-q", "--squash", "feat/demo")
	p := filepath.Join(work, shared)
	b, _ := os.ReadFile(p)
	_ = os.WriteFile(p, []byte(strings.Replace(string(b), "Feature line.\n",
		"Feature  line.\n", 1)), 0o644)
	git(t, work, "commit", "-q", "-am", "Demo (#9)")
	git(t, work, "push", "-q", "origin", "main")
	git(t, work, "fetch", "-q", "origin")
	if got := failures(Phase(here(work), x3(9))); !strings.Contains(got,
		"no PR commit has its tree or is its merge") {
		t.Errorf("x3 on a whitespace-only difference: %q, want it unmerged", got)
	}
}

// TestCrissCrossMergeBasesFail: with two merge bases between the ref and the
// squash's parent, the check does not choose one; it fails and names both.
func TestCrissCrossMergeBasesFail(t *testing.T) {
	work := repo(t, design)
	d := head(t, work)
	git(t, work, "checkout", "-q", "main")
	commitEdit(t, work, "other.txt", "another feature", func(string) string {
		return "other\n"
	})
	m := head(t, work)
	git(t, work, "merge", "-q", "--no-ff", "-m", "main merges the feature", d)
	git(t, work, "checkout", "-q", "feat/demo")
	git(t, work, "merge", "-q", "--no-ff", "-m", "feature merges main", m)
	commitEdit(t, work, "more.txt", "more feature", func(string) string { return "more\n" })
	git(t, work, "push", "-q", "origin", "feat/demo")
	git(t, work, "checkout", "-q", "main")
	commitEdit(t, work, "third.txt", "a third feature", func(string) string {
		return "third\n"
	})
	git(t, work, "push", "-q", "origin", "main")
	squash(t, work, "#9")
	got := failures(Phase(here(work), x3(9)))
	if !strings.Contains(got, "merge bases ") || !strings.Contains(got, d) ||
		!strings.Contains(got, m) {
		t.Errorf("x3 on a criss-cross history: %q, want merge bases %s and %s named",
			got, d, m)
	}
}

func head(t *testing.T, work string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", work, "rev-parse", "--short=7", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// TestSquashAfterMainMovedIgnoresDiffConfig: the diffs pin every option that
// shapes them, so repository configuration, and running from a subdirectory,
// change neither the verdict nor the info.
func TestSquashAfterMainMovedIgnoresDiffConfig(t *testing.T) {
	work := mainMoved(t)
	squash(t, work, "#9")
	plain := Phase(here(work), x3(9))
	if !OK(plain) {
		t.Fatalf("x3 with no config: %s", failures(plain))
	}
	git(t, work, "config", "diff.algorithm", "histogram")
	git(t, work, "config", "diff.relative", "true")
	git(t, work, "config", "diff.indentHeuristic", "false")
	for _, dir := range []string{work, filepath.Join(work, "docs")} {
		rs := Phase(here(dir), x3(9))
		if !OK(rs) || rs[0].Info != plain[0].Info {
			t.Errorf("x3 from %s with diff config: %q (ok %v), want %q", dir,
				rs[0].Info, OK(rs), plain[0].Info)
		}
	}
}

// TestCloseAfterASquash: once the squashed local branch is deleted (with -D,
// FLOW-16) and GitHub has deleted the remote one, Close passes on the PR
// commit alone.
func TestCloseAfterASquash(t *testing.T) {
	work := repo(t, design)
	commit(t, work, archived)
	env := here(work)
	p := demo(4)
	p.Kind, p.Round, p.PR = "process", "process", &queue.PR{Number: 9}
	squash(t, work, "#9")
	if got := failures(Phase(env, p)); !strings.Contains(got, "branch deleted") ||
		strings.Contains(got, "merged (FLOW-08)") {
		t.Fatalf("x4 before the branches go: %q, want only the deletions failing", got)
	}
	git(t, work, "push", "-q", "origin", ":feat/demo")
	git(t, work, "branch", "-q", "-D", "feat/demo")
	git(t, work, "fetch", "-q", "--prune", "origin")
	if rs := Phase(env, p); !OK(rs) {
		t.Errorf("x4 after a squash: %s", failures(rs))
	}
}

// TestTrackedCheck: a tracked item has no done-when check. Its branch, design
// and PR are in its home repository, where wf runs no gate, and the result
// says so (FLOW-03).
func TestTrackedCheck(t *testing.T) {
	f := &queue.Feature{Feature: "m1", Round: "tracked", Status: "in_progress",
		Repos: []string{"buildwarden/buildwarden-relay"}}
	for _, phase := range []int{1, 2} {
		f.Phase = phase
		// No repository is given: nothing is read from one.
		rs := Phase(Env{}, f)
		want := Result{"tracked", true,
			"wf runs no gate in buildwarden/buildwarden-relay (FLOW-03)"}
		if len(rs) != 1 || rs[0] != want {
			t.Errorf("phase %d: %+v, want %+v", phase, rs, want)
		}
	}
}

// fullHead is the commit the ref names in the checkout.
func fullHead(t *testing.T, work, ref string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", work, "rev-parse", ref).Output()
	if err != nil {
		t.Fatalf("rev-parse %s: %v", ref, err)
	}
	return strings.TrimSpace(string(out))
}

// greenPR is PR n with CI green for the branch's pushed head.
func greenPR(t *testing.T, work string, n int) *queue.PR {
	t.Helper()
	return &queue.PR{Number: n, CI: "green", Head: fullHead(t, work, "origin/feat/demo")}
}

// TestPRGreenIsForTheHead: a CI result counts only for the commit it was
// read for, so Publish's gate fails on a pr.head that is absent or is not the
// branch's pushed head (FLOW-08).
func TestPRGreenIsForTheHead(t *testing.T) {
	work := repo(t, archived)
	env, f := here(work), demo(6)
	f.PR = greenPR(t, work, 5)
	if rs := Phase(env, f); !OK(rs) {
		t.Fatalf("phase 6 with CI green for the head: %s", failures(rs))
	}
	f.PR.Head = f.PR.Head[:7]
	if rs := Phase(env, f); !OK(rs) {
		t.Fatalf("phase 6 with pr.head abbreviated: %s", failures(rs))
	}
	const name = "PR open with CI green (FLOW-11)"
	for _, head := range []string{"", "abc", "0000000"} {
		f.PR.Head = head
		if got := failures(Phase(env, f)); !strings.Contains(got, name) {
			t.Errorf("pr.head %q: failures %q, want %q", head, got, name)
		}
	}
	// A push the loop did not read CI for leaves the result behind.
	f.PR = greenPR(t, work, 5)
	commitEdit(t, work, "late.txt", "pushed after CI", func(string) string { return "x\n" })
	git(t, work, "push", "-q", "origin", "feat/demo")
	if got := failures(Phase(env, f)); !strings.Contains(got, name) {
		t.Errorf("a head pushed after CI was read: failures %q, want %q", got, name)
	}
}

// besideEdit builds a14's case: lines.txt is on main; feat/demo (B) edits
// its line 8 and main (A) then edits its line 5, so each change lies within
// three lines of the other. It returns the checkout, on feat/demo, and B's
// head.
func besideEdit(t *testing.T) (work, pre string) {
	t.Helper()
	work = repo(t, design)
	edit := func(n string) func(string) string {
		return func(s string) string {
			return strings.Replace(s, "line "+n+"\n", "line "+n+" edited\n", 1)
		}
	}
	git(t, work, "checkout", "-q", "main")
	commitEdit(t, work, "lines.txt", "lines", func(string) string {
		return "line 1\nline 2\nline 3\nline 4\nline 5\nline 6\nline 7\nline 8\n" +
			"line 9\nline 10\n"
	})
	git(t, work, "push", "-q", "origin", "main")
	git(t, work, "checkout", "-q", "feat/demo")
	git(t, work, "merge", "-q", "--no-edit", "main")
	commitEdit(t, work, "lines.txt", "B edits line 8", edit("8"))
	git(t, work, "push", "-q", "origin", "feat/demo")
	git(t, work, "checkout", "-q", "main")
	commitEdit(t, work, "lines.txt", "A edits line 5", edit("5"))
	git(t, work, "push", "-q", "origin", "main")
	git(t, work, "fetch", "-q", "origin")
	git(t, work, "checkout", "-q", "feat/demo")
	return work, fullHead(t, work, "feat/demo")
}

// TestSquashBesideEdit: a branch refreshed onto a main that edited a line
// beside one of its hunks, and then squash-merged, is confirmed for both of
// its refs: the refreshed head by the tree, and a ref left at the head from
// before the refresh by the merge-tree proof.
// So is a squash made with no refresh, round the up-to-date requirement
// (FLOW-08, FLOW-16; a14 and case 22 of the loop-parallel design).
func TestSquashBesideEdit(t *testing.T) {
	const local, remote = "refs/heads/feat/demo", "refs/remotes/origin/feat/demo"
	byChange := func(ref string) *regexp.Regexp {
		return regexp.MustCompile(regexp.QuoteMeta(ref) +
			` squash-merged as [0-9a-f]+ after main moved \(merged onto `)
	}
	t.Run("refreshed", func(t *testing.T) {
		work, pre := besideEdit(t)
		git(t, work, "merge", "-q", "--no-edit", "origin/main")
		git(t, work, "push", "-q", "origin", "feat/demo")
		// An attended checkout that held the branch before its refresh.
		git(t, work, "checkout", "-q", "main")
		git(t, work, "branch", "-q", "-f", "feat/demo", pre)
		git(t, work, "merge", "-q", "--squash", "origin/feat/demo")
		git(t, work, "commit", "-q", "-m", "Demo (#9)")
		git(t, work, "push", "-q", "origin", "main")
		git(t, work, "fetch", "-q", "origin")
		rs := Phase(here(work), x3(9))
		if !OK(rs) {
			t.Fatalf("x3 after a refresh beside an edit: %s", failures(rs))
		}
		if !strings.Contains(rs[0].Info, remote+" squash-merged as ") ||
			!strings.Contains(rs[0].Info, "(tree ") {
			t.Errorf("info %q, want the refreshed head confirmed by the tree",
				rs[0].Info)
		}
		if !byChange(local).MatchString(rs[0].Info) {
			t.Errorf("info %q, want the older ref confirmed by its merge", rs[0].Info)
		}
	})
	t.Run("no refresh", func(t *testing.T) {
		work, _ := besideEdit(t)
		squash(t, work, "#9")
		rs := Phase(here(work), x3(9))
		if !OK(rs) {
			t.Fatalf("x3 on a squash made behind main beside an edit: %s",
				failures(rs))
		}
		for _, ref := range []string{local, remote} {
			if !byChange(ref).MatchString(rs[0].Info) {
				t.Errorf("info %q, want %s confirmed by its merge", rs[0].Info,
					ref)
			}
		}
	})
}

// consolidated is the archived design with a Consolidation entry that names
// the commit of main the branch merged.
func consolidated(main string) string {
	return strings.Replace(archived, "Nothing landed that overlaps.",
		"Nothing landed that overlaps.\n\n- 2026-11-15: merged `main` at `"+main+
			"`; nothing overlaps.", 1)
}

// refreshed moves main, merges it into feat/demo with a Consolidation entry
// that names it, and pushes; it returns main's commit.
func refreshed(t *testing.T, work string) string {
	t.Helper()
	git(t, work, "checkout", "-q", "main")
	commitEdit(t, work, "other.txt", "another item", func(s string) string {
		return s + "other\n"
	})
	git(t, work, "push", "-q", "origin", "main")
	git(t, work, "fetch", "-q", "origin")
	main := fullHead(t, work, "origin/main")
	git(t, work, "checkout", "-q", "feat/demo")
	git(t, work, "merge", "-q", "--no-edit", "origin/main")
	commit(t, work, consolidated(main[:9]))
	return main
}

// TestRefreshDoneWhen: a refresh is done when the branch contains current
// main and is pushed, its Consolidation section names the main commit merged,
// and, with a PR recorded, the design is archived and CI is green for the
// pushed head (FLOW-03, FLOW-10).
func TestRefreshDoneWhen(t *testing.T) {
	work := repo(t, archived)
	env, f := here(work), demo(7)
	wantFails := func(why string, want ...string) {
		t.Helper()
		got := failures(Refresh(env, f))
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: failures %q, want %q", why, got, w)
			}
		}
		if len(want) == 0 && got != "" {
			t.Errorf("%s: %s", why, got)
		}
	}
	const named = "consolidation names the main commit merged (FLOW-10)"
	f.PR = greenPR(t, work, 5)
	wantFails("main not moved, no entry", named)

	git(t, work, "checkout", "-q", "main")
	commitEdit(t, work, "other.txt", "another item", func(string) string { return "o\n" })
	git(t, work, "push", "-q", "origin", "main")
	git(t, work, "fetch", "-q", "origin")
	git(t, work, "checkout", "-q", "feat/demo")
	wantFails("main moved", "current main merged")
	// Case 38: Publish's gate fails on the same ground, and no later step of
	// Publish merges main; the refresh is what lets it pass.
	pub := demo(6)
	pub.PR = greenPR(t, work, 5)
	if got := failures(Phase(env, pub)); !strings.Contains(got, "current main merged") {
		t.Errorf("f6-open-pr's gate behind main: %q", got)
	}

	main := refreshed(t, work)
	wantFails("CI read for the head before the refresh", "PR open with CI green")
	f.PR = greenPR(t, work, 5)
	wantFails("refreshed")
	pub.PR = greenPR(t, work, 5)
	if rs := Phase(env, pub); !OK(rs) {
		t.Errorf("f6-open-pr's gate after the refresh: %s", failures(rs))
	}
	f.PR.CI = "pending"
	wantFails("CI pending", "PR open with CI green")
	f.PR = greenPR(t, work, 5)

	// The entry must name the commit merged, not an older main.
	old := fullHead(t, work, "origin/main~1")
	commit(t, work, consolidated(old[:9]))
	f.PR = greenPR(t, work, 5)
	wantFails("the entry names an older main", named)
	commit(t, work, strings.Replace(consolidated(main), "status: archived",
		"status: active", 1))
	f.PR = greenPR(t, work, 5)
	wantFails("not archived with a PR recorded", "design archived")

	// A feature still in Publish has no PR yet: the archive and CI are
	// f6-open-pr's.
	f.Phase, f.PR = 6, nil
	wantFails("in Publish, no PR")

	// The local head ahead of the remote is not pushed.
	commitEdit(t, work, "late.txt", "not pushed", func(string) string { return "x\n" })
	wantFails("local head ahead", "branch pushed (FLOW-17)")
	git(t, work, "push", "-q", "origin", "feat/demo")

	// A process item: main merged, pushed, archived, CI green.
	x := x3(5)
	x.PR = greenPR(t, work, 5)
	f = x
	wantFails("a process item, not archived", "design archived")
	commit(t, work, archived)
	x.PR = greenPR(t, work, 5)
	wantFails("a process item")
	if Merged(env, x) {
		t.Error("Merged reports an open PR as merged")
	}
}

// TestCloseReadsRecordedMerge: Close passes on the home's recorded merge
// commit once it is on the trunk, and fails on one that is not; with none
// recorded it proves the merge as before (D3, FLOW-16).
func TestCloseReadsRecordedMerge(t *testing.T) {
	work := repo(t, design)
	commit(t, work, archived)
	env := here(work)
	p := demo(4)
	p.Kind, p.Round, p.PR = "process", "process", &queue.PR{Number: 9}
	mergeIn(t, work, "9")
	merge := fullHead(t, work, "origin/main")
	git(t, work, "push", "-q", "origin", ":feat/demo")
	git(t, work, "checkout", "-q", "main")
	git(t, work, "branch", "-q", "-D", "feat/demo")
	git(t, work, "fetch", "-q", "--prune", "origin")
	if rs := Phase(env, p); !OK(rs) {
		t.Fatalf("x4 proved: %s", failures(rs))
	}
	p.PR.Merged = merge
	r := result(t, Phase(env, p), "merged (FLOW-08)")
	if !r.OK || !strings.Contains(r.Info, "recorded merge "+merge[:7]) {
		t.Errorf("x4 on the recorded merge: %+v", r)
	}
	p.PR.Merged = strings.Repeat("e", 40)
	if r := result(t, Phase(env, p), "merged (FLOW-08)"); r.OK {
		t.Errorf("x4 on a recorded merge not on the trunk: %+v", r)
	}
}

// TestGuideNoChangeLine: Guide's done-when passes with no guide changed when
// the design names, for its surface, a page under a guide prefix that exists
// on the branch; a missing path, a path outside the guide prefixes, or a
// surface with no line fails (D6, FLOW-03).
func TestGuideNoChangeLine(t *testing.T) {
	const name = "guides or examples updated"
	work := repo(t, design)
	page := filepath.Join(work, "docs", "book", "src", "guide", "output.md")
	_ = os.MkdirAll(filepath.Dir(page), 0o755)
	if err := os.WriteFile(page, []byte("# Output\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, work, "checkout", "-q", "main")
	git(t, work, "add", ".")
	git(t, work, "commit", "-q", "-m", "guide page")
	git(t, work, "push", "-q", "origin", "main")
	git(t, work, "checkout", "-q", "feat/demo")
	git(t, work, "merge", "-q", "--no-edit", "main")
	env, f := here(work), demo(5)
	if r := result(t, Phase(env, f), name); r.OK || !strings.Contains(r.Info,
		"no line names it") {
		t.Fatalf("no line: %+v", r)
	}
	for line, ok := range map[string]bool{
		"Guide: no change: `docs/book/src/guide/output.md` covers `output`.": true,
		"- Guide: no change: docs/book/src/guide/output.md covers output.":   true,
		"Guide: no change: docs/book/src/guide/missing.md covers output.":    false,
		"Guide: no change: docs/design/TEMPLATE.md covers output.":           false,
		"Guide: no change: docs/book/src/guide/output.md covers config.":     false,
	} {
		commit(t, work, strings.Replace(design, "Write inputs/.", "Write inputs/.\n\n"+
			line, 1))
		if r := result(t, Phase(env, f), name); r.OK != ok {
			t.Errorf("%s: %+v, want ok %v", line, r, ok)
		}
	}
}

// TestPRCommitsSubjectOnly: a trunk commit names pull request 7 only by its
// subject as GitHub writes a merge ("Merge pull request #7 ...") or a squash
// ("... (#7)"); a mention in the body, elsewhere in the subject, or of #70
// does not count (FLOW-08).
func TestPRCommitsSubjectOnly(t *testing.T) {
	work := repo(t, design)
	git(t, work, "checkout", "-q", "main")
	for _, msg := range []string{
		"Fix a thing\n\nFollows (#7) and Merge pull request #7 from o/x",
		"Revert (#7) partly",
		"Merge pull request #70 from o/x",
		"Squashed (#70)",
		"Merge pull request #7 from o/feat/demo",
		"Squashed demo (#7)",
	} {
		git(t, work, "commit", "-q", "--allow-empty", "-m", msg)
	}
	git(t, work, "push", "-q", "origin", "main")
	git(t, work, "fetch", "-q", "origin")
	c := newChecker(here(work), demo(7))
	var subjects []string
	for _, l := range c.prCommits(7) {
		_, s, _ := strings.Cut(l, " ")
		subjects = append(subjects, s)
	}
	if got := strings.Join(subjects, "|"); got !=
		"Squashed demo (#7)|Merge pull request #7 from o/feat/demo" {
		t.Errorf("prCommits(7) subjects %q", got)
	}
}

// TestHomeMergeFastForward: the merge confirmation records the home's merge
// by the merge step's proofs, as for a work entry: a fast-forward merge,
// whose trunk names no pull request, is recorded at the trunk's head; an
// unmerged branch records nothing (D3, FLOW-08).
func TestHomeMergeFastForward(t *testing.T) {
	work := repo(t, design)
	env := here(work)
	env.GitHub = &fakeGitHub{merged: true}
	f := demo(7)
	f.PR = &queue.PR{Number: 9}
	if sha := HomeMerge(env, f); sha != "" {
		t.Fatalf("an unmerged branch: %s", sha)
	}
	git(t, work, "checkout", "-q", "main")
	git(t, work, "merge", "-q", "--ff-only", "feat/demo")
	git(t, work, "push", "-q", "origin", "main")
	git(t, work, "fetch", "-q", "origin")
	if sha, want := HomeMerge(env, f), fullHead(t, work, "origin/main"); sha != want {
		t.Errorf("a fast-forward merge GitHub confirms: %q, want %s", sha, want)
	}
}

// staleOpen moves the checkout's main one commit past feat/demo's base,
// points the local feat/demo at main's parent and drops origin/feat/demo:
// a stale branch ref the trunk contains, whose pull request may still be
// open.
func staleOpen(t *testing.T, work string) {
	t.Helper()
	git(t, work, "checkout", "-q", "main")
	if err := os.WriteFile(filepath.Join(work, "later.md"), []byte("later\n"),
		0o644); err != nil {
		t.Fatal(err)
	}
	git(t, work, "add", ".")
	git(t, work, "commit", "-q", "-m", "later")
	git(t, work, "push", "-q", "origin", "main")
	git(t, work, "fetch", "-q", "origin")
	git(t, work, "branch", "-q", "-f", "feat/demo", "main~1")
	git(t, work, "update-ref", "-d", "refs/remotes/origin/feat/demo")
}

// TestMergeRecordedOnlyOnGitHub: the merge confirmation records a pull
// request's merge, the home's pr.merged and each work entry's merged, only
// once GitHub's merged field confirms it for that pull request. A stale
// branch ref the trunk contains, with no remote ref, passes the merge step's
// proofs, but with the pull request open, or GitHub unreadable, nothing is
// recorded (fail closed); confirmed, the trunk's head is (D3 of
// docs/design/loop-merged-pr-progress.md, FLOW-08).
func TestMergeRecordedOnlyOnGitHub(t *testing.T) {
	for _, c := range []struct {
		name   string
		gh     fakeGitHub
		record bool
	}{
		{"open", fakeGitHub{merged: false}, false},
		{"unreadable", fakeGitHub{merged: true, mergedErr: errors.New("gh: 502")}, false},
		{"merged", fakeGitHub{merged: true}, true},
	} {
		env, f, clone := twoRepos(t, 7, specsProfile)
		f.PR, f.Work[0].PR = &queue.PR{Number: 9}, &queue.PR{Number: 7}
		branchIn(t, clone, "spec.md")
		staleOpen(t, env.Repo)
		staleOpen(t, clone)
		gh := c.gh
		env.GitHub = &gh
		home, works := HomeMerge(env, f), WorkMerges(env, f)
		if gh.mergedReads != 2 {
			t.Errorf("%s: %d reads of GitHub's merged field, want 2", c.name,
				gh.mergedReads)
		}
		wantHome, wantWork := "", ""
		if c.record {
			wantHome = fullHead(t, env.Repo, "origin/main")
			wantWork = fullHead(t, clone, "origin/main")
		}
		if home != wantHome {
			t.Errorf("%s: HomeMerge = %q, want %q", c.name, home, wantHome)
		}
		if works[0] != wantWork {
			t.Errorf("%s: WorkMerges = %q, want %q", c.name, works[0], wantWork)
		}
	}
}

// TestRefreshSkipsMergedHome: a refresh whose home pull request has merged,
// its branch deleted locally and on the remote, reports the merge and
// passes, a feature or a process item, whether the queue records the merge
// or GitHub's merged field confirms the detected one; the declaration and
// the archive, which read the deleted branch, are not checked (D2, FLOW-03).
func TestRefreshSkipsMergedHome(t *testing.T) {
	work := repo(t, archived)
	mergeIn(t, work, "9")
	merge := fullHead(t, work, "origin/main")
	git(t, work, "push", "-q", "origin", ":feat/demo")
	git(t, work, "checkout", "-q", "main")
	git(t, work, "branch", "-q", "-D", "feat/demo")
	git(t, work, "fetch", "-q", "--prune", "origin")
	for _, round := range []string{"feature", "process"} {
		for _, how := range []string{"recorded", "detected"} {
			env, f := here(work), demo(7)
			f.Round, f.PR = round, &queue.PR{Number: 9}
			if how == "recorded" {
				f.PR.Merged = merge
			} else {
				env.GitHub = &fakeGitHub{merged: true}
			}
			rs := Refresh(env, f)
			if !OK(rs) || len(rs) != 1 || !strings.Contains(rs[0].Info,
				"merged at "+merge[:7]+" ("+how+")") {
				t.Errorf("%s, %s: %+v", round, how, rs)
			}
		}
	}
}
