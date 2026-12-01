package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRoundsReadsDoneItems runs wf rounds on a checkout with one open item
// and one in queue/done/, and expects both listed, only the done one in the
// totals, and nothing written.
func TestRoundsReadsDoneItems(t *testing.T) {
	dir := stateDir(t, "")
	if err := os.MkdirAll(filepath.Join(dir, "queue", "done"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"queue/open.yaml": "feature: open\nstatus: in_progress\nsteps:\n" +
			"  - {id: f1-design, status: done}\n" +
			"  - {id: f1-design-r2, status: pending}\n" +
			"history:\n  - {event: 'back to design: a finding'}\n",
		"queue/done/shipped.yaml": "feature: shipped\nkind: process\nstatus: done\n" +
			"steps:\n  - {id: x1-design, status: done}\n" +
			"  - {id: x2-implement, status: done}\n" +
			"  - {id: x2-implement-r2, status: done}\n" +
			"history:\n  - {event: 'back to implement: x3-merge'}\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	line := "rounds: 1 done items, 3 steps (3.0 per item), 1 repeat steps, " +
		"1 returns (0 to design, 1 to implement)\n"
	out, err := wf(t, dir, "rounds")
	want := "item\tkind\tstatus\tsteps\trepeats\tto-design\tto-implement\n" +
		"shipped\tprocess\tdone\t3\t1\t0\t1\n" +
		"open\tfeature\tin_progress\t2\t1\t1\t0\n" + line
	if err != nil || out != want {
		t.Errorf("wf rounds = %v\n%s\nwant\n%s", err, out, want)
	}
	if out, err := wf(t, dir, "rounds", "-line"); err != nil || out != line {
		t.Errorf("wf rounds -line = %v, %q, want %q", err, out, line)
	}
	out, err = wf(t, dir, "rounds", "-top", "1")
	if err != nil || strings.Contains(out, "open\t") || !strings.HasSuffix(out, line) {
		t.Errorf("wf rounds -top 1 = %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "QUEUE.md")); !os.IsNotExist(err) {
		t.Errorf("wf rounds wrote QUEUE.md: %v", err)
	}
}
