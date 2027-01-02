package main

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
)

// releaseBranch is the branch a tag must be on, a pre-release's too.
const releaseBranch = "main"

// tagForm is a tag that releases a driver: v and a version from 1.0.0 on, with
// nothing after it or with -dev.N or -rc.N, N from 1.
var tagForm = regexp.MustCompile(
	`^v([1-9][0-9]*\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)(?:-(?:dev|rc)\.[1-9][0-9]*)?)$`)

// parseTag is the version that tag releases.
func parseTag(tag string) (string, error) {
	m := tagForm.FindStringSubmatch(tag)
	if m == nil {
		return "", fmt.Errorf("the tag %q makes no release: give vX.Y.Z-dev.N or "+
			"vX.Y.Z-rc.N, N from 1, or vX.Y.Z, from v1.0.0 on, on %s", tag,
			releaseBranch)
	}
	return m[1], nil
}

// runCheckTag refuses a tag of no release's form and one whose commit is not
// on the release branch, as the clone in the working directory has it from origin.
func runCheckTag(args []string, stdout io.Writer) error {
	rest, err := parse(noFlags(), args, 1, 1)
	if err != nil {
		return err
	}
	tag := rest[0]
	version, err := parseTag(tag)
	if err != nil {
		return err
	}
	// In full, so that no branch of the tag's name, and no tag of the
	// branch's, is read in place of it.
	commit := "refs/tags/" + tag + "^{commit}"
	if err := has(commit, "the tag "+tag); err != nil {
		return err
	}
	remote := "refs/remotes/origin/" + releaseBranch
	if err := has(remote, "the branch "+releaseBranch+" of origin"); err != nil {
		return err
	}
	if err := git("merge-base", "--is-ancestor", commit, remote); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return fmt.Errorf("the tag %s is not on %s: tag a commit of it", tag,
				releaseBranch)
		}
		return err
	}
	fmt.Fprintln(stdout, version)
	return nil
}

// has refuses a clone that has not the ref, which it calls what.
func has(ref, what string) error {
	if err := git("rev-parse", "--quiet", "--verify", ref); err != nil {
		return fmt.Errorf("this clone has not %s: fetch every branch and tag: %w",
			what, err)
	}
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
