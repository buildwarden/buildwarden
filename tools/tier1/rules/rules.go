// Package rules extracts the rule index from docs/development/ (LINT-01),
// loads rules.yaml, and self-checks that every automated-tagged rule is
// mapped to one tier (LINT-02).
package rules

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/buildwarden/buildwarden/tools/tier1/report"
)

// Mapping is one rules.yaml entry. Exactly one field is set.
type Mapping struct {
	Check    []string `yaml:"check"`
	Owner    string   `yaml:"owner"`
	FollowUp string   `yaml:"follow-up"`
}

// Seam is a versioned seam with a contract document (GLOBAL-08).
type Seam struct {
	Name     string   `yaml:"name"`
	Code     []string `yaml:"code"`
	Contract string   `yaml:"contract"`
}

// SchemaDoc is RELAY-05's specs/ layout: under Root, each
// <dir>/v<N>.schema.json has a v<N>.md beside it. ProseOnly names the
// directories that hold documents only.
type SchemaDoc struct {
	Root      string   `yaml:"root"`
	ProseOnly []string `yaml:"prose_only"`
}

// Config is rules.yaml.
type Config struct {
	Rules     map[string]Mapping `yaml:"rules"`
	Bootstrap struct {
		Doc     string   `yaml:"doc"`
		Surface []string `yaml:"surface"`
	} `yaml:"bootstrap"`
	SchemaDoc SchemaDoc `yaml:"schema_doc"`
	Seams     []Seam    `yaml:"seams"`
	Surface   struct {
		Dir  string   `yaml:"dir"`
		Docs []string `yaml:"docs"`
	} `yaml:"surface"`
	// DesignTolerate is not tier 1's: wf reads the key from rules.yaml, which
	// its profile names as rules.index (FLOW-12). It is declared only so that
	// the strict parse accepts it, and goes when tools/workflow does.
	DesignTolerate map[string][]string `yaml:"design_tolerate"`
}

// ParseConfig parses rules.yaml, rejecting unknown keys so a typo is not a
// silently empty check.
func ParseConfig(data []byte) (*Config, error) {
	var c Config
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("rules.yaml: %w", err)
	}
	return &c, nil
}

// Checks are the tier-1 check IDs a rules.yaml check entry may name.
var Checks = []string{
	"rule-index", "bootstrap-surface", "schema-doc", "seam-contract",
	"surface-docs", "surface-removed", "ledger-single-writer", "relay-diskless",
	"executor-no-cgo", "large-literal", "exported-doc", "gofmt-touched",
	"error-wrap", "tests-with-change",
}

// file is rules.yaml's path, relative to the repo root.
const file = "tools/tier1/rules.yaml"

// SelfCheck is the rule-index check: the index's own problems, every
// automated rule mapped, every mapping naming a live rule, exactly one tier
// and only tier-1 check IDs (LINT-01, LINT-02).
func SelfCheck(ix *Index, c *Config) []report.Finding {
	out := append([]report.Finding(nil), ix.Problems...)
	f := func(rule, format string, a ...any) {
		out = append(out, report.Finding{Rule: "LINT-02",
			Severity: ix.Severity("LINT-02"), File: file, Check: "rule-index",
			Message: rule + ": " + fmt.Sprintf(format, a...)})
	}
	live := map[string]bool{}
	for _, r := range ix.Rules {
		live[r.ID] = true
		if _, ok := c.Rules[r.ID]; r.Automated && !ok {
			f(r.ID, "automated-tagged in %s but not mapped in rules.yaml", r.File)
		}
	}
	ids := make([]string, 0, len(c.Rules))
	for id := range c.Rules {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		r := c.Rules[id]
		if !live[id] {
			f(id, "mapped in rules.yaml but no such rule in %s", Dir)
		}
		n := 0
		for _, set := range []bool{len(r.Check) > 0, r.Owner != "", r.FollowUp != ""} {
			if set {
				n++
			}
		}
		if n != 1 {
			f(id, "needs exactly one of check, owner or follow-up")
		}
		for _, ch := range r.Check {
			if !slices.Contains(Checks, ch) {
				f(id, "unknown check %q", ch)
			}
		}
	}
	return out
}
