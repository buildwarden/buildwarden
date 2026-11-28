package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/buildwarden/buildwarden/tools/workflow/check"
	"github.com/buildwarden/buildwarden/tools/workflow/queue"
)

// native is wf native, the native wrapper's and the install scripts' reading
// of the repositories a machine lists in hosts.yaml (a14 of
// docs/design/loop-repository.md). -repo is the machine's dedicated
// checkout; a second repository's clone is .dev/checkouts/<owner>/<name> in
// it.
//
//   - -clones prints "<owner>/<name>\t<trunk>" for each listed repository
//     other than the queue's own: the clones the wrapper resets to their
//     trunk.
//   - -prepare runs, for each host name the machine serves, the native.prepare
//     commands of each listed repository whose profile file names it, in that
//     repository's checkout, its output on stderr. A command that fails
//     prints "stale\t<host>\t<cmd> in <repo> failed (native.prepare): <cause>":
//     the wrapper skips that host's steps this run. It fails only when it
//     cannot run at all.
//   - -check is the install check (LOOP-05): each clone is there, its origin
//     is the listed repository and it is clean; each profile's
//     toolchain_check passes; each served host's native.check commands run,
//     a failure a warning (the run's native.prepare rebuilds the asset); a
//     failed line ends in ": <cause>". A
//     missing clone is reported with the git clone command for the owner to
//     run; nothing is cloned or installed.
func native(s *queue.State, o opts) error {
	if o.machine == "" {
		return errors.New("native needs -machine")
	}
	m, err := s.Machine(o.machine)
	if err != nil {
		return err
	}
	switch {
	case o.clones:
		for _, r := range s.Lists(m) {
			if r == s.Config.Repository {
				continue
			}
			trunk, err := s.Config.Trunk(r)
			if err != nil {
				return err
			}
			fmt.Printf("%s\t%s\n", r, trunk)
		}
		return nil
	case o.prepare:
		return nativePrepare(s, m, o)
	case o.check:
		return nativeCheck(s, m, o)
	}
	return errors.New("native needs -clones, -prepare or -check")
}

// listedCheckout is one repository the machine lists, as the native side
// reads it.
type listedCheckout struct {
	name, dir string
	profile   *check.Profile
}

// listedCheckouts returns each repository the machine lists, with its
// checkout and, for one whose config.yaml entry names a profile, its profile
// file as the checkout has it, at its trunk after the wrapper's reset.
func listedCheckouts(s *queue.State, m *queue.Machine, o opts) ([]listedCheckout,
	error,
) {
	var out []listedCheckout
	for _, r := range s.Lists(m) {
		c := listedCheckout{name: r, dir: o.repo}
		if r != s.Config.Repository {
			c.dir = filepath.Join(o.repo, ".dev", "checkouts", filepath.FromSlash(r))
		}
		e := s.Config.Entry(r)
		if e == nil {
			return nil, fmt.Errorf("config.yaml's repositories has no entry for %s", r)
		}
		if e.Profile != "" {
			path := filepath.Join(c.dir, filepath.FromSlash(e.Profile))
			p, err := check.ReadProfile(path)
			if err == nil {
				err = p.CheckTrunk(r+":"+e.Profile, e.Trunk)
			}
			if err != nil {
				return nil, fmt.Errorf("%s: %w", r, err)
			}
			c.profile = p
		}
		out = append(out, c)
	}
	return out, nil
}

// runIn runs one command in dir, through its script's interpreter on Windows,
// with the command's output on wf's stderr: wf's stdout carries only its
// report lines, which the native wrapper reads. A failure's error is its
// cause on one line: the exit status, or why the command could not start.
func runIn(dir string, argv []string) error {
	if len(argv) == 0 {
		return errors.New("an empty command")
	}
	argv, err := interpreter(runtime.GOOS, dir, argv, exec.LookPath)
	if err != nil {
		return oneLine(err)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return oneLine(err)
	}
	return nil
}

