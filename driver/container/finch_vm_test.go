package container

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
)

// What the fake finch's `vm status` gives, beside the three states finch
// prints: a word finch does not print, a failure and no answer.
const (
	vmUnknown = "Wobbly"
	vmFails   = "fail"
	vmHangs   = "hang"
	// vmHangsOnce hangs on the first `vm status` and says Stopped after.
	vmHangsOnce = "hang-once"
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

// fakeFinch is a finch, a POSIX shell script that runs only the shell's
// builtins and /bin/sleep (PATH holds the fakes alone), whose VM's state is
// a fixture file: `vm status` prints it (or fails, or hangs), `vm start`
// acts as start says, and every call is logged.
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
	read -r s < '`+f.state+`'
	case "$s" in
	`+vmFails+`) echo 'FATA[0000] lima: instance "finch" is broken' >&2; exit 1 ;;
	`+vmHangs+`) /bin/sleep 30 ;;
	`+vmHangsOnce+`) echo `+vmStopped+` > '`+f.state+`'; /bin/sleep 30 ;;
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

// finch's check where it has a VM is `finch vm status`, never its version
// query: its trimmed stdout is the state, and a failure, an unknown word
// or no answer in time is no state (Decision 1).
func TestFinchVMStateReadsVMStatus(t *testing.T) {
	for _, tc := range []struct {
		fixture, state, said string
		timedOut             bool
	}{
		{vmRunning, vmRunning, vmRunning, false},
		{vmStopped, vmStopped, vmStopped, false},
		{vmNonexistent, vmNonexistent, vmNonexistent, false},
		{vmUnknown, "", vmUnknown, false},
		{vmFails, "", `FATA[0000] lima: instance "finch" is broken`, false},
		{vmHangs, "", "", true},
	} {
		t.Run(tc.fixture, func(t *testing.T) {
			f := installFinch(t, tc.fixture, startUp, nil)
			timeout := 3 * time.Second
			if tc.timedOut {
				timeout = 200 * time.Millisecond
			}
			vm := finchVMState(timeout)
			if !vm.asked || vm.state != tc.state || vm.said != tc.said ||
				vm.timedOut != tc.timedOut {
				t.Errorf("finchVMState = %+v; want state %q, said %q, "+
					"timed out %v", vm, tc.state, tc.said, tc.timedOut)
			}
			f.wantCalls("vm status\n")
		})
	}
}

// Each state that is not Running has its message and fix, naming `finch
// vm status`, the state and, when a command read it and it is false,
// start_finch_vm and its file (Decision 5).
func TestFinchVMErrorsNameTheStateAndTheSetting(t *testing.T) {
	const off = "in /src/repo/warden.toml"
	stopped := finchVM{asked: true, state: vmStopped, said: vmStopped}
	for _, tc := range []struct {
		name     string
		err      error
		msg, fix string
	}{
		{"stopped, the setting false", finchVMError(stopped, off),
			"container runtime finch is installed but its VM is not running " +
				"(`finch vm status`: Stopped)",
			"start its VM: finch vm start; a build starts it itself when " +
				"[driver.container] start_finch_vm is true, and it is false " +
				"in /src/repo/warden.toml"},
		{"stopped, the setting not read", finchVMError(stopped, ""),
			"container runtime finch is installed but its VM is not running " +
				"(`finch vm status`: Stopped)",
			"start its VM: finch vm start"},
		{"nonexistent", finchVMError(finchVM{asked: true, state: vmNonexistent}, off),
			"container runtime finch is installed but has no VM " +
				"(`finch vm status`: Nonexistent)",
			"create it: finch vm init"},
		{"an unknown state", finchVMError(finchVM{asked: true, said: "Wobbly\x1b"}, off),
			"container runtime finch is installed but `finch vm status` failed: " +
				`"Wobbly\x1b"`,
			"check finch: finch vm status"},
		{"no answer", finchVMError(finchVM{asked: true, timedOut: true,
			waited: 10 * time.Second}, ""),
			"container runtime finch is installed but `finch vm status` failed: " +
				"no answer within 10 s",
			"check finch: finch vm status"},
		{"a start that failed", finchVMDidNotStart(" exit status 1"),
			"container runtime finch's VM did not start " +
				"(`finch vm start` exit status 1)",
			"start it by hand and see finch's error: finch vm start"},
		{"a start that left it stopped",
			finchVMDidNotStart(", then `finch vm status`: " + vmStateWord(stopped)),
			"container runtime finch's VM did not start (`finch vm start`, then " +
				"`finch vm status`: Stopped)",
			"start it by hand and see finch's error: finch vm start"},
		{"named by --runtime, stopped, the setting false",
			namedFinchVMError(cliFromFlag, stopped, off),
			"--runtime names the container runtime finch, which is installed but " +
				"its VM is not running (`finch vm status`: Stopped)",
			"start its VM: finch vm start; a build starts it itself when " +
				"[driver.container] start_finch_vm is true, and it is false " +
				"in /src/repo/warden.toml, or pass --runtime another runtime, " +
				"or leave it out"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var fe *driver.FixableError
			if !errors.As(tc.err, &fe) || fe.Msg != tc.msg || fe.Fix != tc.fix {
				t.Errorf("got %v\nwant %q\nfix  %q", tc.err, tc.msg, tc.fix)
			}
		})
	}
}

