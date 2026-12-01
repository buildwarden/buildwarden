package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/tools/workflow/queue"
)

// loopMerge merges a branch that writes the file into the program trunk as
// a merge commit, pushes it and fetches.
func loopMerge(t *testing.T, work, name, file string) {
	t.Helper()
	git(t, work, "checkout", "-q", "-b", name, "origin/"+programTrunk)
	full := filepath.Join(work, filepath.FromSlash(file))
	_ = os.MkdirAll(filepath.Dir(full), 0o755)
	_ = os.WriteFile(full, []byte(name+"\n"), 0o644)
	git(t, work, "add", ".")
	git(t, work, "commit", "-q", "-m", name)
	git(t, work, "checkout", "-q", "-B", "pt", "origin/"+programTrunk)
	git(t, work, "merge", "-q", "--no-ff", "-m", "Merge pull request #1 from o/"+name, name)
	git(t, work, "push", "-q", "origin", "pt:"+programTrunk)
	git(t, work, "fetch", "-q", "origin")
}

// TestTagNext: the next pre-release is the next minor's -dev.N after the
// latest release without a suffix, counting up; a head with nothing changed
// since its last tag gets none, and neither does a head whose checks failed;
// a docs-only merge that follows an untagged code merge still names the code
// merge's tag (FLOW-20, Decision 15; D4 of loop-merged-pr-progress).
func TestTagNext(t *testing.T) {
	g := gateFixture(t, design, nil)
	git(t, g.work, "tag", "v0.6.0", "origin/main")
	loopMerge(t, g.work, "relay-a", "relay/a.go")
	tags, _, why, err := TagNext(g.env, hereRepo)
	if err != nil || len(tags) != 1 || tags[0] != "v0.7.0-dev.1" {
		t.Fatalf("TagNext = %v, %q, %v; want v0.7.0-dev.1", tags, why, err)
	}
	git(t, g.work, "tag", tags[0], "origin/"+programTrunk)
	if tags, _, why, _ := TagNext(g.env, hereRepo); len(tags) != 0 ||
		!strings.Contains(why, "changed since its last tag") {
		t.Fatalf("a tagged head: %v, %q", tags, why)
	}
	loopMerge(t, g.work, "relay-b", "relay/b.go")
	if tags, _, _, _ := TagNext(g.env, hereRepo); len(tags) != 1 ||
		tags[0] != "v0.7.0-dev.2" {
		t.Fatalf("after a second merge: %v", tags)
	}
	g.gh.runs[0].Conclusion = "failure"
	if tags, _, why, _ := TagNext(g.env, hereRepo); len(tags) != 0 ||
		!strings.Contains(why, "not green") {
		t.Fatalf("a failed check: %v, %q", tags, why)
	}
	g.gh.runs[0].Conclusion = "success"
	loopMerge(t, g.work, "docs-c", "docs/guide.md")
	if tags, _, why, _ := TagNext(g.env, hereRepo); len(tags) != 1 ||
		tags[0] != "v0.7.0-dev.2" {
		t.Fatalf("a docs-only merge after an untagged code merge: %v, %q", tags, why)
	}
	git(t, g.work, "tag", "v0.7.0-dev.2", "origin/"+programTrunk)
	loopMerge(t, g.work, "docs-d", "docs/other.md")
	if tags, _, why, _ := TagNext(g.env, hereRepo); len(tags) != 0 ||
		!strings.Contains(why, "no consumable") {
		t.Fatalf("a docs-only merge after the tag: %v, %q", tags, why)
	}
}

// TestNextDev: with no release the series starts at v0.1.0; a specification
// counts its own tags; the harness is tagged first.
func TestNextDev(t *testing.T) {
	if got := nextPre(nil, "", "dev"); got != "v0.1.0-dev.1" {
		t.Errorf("no release: %s", got)
	}
	tags := []string{"relay-claim/v0.1.0", "relay-claim/v0.2.0-dev.3", "v1.0.0"}
	if got := nextPre(tags, "relay-claim/", "dev"); got != "relay-claim/v0.2.0-dev.4" {
		t.Errorf("a specification: %s", got)
	}
	modules := func(dir string) bool {
		return dir == "relay-claim" || dir == "conformance" || dir == ".github"
	}
	got := consumables(specsRepo, []string{"relay-claim/spec.go", "conformance/x.go",
		"README.md", ".github/workflows/ci.yml", "tools/lint.sh", "scripts/x.sh"}, modules)
	if strings.Join(got, " ") != "conformance/ relay-claim/" {
		t.Errorf("consumables = %v, want the harness first and no CI or tooling "+
			"directory", got)
	}
}

