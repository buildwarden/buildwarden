package main

import (
	"os/exec"
	"testing"
)

// inGit makes a clone's likeness in a scratch directory and the working one:
// main and program/componentization of origin, one commit apart each from a
// common first, a commit of neither, and a tag on each commit it is given.
func inGit(t *testing.T, tags map[string][]string) {
	t.Helper()
	t.Chdir(t.TempDir())
	// Nothing of the machine's own configuration, such as signed tags.
	t.Setenv("GIT_CONFIG_GLOBAL", "")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL",
		"GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "test")
	}
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "first")
	git("commit", "-q", "--allow-empty", "-m", "first")
	for _, branch := range []string{"main", "program/componentization", "neither"} {
		git("checkout", "-q", "-b", branch, "first")
		git("commit", "-q", "--allow-empty", "-m", branch)
		for _, tag := range tags[branch] {
			git("tag", tag)
		}
		if branch != "neither" {
			git("update-ref", "refs/remotes/origin/"+branch, "HEAD")
		}
	}
}

// A tag of a release's form, on a branch its form may be on, gives its version.
// A pre-release is on the program's branch or on main: a driver pins the kit from
// before its repository lands on main, and releases from there after it.
func TestCheckTag(t *testing.T) {
	inGit(t, map[string][]string{
		"program/componentization": {"v1.0.0-dev.1", "v1.10.0-rc.12"},
		"main":                     {"v1.0.0", "v12.0.3", "v1.0.0-dev.2", "v1.0.0-rc.1"},
	})
	for tag, want := range map[string]string{"v1.0.0-dev.1": "1.0.0-dev.1",
		"v1.10.0-rc.12": "1.10.0-rc.12", "v1.0.0": "1.0.0", "v12.0.3": "12.0.3",
		"v1.0.0-dev.2": "1.0.0-dev.2", "v1.0.0-rc.1": "1.0.0-rc.1"} {
		if code, out, errs := call("check-tag", tag); code != 0 || out != want+"\n" {
			t.Errorf("%s: exit %d, %q %s; want %s", tag, code, out, errs, want)
		}
	}
}

// The program's branch is deleted some time after it lands: a tag on main needs
// it no more, and a tag that is not on main is refused for the clone's want of it.
func TestCheckTagWithoutTheProgramBranch(t *testing.T) {
	inGit(t, map[string][]string{
		"program/componentization": {"v1.0.0-dev.1"},
		"main":                     {"v1.0.0-dev.2"},
	})
	if err := git("update-ref", "-d", "refs/remotes/origin/program/componentization"); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := call("check-tag", "v1.0.0-dev.2"); code != 0 || out != "1.0.0-dev.2\n" {
		t.Errorf("on main: exit %d, %q %s", code, out, errs)
	}
	refused(t, "this clone has not the branch program/componentization of origin",
		"check-tag", "v1.0.0-dev.1")
}

// A release that is not on main, a pre-release on neither branch, and a tag that
// this clone has not release nothing.
func TestCheckTagRefusesACommitOfAnotherBranch(t *testing.T) {
	inGit(t, map[string][]string{
		"program/componentization": {"v1.0.0"},
		"neither":                  {"v1.1.0", "v1.1.0-dev.1"},
	})
	for tag, want := range map[string]string{
		"v1.0.0":       "the tag v1.0.0 is not on main: tag a commit of it",
		"v1.1.0":       "the tag v1.1.0 is not on main",
		"v1.1.0-dev.1": "the tag v1.1.0-dev.1 is not on main or program/componentization: tag a commit of it",
		"v2.0.0":       "this clone has not the tag v2.0.0: fetch every branch and tag",
	} {
		refused(t, want, "check-tag", tag)
	}
}

// Each other form is refused, before git is asked: below v1.0.0, a number
// with a leading zero or from 0, another suffix, a dry run's version.
func TestCheckTagRefusesAnotherForm(t *testing.T) {
	for _, tag := range []string{"", "1.0.0", "v1", "v1.0", "v1.0.0.0", "v0.9.0", "v0.1.0-dev.1",
		"v0.0.0-dryrun", "v01.0.0", "v1.00.0", "v1.0.0-dev", "v1.0.0-dev.0", "v1.0.0-dev.01",
		"v1.0.0-beta.1", "v1.0.0-dev.1.2", "v1.0.0+1", "v1.0.0 ", "v1.0.0\n", "V1.0.0",
		"release/v1.0.0"} {
		refused(t, "makes no release: give vX.Y.Z-dev.N", "check-tag", tag)
	}
}
