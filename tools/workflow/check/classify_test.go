package check

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// kindBefore is kindOf as wf hard-coded it before it read the profile file.
func kindBefore(p string) pathKind {
	switch {
	case strings.HasPrefix(p, "docs/development/"), strings.HasPrefix(p, "tools/tier1/"),
		strings.HasPrefix(p, "tools/workflow/check/"), p == "docs/design/TEMPLATE.md":
		return rulePath
	case strings.HasPrefix(p, ".claude/"), strings.HasPrefix(p, "tools/workflow/"):
		return machinery
	}
	return ordinary
}

// TestKindOfHere: this repository's profile file classifies every path of
// its tree as wf did before it read the file (Validation plan test 3).
func TestKindOfHere(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	out, err := exec.Command("git", "-C", root, "ls-files").Output()
	if err != nil {
		t.Skipf("no checkout of the repository to list: %v", err)
	}
	p := hereProfile(t)
	k, err := newClassifier(profilePath, profilePath, p.Rules)
	if err != nil {
		t.Fatal(err)
	}
	paths := strings.Fields(string(out))
	if len(paths) < 100 {
		t.Fatalf("only %d paths listed", len(paths))
	}
	for _, path := range append(paths, ".claude/x", "tools/workflow/x/y.go") {
		if got, want := k.kindOf(path), kindBefore(path); got != want {
			t.Errorf("kindOf(%s) = %d, was %d", path, got, want)
		}
	}
}
