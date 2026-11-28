package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// nativeDirs is a state whose machine m serves container-any and linux-kvm
// and lists o/here and o/specs, and a dedicated checkout of o/here whose
// profile file prepares container-any with a command that fails and
// linux-kvm with one that passes.
func nativeDirs(t *testing.T) (dir, repo string) {
	t.Helper()
	dir = stateDir(t, here)
	write(t, dir, "hosts.yaml", "machines:\n  - name: m\n    hosts: [container-any, "+
		"linux-kvm, qemu-any]\n    repositories: [o/here, o/specs]\n")
	repo = codeRepo(t)
	_ = os.MkdirAll(filepath.Join(repo, "docs", "development"), 0o755)
	write(t, repo, "docs/development/loop-profile.yaml", "version: 1\ntrunk: main\n"+
		"toolchain_check: [git, --version]\nnative:\n  prepare:\n"+
		"    container-any: [[git, no-such-command]]\n    linux-kvm: [[git, --version]]\n"+
		"  check:\n    linux-kvm: [[git, no-such-command]]\n")
	return dir, repo
}

// TestNativeCommand: wf native lists the clones to reset, runs each
// profile's native.prepare for the machine's hosts with a failure staling
// only its host and naming its cause, keeps the commands' output off its
// stdout, and checks the clones at install without making one (Validation
// plan, Native; a14; native-prepare-windows-exec, Decisions 2 and 3).
func TestNativeCommand(t *testing.T) {
	dir, repo := nativeDirs(t)
	args := []string{"-repo", repo, "-machine", "m"}
	if got := must(t, dir, "native", append(args, "-clones")...); got != "o/specs\tmain\n" {
		t.Errorf("wf native -clones = %q", got)
	}
	out := must(t, dir, "native", append(args, "-prepare")...)
	if !strings.Contains(out, "stale\tcontainer-any\tgit no-such-command in o/here failed "+
		"(native.prepare): exit status 1\n") ||
		!strings.Contains(out, "prepared\tlinux-kvm\tgit --version in o/here") ||
		strings.Contains(out, "qemu-any") || strings.Contains(out, "git version") {
		t.Errorf("wf native -prepare printed:\n%s", out)
	}

	out, err := wf(t, dir, "native", append(args, "-check")...)
	if err == nil || !strings.Contains(out, "FAIL  no clone of o/specs: run git clone "+
		"https://github.com/o/specs.git") {
		t.Fatalf("no clone: err %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(repo, ".dev", "checkouts")); err == nil {
		t.Fatal("wf native -check made a clone directory")
	}
	other := codeRepo(t)
	named := filepath.Join(t.TempDir(), "o", "specs.git")
	gitT(t, filepath.Dir(other), "clone", "-q", "--bare", "origin.git", named)
	clone := filepath.Join(repo, ".dev", "checkouts", "o", "specs")
	gitT(t, repo, "clone", "-q", filepath.ToSlash(named),
		filepath.Join(".dev", "checkouts", "o", "specs"))
	entireHooksIn(t, repo)
	entireHooksIn(t, clone)
	out = must(t, dir, "native", append(args, "-check")...)
	for _, w := range []string{"ok    the clone", "ok    the clone of o/specs is clean",
		"ok    Entire git hooks in " + filepath.ToSlash(repo),
		"ok    Entire git hooks in " + filepath.ToSlash(clone),
		"ok    o/here toolchain: git --version",
		"warn  o/here linux-kvm: git no-such-command: exit status 1\n"} {
		if !strings.Contains(out, w) {
			t.Errorf("wf native -check lacks %q:\n%s", w, out)
		}
	}
}

// TestNativeCheckEntireHooks: wf native -check fails a checkout whose hooks
// directory lacks one of Entire's five git hooks, or holds one that is not
// Entire's, naming the hooks and entire enable (a6, FLOW-18).
func TestNativeCheckEntireHooks(t *testing.T) {
	dir, repo := nativeDirs(t)
	write(t, dir, "hosts.yaml", "machines:\n  - name: m\n    hosts: [linux-kvm]\n")
	args := []string{"native", "-repo", repo, "-machine", "m", "-check"}
	out, err := wf(t, dir, args[0], args[1:]...)
	want := "FAIL  Entire git hooks in " + filepath.ToSlash(repo) + ": prepare-commit-msg, " +
		"commit-msg, post-commit, post-rewrite, pre-push missing or not Entire's; run " +
		"entire enable in " + filepath.ToSlash(repo)
	if err == nil || !strings.Contains(out, want) {
		t.Fatalf("no hooks: err %v, want %q in\n%s", err, want, out)
	}
	entireHooksIn(t, repo)
	hooks := gitHooksDir(t, repo)
	write(t, hooks, "pre-push", "#!/bin/sh\nexit 0\n")
	out, err = wf(t, dir, args[0], args[1:]...)
	if err == nil || !strings.Contains(out, ": pre-push missing or not Entire's") {
		t.Fatalf("a foreign pre-push: err %v\n%s", err, out)
	}
	entireHooksIn(t, repo)
	out = must(t, dir, args[0], args[1:]...)
	if !strings.Contains(out, "ok    Entire git hooks in "+filepath.ToSlash(repo)) {
		t.Errorf("all five hooks:\n%s", out)
	}
}

// gitHooksDir returns the hooks directory git uses in checkout dir.
func gitHooksDir(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("git", "rev-parse", "--git-path", "hooks")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	hooks := strings.TrimSpace(string(out))
	if !filepath.IsAbs(hooks) {
		hooks = filepath.Join(dir, hooks)
	}
	return hooks
}

// entireHooksIn writes stand-ins for Entire's five git hooks into checkout
// dir, each naming entire as Entire's own do.
func entireHooksIn(t *testing.T, dir string) {
	t.Helper()
	hooks := gitHooksDir(t, dir)
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"prepare-commit-msg", "commit-msg", "post-commit",
		"post-rewrite", "pre-push"} {
		write(t, hooks, h, "#!/bin/sh\n# Entire CLI hooks\nentire hooks git "+h+"\n")
	}
}