// TestTagNextWaitsForTheSpecsWorkflow: nothing is proposed in the
// specifications repository until specs-prerelease-tags is done.
func TestTagNextWaitsForTheSpecsWorkflow(t *testing.T) {
	s := hereState()
	s.Config.Repositories = append(s.Config.Repositories, queue.RepositoryEntry{
		Name: specsRepo, Trunk: "main", ProgramTrunk: programTrunk})
	tags, _, why, err := TagNext(Env{State: s}, specsRepo)
	if err != nil || len(tags) != 0 || !strings.Contains(why, specsTagsItem) {
		t.Fatalf("TagNext = %v, %q, %v", tags, why, err)
	}
}

// rcFixture is a program item, demo, whose pull request merged into the
// program trunk with a go.mod that pins the relay-claim specification at
// v0.2.0-dev.1, the latest tag in the specifications repository's clone.
func rcFixture(t *testing.T) *gated {
	t.Helper()
	g := gateFixture(t, design, func(work string) {
		p := filepath.Join(work, "tools", "conformance", "relay-claim", "go.mod")
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		mod := "module github.com/o/here/tools/conformance/relay-claim\n\n" +
			"go 1.26\n\nrequire (\n" +
			"\tgithub.com/buildwarden/buildwarden-specs/relay-claim v0.2.0-dev.1" +
			" // indirect\n" +
			"\tgithub.com/other/thing v1.0.0\n)\n"
		_ = os.WriteFile(p, []byte(mod), 0o644)
		git(t, work, "add", ".")
		git(t, work, "commit", "-q", "-m", "pin")
	})
	g.head = fullHead(t, g.work, "origin/feat/demo")
	g.f.PR.Head = g.head
	g.f.Status = "done"
	git(t, g.work, "tag", "v0.6.0", "origin/main")
	git(t, g.work, "checkout", "-q", "-B", "pt", "origin/"+programTrunk)
	git(t, g.work, "merge", "-q", "--no-ff", "-m", "Merge pull request #42 from o/feat/demo",
		"feat/demo")
	git(t, g.work, "push", "-q", "origin", "pt:"+programTrunk)
	git(t, g.work, "fetch", "-q", "origin")
	g.env.Checkouts = t.TempDir()
	specs := filepath.Join(g.env.Checkouts, "buildwarden", "buildwarden-specs")
	_ = os.MkdirAll(specs, 0o755)
	git(t, specs, "init", "-q", "-b", "main")
	git(t, specs, "commit", "-q", "--allow-empty", "-m", "specs")
	for _, tag := range []string{"relay-claim/v0.1.0", "relay-claim/v0.2.0-dev.1"} {
		git(t, specs, "tag", tag)
	}
	g.env.State.Config.Repositories = append(g.env.State.Config.Repositories,
		queue.RepositoryEntry{Name: specsRepo, Trunk: "main"})
	return g
}

// TestTagNextRC: once the component's last phase has merged on the program
// trunk, its checks are green and it pins the latest pre-release of what it
// consumes, the next tag is the next minor's -rc.N after the latest release
// without a suffix, counting up; an open program item in the repository, a
// pin behind the latest pre-release, a failed check, a tagged head or a last
// phase not merged gets none (FLOW-20, a17 (a)).
func TestTagNextRC(t *testing.T) {
	g := rcFixture(t)
	tags, _, why, err := TagNextRC(g.env, hereRepo, "demo")
	if err != nil || len(tags) != 1 || tags[0] != "v0.7.0-rc.1" {
		t.Fatalf("TagNextRC = %v, %q, %v; want v0.7.0-rc.1", tags, why, err)
	}
	git(t, g.work, "tag", "v0.7.0-rc.1", "origin/"+programTrunk)
	if tags, _, why, _ := TagNextRC(g.env, hereRepo, "demo"); len(tags) != 0 ||
		!strings.Contains(why, "is tagged") {
		t.Fatalf("a tagged head: %v, %q", tags, why)
	}
	loopMerge(t, g.work, "relay-b", "relay/b.go")
	if tags, _, _, _ := TagNextRC(g.env, hereRepo, "demo"); len(tags) != 1 ||
		tags[0] != "v0.7.0-rc.2" {
		t.Fatalf("after a second merge: %v", tags)
	}
	if _, _, _, err := TagNextRC(g.env, hereRepo, ""); err == nil {
		t.Error("an -rc with no item of the last phase was proposed")
	}

	for name, c := range map[string]struct {
		change func(t *testing.T, g *gated)
		why    string
	}{
		"an open program item": {func(_ *testing.T, g *gated) {
			g.env.State.Features = append(g.env.State.Features, &queue.Feature{
				Feature: "next-phase", Program: true, Status: "queued"})
		}, "still open"},
		"a pin behind the latest pre-release": {func(t *testing.T, g *gated) {
			git(t, filepath.Join(g.env.Checkouts, "buildwarden", "buildwarden-specs"),
				"tag", "relay-claim/v0.2.0-rc.1")
		}, "latest pre-releases"},
		"a failed check": {func(_ *testing.T, g *gated) {
			g.gh.runs[0].Conclusion = "failure"
		}, "not green"},
		"the last phase not merged": {func(_ *testing.T, g *gated) {
			g.f.PR.Head = strings.Repeat("d", 40)
		}, "has not merged"},
	} {
		g := rcFixture(t)
		c.change(t, g)
		tags, _, why, err := TagNextRC(g.env, hereRepo, "demo")
		if len(tags) != 0 || (!strings.Contains(why, c.why) &&
			(err == nil || !strings.Contains(err.Error(), c.why))) {
			t.Errorf("%s: %v, %q, %v; want none, %q", name, tags, why, err, c.why)
		}
	}
}

