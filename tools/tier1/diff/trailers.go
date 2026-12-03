package diff

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/buildwarden/buildwarden/tools/tier1/report"
)

// Allow is one Tier1-Allow trailer: findings against Rule on paths matching
// Glob are suppressed, and Reason is printed with them (LINT-05).
type Allow struct {
	Rule, Glob, Reason, Commit string
}

var (
	trailerRe = regexp.MustCompile(`^Tier1-Allow:\s*(.*)$`)
	allowRe   = regexp.MustCompile(`^([A-Z]+-\d{2})\s+(\S+):(.*)$`)
)

// trailers parses the Tier1-Allow trailers of one commit's message: the
// allows, and a suppression finding for each trailer that has no reason or
// is not in the "<RULE-ID> <path-glob>: <reason>" form (LINT-05).
func trailers(sha, body string) ([]Allow, []report.Finding) {
	var allows []Allow
	var bad []report.Finding
	for _, line := range strings.Split(body, "\n") {
		m := trailerRe.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		a := allowRe.FindStringSubmatch(m[1])
		if a == nil || strings.TrimSpace(a[3]) == "" {
			msg := fmt.Sprintf("commit %.12s: Tier1-Allow %q needs the form "+
				"\"<RULE-ID> <path-glob>: <reason>\" with a reason", sha, m[1])
			bad = append(bad, report.Finding{Rule: "LINT-05", Severity: report.Must,
				Check: "suppression", Message: msg})
			continue
		}
		allows = append(allows, Allow{Rule: a[1], Glob: a[2],
			Reason: strings.TrimSpace(a[3]), Commit: sha})
	}
	return allows, bad
}
