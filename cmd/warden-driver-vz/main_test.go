package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
)

// envTestAsDriver makes the test binary a driver process: TestMain, on the
// process's main goroutine as main is, calls drivercmd.Main over a driver
// whose functions print the goroutine they were called on.
const envTestAsDriver = "WARDEN_TEST_AS_DRIVER"

func TestMain(m *testing.M) {
	if os.Getenv(envTestAsDriver) != "" {
		drivercmd.Main(goroutineDriver(goroutineID()))
	}
	os.Exit(m.Run())
}

// goroutineID is the calling goroutine's number, from its stack's header
// ("goroutine 12 [running]:").
func goroutineID() string {
	buf := make([]byte, 64)
	buf = buf[:runtime.Stack(buf, false)]
	return string(bytes.Fields(buf)[1])
}

// goroutineDriver is a driver whose functions each print, on standard error,
// their name and whether they were called on the goroutine numbered main.
func goroutineDriver(main string) *drivercmd.Driver {
	record := func(what string) {
		where := "another goroutine"
		if goroutineID() == main {
			where = "Main's goroutine"
		}
		fmt.Fprintf(os.Stderr, "%s ran on %s\n", what, where)
	}
	return &drivercmd.Driver{
		Describe: drivercmd.Describe{Name: "goroutine", Version: "1.2.3", Vendor: "test",
			BugURL: "https://example.invalid/bugs",
			Guests: []string{"vm:linux/arm64"},
			Capabilities: drivercmd.Capabilities{Keep: "none", Containerfile: "ignore",
				ImageOS: []string{"linux"}, DefaultImageOS: "linux"}},
		Preflight: func(context.Context, *driver.Start) error {
			record("preflight")
			return nil
		},
		Run: func(context.Context, *driver.Start, driver.Host) ([]string, error) {
			record("run")
			return nil, nil
		},
		Doctor: func(context.Context, *drivercmd.DoctorRequest) (bool, error) {
			record("doctor")
			return false, nil
		},
		Prepare: func(context.Context, *drivercmd.PrepareRequest) (string, error) {
			record("image-prepare")
			return "", nil
		},
	}
}

// The kit calls every command's function on the goroutine drivercmd.Main
// runs on: the build, its probe and the commands with a request alike. This
// driver locks the process's main thread in an init of package main
// (main_darwin_arm64.go) and depends on it: Virtualization.framework's
// restore is serviced on that thread.
func TestCommandsRunOnMainsGoroutine(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	const start = `{"type":"start","contract":1,"build_id":"k3v9x2ab","mode":"build",` +
		`"claim_token":"t","guest_os":"linux","context_dir":"/c",` +
		`"build_script":"/s/b.sh","diagnostics_dir":"/o","state_file":"/l/s.state",` +
		`"args":[]}` + "\n"
	const probe = `{"type":"start","contract":1,"probe":true,"mode":"build",` +
		`"guest_os":"linux","context_dir":"/c","args":[]}` + "\n"
	for _, c := range []struct{ name, command, stdin, want string }{
		{"probe", drivercmd.CmdRun, probe, "preflight"},
		{"run", drivercmd.CmdRun, start, "run"},
		{"doctor", drivercmd.CmdDoctor, `{"contract":1}`, "doctor"},
		{"image-prepare", drivercmd.CmdImagePrepare, `{"contract":1,"os":"linux"}`,
			"image-prepare"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cmd := exec.Command(exe, c.command)
			cmd.Env = append(os.Environ(), envTestAsDriver+"=1")
			cmd.Stdin = strings.NewReader(c.stdin)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("%v\n%s", err, stderr.String())
			}
			if !strings.Contains(stderr.String(), c.want+" ran on Main's goroutine\n") ||
				strings.Contains(stderr.String(), "another goroutine") {
				t.Errorf("the driver printed %q, want %s called on Main's goroutine",
					stderr.String(), c.want)
			}
		})
	}
}
