package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/tools/workflow/queue"
)

// mergedLine is the result a repository whose pull request has merged
// reports in place of its checks (FLOW-03).
const mergedLine = "merged, not checked again (FLOW-03) in o/specs"

// twoRepoGate is gateFixture's program item with a work entry in o/specs on
// the program trunk there too, its branch pushed with PR #7 recorded.
func twoRepoGate(t *testing.T) (*gated, string) {
	t.Helper()
	g := gateFixture(t, design, nil)
	checkouts := t.TempDir()
	clone := second(t, checkouts, specsProfile)
	git(t, clone, "push", "-q", "origin", "main:refs/heads/"+programTrunk)
	branchIn(t, clone, "spec.go")
	g.env.Checkouts = checkouts
	s := g.env.State
	s.Config.Repositories = append(s.Config.Repositories, queue.RepositoryEntry{
		Name: "o/specs", Trunk: "main", Profile: "loop-profile.yaml",
		ProgramTrunk: programTrunk})
	g.f.Repos = []string{hereRepo, "o/specs"}
	head := fullHead(t, clone, "origin/feat/demo")
	g.f.Work = []queue.Work{{Repo: "o/specs", Branch: "feat/demo", Trunk: programTrunk,
		PR: &queue.PR{Number: 7, CI: "green", Head: head}}}
	return g, clone
}

// mergeInto merges feat/demo into the program trunk of the clone as PR n's
// merge commit, pushes it, deletes the branch on the remote as GitHub does,
// and fetches with prune.
func mergeInto(t *testing.T, clone, n string) string {
	t.Helper()
	git(t, clone, "checkout", "-q", "-B", "pt", "origin/"+programTrunk)
	git(t, clone, "merge", "-q", "--no-ff", "-m", "Merge pull request #"+n+
		" from o/feat/demo", "feat/demo")
	git(t, clone, "push", "-q", "origin", "pt:"+programTrunk, ":feat/demo")
	git(t, clone, "fetch", "-q", "--prune", "origin")
	return fullHead(t, clone, "origin/"+programTrunk)
}

// TestMergeGateSkipsMergedEntry: the merge gate of a two-entry item whose
// specs pull request has merged, its branch deleted, passes there with the
// merge line and reads nothing from GitHub, whether the queue records the
// merge or the proofs detect it, and still gates the home; it does not wait
// on the human there either (FLOW-03, FLOW-08).
func TestMergeGateSkipsMergedEntry(t *testing.T) {
	g, clone := twoRepoGate(t)
	if rs := MergeReady(g.env, g.f, "o/specs"); OK(rs) {
		t.Fatalf("the gate passed in o/specs before its merge: %+v", rs)
	}
	merge := mergeInto(t, clone, "7")
	g.gh.reads = 0
	for _, how := range []string{"detected", "recorded"} {
		if how == "recorded" {
			g.f.Work[0].Merged = merge
		}
		rs := MergeReady(g.env, g.f, "o/specs")
		if !OK(rs) || len(rs) != 1 || !strings.Contains(rs[0].Info,
			"merged at "+merge[:7]+" ("+how+"), not checked again") {
			t.Errorf("%s: %+v", how, rs)
		}
		if g.gh.reads != 0 {
			t.Errorf("%s: the gate read the merged PR from GitHub %d times", how,
				g.gh.reads)
		}
		if MergeWaitsOnHuman(g.env, g.f, "o/specs") {
			t.Errorf("%s: a merged PR waits on the human", how)
		}
	}
	if rs := MergeReady(g.env, g.f, hereRepo); !OK(rs) || len(rs) < 10 {
		t.Fatalf("the home's gate: %+v", rs)
	}
}