// TestVersionOrder: a release orders after its -rc, an -rc after its -dev,
// and the next minor's -dev after both; the specifications directories with
// a -dev tag of their next version take an -rc, the harness first.
func TestVersionOrder(t *testing.T) {
	order := []string{"v0.1.0", "v0.2.0-dev.1", "v0.2.0-dev.10", "v0.2.0-rc.1", "v0.2.0"}
	for i := 1; i < len(order); i++ {
		a, _ := parseVersion(order[i-1])
		b, ok := parseVersion(order[i])
		if !ok || a.compare(b) >= 0 {
			t.Errorf("%s does not order before %s", order[i-1], order[i])
		}
	}
	tags := []string{"relay-claim/v0.1.0", "relay-claim/v0.2.0-dev.2", "collector/v0.1.0",
		"conformance/v0.1.0-dev.1", "collector/v0.1.0-dev.1"}
	if got := strings.Join(devDirs(tags), " "); got != "conformance/ relay-claim/" {
		t.Errorf("devDirs = %s", got)
	}
	if got := nextPre(tags, "relay-claim/", "rc"); got != "relay-claim/v0.2.0-rc.1" {
		t.Errorf("nextPre rc = %s", got)
	}
}

// TestTagNextCountsDueTags: a tag the records hold as due counts as taken,
// so the next merge's name is -dev.2 while -dev.1 is due, and a head with a
// pre-release due gets none, the due tag being the base at its head; once
// the tag record closes it, the tag in the clone counts as before (FLOW-17).
func TestTagNextCountsDueTags(t *testing.T) {
	g := gateFixture(t, design, nil)
	git(t, g.work, "tag", "v0.6.0", "origin/main")
	loopMerge(t, g.work, "relay-a", "relay/a.go")
	tags, head, why, err := TagNext(g.env, hereRepo)
	if err != nil || len(tags) != 1 || tags[0] != "v0.7.0-dev.1" {
		t.Fatalf("TagNext = %v, %q, %v; want v0.7.0-dev.1", tags, why, err)
	}
	if want := fullHead(t, g.work, "origin/"+programTrunk); head != want {
		t.Fatalf("head %s, want the program trunk's %s", head, want)
	}
	s := g.env.State
	s.Records = append(s.Records, queue.Record{Kind: "tag-due", Repo: hereRepo,
		Head: head, Ref: tags[0]})
	if tags, _, why, _ := TagNext(g.env, hereRepo); len(tags) != 0 ||
		!strings.Contains(why, "changed since its last tag") {
		t.Fatalf("a head with a pre-release due: %v, %q", tags, why)
	}
	loopMerge(t, g.work, "relay-b", "relay/b.go")
	if tags, _, _, _ := TagNext(g.env, hereRepo); len(tags) != 1 ||
		tags[0] != "v0.7.0-dev.2" {
		t.Fatalf("while -dev.1 is due: %v", tags)
	}
	git(t, g.work, "tag", "v0.7.0-dev.1", head)
	s.Records = append(s.Records, queue.Record{Kind: "tag", Repo: hereRepo, Head: head,
		Ref: "v0.7.0-dev.1"})
	if tags, _, _, _ := TagNext(g.env, hereRepo); len(tags) != 1 ||
		tags[0] != "v0.7.0-dev.2" {
		t.Fatalf("after -dev.1 was created: %v", tags)
	}
}

