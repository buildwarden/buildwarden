package container

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// What the fake finch's `vm status` gives, beside the three states finch
// prints: a word finch does not print, a failure and no answer.
const (
	vmUnknown = "Wobbly"
	vmFails   = "fail"
	vmHangs   = "hang"
)

// How the fake finch's `vm start` goes.
const (
	// startUp starts the VM: vm status says Running after it.
	startUp = "up"
	// startStays exits 0 and leaves the VM stopped.
	startStays = "stays"
	// startFails exits 1 with an error, leaving the VM stopped.
	startFails = "fails"
)

// fakeFinch is a finch, a POSIX shell script, whose VM's state is a fixture
// file: `vm status` prints it (or fails, or hangs), `vm start` acts as
// start says, and every call is logged.
type fakeFinch struct {
	t          *testing.T
	state, log string
}

// writeFinch writes a fake finch into dir whose VM is in state, and whose
// `vm start` goes as start says. Any call but vm status and vm start, finch
// version among them, is logged and exits 2.
func writeFinch(t *testing.T, dir, state, start string) *fakeFinch {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake finch is a POSIX shell script")
	}
	f := &fakeFinch{t: t, state: filepath.Join(t.TempDir(), "state"),
		log: filepath.Join(t.TempDir(), "calls")}
	f.set(state)
	startBody := map[string]string{
		startUp: "echo 'INFO[0000] Starting existing Finch virtual machine...'\n" +
			"echo " + vmRunning + " > '" + f.state + "'",
		startStays: "exit 0",
		startFails: "echo 'FATA[0001] failed to start VM' >&2\nexit 1",
	}[start]
	writeScript(t, filepath.Join(dir, "finch"), `#!/bin/sh
echo "$*" >> '`+f.log+`'
case "$*" in
"vm status")
	s=$(cat '`+f.state+`')
	case "$s" in
	`+vmFails+`) echo 'FATA[0000] lima: instance "finch" is broken' >&2; exit 1 ;;
	`+vmHangs+`) /bin/sleep 30 ;;
	*) echo "$s" ;;
	esac ;;
"vm start")
	`+startBody+` ;;
*) exit 2 ;;
esac
`)
	return f
}

// set puts the fake's VM in state.
func (f *fakeFinch) set(state string) {
	f.t.Helper()
	if err := os.WriteFile(f.state, []byte(state+"\n"), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// calls are the fake's calls so far, one per line. finch's version query,
// which starts a stopped VM on macOS, is never among them where finch has
// a VM (Decision 1).
func (f *fakeFinch) calls() string {
	f.t.Helper()
	b, _ := os.ReadFile(f.log)
	if strings.Contains(string(b), "version") {
		f.t.Errorf("finch was asked its version:\n%s", b)
	}
	return string(b)
}

// wantCalls checks the fake's calls.
func (f *fakeFinch) wantCalls(want string) {
	f.t.Helper()
	if got := f.calls(); got != want {
		f.t.Errorf("finch ran %q, want %q", got, want)
	}
}

// withFinchVM makes finch a runtime with a VM, as on macOS and Windows, or
// without one, as on Linux, for one test.
func withFinchVM(t *testing.T, has bool) {
	t.Helper()
	old := finchHasVM
	finchHasVM = has
	t.Cleanup(func() { finchHasVM = old })
}

// installFinch puts a fake finch, with a VM, on a PATH of its own, beside
// a fake of each runtime in others giving its reply, with no runtime
// named.
func installFinch(t *testing.T, state, start string, others map[string]reply) *fakeFinch {
	t.Helper()
	withFinchVM(t, true)
	dir := t.TempDir()
	f := writeFinch(t, dir, state, start)
	for name, r := range others {
		writeRuntime(t, dir, name, r)
	}
	onlyOnPath(t, dir)
	t.Setenv("WARDEN_CTR_CLI", "")
	t.Setenv("WARDEN_IMAGE", "")
	return f
}