// TestMergeGateNotSpoofed: a pull request is detected as merged only by a
// commit on the trunk that names it and the merge proofs: a branch whose PR
// the trunk does not name, a commit naming the PR while the branch is not
// in it, or a branch that adds nothing, is gated as before (FLOW-08).
func TestMergeGateNotSpoofed(t *testing.T) {
	g, clone := twoRepoGate(t)
	// The trunk names PR #7, but the branch is not in it.
	git(t, clone, "checkout", "-q", "-B", "pt", "origin/"+programTrunk)
	git(t, clone, "commit", "-q", "--allow-empty", "-m", "Unrelated (#7)")
	git(t, clone, "push", "-q", "origin", "pt:"+programTrunk)
	git(t, clone, "fetch", "-q", "origin")
	if rs := MergeReady(g.env, g.f, "o/specs"); OK(rs) ||
		strings.Contains(rs[0].Info, "not checked again") {
		t.Errorf("a commit naming the PR without the branch: %+v", rs)
	}
	// A branch that adds nothing to the trunk, its PR recorded and not
	// named on the trunk, and then with no PR recorded.
	g, clone = twoRepoGate(t)
	git(t, clone, "checkout", "-q", "-B", "feat/demo", "origin/"+programTrunk)
	git(t, clone, "push", "-q", "-f", "origin", "feat/demo")
	git(t, clone, "fetch", "-q", "origin")
	if rs := MergeReady(g.env, g.f, "o/specs"); OK(rs) ||
		strings.Contains(rs[0].Info, "not checked again") {
		t.Errorf("a branch equal to the trunk: %+v", rs)
	}
	g.f.Work[0].PR = nil
	if rs := MergeReady(g.env, g.f, "o/specs"); OK(rs) {
		t.Errorf("a branch equal to the trunk, no PR: %+v", rs)
	}
}

// TestRefreshSkipsMergedEntry: a refresh of a two-repository item whose
// specs pull request has merged, its branch gone, reports the merge there
// and checks nothing else in it; before the merge the same entry's branch
// fails the refresh's checks (FLOW-03, FLOW-10).
func TestRefreshSkipsMergedEntry(t *testing.T) {
	env, f, clone := twoRepos(t, 7, specsProfile)
	branchIn(t, clone, "spec.md")
	f.Work[0].PR = &queue.PR{Number: 7}
	if rs := named(Refresh(env, f)); OK(rs) {
		t.Fatalf("refresh before the merge in o/specs: %+v", rs)
	}
	mergeIn(t, clone, "7")
	git(t, clone, "push", "-q", "origin", ":feat/demo")
	git(t, clone, "checkout", "-q", "main")
	git(t, clone, "branch", "-q", "-D", "feat/demo")
	git(t, clone, "fetch", "-q", "--prune", "origin")
	rs := named(Refresh(env, f))
	if len(rs) != 1 || !rs[0].OK || rs[0].Name != mergedLine ||
		!strings.Contains(rs[0].Info, "(detected)") {
		t.Fatalf("refresh after the merge in o/specs: %+v", rs)
	}
}

// TestPhaseSkipsMergedEntry: Implement's and Publish's per-repository checks
// report a recorded merge in place of their checks, once, while the merge
// step's own check still runs there (FLOW-03).
func TestPhaseSkipsMergedEntry(t *testing.T) {
	env, f, clone := twoRepos(t, 6, specsProfile)
	branchIn(t, clone, "spec.md")
	f.Work[0].PR = &queue.PR{Number: 7}
	mergeIn(t, clone, "7")
	git(t, clone, "push", "-q", "origin", ":feat/demo")
	git(t, clone, "fetch", "-q", "--prune", "origin")
	merge := fullHead(t, clone, "origin/main")
	f.Work[0].Merged = merge
	for _, phase := range []int{3, 6} {
		f.Phase = phase
		rs := named(Phase(env, f))
		if len(rs) != 1 || !rs[0].OK || rs[0].Name != mergedLine ||
			!strings.Contains(rs[0].Info, merge[:7]+" (recorded)") {
			t.Errorf("phase %d: %+v", phase, rs)
		}
	}
	f.Phase = 7
	if r := result(t, Phase(env, f), "merged (FLOW-08) in o/specs"); !r.OK {
		t.Errorf("phase 7's own check in o/specs: %+v", r)
	}
	f.Phase = 8
	if got := failures(named(Phase(env, f))); !strings.Contains(got,
		"local branch deleted (FLOW-16) in o/specs") {
		t.Errorf("Close with the local branch left in o/specs: failures %q", got)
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
