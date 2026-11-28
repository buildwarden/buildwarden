package queue

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestChangeReadsCRLFAsLF: a queue file git checked out with CRLF ends is
// unchanged, and one whose priority line also changed differs only in its
// priority, whatever the machine's core.autocrlf (native-prepare-windows-exec,
// T3).
func TestChangeReadsCRLFAsLF(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
			"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.autocrlf",
			"GIT_CONFIG_VALUE_0=false")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	committed := "feature: x\npriority: 2\nstatus: queued\n"
	file := filepath.Join(dir, "queue", "x.yaml")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(committed), 0o644); err != nil {
		t.Fatal(err)
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-q", "-m", "x")
	crlf := func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }
	for _, c := range []struct{ name, text, want string }{
		{"as committed", committed, "none"},
		{"with CRLF ends", crlf(committed), "none"},
		{"with CRLF ends and a new priority",
			crlf(strings.Replace(committed, "priority: 2", "priority: 3", 1)),
			"priority"},
		{"with CRLF ends and a new status",
			crlf(strings.Replace(committed, "queued", "done", 1)), "other"},
	} {
		if err := os.WriteFile(file, []byte(c.text), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := stateGit{dir}.change("queue/x.yaml")
		if err != nil || got != c.want {
			t.Errorf("%s: change = %q, %v, want %q", c.name, got, err, c.want)
		}
	}
}