// interpreter returns the command to run for argv on goos. Windows has no
// #! exec, so there, when argv[0] names a file (relative to dir) whose first
// line starts with #!, the command is that line's interpreter, found on PATH
// by its base name with env skipped and at most one argument kept, followed
// by argv: #!/usr/bin/env bash and #!/bin/bash run bash, #!/bin/sh -e runs
// sh -e. This is what the kernel does on Linux and macOS, so a profile
// command means the same on every machine. Everything else is returned as
// it is. The interpreter is the first on PATH: under Git Bash that is Git's,
// and a PATH that puts C:\Windows\System32 first finds WSL's bash.exe.
func interpreter(goos, dir string, argv []string,
	lookPath func(string) (string, error),
) ([]string, error) {
	if goos != "windows" {
		return argv, nil
	}
	file := argv[0]
	if !filepath.IsAbs(file) {
		file = filepath.Join(dir, file)
	}
	line, ok := shebang(file)
	if !ok {
		return argv, nil
	}
	fields := strings.Fields(line)
	if len(fields) > 0 && path.Base(fields[0]) == "env" {
		fields = fields[1:]
	}
	if len(fields) == 0 {
		return nil, fmt.Errorf("%s: its #! line names no interpreter", argv[0])
	}
	name := path.Base(fields[0])
	found, err := lookPath(name)
	if err != nil {
		return nil, fmt.Errorf("%s: its interpreter %s is not on PATH", argv[0], name)
	}
	return slices.Concat([]string{found}, fields[1:min(len(fields), 2)], argv), nil
}

// shebang returns what follows #! on the file's first line, a CR before its
// newline dropped, and whether the file starts with #!.
func shebang(file string) (string, bool) {
	f, err := os.Open(file)
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()
	first, err := bufio.NewReader(f).ReadString('\n')
	if err != nil && first == "" {
		return "", false
	}
	line, ok := strings.CutPrefix(first, "#!")
	return strings.TrimRight(line, "\r\n"), ok
}

// oneLine is the error with its tabs and newlines as spaces, to end a
// report line.
func oneLine(err error) error {
	return errors.New(strings.Join(strings.Fields(err.Error()), " "))
}

// because is ": <cause>" for a failed command, empty for one that passed.
func because(err error) string {
	if err == nil {
		return ""
	}
	return ": " + err.Error()
}

// nativePrepare is wf native -prepare. A host's prepare that fails stales
// only that host for the run (Defaults and overrides).
func nativePrepare(s *queue.State, m *queue.Machine, o opts) error {
	cs, err := listedCheckouts(s, m, o)
	if err != nil {
		return err
	}
	for _, h := range m.Hosts {
		for _, c := range cs {
			if c.profile == nil {
				continue
			}
			for _, argv := range c.profile.Native.Prepare[h] {
				if err := runIn(c.dir, argv); err != nil {
					fmt.Printf("stale\t%s\t%s in %s failed (native.prepare)%s\n",
						h, strings.Join(argv, " "), c.name, because(err))
					break
				}
				fmt.Printf("prepared\t%s\t%s in %s\n", h, strings.Join(argv, " "),
					c.name)
			}
		}
	}
	return nil
}

// nativeCheck is wf native -check, the install scripts' check of the clones,
// their Entire git hooks and the profiles' commands. It prints ok, warn and
// FAIL lines and fails when any check does.
func nativeCheck(s *queue.State, m *queue.Machine, o opts) error {
	c := &installCheck{}
	present := c.clones(s, m, o)
	for _, r := range present {
		dir := o.repo
		if r != s.Config.Repository {
			dir = filepath.Join(o.repo, ".dev", "checkouts", filepath.FromSlash(r))
		}
		c.entireHooks(dir)
	}
	if c.problems == 0 {
		cs, err := listedCheckouts(s, m, o)
		if err != nil {
			return err
		}
		for _, l := range cs {
			if l.profile != nil && slices.Contains(present, l.name) {
				c.profile(l, m)
			}
		}
	}
	if c.problems > 0 {
		return fmt.Errorf("%d problems", c.problems)
	}
	return nil
}

