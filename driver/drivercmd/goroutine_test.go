package drivercmd

import (
	"bytes"
	"context"
	"io"
	"runtime"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
)

// goroutineID is the calling goroutine's number, from its stack's header
// ("goroutine 12 [running]:").
func goroutineID() string {
	buf := make([]byte, 64)
	buf = buf[:runtime.Stack(buf, false)]
	return string(bytes.Fields(buf)[1])
}

// Main calls every command's function on the goroutine it runs on itself:
// the build, its probe and the commands with a request alike. A driver that
// locks the process's main thread for its platform (vz) depends on it.
func TestCommandsRunOnMainsGoroutine(t *testing.T) {
	var ran []string
	record := func(what string) { ran = append(ran, what+" "+goroutineID()) }
	d := kitDriver(t)
	d.Preflight = func(context.Context, *driver.Start) error {
		record("probe")
		return nil
	}
	d.Run = func(context.Context, *driver.Start, driver.Host) ([]string, error) {
		record("run")
		return nil, nil
	}
	d.Doctor = func(context.Context, *DoctorRequest) (bool, error) {
		record("doctor")
		return false, nil
	}
	d.Prepare = func(context.Context, *PrepareRequest) (string, error) {
		record("image-prepare")
		return "", nil
	}
	probeLine := `{"type":"start","contract":1,"probe":true,"mode":"build",` +
		`"guest_os":"linux","context_dir":"/c","args":[]}` + "\n"
	var want []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		id := goroutineID()
		for _, c := range []struct{ what, command, stdin string }{
			{"probe", CmdRun, probeLine},
			{"run", CmdRun, startLine},
			{"doctor", CmdDoctor, `{"contract":1}`},
			{"image-prepare", CmdImagePrepare, `{"contract":1,"os":"linux"}`},
		} {
			want = append(want, c.what+" "+id)
			if code := runMain(d, []string{c.command}, []string{},
				strings.NewReader(c.stdin), io.Discard, io.Discard); code != 0 {
				t.Errorf("%s: exit %d", c.what, code)
			}
		}
	}()
	<-done
	if strings.Join(ran, ", ") != strings.Join(want, ", ") {
		t.Errorf("the functions ran on %q, want Main's goroutine: %q", ran, want)
	}
}
