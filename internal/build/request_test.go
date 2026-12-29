package build

import (
	"path/filepath"
	"strings"
	"testing"
)

// Every driver takes --timeout, and only one that runs virtual machines takes the
// flags of one.
func TestValidateFlagsForDriver(t *testing.T) {
	f := unflagged()
	f.Timeout = "10m"
	if err := f.CheckFor(false); err != nil {
		t.Fatalf("--timeout must be accepted by every driver: %v", err)
	}
	f.CPUs, f.KeepVMs = 8, true
	if err := f.CheckFor(false); err == nil ||
		!strings.Contains(err.Error(), "--cpus") {
		t.Fatalf("--cpus with a driver that runs containers: %v", err)
	}
	if err := f.CheckFor(true); err != nil {
		t.Fatalf("--cpus and --keep-vms with a driver that runs VMs: %v", err)
	}
}

// unflagged is a line that gave no flag.
func unflagged() *Flags {
	return &Flags{Changed: func(string) bool { return false }}
}

// scriptIn is the input of a build of a script in the context dir, for a test of
// something else of the request.
func scriptIn(dir string) *buildInput {
	return &buildInput{contextDir: dir, script: filepath.Join(dir, "build.sh")}
}

// buildProject is the input of a build in a context of its own.
func buildProject(t *testing.T) *buildInput {
	t.Helper()
	return scriptIn(t.TempDir())
}