// installCheck counts the problems wf native -check reports.
type installCheck struct{ problems int }

func (c *installCheck) line(word, format string, a ...any) {
	fmt.Printf("  %s  %s\n", word, fmt.Sprintf(format, a...))
}

func (c *installCheck) report(ok bool, format string, a ...any) {
	if ok {
		c.line("ok  ", format, a...)
		return
	}
	c.problems++
	c.line("FAIL", format, a...)
}

// clones checks each listed repository's clone and returns the
// repositories whose checkout is there and names them.
func (c *installCheck) clones(s *queue.State, m *queue.Machine, o opts) []string {
	var present []string
	for _, r := range s.Lists(m) {
		if r == s.Config.Repository {
			present = append(present, r)
			continue
		}
		dir := filepath.Join(o.repo, ".dev", "checkouts", filepath.FromSlash(r))
		if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
			c.report(false, "no clone of %s: run git clone "+
				"https://github.com/%s.git %s, and install its toolchain", r, r,
				filepath.ToSlash(dir))
			continue
		}
		url, _ := git(dir, "remote", "get-url", "origin")
		bare := strings.TrimSuffix(url, ".git")
		named := strings.HasSuffix(bare, "/"+r) || strings.HasSuffix(bare, ":"+r)
		c.report(named, "the clone %s has origin %s", filepath.ToSlash(dir), url)
		st, err := git(dir, "status", "--porcelain", "--untracked-files=no")
		c.report(err == nil && st == "", "the clone of %s is clean", r)
		if named {
			present = append(present, r)
		}
	}
	return present
}

// entireHookNames are the git hooks Entire 0.12.2's `entire enable` installs; a
// commit in a checkout without them is not linked to its session (FLOW-18).
var entireHookNames = []string{"prepare-commit-msg", "commit-msg", "post-commit",
	"post-rewrite", "pre-push"}

// entireHooks checks that each of entireHookNames is in the checkout dir's hooks
// directory (git rev-parse --git-path hooks, which follows core.hooksPath)
// and names entire. A miss is a FAIL naming the command that installs them
// (a6 of docs/design/native-loop-fixes.md).
func (c *installCheck) entireHooks(dir string) {
	where := filepath.ToSlash(dir)
	hooks, err := git(dir, "rev-parse", "--git-path", "hooks")
	if err != nil {
		c.report(false, "Entire git hooks in %s: %v", where, err)
		return
	}
	if !filepath.IsAbs(hooks) {
		hooks = filepath.Join(dir, hooks)
	}
	var missing []string
	for _, h := range entireHookNames {
		raw, err := os.ReadFile(filepath.Join(hooks, h))
		if err != nil || !strings.Contains(strings.ToLower(string(raw)), "entire") {
			missing = append(missing, h)
		}
	}
	if len(missing) > 0 {
		c.report(false, "Entire git hooks in %s: %s missing or not Entire's; run "+
			"entire enable in %s (FLOW-18)", where, strings.Join(missing, ", "), where)
		return
	}
	c.report(true, "Entire git hooks in %s", where)
}

// profile runs the checkout's toolchain_check, which must pass, and the
// native.check of each host the machine serves. As before the profile held
// it, a failed native.check warns: the run's native.prepare rebuilds the
// asset.
func (c *installCheck) profile(l listedCheckout, m *queue.Machine) {
	if tc := l.profile.ToolchainCheck; len(tc) > 0 {
		err := runIn(l.dir, tc)
		c.report(err == nil, "%s toolchain: %s%s", l.name, strings.Join(tc, " "),
			because(err))
	}
	for _, h := range m.Hosts {
		for _, argv := range l.profile.Native.Check[h] {
			word := "ok  "
			err := runIn(l.dir, argv)
			if err != nil {
				word = "warn"
			}
			c.line(word, "%s %s: %s%s", l.name, h, strings.Join(argv, " "), because(err))
		}
	}
}