// specsFixture is a specifications repository at a program trunk whose
// release workflow takes pre-release tags: relay-claim, conformance and
// collector are modules tagged on main, and the program trunk starts there.
func specsFixture(t *testing.T) *gated {
	t.Helper()
	root := t.TempDir()
	origin, work := filepath.Join(root, "origin.git"), filepath.Join(root, "work")
	git(t, root, "init", "-q", "--bare", "-b", "main", origin)
	git(t, root, "clone", "-q", origin, work)
	git(t, work, "checkout", "-q", "-b", "main")
	for p, text := range map[string]string{
		"relay-claim/go.mod": "module r\n", "relay-claim/cases/a.go": "a\n",
		"conformance/go.mod": "module c\n", "conformance/attach/a.go": "a\n",
		"collector/go.mod": "module k\n", "collector/k.go": "k\n",
		".github/workflows/release.yml": "r\n", "Makefile": "all:\n", "README.md": "r\n",
	} {
		full := filepath.Join(work, filepath.FromSlash(p))
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, work, "add", ".")
	git(t, work, "commit", "-q", "-m", "base")
	for _, tag := range []string{"relay-claim/v0.1.0", "conformance/v0.2.1",
		"collector/v0.1.0"} {
		git(t, work, "tag", tag)
	}
	git(t, work, "push", "-q", "origin", "main", "main:refs/heads/"+programTrunk)
	git(t, work, "fetch", "-q", "origin")
	s := &queue.State{Features: []*queue.Feature{{Feature: specsTagsItem,
		Status: "done"}}}
	s.Config.Repository = specsRepo
	s.Config.Repositories = []queue.RepositoryEntry{{Name: specsRepo, Trunk: "main",
		ProgramTrunk: programTrunk}}
	gh := &fakeGitHub{runs: []CheckRun{{"ci-ok", "completed", "success"}},
		required: []string{"ci-ok"}}
	return &gated{env: Env{Repo: work, State: s, GitHub: gh}, gh: gh, work: work}
}

// mergeFiles merges a branch that writes the files into the program trunk as
// a merge commit, pushes it and fetches.
func mergeFiles(t *testing.T, work, name string, files ...string) {
	t.Helper()
	git(t, work, "checkout", "-q", "-b", name, "origin/"+programTrunk)
	for _, file := range files {
		full := filepath.Join(work, filepath.FromSlash(file))
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		_ = os.WriteFile(full, []byte(name+"\n"), 0o644)
	}
	git(t, work, "add", ".")
	git(t, work, "commit", "-q", "-m", name)
	git(t, work, "checkout", "-q", "-B", "pt", "origin/"+programTrunk)
	git(t, work, "merge", "-q", "--no-ff", "-m", "Merge pull request #1 from o/"+name, name)
	git(t, work, "push", "-q", "origin", "pt:"+programTrunk)
	git(t, work, "fetch", "-q", "origin")
}

// TestTagNextSinceLastTag: a merge that changes relay-claim and the harness
// and adds a new module directory, then a sync that changes only CI and the
// Makefile, names exactly the three tags the first merge made due, as the
// replay on buildwarden-specs at efe65d0 does; with the head red, none, and
// once green the same three; with them due at the head, none (D4 of
// loop-merged-pr-progress, FLOW-20).
func TestTagNextSinceLastTag(t *testing.T) {
	g := specsFixture(t)
	mergeFiles(t, g.work, "seam-8", "relay-claim/cases/b.go", "conformance/inprocess/b.go",
		"relay-release-forms/go.mod", "relay-release-forms/forms.go")
	mergeFiles(t, g.work, "sync", ".github/workflows/release.yml", "Makefile")
	want := "conformance/v0.3.0-dev.1 relay-claim/v0.2.0-dev.1 " +
		"relay-release-forms/v0.1.0-dev.1"
	g.gh.runs[0].Conclusion = "failure"
	if tags, _, why, err := TagNext(g.env, specsRepo); len(tags) != 0 ||
		!strings.Contains(why, "not green") {
		t.Fatalf("a red head: %v, %q, %v", tags, why, err)
	}
	g.gh.runs[0].Conclusion = "success"
	tags, head, why, err := TagNext(g.env, specsRepo)
	if err != nil || strings.Join(tags, " ") != want {
		t.Fatalf("TagNext = %v, %q, %v; want %s", tags, why, err, want)
	}
	s := g.env.State
	for _, tag := range tags {
		s.Records = append(s.Records, queue.Record{Kind: "tag-due", Repo: specsRepo,
			Head: head, Ref: tag})
	}
	if tags, _, why, _ := TagNext(g.env, specsRepo); len(tags) != 0 ||
		!strings.Contains(why, "changed since its last tag") {
		t.Fatalf("with the three due at the head: %v, %q", tags, why)
	}
	mergeFiles(t, g.work, "collector-fix", "collector/k.go")
	if tags, _, _, _ := TagNext(g.env, specsRepo); strings.Join(tags, " ") !=
		"collector/v0.2.0-dev.1" {
		t.Fatalf("a later collector merge: %v", tags)
	}
}

