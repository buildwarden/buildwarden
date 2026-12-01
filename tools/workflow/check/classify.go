package check

import (
	"fmt"
	"regexp"
	"strings"
)

// workflowsDir holds the CI workflows. Only their jobs that run the rule
// enforcement, and the needs: entries that name those jobs, are guarded; the
// rest is ordinary code (workflowGuardChanged).
const workflowsDir = ".github/workflows/"

// pathKind says what a sync's guard makes of a resolution path.
type pathKind int

const (
	ordinary  pathKind = iota
	rulePath           // a rule or its enforcement
	machinery          // the loop's own machinery
)

// classifier is the classification of one repository's paths that a program
// sync's resolution is held to (GuardedResolution): its profile's rules
// keys.
type classifier struct {
	// paths and machinery are path prefixes; a prefix that names a file
	// matches that file only.
	paths, machinery []string
	// runs matches a CI step that runs the rule enforcement; nil, none does.
	runs *regexp.Regexp
	// profile is the profile file's path, which is always a rule path.
	profile string
}

// newClassifier builds the classification from a profile's rules keys. A
// rule_jobs that does not compile is an error naming the file.
func newClassifier(name, profilePath string, r ProfileRules) (classifier, error) {
	k := classifier{paths: r.Paths, machinery: r.Machinery, profile: profilePath}
	if r.RuleJobs != "" {
		re, err := regexp.Compile(r.RuleJobs)
		if err != nil {
			return k, fmt.Errorf("profile file %s: rules.rule_jobs: %v", name, err)
		}
		k.runs = re
	}
	return k, nil
}

// kindOf classifies a path. A workflow file is ordinary here; whether its
// change touches a rule-running job decides (workflowGuardChanged).
func (k classifier) kindOf(p string) pathKind {
	switch {
	case k.profile != "" && p == k.profile, underAny(p, k.paths):
		return rulePath
	case underAny(p, k.machinery):
		return machinery
	}
	return ordinary
}

// underAny reports whether p is one of the prefixes or under one that ends
// in a slash.
func underAny(p string, prefixes []string) bool {
	for _, pre := range prefixes {
		if p == pre || (strings.HasSuffix(pre, "/") && strings.HasPrefix(p, pre)) {
			return true
		}
	}
	return false
}
