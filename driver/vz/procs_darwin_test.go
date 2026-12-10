//go:build darwin

package vz

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
)

// sleeper starts a copy of /bin/sleep at path, which the test kills at its
// end if reap did not, and returns it as the Mac's process table has it.
func sleeper(t *testing.T, path string) (*exec.Cmd, process) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := driver.CopyFile("/bin/sleep", path); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o700); err != nil {
		t.Fatal(err)
	}
	// An ad-hoc signature, as the driver gives the relay's copy: a copied
	// system binary keeps none that is valid for it on Apple Silicon.
	_ = exec.Command("codesign", "--force", "--sign", "-", path).Run()
	cmd := exec.Command(path, "600")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	started, found, err := processStarted(cmd.Process.Pid)
	if err != nil || !found {
		t.Fatalf("the child is not in the process table: %v, %v", found, err)
	}
	exe, err := processExecutable(cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	return cmd, process{PID: cmd.Process.Pid, Started: started, Executable: exe}
}

// On the Mac's own process table: this process is found with its
// executable, and a process that does not exist is not.
func TestHostProcesses(t *testing.T) {
	self, err := hostProcesses.self()
	if err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	if self.PID != os.Getpid() || self.Started == "" ||
		filepath.Base(self.Executable) != filepath.Base(exe) {
		t.Errorf("this process is %+v, the test binary %s", self, exe)
	}
	cmd := exec.Command("/usr/bin/true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if _, found, err := processStarted(cmd.Process.Pid); found || err != nil {
		t.Errorf("an exited process is found: %v, %v", found, err)
	}
}

// reap on live processes: a surviving run process is killed on the
// three-way match, and the relay by the path of the build's own copy; a
// process whose recorded start time differs is left alone.
func TestReapLiveProcesses(t *testing.T) {
	bin := t.TempDir()
	runCmd, run := sleeper(t, filepath.Join(bin, "warden-driver-vz"))
	_, other := sleeper(t, filepath.Join(bin, "warden-driver-other"))
	root, workDir, stateFile := deadBuild(t, run)
	relayCmd, _ := sleeper(t, filepath.Join(workDir, relayName(reapID)))

	var log bytes.Buffer
	removed, err := reapBuild(&hostProcesses, &log, reapID, stateFile)
	if err != nil || removed != 3 {
		t.Fatalf("reap removed %d, %v, want the driver, the relay and the work "+
			"directory in %s\n%s", removed, err, root, log.String())
	}
	for name, cmd := range map[string]*exec.Cmd{"driver": runCmd, "relay": relayCmd} {
		if err := cmd.Wait(); err == nil {
			t.Errorf("the %s was not killed", name)
		}
	}
	if _, err := os.Stat(workDir); !os.IsNotExist(err) {
		t.Errorf("the work directory is left: %v", err)
	}
	if again, err := reapBuild(&hostProcesses, &log, reapID, stateFile); err != nil ||
		again != 0 {
		t.Errorf("a second reap removed %d, %v", again, err)
	}

	// The ID alive with another start time is not the build's.
	stale := other
	stale.Started = "1.000000"
	_, _, stateFile = deadBuild(t, stale)
	if removed, err := reapBuild(&hostProcesses, &log, reapID, stateFile); err != nil ||
		removed != 1 {
		t.Errorf("reap removed %d, %v, want the work directory alone", removed, err)
	}
	if _, found, _ := processStarted(other.PID); !found {
		t.Error("a process that only shares the recorded ID was killed")
	}
}
