package coupling

import (
	"testing"

	"github.com/buildwarden/buildwarden/tools/tier1"
	"github.com/buildwarden/buildwarden/tools/tier1/diff"
	"github.com/buildwarden/buildwarden/tools/tier1/internal/gittest"
	"github.com/buildwarden/buildwarden/tools/tier1/report"
	"github.com/buildwarden/buildwarden/tools/tier1/rules"
)

var base = map[string]string{
	"README.md": "readme\n",
	"main.go":   "package main\n",
}

// checkerOn commits change, with msg as the commit message, on a branch off
// a fresh scratch repo holding files, and returns a Checker over the diff
// from main.
func checkerOn(t *testing.T, files map[string]string, msg string,
	change map[string]string,
) *Checker {
	t.Helper()
	r := gittest.New(t, files)
	r.Commit(msg, change)
	d, err := diff.Load(r.Dir, "origin/main")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := rules.ParseConfig(tier1.RulesYAML)
	if err != nil {
		t.Fatal(err)
	}
	ix := &rules.Index{Rules: []rules.Rule{
		{ID: "BOOT-07", Severity: report.MustReview},
		{ID: "EXEC-05", Severity: report.Should},
	}}
	return &Checker{Diff: d, Cfg: cfg, Index: ix}
}

// checker is checkerOn over base.
func checker(t *testing.T, change map[string]string) *Checker {
	t.Helper()
	return checkerOn(t, base, "change", change)
}