// TestNativeInterpreter: on Windows a command whose file starts with #! runs
// through the interpreter the line names, found on PATH, env skipped and one
// argument kept, CRLF ends and all; anything else, and every command on
// Linux, runs as given; an interpreter not on PATH is an error naming it
// (native-prepare-windows-exec, Decision 1).
func TestNativeInterpreter(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"env.sh":  "#!/usr/bin/env bash\necho\n",
		"sh.sh":   "#!/bin/sh -e\necho\n",
		"crlf.sh": "#!/usr/bin/env bash\r\necho\r\n",
		"two.sh":  "#!/bin/bash -e -x\necho\n",
		"none.sh": "echo\n",
		"zsh.sh":  "#!/usr/bin/env zsh\necho\n",
		"bare.sh": "#!\necho\n",
	} {
		write(t, dir, name, text)
	}
	onPath := func(name string) (string, error) {
		if name == "bash" || name == "sh" {
			return "/found/" + name, nil
		}
		return "", exec.ErrNotFound
	}
	for _, c := range []struct {
		goos string
		argv []string
		want string
	}{
		{"windows", []string{"env.sh", "a"}, "/found/bash env.sh a"},
		{"windows", []string{"sh.sh"}, "/found/sh -e sh.sh"},
		{"windows", []string{"crlf.sh"}, "/found/bash crlf.sh"},
		{"windows", []string{"two.sh"}, "/found/bash -e two.sh"},
		{"windows", []string{filepath.Join(dir, "env.sh")},
			"/found/bash " + filepath.Join(dir, "env.sh")},
		{"windows", []string{"none.sh"}, "none.sh"},
		{"windows", []string{"missing.sh", "a"}, "missing.sh a"},
		{"windows", []string{"git", "--version"}, "git --version"},
		{"windows", []string{"zsh.sh"},
			"error: zsh.sh: its interpreter zsh is not on PATH"},
		{"windows", []string{"bare.sh"},
			"error: bare.sh: its #! line names no interpreter"},
		{"linux", []string{"env.sh", "a"}, "env.sh a"},
		{"linux", []string{"crlf.sh"}, "crlf.sh"},
		{"linux", []string{"zsh.sh"}, "zsh.sh"},
		{"darwin", []string{"sh.sh"}, "sh.sh"},
	} {
		argv, err := interpreter(c.goos, dir, c.argv, onPath)
		got := strings.Join(argv, " ")
		if err != nil {
			got = "error: " + err.Error()
		}
		if got != c.want {
			t.Errorf("%s %v: %q, want %q", c.goos, c.argv, got, c.want)
		}
	}
}

// TestNativeScript: a profile's native.prepare that is a #!/bin/sh script
// runs, by the kernel on Linux and macOS and through its interpreter on
// Windows; one that exits 3 stales its host with that cause; neither's
// output reaches wf's stdout (native-prepare-windows-exec, Decisions 1-3).
func TestNativeScript(t *testing.T) {
	dir, repo := nativeDirs(t)
	_ = os.MkdirAll(filepath.Join(repo, "bin"), 0o755)
	for name, text := range map[string]string{
		"bin/ok.sh":   "#!/bin/sh\necho from-ok\necho made > made.txt\n",
		"bin/fail.sh": "#!/bin/sh\necho from-fail\nexit 3\n",
	} {
		if err := os.WriteFile(filepath.Join(repo, filepath.FromSlash(name)), []byte(text),
			0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, repo, "docs/development/loop-profile.yaml", "version: 1\ntrunk: main\n"+
		"native:\n  prepare:\n    container-any: [[bin/fail.sh]]\n"+
		"    linux-kvm: [[bin/ok.sh]]\n")
	out := must(t, dir, "native", "-repo", repo, "-machine", "m", "-prepare")
	want := "stale\tcontainer-any\tbin/fail.sh in o/here failed (native.prepare): " +
		"exit status 3\nprepared\tlinux-kvm\tbin/ok.sh in o/here\n"
	if out != want {
		t.Errorf("wf native -prepare printed %q, want %q", out, want)
	}
	if _, err := os.Stat(filepath.Join(repo, "made.txt")); err != nil {
		t.Errorf("bin/ok.sh did not run in the checkout: %v", err)
	}
}