// captureBuildStderr makes run's standard error a buffer for one test.
func captureBuildStderr(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	old := buildStderr
	buildStderr = &b
	t.Cleanup(func() { buildStderr = old })
	return &b
}

// finchSettingFile is the project file's start_finch_vm line: "" for none,
// else "true" or "false".
func finchSettingFile(v string) string {
	if v == "" {
		return ""
	}
	return "[driver.container]\nstart_finch_vm = " + v + "\n"
}

// The start line, as run prints it for a setting from where.
func startLine(where string) string {
	return "[warden] finch's VM is stopped; starting it (finch vm start), as " +
		"[driver.container] start_finch_vm is true (" + where + ")\n"
}

// The probe makes no call to a named finch, whatever start_finch_vm says
// and whatever state its VM is in: its engine is asked at the build's first
// engine call (Decision 4, Decision 26).
func TestNamedFinchProbeAsksNothing(t *testing.T) {
	for _, setting := range []string{"", "true", "false"} {
		t.Run("start_finch_vm "+setting, func(t *testing.T) {
			f := installFinch(t, vmStopped, startUp, nil)
			r := newRuntimeTest(t)
			r.configure(finchSettingFile(setting))
			r.flag = "finch"
			if err := runtimeCommands[0].call(r); err != nil {
				t.Errorf("the probe = %v; want it to pass, finch not asked",
					err)
			}
			f.wantCalls("")
		})
	}
}

