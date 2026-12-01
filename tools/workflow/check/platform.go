package check

import (
	"go/build/constraint"
	"path"
	"runtime"
	"slices"
	"strings"
)

// PlatformGate is the profile file's platform_gate key: Command is run
// once more with GOOS=<os> for each of GOOS, the host's apart, whose
// build-tagged Go files the item's branch changes (FLOW-17).
type PlatformGate struct {
	GOOS    []string `yaml:"goos"`
	Command []string `yaml:"command"`
}

// unixOS are the systems the build tag unix stands for among those a
// profile is likely to list.
var unixOS = []string{"aix", "android", "darwin", "dragonfly", "freebsd", "illumos",
	"ios", "linux", "netbsd", "openbsd", "solaris"}

// platformGate runs the profile's platform gate (FLOW-17): a fix that
// touches another platform's files is linted for it here, not left to the
// agent that made it. A platform no changed file is tagged for adds no
// result.
func (c *checker) platformGate(g PlatformGate) {
	if len(g.GOOS) == 0 || len(g.Command) == 0 {
		return
	}
	const name = "platform gate (FLOW-17)"
	rev := "refs/heads/" + c.f.Branch
	files, err := c.git("diff", "--name-only", "--no-renames", "--diff-filter=d",
		c.trunk()+"..."+c.f.Branch)
	if err != nil {
		c.add(name, false, "%v", err)
		return
	}
	touched := map[string]bool{}
	for _, p := range strings.Fields(files) {
		if !strings.HasSuffix(p, ".go") {
			continue
		}
		text, err := c.git("show", rev+":"+p)
		if err != nil {
			c.add(name, false, "%v", err)
			return
		}
		for _, goos := range taggedFor(p, text, g.GOOS) {
			touched[goos] = true
		}
	}
	for _, goos := range g.GOOS {
		if touched[goos] && goos != runtime.GOOS {
			c.command(g.Command, "GOOS="+goos)
		}
	}
}

// taggedFor returns which of the systems in list a Go file is build-tagged
// for: by its name's _<os> suffix, or by a //go:build line that names a
// system and can hold on that one. A file with neither is every
// platform's, which the fast gate covers on the host, and returns none.
func taggedFor(name, text string, list []string) []string {
	if goos := nameOS(name, list); goos != "" {
		return []string{goos}
	}
	expr := buildLine(text)
	if expr == nil {
		return nil
	}
	var out []string
	for _, goos := range list {
		named := false
		eval := func(other bool) bool {
			return expr.Eval(func(tag string) bool {
				switch {
				case tag == "unix":
					named = true
					return slices.Contains(unixOS, goos)
				case slices.Contains(list, tag) || slices.Contains(unixOS, tag):
					named = true
					return tag == goos
				}
				return other
			})
		}
		// A tag that is not a system (an architecture, cgo) may be either.
		if (eval(true) || eval(false)) && named {
			out = append(out, goos)
		}
	}
	return out
}

// nameOS is the system a Go file's name restricts it to, as go build reads
// it: x_<os>.go, x_<os>_<arch>.go, and either before _test.
func nameOS(name string, list []string) string {
	base := strings.TrimSuffix(strings.TrimSuffix(path.Base(name), ".go"), "_test")
	parts := strings.Split(base, "_")
	for _, i := range []int{len(parts) - 1, len(parts) - 2} {
		if i >= 1 && slices.Contains(list, parts[i]) {
			return parts[i]
		}
	}
	return ""
}

// buildLine is the file's //go:build constraint, nil when it has none. The
// line stands before the package clause.
func buildLine(text string) constraint.Expr {
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "package ") {
			return nil
		}
		if constraint.IsGoBuild(line) {
			expr, err := constraint.Parse(line)
			if err != nil {
				return nil
			}
			return expr
		}
	}
	return nil
}
