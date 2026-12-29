package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// scriptIn is the input of a build of a script in the context dir, for a test of
// something else of the request.
func scriptIn(dir string) *buildInput {
	return &buildInput{contextDir: dir, script: filepath.Join(dir, "build.sh")}
}

// Every driver takes --timeout, and only one that runs virtual machines takes the
// flags of one.
func TestValidateFlagsForDriver(t *testing.T) {
	defer func() { flagBuild.cpus, flagBuild.keepVMs, flagBuild.timeout = 0, false, "" }()

	flagBuild.timeout = "10m"
	if err := flagBuild.checkFor(false); err != nil {
		t.Fatalf("--timeout must be accepted by every driver: %v", err)
	}
	flagBuild.cpus, flagBuild.keepVMs = 8, true
	if err := flagBuild.checkFor(false); err == nil ||
		!strings.Contains(err.Error(), "--cpus") {
		t.Fatalf("--cpus with a driver that runs containers: %v", err)
	}
	if err := flagBuild.checkFor(true); err != nil {
		t.Fatalf("--cpus and --keep-vms with a driver that runs VMs: %v", err)
	}
}

// Behaviour 2 and 3: a driver's flag is that driver's; another one refuses it as a
// flag it does not take, naming itself.
func TestADriversFlagIsItsOwn(t *testing.T) {
	dir := inDriverDir(t, "")
	putTestDriver(t, dir, "one", "vm:linux/"+runtime.GOARCH)
	useFake(t, kindVM)
	_, err := runWarden(t, "build", "--driver", "one", "--greeting", "hi")
	wantFixable(t, err, `unknown flag --greeting for driver "one"`,
		"see 'warden build --driver one --help' for the flags this driver takes")
	if _, err := runWarden(t, "build", "--driver", "fake", "--greeting", "hi",
		"--help"); err != nil {
		t.Fatal(err)
	}
	if got := driverFlags.argsFor("run"); len(got) != 1 || got[0] != "--greeting=hi" {
		t.Errorf("the fake's args = %q, want [--greeting=hi]", got)
	}
}

// namedChoice is the choice of the driver sd, named.
func namedChoice(sd *selectedDriver) *driverChoice {
	return &driverChoice{named: true, driverSource: sourceFlag,
		candidates: []driverCandidate{{Name: sd.name(), State: candidateSelected}}, sd: sd}
}