// The build's first engine call on a named finch asks its VM's state, and
// starts a stopped VM when start_finch_vm is true or unset, saying so and
// naming where the value came from; it asks the state again and goes on,
// or fails with the start hint. With the setting false, or a VM that does
// not exist or whose state is not known, it never starts it (Decision 4,
// Decision 8; GLOBAL-10).
func TestNamedFinchFirstEngineCall(t *testing.T) {
	for _, tc := range []struct {
		name, state, start, setting string
		calls, msg, fix             string
		started                     bool
	}{
		{name: "running", state: vmRunning, start: startUp, calls: "vm status\n"},
		{name: "stopped, unset", state: vmStopped, start: startUp,
			calls: "vm status\nvm start\nvm status\n", started: true},
		{name: "stopped, true in the file", state: vmStopped, start: startUp,
			setting: "true", calls: "vm status\nvm start\nvm status\n", started: true},
		{name: "stopped, the start fails", state: vmStopped, start: startFails,
			calls: "vm status\nvm start\n", started: true,
			msg: "container runtime finch's VM did not start " +
				"(`finch vm start` exit status 1)",
			fix: "start it by hand and see finch's error: finch vm start"},
		{name: "stopped, the start leaves it stopped", state: vmStopped,
			start: startStays, calls: "vm status\nvm start\nvm status\n",
			started: true,
			msg: "container runtime finch's VM did not start " +
				"(`finch vm start`, then `finch vm status`: Stopped)",
			fix: "start it by hand and see finch's error: finch vm start"},
		{name: "stopped, false in the file", state: vmStopped, start: startUp,
			setting: "false", calls: "vm status\n",
			msg: "container runtime finch is installed but its VM is not running " +
				"(`finch vm status`: Stopped)",
			fix: "start its VM: finch vm start; a build starts it itself when " +
				"[driver.container] start_finch_vm is true, and it is false " +
				"in <file>"},
		{name: "nonexistent", state: vmNonexistent, start: startUp,
			calls: "vm status\n",
			msg: "container runtime finch is installed but has no VM " +
				"(`finch vm status`: Nonexistent)",
			fix: "create it: finch vm init"},
		{name: "an unknown state", state: vmUnknown, start: startUp,
			calls: "vm status\n",
			msg: "container runtime finch is installed but `finch vm status` " +
				`failed: "Wobbly"`,
			fix: "check finch: finch vm status"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := installFinch(t, tc.state, tc.start, nil)
			out := captureBuildStderr(t)
			r := newRuntimeTest(t)
			r.configure(finchSettingFile(tc.setting))
			r.flag = "finch"
			set, err := r.settings(drivercmd.CmdRun)
			if err != nil {
				t.Fatal(err)
			}
			err = checkEngine(context.Background(), "finch", set, false)
			f.wantCalls(tc.calls)
			fix := strings.ReplaceAll(tc.fix, "<file>", r.file)
			wantFinchError(t, err, tc.msg, fix)
			wantStartLine(t, out.String(), tc.started, tc.setting, r.file)
		})
	}
}

// wantFinchError checks that err is nil when msg is "", else a fixable
// error with msg and fix.
func wantFinchError(t *testing.T, err error, msg, fix string) {
	t.Helper()
	if msg == "" {
		if err != nil {
			t.Errorf("got %v; want no error", err)
		}
		return
	}
	var fe *driver.FixableError
	if !errors.As(err, &fe) || fe.Msg != msg || fe.Fix != fix {
		t.Errorf("got %v\nwant %q\nfix  %q", err, msg, fix)
	}
}

// wantStartLine checks that out begins with the start line, naming the
// default or the file, when the VM was started, and is empty when not.
func wantStartLine(t *testing.T, out string, started bool, setting, file string) {
	t.Helper()
	if !started {
		if out != "" {
			t.Errorf("printed %q; want nothing, the VM not started", out)
		}
		return
	}
	where := "the default"
	if setting != "" {
		where = "in " + file
	}
	if !strings.HasPrefix(out, startLine(where)) {
		t.Errorf("printed %q; want it to start with %q", out, startLine(where))
	}
}

// A build with start_finch_vm false in its file, on a named finch whose VM
// is stopped, never runs vm start and fails at its first engine call, after
// the state file, with the error naming the setting and the file (Decision
// 4, Decision 26).
func TestNamedFinchSettingFalseFailsTheBuild(t *testing.T) {
	f := installFinch(t, vmStopped, startUp, nil)
	out := captureBuildStderr(t)
	r := newRuntimeTest(t)
	r.configure(finchSettingFile("false"))
	stateFile := filepath.Join(t.TempDir(), "x.state")
	_, err := drivercmd.Call(context.Background(), Driver(), drivercmd.CmdRun,
		&drivercmd.Request{Start: &driver.Start{Contract: 1, BuildID: "k3v9x2ab",
			Mode: driver.ModeBuild, GuestOS: "linux", TempDir: t.TempDir(),
			StateFile: stateFile, ConfigFile: r.file,
			Args: []string{"--runtime=finch"}},
			Streams: drivercmd.Streams{Stderr: out}},
		&exitHost{exits: make(chan string, 1)})
	wantFinchError(t, err, "container runtime finch is installed but its VM is "+
		"not running (`finch vm status`: Stopped)", "start its VM: finch vm start; "+
		"a build starts it itself when [driver.container] start_finch_vm is true, "+
		"and it is false in "+r.file)
	f.wantCalls("vm status\n")
	var st state
	if found, _ := drivercmd.LoadState(stateFile, &st); !found || st.Runtime != "finch" {
		t.Errorf("state %+v, found %v; want finch, written before the engine call",
			st, found)
	}
	if strings.Contains(out.String(), "starting it") {
		t.Errorf("printed the start line with the setting false:\n%s", out)
	}
}

