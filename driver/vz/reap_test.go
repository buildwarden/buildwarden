package vz

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
	"github.com/buildwarden/buildwarden/driver/relaysource"
)

// fakeProcesses is a process table for reap's tests: the processes in it
// are live until killed.
type fakeProcesses struct {
	procs  []process
	killed []int
	// immortal are processes a kill does not end, and noKill ones it fails on.
	immortal, noKill map[int]bool
}

func (f *fakeProcesses) table() *processes {
	find := func(pid int) *process {
		for i := range f.procs {
			if f.procs[i].PID == pid {
				return &f.procs[i]
			}
		}
		return nil
	}
	return &processes{
		started: func(pid int) (string, bool, error) {
			if p := find(pid); p != nil {
				return p.Started, true, nil
			}
			return "", false, nil
		},
		executable: func(pid int) (string, error) {
			if p := find(pid); p != nil {
				return p.Executable, nil
			}
			return "", errors.New("no such process")
		},
		named: func(name string) ([]process, error) {
			var out []process
			for _, p := range f.procs {
				if filepath.Base(p.Executable) == name {
					out = append(out, p)
				}
			}
			return out, nil
		},
		kill: func(pid int) error {
			if f.noKill[pid] {
				return errors.New("operation not permitted")
			}
			f.killed = append(f.killed, pid)
			if f.immortal[pid] {
				return nil
			}
			for i := range f.procs {
				if f.procs[i].PID == pid {
					f.procs = append(f.procs[:i], f.procs[i+1:]...)
					break
				}
			}
			return nil
		},
	}
}

const reapID = "k3v9x2ab"

// deadBuild is what a killed build left under a fresh root: its work
// directory with the relay's copy, and a state file naming run.
func deadBuild(t *testing.T, run process) (root, workDir, stateFile string) {
	t.Helper()
	root = t.TempDir()
	workDir = filepath.Join(root, "warden-vz-"+reapID+"-1234")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "build-disk.img"), []byte("disk"),
		0o600); err != nil {
		t.Fatal(err)
	}
	stateFile = filepath.Join(t.TempDir(), "build-vz-"+reapID+".state")
	if err := drivercmd.SaveState(stateFile, state{Run: run, TmpRoot: root}); err != nil {
		t.Fatal(err)
	}
	return root, workDir, stateFile
}

func wantFixable(t *testing.T, err error, part string) {
	t.Helper()
	var fe *driver.FixableError
	if !errors.As(err, &fe) || fe.Fix == "" || !strings.Contains(fe.Msg, part) {
		t.Errorf("error %v, want a fixable error with a fix that names %q", err, part)
	}
}

