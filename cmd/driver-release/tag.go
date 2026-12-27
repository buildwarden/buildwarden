package main

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
)

// The branches a release's tag is on: a pre-release's and a release's.
const (
	preReleaseBranch = "program/componentization"
	releaseBranch    = "main"
)

// tagForm is a tag that releases a driver: v and a version from 1.0.0 on, with
// nothing after it or with -dev.N or -rc.N, N from 1.
var tagForm = regexp.MustCompile(
	`^v([1-9][0-9]*\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)(-(?:dev|rc)\.[1-9][0-9]*)?)$`)

// parseTag is the version that tag releases and the branch its commit must be
// on.
func parseTag(tag string) (version, branch string, err error) {
	m := tagForm.FindStringSubmatch(tag)
	switch {
	case m == nil:
		return "", "", fmt.Errorf("the tag %q makes no release: give vX.Y.Z-dev.N or "+
			"vX.Y.Z-rc.N, N from 1, on %s, or vX.Y.Z on %s, from v1.0.0 on", tag,
			preReleaseBranch, releaseBranch)
	case m[2] != "":
		return m[1], preReleaseBranch, nil
	}
	return m[1], releaseBranch, nil
}

// runCheckTag refuses a tag of no release's form and one whose commit is not
// on its branch, as the clone in the working directory has it from origin.
func runCheckTag(args []string, stdout io.Writer) error {
	rest, err := parse(noFlags(), args, 1, 1)
	if err != nil {
		return err
	}
	tag := rest[0]
	version, branch, err := parseTag(tag)
	if err != nil {
		return err
	}
	// In full, so that no branch of the tag's name, and no tag of the
	// branch's, is read in place of it.
	commit, remote := "refs/tags/"+tag+"^{commit}", "refs/remotes/origin/"+branch
	for ref, what := range map[string]string{commit: "the tag " + tag,
		remote: "the branch " + branch + " of origin"} {
		if err := git("rev-parse", "--quiet", "--verify", ref); err != nil {
			return fmt.Errorf("this clone has not %s: fetch every branch and tag: %w",
				what, err)
		}
	}
	err = git("merge-base", "--is-ancestor", commit, remote)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return fmt.Errorf("the tag %s is not on %s: tag a commit of it", tag, branch)
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, version)
	return nil
}

// git runs git in the working directory. Its error wraps git's exit and has
// what git said.
func git(args ...string) error {
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s: %w %s", strings.Join(args, " "), err,
			strings.TrimSpace(string(out)))
	}
	return nil
}
