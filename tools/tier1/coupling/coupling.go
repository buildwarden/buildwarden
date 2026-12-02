// Package coupling holds tier 1's file-level checks: each compares the paths
// a diff changed with other paths it should have changed with (LINT-02).
package coupling

import (
	"fmt"

	"github.com/buildwarden/buildwarden/tools/tier1/diff"
	"github.com/buildwarden/buildwarden/tools/tier1/report"
	"github.com/buildwarden/buildwarden/tools/tier1/rules"
)

// Checker runs the coupling checks over one diff.
type Checker struct {
	Diff  *diff.Diff
	Cfg   *rules.Config
	Index *rules.Index
	// WholeTree also runs the checks of invariants that hold over the whole
	// tree (the specs/ layout) when the diff does not touch them: `tier1
	// -all`, for an audit of HEAD rather than of a change.
	WholeTree bool
	changed   []string // the paths() cache
}

func (c *Checker) finding(rule, check, file, format string, a ...any) report.Finding {
	return report.Finding{Rule: rule, Severity: c.Index.Severity(rule), File: file,
		Check: check, Message: fmt.Sprintf(format, a...)}
}
