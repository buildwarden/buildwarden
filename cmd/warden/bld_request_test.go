package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Every driver takes --timeout, and only one that runs virtual machines takes the
// flags of one.
func TestValidateFlagsForDriver(t *testing.T) {
	f := unflagged()
	f.timeout = "10m"
	if err := f.checkFor(false); err != nil {
		t.Fatalf("--timeout must be accepted by every driver: %v", err)
	}
	f.cpus, f.keepVMs = 8, true
	if err := f.checkFor(false); err == nil ||
		!strings.Contains(err.Error(), "--cpus") {
		t.Fatalf("--cpus with a driver that runs containers: %v", err)
	}
	if err := f.checkFor(true); err != nil {
		t.Fatalf("--cpus and --keep-vms with a driver that runs VMs: %v", err)
	}
}

// unflagged is a line that gave no flag.
func unflagged() *buildFlags {
	return &buildFlags{changed: func(string) bool { return false }}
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
