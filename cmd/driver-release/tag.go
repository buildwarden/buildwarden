package main

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
)

// The branches a tag may be on. A pre-release may be on either: a driver runs this
// at its kit pin, which stays the same while its repository moves from the
// program's branch to main, and it releases from both.
var (
	releaseBranches    = []string{"main"}
	preReleaseBranches = []string{"main", "program/componentization"}
)

// tagForm is a tag that releases a driver: v and a version from 1.0.0 on, with
// nothing after it or with -dev.N or -rc.N, N from 1.
var tagForm = regexp.MustCompile(
	`^v([1-9][0-9]*\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)(-(?:dev|rc)\.[1-9][0-9]*)?)$`)

// parseTag is the version that tag releases and the branches its commit must be
// on one of.
func parseTag(tag string) (version string, branches []string, err error) {
	m := tagForm.FindStringSubmatch(tag)
	switch {
	case m == nil:
		return "", nil, fmt.Errorf("the tag %q makes no release: give vX.Y.Z-dev.N or "+
			"vX.Y.Z-rc.N, N from 1, on %s, or vX.Y.Z on %s, from v1.0.0 on", tag,
			strings.Join(preReleaseBranches, " or "),
			strings.Join(releaseBranches, " or "))
	case m[2] != "":
		return m[1], preReleaseBranches, nil
	}
	return m[1], releaseBranches, nil
}

// runCheckTag refuses a tag of no release's form and one whose commit is not
// on a branch of that form's, as the clone in the working directory has them from
// origin.
func runCheckTag(args []string, stdout io.Writer) error {
	rest, err := parse(noFlags(), args, 1, 1)
	if err != nil {
		return err
	}
	tag := rest[0]
	version, branches, err := parseTag(tag)
	if err != nil {
		return err
	}
	// In full, so that no branch of the tag's name, and no tag of the
	// branch's, is read in place of it.
	commit := "refs/tags/" + tag + "^{commit}"
	if err := has(commit, "the tag "+tag); err != nil {
		return err
	}
	// One branch that has the commit is enough. One that this clone has not
	// refuses the tag only when no other has it.
	var missing error
	for _, branch := range branches {
		remote := "refs/remotes/origin/" + branch
		if err := has(remote, "the branch "+branch+" of origin"); err != nil {
			missing = errors.Join(missing, err)
			continue
		}
		err := git("merge-base", "--is-ancestor", commit, remote)
		if err == nil {
			fmt.Fprintln(stdout, version)
			return nil
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return err
		}
	}
	if missing != nil {
		return missing
	}
	return fmt.Errorf("the tag %s is not on %s: tag a commit of it", tag,
		strings.Join(branches, " or "))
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
