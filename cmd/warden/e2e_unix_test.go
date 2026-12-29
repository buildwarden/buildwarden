//go:build !windows

package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The end-to-end cases that signal warden, the driver or both: a terminal's
// signals and kill(1) have no counterpart for one process on Windows, where
// container-any's native step runs them.

// lockedBuffer is a bytes.Buffer that a test reads while a process writes it.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// running is a warden started in the background.
type running struct {
	t      *testing.T
	cmd    *exec.Cmd
	output *lockedBuffer
	done   chan struct{}
}

func (e *e2e) start(extraEnv []string, args ...string) *running {
	e.t.Helper()
	cmd := e.command(extraEnv, args...)
	r := &running{t: e.t, cmd: cmd, output: &lockedBuffer{}, done: make(chan struct{})}
	cmd.Stdout, cmd.Stderr = r.output, r.output
	if err := cmd.Start(); err != nil {
		e.t.Fatal(err)
	}
	go func() {
		_ = cmd.Wait()
		close(r.done)
	}()
	e.t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-r.done
	})
	return r
}

// waitFor waits until warden has printed s.
func (r *running) waitFor(s string) {
	r.t.Helper()
	deadline := time.Now().Add(time.Minute)
	for !strings.Contains(r.output.String(), s) {
		if time.Now().After(deadline) {
			r.t.Fatalf("warden did not print %q:\n%s", s, r.output.String())
		}
		select {
		case <-r.done:
			if !strings.Contains(r.output.String(), s) {
				r.t.Fatalf("warden exited without printing %q:\n%s", s,
					r.output.String())
			}
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func (r *running) signal(sig os.Signal) {
	r.t.Helper()
	if err := r.cmd.Process.Signal(sig); err != nil {
		r.t.Fatal(err)
	}
}

// wait waits for warden's exit and returns its output and exit code.
func (r *running) wait() (string, int) {
	r.t.Helper()
	select {
	case <-r.done:
	case <-time.After(2 * time.Minute):
		r.t.Fatalf("warden did not exit:\n%s", r.output.String())
	}
	return r.output.String(), r.cmd.ProcessState.ExitCode()
}

// children are the PIDs of pid's child processes.
func children(t *testing.T, pid int) []int {
	t.Helper()
	pgrep, err := exec.LookPath("pgrep")
	if err != nil {
		t.Skip("pgrep is not on PATH")
	}
	out, err := exec.Command(pgrep, "-P", strconv.Itoa(pid)).Output()
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) {
		t.Fatal(err)
	}
	var pids []int
	for _, f := range strings.Fields(string(out)) {
		if n, err := strconv.Atoi(f); err == nil {
			pids = append(pids, n)
		}
	}
	return pids
}

// buildProcesses are the build's driver, a child of warden, and its stub
// relay, a child of the driver; each is killed when the test ends.
func (r *running) buildProcesses() (driverPID, relayPID int) {
	r.t.Helper()
	drivers := children(r.t, r.cmd.Process.Pid)
	if len(drivers) != 1 {
		r.t.Fatalf("warden has %d children, want the driver", len(drivers))
	}
	relays := children(r.t, drivers[0])
	if len(relays) != 1 {
		r.t.Fatalf("the driver has %d children, want the stub relay", len(relays))
	}
	r.t.Cleanup(func() {
		_ = syscall.Kill(drivers[0], syscall.SIGKILL)
		_ = syscall.Kill(relays[0], syscall.SIGKILL)
	})
	return drivers[0], relays[0]
}

// gone waits until pid has exited.
func gone(t *testing.T, pid int, what string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("%s (PID %d) is still running", what, pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// A build ended by a signal: Ctrl-C exits 130 and SIGTERM 1, each after the
// driver's teardown; a second Ctrl-C during the teardown kills the driver
// and reaps (DRV-52).
func TestE2ESignals(t *testing.T) {
	for _, tc := range []struct {
		name    string
		signals []os.Signal
		env     []string
		code    int
		says    string
	}{
		{"ctrl-c", []os.Signal{os.Interrupt}, nil, 130, "build interrupted"},
		{"sigterm", []os.Signal{syscall.SIGTERM}, nil, 1, "build terminated (SIGTERM)"},
		{"second ctrl-c", []os.Signal{os.Interrupt, os.Interrupt},
			[]string{"WARDEN_FAKE_TEARDOWN=1m"}, 130, "build interrupted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newE2E(t)
			e.script("output started", "sleep 1m")
			r := e.start(tc.env, e.buildArgs()...)
			r.waitFor("started")
			_, relay := r.buildProcesses()
			r.signal(tc.signals[0])
			if len(tc.signals) > 1 {
				r.waitFor("press ctrl+c again to force")
				gone(t, relay, "the stub relay")
				r.signal(tc.signals[1])
			}
			out, code := r.wait()
			wantExit(t, code, tc.code, out)
			wantIn(t, "output", out, tc.says)
			e.noLeftovers(0)
		})
	}
}

// A driver killed mid-build is a driver defect: the build fails, and warden
// reaps it (DRV-54).
func TestE2EKilledDriver(t *testing.T) {
	e := newE2E(t)
	e.script("output started", "sleep 1m")
	r := e.start(nil, e.buildArgs()...)
	r.waitFor("started")
	driverPID, _ := r.buildProcesses()
	if err := syscall.Kill(driverPID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	out, code := r.wait()
	wantExit(t, code, 1, out)
	wantIn(t, "output", out, "driver defect", "ended with neither stopped nor failed",
		"build FAILED")
	e.noLeftovers(0)
}

// A warden killed mid-build closes the driver's input; the driver tears
// down by itself and leaves no relay and no work directory (DRV-50, DRV-51).
// warden's own lock, record and stage directory stay for warden clean.
func TestE2EKilledWarden(t *testing.T) {
	e := newE2E(t)
	e.script("output started", "sleep 1m")
	r := e.start(nil, e.buildArgs()...)
	r.waitFor("started")
	driverPID, relayPID := r.buildProcesses()
	r.signal(syscall.SIGKILL)
	r.wait()
	gone(t, driverPID, "the driver")
	gone(t, relayPID, "the stub relay")
	for _, left := range e.leftovers() {
		if strings.HasPrefix(filepath.Base(left), "warden-fake-") {
			t.Errorf("the driver left its work directory %s", left)
		}
	}
}

// warden clean reaps a build whose warden and driver were both killed, from
// its record, and runs the driver's clean with the live builds as keep_ids,
// so a running build's work stays (DRV-27, DRV-58, DRV-60).
func TestE2EClean(t *testing.T) {
	e := newE2E(t)
	e.script("output started", "sleep 1m")
	// The fake ignores the end of its input, so it outlives its warden
	// until it is killed too.
	dead := e.start([]string{"WARDEN_FAKE_FAULT=ignore-end-of-input"}, e.buildArgs()...)
	dead.waitFor("started")
	driverPID, _ := dead.buildProcesses()
	dead.signal(syscall.SIGKILL)
	dead.wait()
	if err := syscall.Kill(driverPID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	gone(t, driverPID, "the driver")

	live := e.start(nil, append([]string{"build", "--driver", "fake", "--tmpdir", e.tmp,
		"--output", filepath.Join(e.root, "live")}, e.ctx)...)
	live.waitFor("started")
	stray := filepath.Join(e.tmp, "warden-fake-abcd1234")
	if err := os.Mkdir(stray, 0o700); err != nil {
		t.Fatal(err)
	}
	before := e.leftovers()

	_, stderr, code := e.run("", nil, "clean", "--driver", "fake")
	wantExit(t, code, 0, stderr)
	wantIn(t, "clean", stderr, "Removing "+stray)
	var kept []string
	for _, left := range e.leftovers() {
		kept = append(kept, filepath.Base(left))
	}
	liveID := buildIDOf(t, live.output.String())
	for _, f := range kept {
		if !strings.Contains(f, liveID) {
			t.Errorf("clean left %s; before it: %v", f, before)
		}
	}
	if !strings.Contains(strings.Join(kept, " "), "warden-fake-"+liveID) {
		t.Errorf("clean removed the running build's work: %v", kept)
	}
	live.signal(os.Interrupt)
	out, code := live.wait()
	wantExit(t, code, 130, out)
	e.noLeftovers(0)
}

// buildIDOf is the build ID the fake printed in output.
func buildIDOf(t *testing.T, output string) string {
	t.Helper()
	_, after, ok := strings.Cut(output, ", build ")
	if !ok || len(after) < 8 {
		t.Fatalf("no build ID in:\n%s", output)
	}
	return after[:8]
}

// warden shell holds the build, attaches to it on warden's terminal and
// exits with the shell's code, then tears the build down (DRV-28, DRV-53).
func TestE2EShell(t *testing.T) {
	e := newE2E(t)
	_, stderr, code := e.run("exit 5\n", nil, "shell", "--driver", "fake", "--tmpdir", e.tmp,
		e.ctx)
	wantExit(t, code, 5, stderr)
	e.noLeftovers(0)
}

// An upgrade and an uninstall while a build runs with the driver stop and name
// the build, which goes on to its end; after it, both work.
func TestE2EDriverInUse(t *testing.T) {
	e, env, folder := installSandbox(t)
	e.installFake(env, folder, "fake@1.0.0")
	e.script("output started", "sleep 1h")
	r := e.start(env, e.buildArgs()...)
	r.waitFor("started")
	for _, args := range [][]string{{"upgrade"}, {"uninstall", "fake"}} {
		_, stderr, code := e.run("", env, append([]string{"driver"}, args...)...)
		wantExit(t, code, 1, stderr)
		wantIn(t, args[0], stderr, " is running with fake", "wait for the build, or stop it")
	}
	select {
	case <-r.done:
		t.Fatalf("the build ended:\n%s", r.output.String())
	default:
	}
	if err := r.cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	<-r.done
	_, stderr, code := e.run("", env, "driver", "upgrade")
	wantExit(t, code, 0, stderr)
	wantIn(t, "upgrade", stderr, "installed fake 1.1.0")
}

// An install the user stops ends with 130 and leaves no part of a driver, also one
// that a build began, which has then no output directory either.
func TestE2EInstallInterrupted(t *testing.T) {
	e, env, folder := alone(t)
	reg := strings.TrimPrefix(env[0], "WARDEN_REGISTRIES"+"=")
	// A driver's file that never ends, as a server that is slow.
	file := filepath.Join(reg, "files", "fake-1.1.0")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(file, 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out")
	for _, args := range [][]string{{"driver", "install", "fake@1.1.0"},
		{"build", "--driver", "fake", "--output", out, e.ctx}} {
		r := e.start(env, args...)
		r.waitFor("copying fake 1.1.0")
		if err := r.cmd.Process.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}
		<-r.done
		if code := r.cmd.ProcessState.ExitCode(); code != 130 {
			t.Errorf("%q: exit code %d:\n%s", args, code, r.output.String())
		}
		left, err := os.ReadDir(folder)
		if err != nil || len(left) != 2 || left[0].Name() != ".lock" ||
			left[1].Name() != "stubrelay" { // which alone put there
			t.Errorf("%q: the folder has %v, %v", args, left, err)
		}
	}
	if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the build's output directory: %v", err)
	}
}

// While an image is being prepared nothing of the build exists yet: no output
// directory, lock or record. Ctrl-C and SIGTERM end the driver and the build
// there, with a build's exit codes, and leave no image.
func TestE2EStopWhilePreparing(t *testing.T) {
	for _, tc := range []struct {
		name string
		sig  os.Signal
		code int
		says string
	}{
		{"ctrl-c", os.Interrupt, 130, "warden: interrupted while preparing the image"},
		{"sigterm", syscall.SIGTERM, 1,
			"warden: terminated (SIGTERM) while preparing the image"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newE2E(t)
			r := e.start(e.vmEnv("WARDEN_IMAGE=fake:1",
				"WARDEN_FAKE_PREPARE_GATE="+filepath.Join(e.root, "never")), e.buildArgs()...)
			r.waitFor("fake: preparing ")
			if _, err := os.Stat(e.out()); !os.IsNotExist(err) {
				t.Errorf("the output directory is there while preparing (%v)", err)
			}
			for _, f := range e.leftovers() {
				if !strings.HasPrefix(filepath.Base(f), "warden-call-") {
					t.Errorf("%s is there while preparing", f)
				}
			}
			drivers := children(t, r.cmd.Process.Pid)
			if len(drivers) != 1 {
				t.Fatalf("warden has %d children, want the driver", len(drivers))
			}
			r.signal(tc.sig)
			out, code := r.wait()
			wantExit(t, code, tc.code, out)
			wantIn(t, "output", out, tc.says)
			gone(t, drivers[0], "the driver")
			if _, err := os.Stat(e.fakeImage("fake:1")); !os.IsNotExist(err) {
				t.Errorf("an image is there after it (%v)", err)
			}
			e.noLeftovers(0)
		})
	}
}

// Two builds that need one missing image at once prepare it once, and both run.
func TestE2EPrepareTwiceAtOnce(t *testing.T) {
	e := newE2E(t)
	gate := filepath.Join(e.root, "gate")
	env := e.vmEnv("WARDEN_IMAGE=fake:1", "WARDEN_FAKE_PREPARE_GATE="+gate)
	first := e.start(env, e.buildArgs()...)
	first.waitFor("fake: preparing ")
	args := e.buildArgs()
	args[len(args)-2] = filepath.Join(e.root, "out2")
	second := e.start(env, args...)
	second.waitFor("fake: waiting for another to prepare fake:1")
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, r := range []*running{first, second} {
		out, code := r.wait()
		wantExit(t, code, 0, out)
		wantIn(t, "output", out, "image: fake:1, prepared: "+e.fakeImage("fake:1"))
	}
	if strings.Contains(second.output.String(), "fake: preparing ") {
		t.Errorf("the second prepared it too:\n%s", second.output.String())
	}
}