// On Linux finch has no VM: its check is its version query, as before, it
// is never started, and start_finch_vm, false here, changes nothing (a2).
func TestLinuxFinchKeepsItsVersionQuery(t *testing.T) {
	for _, tc := range []struct {
		name string
		r    reply
		msg  string
	}{
		{"up", answers, ""},
		{"down", fails, "container runtime finch is installed but not running " +
			"(`finch version` failed)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withFinchVM(t, false)
			installRuntime(t, "finch", tc.r)
			out := captureBuildStderr(t)
			r := newRuntimeTest(t)
			r.configure(finchSettingFile("false"))
			r.flag = "finch"
			set, err := r.settings(drivercmd.CmdRun)
			if err != nil {
				t.Fatal(err)
			}
			err = checkEngine(context.Background(), "finch", set, false)
			wantFinchError(t, err, tc.msg, "start its VM: finch vm start "+
				"(or finch vm init the first time); warden doctor checks it")
			if out.Len() != 0 {
				t.Errorf("printed %q on Linux finch", out)
			}
		})
	}
}

// Detection with nothing named prefers a runtime that is up: with podman
// up, a stopped finch is passed over and not started (a5).
func TestDetectionPrefersARuntimeThatIsUp(t *testing.T) {
	f := installFinch(t, vmStopped, startUp, map[string]reply{"podman": answers})
	r := newRuntimeTest(t)
	set, err := r.settings(drivercmd.CmdRun)
	if err != nil {
		t.Fatal(err)
	}
	if rt, startVM, err := resolveBuildRuntime(set); rt != "podman" || startVM ||
		err != nil {
		t.Errorf("resolveBuildRuntime = %q, %v, %v; want podman, no start",
			rt, startVM, err)
	}
	f.wantCalls("vm status\n")
}

// With none up and finch's VM stopped, a build's detection chooses finch
// when start_finch_vm is true: the probe passes, and run starts the VM at
// its first engine call. With the setting false, the probe fails with
// detection's error, which names finch's state and the setting (Decision
// 7).
func TestDetectionChoosesAStoppedFinchOnlyToStartIt(t *testing.T) {
	t.Run("start_finch_vm unset", func(t *testing.T) {
		f := installFinch(t, vmStopped, startUp, map[string]reply{"podman": fails})
		out := captureBuildStderr(t)
		r := newRuntimeTest(t)
		if err := runtimeCommands[0].call(r); err != nil {
			t.Fatalf("the probe = %v; want it to pass", err)
		}
		set, err := r.settings(drivercmd.CmdRun)
		if err != nil {
			t.Fatal(err)
		}
		rt, startVM, err := resolveBuildRuntime(set)
		if rt != "finch" || !startVM || err != nil {
			t.Fatalf("resolveBuildRuntime = %q, %v, %v; want finch, its start "+
				"pending", rt, startVM, err)
		}
		f.wantCalls("vm status\nvm status\n")
		if err := checkEngine(context.Background(), rt, set, startVM); err != nil {
			t.Fatalf("checkEngine = %v; want the VM started", err)
		}
		f.wantCalls("vm status\nvm status\nvm status\nvm start\nvm status\n")
		wantStartLine(t, out.String(), true, "", "")
	})
	t.Run("start_finch_vm false", func(t *testing.T) {
		f := installFinch(t, vmStopped, startUp, map[string]reply{"podman": fails})
		r := newRuntimeTest(t)
		r.configure(finchSettingFile("false"))
		wantFinchError(t, runtimeCommands[0].call(r),
			"container runtime finch is installed but its VM is not running "+
				"(`finch vm status`: Stopped); also installed, not running: "+
				"podman",
			"start its VM: finch vm start; a build starts it itself when "+
				"[driver.container] start_finch_vm is true, and it is false in "+
				r.file)
		f.wantCalls("vm status\n")
	})
}

