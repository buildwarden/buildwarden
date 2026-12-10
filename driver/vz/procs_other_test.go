//go:build !darwin

package vz

import (
	"bytes"
	"os"
	"testing"
)

// Off macOS, where no vz build runs, a state file that names a process is
// never reported as reaped: reap exits 1 and leaves the work directory.
func TestReapOffMacOSLooksNothingUp(t *testing.T) {
	_, workDir, stateFile := deadBuild(t, process{PID: os.Getpid(), Started: "1",
		Executable: "/opt/warden/warden-driver-vz"})
	removed, err := reapBuild(&hostProcesses, &bytes.Buffer{}, reapID, stateFile)
	wantFixable(t, err, "looks up processes on macOS only")
	if removed != 0 {
		t.Errorf("removed %d", removed)
	}
	if _, err := os.Stat(workDir); err != nil {
		t.Errorf("the work directory was removed: %v", err)
	}
}