// TestTagNextNearestBase: once an -rc is tagged, the -dev tags its next
// version keeps counting rank below it, yet the base is the tag nearest the
// head: a merge after both names the next -dev, and with that one due, or
// tagged, at the head nothing more is named (D4 of loop-merged-pr-progress,
// FLOW-17).
func TestTagNextNearestBase(t *testing.T) {
	g := gateFixture(t, design, nil)
	git(t, g.work, "tag", "v0.6.0", "origin/main")
	loopMerge(t, g.work, "relay-a", "relay/a.go")
	git(t, g.work, "tag", "v0.7.0-dev.1", "origin/"+programTrunk)
	git(t, g.work, "tag", "v0.7.0-rc.1", "origin/"+programTrunk)
	if tags, _, why, _ := TagNext(g.env, hereRepo); len(tags) != 0 {
		t.Fatalf("a head tagged -dev and -rc: %v, %q", tags, why)
	}
	loopMerge(t, g.work, "relay-b", "relay/b.go")
	tags, head, why, err := TagNext(g.env, hereRepo)
	if err != nil || strings.Join(tags, " ") != "v0.7.0-dev.2" {
		t.Fatalf("a merge after the -rc: %v, %q, %v; want v0.7.0-dev.2", tags, why, err)
	}
	s := g.env.State
	s.Records = append(s.Records, queue.Record{Kind: "tag-due", Repo: hereRepo,
		Head: head, Ref: tags[0]})
	if tags, _, why, _ := TagNext(g.env, hereRepo); len(tags) != 0 ||
		!strings.Contains(why, "changed since its last tag") {
		t.Fatalf("-dev.2 due at the head: %v, %q", tags, why)
	}
	s.Records = nil
	git(t, g.work, "tag", "v0.7.0-dev.2", head)
	if tags, _, why, _ := TagNext(g.env, hereRepo); len(tags) != 0 ||
		!strings.Contains(why, "changed since its last tag") {
		t.Fatalf("-dev.2 tagged at the head: %v, %q", tags, why)
	}
}

// TestTagNextMovedOut: a file moved out of a specification's directory
// changes that specification, though git's rename detection would list only
// its new path (D4 of loop-merged-pr-progress).
func TestTagNextMovedOut(t *testing.T) {
	g := specsFixture(t)
	git(t, g.work, "tag", "relay-claim/v0.2.0-dev.1", "origin/"+programTrunk)
	git(t, g.work, "tag", "conformance/v0.3.0-dev.1", "origin/"+programTrunk)
	git(t, g.work, "tag", "collector/v0.2.0-dev.1", "origin/"+programTrunk)
	git(t, g.work, "checkout", "-q", "-b", "move", "origin/"+programTrunk)
	_ = os.MkdirAll(filepath.Join(g.work, "tools"), 0o755)
	git(t, g.work, "mv", "relay-claim/cases/a.go", "tools/a.go")
	git(t, g.work, "commit", "-q", "-m", "move")
	git(t, g.work, "checkout", "-q", "-B", "pt", "origin/"+programTrunk)
	git(t, g.work, "merge", "-q", "--no-ff", "-m", "Merge pull request #2 from o/move", "move")
	git(t, g.work, "push", "-q", "origin", "pt:"+programTrunk)
	git(t, g.work, "fetch", "-q", "origin")
	if tags, _, why, err := TagNext(g.env, specsRepo); err != nil ||
		strings.Join(tags, " ") != "relay-claim/v0.2.0-dev.2" {
		t.Fatalf("a file moved out of relay-claim: %v, %q, %v", tags, why, err)
	}
}
