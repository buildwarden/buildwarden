package main

import (
	"runtime"
	"testing"
)

// The image commands and setup of a driver that has none of them say so, and a
// driver that has no host setup but prepares images points to image prepare.
func TestImagesAndSetupOfADriver(t *testing.T) {
	dir := inDriverDir(t, "")
	putTestDriver(t, dir, "one", "vm:linux/"+runtime.GOARCH)
	putTestDriver(t, dir, "two", "vm:linux/"+runtime.GOARCH)
	t.Setenv("WARDEN_TEST_DESCRIBE_two", "images")
	_, err := runWarden(t, "image", "prepare", "--driver", "one")
	wantFixable(t, err, `driver "one" prepares no images`, "")
	_, err = runWarden(t, "image", "verify", "--driver", "one")
	wantFixable(t, err, `driver "one" has no base-image layer cache on this host`,
		"warden image verify --driver qemu|hyperv|vz|firecracker")
	t.Setenv("WARDEN_TEST_DESCRIBE_one", "bare")
	for name, want := range map[string]string{
		"one": "--driver one needs no host setup\n",
		"two": "--driver two needs no host setup; prepare a base image with " +
			"'warden image prepare'\n",
	} {
		if got := captureStdout(t, func() { _, err = runWarden(t, "setup", "--driver", name) }); err != nil ||
			got != want {
			t.Errorf("setup of %s printed %q, %v; want %q", name, got, err, want)
		}
	}
}

// image verify fails, with the count, when a driver finds a layer that changed or
// is missing. What is one is the driver's to say (driver's LayerCache tests).
func TestImageVerifyDrift(t *testing.T) {
	dir := inDriverDir(t, "")
	putTestDriver(t, dir, "one", "vm:linux/"+runtime.GOARCH)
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
