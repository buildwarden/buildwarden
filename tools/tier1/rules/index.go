package rules

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/buildwarden/buildwarden/tools/tier1/report"
)

// Dir is where the standards live, relative to the repo root.
const Dir = "docs/development"

// Rule is one rule header with its metadata lines.
type Rule struct {
	ID        string          `json:"id"`
	Title     string          `json:"title"`
	Severity  report.Severity `json:"severity"`
	Check     string          `json:"check"`
	Automated bool            `json:"automated"`
	File      string          `json:"file"`
	Line      int             `json:"line"`
}

// Index is the extracted rule index.
type Index struct {
	Rules []Rule
	// Problems are headers whose Severity or Check line is missing or invalid.
	Problems []report.Finding
}

// Severity is the rule's severity, or MUST for an ID the index lacks, so an
// unknown rule never silently stops blocking.
func (ix *Index) Severity(id string) report.Severity {
	for _, r := range ix.Rules {
		if r.ID == id && r.Severity != "" {
			return r.Severity
		}
	}
	return report.Must
}

var (
	headerRe = regexp.MustCompile(`^### ([A-Z]+-\d{2}) — (.+)$`)
	sevRe    = regexp.MustCompile(`^\*\*Severity:\*\*\s*(.*)$`)
	checkRe  = regexp.MustCompile(`^\*\*Check:\*\*\s*(.*)$`)
	qualRe   = regexp.MustCompile(`\s*\([^)]*\)$`)
)

// Load parses every docs/development/*.md under root except README.md, whose
// GLOBAL-08 header is the format example.
func Load(root string) (*Index, error) {
	files, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(Dir), "*.md"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	ix := &Index{}
	for _, f := range files {
		if filepath.Base(f) == "README.md" {
			continue
		}
		text, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		ix.parse(path.Join(Dir, filepath.Base(f)), string(text))
	}
	return ix, nil
}

func (ix *Index) parse(file, text string) {
	var cur *Rule
	finish := func() {
		if cur != nil {
			ix.validate(*cur)
			ix.Rules = append(ix.Rules, *cur)
		}
		cur = nil
	}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if m := headerRe.FindStringSubmatch(line); m != nil {
			finish()
			cur = &Rule{ID: m[1], Title: m[2], File: file, Line: i + 1}
			continue
		}
		if cur == nil {
			continue
		}
		if strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "### ") {
			finish()
		} else if m := sevRe.FindStringSubmatch(line); m != nil && cur.Severity == "" {
			cur.Severity = report.Severity(strings.TrimSpace(m[1]))
		} else if m := checkRe.FindStringSubmatch(line); m != nil && cur.Check == "" {
			cur.Check = strings.TrimSpace(m[1])
			cur.Automated = strings.Contains(cur.Check, "automated")
		}
	}
	finish()
}

func (ix *Index) validate(r Rule) {
	bad := func(format string, a ...any) {
		ix.Problems = append(ix.Problems, report.Finding{Rule: "LINT-01",
			Severity: report.Must, File: r.File, Line: r.Line, Check: "rule-index",
			Message: r.ID + ": " + fmt.Sprintf(format, a...)})
	}
	switch r.Severity {
	case report.Must, report.MustReview, report.Should:
	case "":
		bad("no **Severity:** line")
	default:
		bad("severity %q is not MUST, MUST-review or SHOULD", r.Severity)
	}
	if r.Check == "" {
		bad("no **Check:** line")
		return
	}
	for _, part := range strings.Split(r.Check, "+") {
		p := qualRe.ReplaceAllString(strings.TrimSpace(part), "")
		if p != "automated" && p != "agent-judgment" {
			bad("check %q: %q is not automated or agent-judgment", r.Check, p)
		}
	}
}