// clean, reap and attach detect without starting anything: a stopped finch
// with nothing else up is detection's error, whatever start_finch_vm says.
func TestCleanDoesNotStartFinch(t *testing.T) {
	for _, command := range runtimeCommands[2:] {
		t.Run(command.name, func(t *testing.T) {
			f := installFinch(t, vmStopped, startUp, nil)
			r := newRuntimeTest(t)
			r.configure(finchSettingFile("true"))
			wantFinchError(t, command.call(r), "container runtime finch is "+
				"installed but its VM is not running (`finch vm status`: Stopped)",
				"start its VM: finch vm start")
			f.wantCalls("vm status\n")
		})
	}
}

// doctorNote is doctor's line for a stopped finch VM, the setting from
// where.
func doctorNote(where string) string {
	return "finch's VM is stopped; a build starts it ([driver.container] " +
		"start_finch_vm is true, " + where + "); to start it now: finch vm start\n"
}

// Doctor never starts finch's VM. A stopped one, named or detected, is
// reported under its runtime line with the setting's name and the start
// hint, and does not block it while start_finch_vm is true; it blocks it
// with the setting false; a VM that does not exist blocks it either way
// (Decision 6, a3, a8).
func TestDoctorReportsAStoppedFinch(t *testing.T) {
	for _, named := range []bool{true, false} {
		for _, tc := range []struct {
			state, setting string
			out, msg, fix  string
		}{
			{state: vmStopped, out: "container runtime: finch\n" +
				doctorNote("the default")},
			{state: vmStopped, setting: "true", out: "container runtime: finch\n" +
				doctorNote("in <file>")},
			{state: vmStopped, setting: "false",
				msg: "its VM is not running (`finch vm status`: Stopped)",
				fix: "and it is false in <file>"},
			{state: vmNonexistent, msg: "has no VM (`finch vm status`: Nonexistent)",
				fix: "create it: finch vm init"},
		} {
			name := fmt.Sprintf("named %v, %s, start_finch_vm %q", named, tc.state,
				tc.setting)
			t.Run(name, func(t *testing.T) {
				doctorOnStoppedFinch(t, named, tc.state, tc.setting, tc.out,
					tc.msg, tc.fix)
			})
		}
	}
}

// doctorOnStoppedFinch runs doctor on a finch, named or not, whose VM is in
// state, with start_finch_vm set as setting says, and checks that it
// prints out, unblocked, when msg is "", else that it is blocked with an
// error holding msg and a fix holding fix; "<file>" stands for the
// project's config file in out and fix.
func doctorOnStoppedFinch(t *testing.T, named bool, state, setting, out, msg,
	fix string) {
	t.Helper()
	f := installFinch(t, state, startUp, nil)
	r := newRuntimeTest(t)
	r.configure(finchSettingFile(setting))
	if named {
		r.flag = "finch"
	}
	res, got, err := callContainer(t, drivercmd.CmdDoctor,
		&drivercmd.Request{Contract: 1, ConfigFile: r.file, Args: r.args()})
	f.wantCalls("vm status\n")
	out = strings.ReplaceAll(out, "<file>", r.file)
	fix = strings.ReplaceAll(fix, "<file>", r.file)
	if msg == "" {
		if err != nil || res.Blocked || got != out {
			t.Errorf("doctor = %v:\n%q\nwant unblocked:\n%q", err, got, out)
		}
		return
	}
	var fe *driver.FixableError
	if !errors.As(err, &fe) || !strings.Contains(fe.Msg, msg) ||
		!strings.Contains(fe.Fix, fix) || strings.Contains(got, "container runtime:") {
		t.Errorf("doctor = %v, printed %q; want blocked with %q, fix %q",
			err, got, msg, fix)
	}
}

