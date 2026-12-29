package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/internal/drivers"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// The image commands and setup of a driver that has none of them say so, and a
// driver that has no host setup but prepares images points to image prepare.
func TestImagesAndSetupOfADriver(t *testing.T) {
	dir := inDriverDir(t, "")
	wardentest.PutTestDriver(t, dir, "one", "vm:linux/"+runtime.GOARCH)
	wardentest.PutTestDriver(t, dir, "two", "vm:linux/"+runtime.GOARCH)
	t.Setenv("WARDEN_TEST_DESCRIBE_two", "images")
	_, err := runWarden(t, "image", "prepare", "--driver", "one")
	wardentest.WantFixable(t, err, `driver "one" prepares no images`, "")
	_, err = runWarden(t, "image", "verify", "--driver", "one")
	wardentest.WantFixable(t, err, `driver "one" keeps no base images on this host`, "")
	_, err = runWarden(t, "image", "prepare", "--driver", "two", "--os", "windows")
	wardentest.WantFixable(t, err, `driver "two" prepares no windows image (it prepares: linux)`, "")
	t.Setenv("WARDEN_TEST_DESCRIBE_one", "bare")
	for name, want := range map[string]string{
		"one": "--driver one needs no host setup\n",
		"two": "--driver two needs no host setup; prepare a base image with " +
			"'warden image prepare'\n",
	} {
		if got := wardentest.CaptureStdout(t, func() { _, err = runWarden(t, "setup", "--driver", name) }); err != nil ||
			got != want {
			t.Errorf("setup of %s printed %q, %v; want %q", name, got, err, want)
		}
	}
}

// image verify fails, with the count, when a driver finds a layer that changed or
// is missing. What is one is the driver's to say (driver's LayerCache tests).
func TestImageVerifyDrift(t *testing.T) {
	dir := inDriverDir(t, "")
	wardentest.PutTestDriver(t, dir, "one", "vm:linux/"+runtime.GOARCH)
	t.Setenv("WARDEN_TEST_DESCRIBE_one", "images")
	if _, err := runWarden(t, "image", "verify", "--driver", "one"); err != nil {
		t.Errorf("no drift: %v", err)
	}
	t.Setenv("WARDEN_TEST_CALL", "drift")
	if _, err := runWarden(t, "image", "verify", "--driver", "one"); err == nil ||
		err.Error() != "2 cached layer(s) changed or missing" {
		t.Errorf("drift: %v", err)
	}
}

// image list and image verify ask every driver found, BuildWarden's or not, in
// driver list's order. One that cannot be asked is reported, the rest are asked,
// and warden exits 1.
func TestImagesOfEveryDriver(t *testing.T) {
	dir := inDriverDir(t, "")
	for _, name := range []string{"qemu", "broken", "other"} {
		wardentest.PutTestDriver(t, dir, name, "vm:linux/"+runtime.GOARCH)
		t.Setenv("WARDEN_TEST_DESCRIBE_"+name, "images")
	}
	asked := filepath.Join(t.TempDir(), "asked")
	t.Setenv("WARDEN_TEST_DESCRIBED", asked)
	for _, tc := range []struct {
		name, command, broken, calls string
		// out is on standard output, reported in the log.
		out, reported string
		err           string
	}{
		{"a list", "list", "ok", "ok", "", "", ""},
		{"a list, one broken", "list", "fixable", "ok", "", "broken", "exit status 1"},
		{"no drift", "verify", "ok", "ok", "", "", ""},
		{"drift in each", "verify", "ok", "drift", "", "", "4 cached layer(s) changed or missing"},
		{"drift, one broken", "verify", "fixable", "drift", "", "broken",
			"4 cached layer(s) changed or missing"},
		{"one broken", "verify", "fixable", "ok", "", "broken", "exit status 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Remove(asked)
			t.Setenv("WARDEN_TEST_CALL", tc.calls)
			t.Setenv("WARDEN_TEST_CALL_broken", tc.broken)
			said := wardentest.CaptureLog(t)
			var err error
			if out := wardentest.CaptureStdout(t, func() { _, err = runWarden(t, "image", tc.command) }); out != tc.out {
				t.Errorf("printed %q, want %q", out, tc.out)
			}
			if err == nil && tc.err != "" || err != nil && err.Error() != tc.err {
				t.Errorf("error %v, want %q", err, tc.err)
			}
			if order, _ := os.ReadFile(asked); string(order) != "qemu\nbroken\nother\n" {
				t.Errorf("asked, in order: %q", order)
			}
			if tc.reported == "" && said.Len() > 0 || tc.reported != "" &&
				!strings.Contains(said.String(), `driver "broken": the test driver refused`) {
				t.Errorf("reported %q", said)
			}
		})
	}
}

// hyperv is no command of warden's: the word is a driver's, as any other.
func TestHypervIsADriversName(t *testing.T) {
	dir := inDriverDir(t, "")
	if name, _, ok := drivers.ExtCommand([]string{"hyperv", "service"}, isCommand); ok {
		t.Errorf("not installed, warden runs it as the driver %q's", name)
	}
	_, err := runWarden(t, "hyperv", "service")
	if err == nil || !strings.Contains(err.Error(), `unknown command "hyperv" for "warden"`) {
		t.Errorf("not installed: %v", err)
	}
	wardentest.PutTestDriver(t, dir, "hyperv", "vm:windows/amd64")
	if _, _, ok := drivers.ExtCommand([]string{"hyperv", "service"}, isCommand); !ok {
		t.Error("installed, warden does not give the line to the driver")
	}
	wardentest.WantFixable(t, drivers.RunExt("hyperv", []string{"service"}, ""),
		`the driver "hyperv" has no commands of its own`, "")
}
