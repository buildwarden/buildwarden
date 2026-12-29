package main

import (
	"runtime"
	"testing"
)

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