// reap kills the surviving run process only when its ID, start time and
// executable all match the state file; then every relay running the build's
// own copy; then removes the work directory. A second reap removes nothing.
func TestReapThreeWayMatch(t *testing.T) {
	run := process{PID: 4242, Started: "1700000000.000001",
		Executable: "/opt/warden/warden-driver-vz"}
	for _, tc := range []struct {
		name string
		live process
		kill bool
	}{
		{"all three match", run, true},
		{"another start time", process{PID: run.PID, Started: "1700000999.000000",
			Executable: run.Executable}, false},
		{"another executable", process{PID: run.PID, Started: run.Started,
			Executable: "/usr/bin/vim"}, false},
		{"another process ID", process{PID: 4243, Started: run.Started,
			Executable: run.Executable}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, workDir, stateFile := deadBuild(t, run)
			relay := process{PID: 5001, Started: "1700000001.000000",
				Executable: filepath.Join(workDir, "warden-relay-"+reapID)}
			// Relays that are not this build's: another build's in the same
			// root, and one of this name outside the recorded root.
			others := []process{
				{PID: 5002, Started: "1", Executable: filepath.Join(root,
					"warden-vz-zzzzzzzz-1", "warden-relay-zzzzzzzz")},
				{PID: 5003, Started: "1", Executable: filepath.Join(t.TempDir(),
					"warden-vz-"+reapID+"-9", "warden-relay-"+reapID)},
			}
			f := &fakeProcesses{procs: append([]process{tc.live, relay}, others...)}
			var log bytes.Buffer
			removed, err := reapBuild(f.table(), &log, reapID, stateFile)
			if err != nil {
				t.Fatal(err)
			}
			wantKilled, wantRemoved := []int{relay.PID}, 2
			if tc.kill {
				wantKilled, wantRemoved = []int{run.PID, relay.PID}, 3
			}
			if removed != wantRemoved || !equalInts(f.killed, wantKilled) {
				t.Errorf("removed %d and killed %v, want %d and %v\n%s", removed,
					f.killed, wantRemoved, wantKilled, log.String())
			}
			if _, err := os.Stat(workDir); !os.IsNotExist(err) {
				t.Errorf("the work directory is left: %v", err)
			}
			if again, err := reapBuild(f.table(), &log, reapID, stateFile); err != nil ||
				again != 0 {
				t.Errorf("a second reap removed %d, %v", again, err)
			}
		})
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// With no state file the build created nothing: reap removes nothing and
// looks nowhere, whatever the process table would answer.
func TestReapWithoutStateFile(t *testing.T) {
	removed, err := reapBuild(&hostProcesses, os.Stderr, reapID,
		filepath.Join(t.TempDir(), "none.state"))
	if removed != 0 || err != nil {
		t.Errorf("reap with no state file = %d, %v", removed, err)
	}
}

// reap never reports success for what it could not look at, kill or see
// gone: each is a fixable error, and the work directory is left for the
// next reap.
func TestReapFailures(t *testing.T) {
	run := process{PID: 4242, Started: "1700000000.000001",
		Executable: "/opt/warden/warden-driver-vz"}
	t.Run("a process that cannot be killed", func(t *testing.T) {
		_, workDir, stateFile := deadBuild(t, run)
		f := &fakeProcesses{procs: []process{run}, noKill: map[int]bool{run.PID: true}}
		_, err := reapBuild(f.table(), &bytes.Buffer{}, reapID, stateFile)
		wantFixable(t, err, "process 4242")
		if _, err := os.Stat(workDir); err != nil {
			t.Errorf("the work directory was removed over a live driver: %v", err)
		}
	})
	t.Run("a process that is not gone after the wait", func(t *testing.T) {
		saved := reapWait
		reapWait = 10 * time.Millisecond
		defer func() { reapWait = saved }()
		_, _, stateFile := deadBuild(t, run)
		f := &fakeProcesses{procs: []process{run}, immortal: map[int]bool{run.PID: true}}
		_, err := reapBuild(f.table(), &bytes.Buffer{}, reapID, stateFile)
		wantFixable(t, err, "is not gone")
	})
	t.Run("a process list that cannot be read", func(t *testing.T) {
		_, _, stateFile := deadBuild(t, run)
		ps := (&fakeProcesses{}).table()
		ps.named = func(string) ([]process, error) { return nil, errors.New("denied") }
		_, err := reapBuild(ps, &bytes.Buffer{}, reapID, stateFile)
		wantFixable(t, err, "could not look at the processes running warden-relay-"+reapID)
	})
	t.Run("a process that cannot be looked up", func(t *testing.T) {
		_, _, stateFile := deadBuild(t, run)
		ps := (&fakeProcesses{}).table()
		ps.started = func(int) (string, bool, error) {
			return "", false, errors.New("denied")
		}
		_, err := reapBuild(ps, &bytes.Buffer{}, reapID, stateFile)
		wantFixable(t, err, "could not look at process 4242")
	})
	t.Run("a state file with no temporary directory", func(t *testing.T) {
		stateFile := filepath.Join(t.TempDir(), "s.state")
		if err := drivercmd.SaveState(stateFile, state{Run: run}); err != nil {
			t.Fatal(err)
		}
		_, err := reapBuild((&fakeProcesses{}).table(), &bytes.Buffer{}, reapID,
			stateFile)
		wantFixable(t, err, "names no temporary directory")
	})
}

// run saves the state file before the work directory exists (DRV-61): it
// names this process and the root the work directory is made in, also when
// the work directory then cannot be made.
func TestStateSavedBeforeWorkDir(t *testing.T) {
	self := process{PID: os.Getpid(), Started: "1700000000.000001",
		Executable: "/opt/warden/warden-driver-vz"}
	f := &fakeProcesses{procs: []process{self}}
	d := &Driver{procs: f.table()}

	root := t.TempDir()
	stateFile := filepath.Join(t.TempDir(), "build.state")
	workDir, err := d.newWorkDir(&driver.BuildRequest{TempDir: root},
		&driver.Start{BuildID: reapID, StateFile: stateFile})
	if err != nil {
		t.Fatal(err)
	}
	var st state
	if found, err := drivercmd.LoadState(stateFile, &st); err != nil || !found ||
		st.Run != self || st.TmpRoot != root || !isWorkDir(workDir, st.TmpRoot, reapID) {
		t.Errorf("state %+v (found %v, %v) for the work directory %s in %s", st, found,
			err, workDir, root)
	}

	// A root that cannot hold a directory: the state is there all the same.
	file := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(file, "tmp")
	stateFile = filepath.Join(t.TempDir(), "build.state")
	if _, err := d.newWorkDir(&driver.BuildRequest{TempDir: blocked},
		&driver.Start{BuildID: reapID, StateFile: stateFile}); err == nil {
		t.Fatal("a work directory was made under a file")
	}
	if found, err := drivercmd.LoadState(stateFile, &st); err != nil || !found ||
		st.TmpRoot != blocked {
		t.Errorf("no state before the work directory: %+v, found %v, %v", st, found, err)
	}

	// With no request tmpdir the root is the system's, as the build sees it.
	if got, err := tmpRoot(""); err != nil || got != filepath.Clean(os.TempDir()) {
		t.Errorf("tmpRoot(\"\") = %q, %v, want %q", got, err, os.TempDir())
	}
}

// staticRelay is a relay source that resolves to one file with a wanted
// digest, as a configured check sets it.
type staticRelay struct{ path, want string }

func (s staticRelay) Relay(context.Context) (*relaysource.Relay, error) {
	return &relaysource.Relay{Origin: "a test", Files: map[relaysource.RelayRole]relaysource.RelayFile{
		relaysource.RelayBinary: {Path: s.path, Want: s.want}}}, nil
}

// The relay is verified before it is copied: a file that fails its check
// never becomes the build's copy.
func TestRelayVerifiedBeforeCopy(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "warden-relay-darwin-arm64")
	if err := os.WriteFile(src, []byte("relay"), 0o700); err != nil {
		t.Fatal(err)
	}
	sum, err := driver.HashFileSHA256(src)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "warden-relay-"+reapID)
	err = copyRelay(context.Background(), staticRelay{src, strings.Repeat("0", 64)}, dst)
	wantFixable(t, err, "SHA-256")
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Errorf("a relay that failed its check was copied: %v", err)
	}
	for _, want := range []string{sum, ""} {
		if err := copyRelay(context.Background(), staticRelay{src, want}, dst); err != nil {
			t.Fatalf("want %q: %v", want, err)
		}
		if got, _ := os.ReadFile(dst); string(got) != "relay" {
			t.Errorf("the build's copy holds %q", got)
		}
	}
}