// Doctor's re-ask, when detection finds none up, skips a finch whose state
// it knows: a stopped VM is not slow. It asks once more one whose query
// timed out.
func TestDoctorReasksFinchOnlyWhenItTimedOut(t *testing.T) {
	for _, tc := range []struct {
		state, calls, msg string
	}{
		{vmStopped, "vm status\n", "its VM is not running (`finch vm status`: Stopped)"},
		{vmHangs, "vm status\nvm status\n",
			"`finch vm status` failed: no answer within 0.3 s"},
	} {
		t.Run(tc.state, func(t *testing.T) {
			f := installFinch(t, tc.state, startUp, map[string]reply{"podman": fails})
			shortTimeouts(t, 200*time.Millisecond, 300*time.Millisecond)
			r := newRuntimeTest(t)
			r.configure(finchSettingFile("false"))
			_, _, err := callContainer(t, drivercmd.CmdDoctor, &drivercmd.Request{
				Contract: 1, ConfigFile: r.file, Args: r.args()})
			f.wantCalls(tc.calls)
			var fe *driver.FixableError
			if !errors.As(err, &fe) || !strings.Contains(fe.Msg, tc.msg) {
				t.Errorf("doctor = %v; want %q", err, tc.msg)
			}
		})
	}
}

// A finch whose 3 s query timed out and whose re-ask then says Stopped is
// one a build that names nothing skips, so doctor is blocked with the slow
// hint even with start_finch_vm true, as for one the re-ask finds Running
// (Decision 26's rule; f4-review finding 1). With the setting false it is
// blocked with the stopped error naming the setting.
func TestDoctorBlocksAFinchStoppedOnlyOnTheReask(t *testing.T) {
	for _, tc := range []struct {
		setting, msg, fix string
	}{
		{"", "container runtime finch answered `finch vm status` (Stopped) " +
			"after more than 0.2 s, so builds skip it", "name it: --runtime finch"},
		{"true", "after more than 0.2 s, so builds skip it", "name it: --runtime finch"},
		{"false", "its VM is not running (`finch vm status`: Stopped)",
			"start_finch_vm is true, and it is false in"},
	} {
		t.Run("start_finch_vm "+tc.setting, func(t *testing.T) {
			f := installFinch(t, vmHangsOnce, startUp,
				map[string]reply{"podman": fails})
			shortTimeouts(t, 200*time.Millisecond, 300*time.Millisecond)
			r := newRuntimeTest(t)
			r.configure(finchSettingFile(tc.setting))
			_, got, err := callContainer(t, drivercmd.CmdDoctor, &drivercmd.Request{
				Contract: 1, ConfigFile: r.file, Args: r.args()})
			f.wantCalls("vm status\nvm status\n")
			var fe *driver.FixableError
			if !errors.As(err, &fe) || !strings.Contains(fe.Msg, tc.msg) ||
				!strings.Contains(fe.Fix, tc.fix) ||
				strings.Contains(got, "container runtime:") {
				t.Errorf("doctor = %v, printed %q; want blocked with %q, fix %q",
					err, got, tc.msg, tc.fix)
			}
		})
	}
}

// describe lists [driver.container] start_finch_vm, a boolean key of run
// and doctor with no flag (Decision 3).
func TestDescribeListsStartFinchVM(t *testing.T) {
	d, err := Driver().Description()
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range d.Keys {
		if k.Key == "driver.container.start_finch_vm" {
			if k.Type != "boolean" || strings.Join(k.Commands, " ") != "run doctor" {
				t.Errorf("describe's key %+v", k)
			}
			for _, fl := range d.Flags {
				if strings.Contains(fl.Name, "finch") {
					t.Errorf("describe has a flag %+v; want the key alone", fl)
				}
			}
			return
		}
	}
	t.Errorf("describe's keys %+v lack driver.container.start_finch_vm", d.Keys)
}
