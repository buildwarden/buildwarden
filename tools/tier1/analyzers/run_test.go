package analyzers

import (
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/tools/tier1/diff"
	"github.com/buildwarden/buildwarden/tools/tier1/internal/gittest"
	"github.com/buildwarden/buildwarden/tools/tier1/report"
)

// TestRun drives the runner over a scratch module: only changed packages under
// a check's scope are analyzed, and findings carry repo-relative paths.
func TestRun(t *testing.T) {
	r := gittest.New(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n",
		"cmd/warden-io/a.go": "package main\n", "other/a.go": "package other\n"})
	literal := "\n\nconst f = \"" + strings.Repeat("x", 5000) + "\"\n"
	r.Commit("change", map[string]string{
		"cmd/warden-io/a.go":      "package main" + literal,
		"cmd/warden-io/a_test.go": "package main" + strings.Replace(literal, "const f", "const g", 1),
		"other/a.go":              "package other" + literal,
	})
	d, err := diff.Load(r.Dir, "origin/main")
	if err != nil {
		t.Fatal(err)
	}
	got, err := Run(d, func(string) report.Severity { return report.Must })
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].File != "cmd/warden-io/a.go" || got[0].Line != 3 ||
		got[0].Rule != "EXEC-05" {
		t.Errorf("findings %+v, want one EXEC-05 at cmd/warden-io/a.go:3", got)
	}
}
