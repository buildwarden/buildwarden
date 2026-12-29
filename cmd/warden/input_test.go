package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// Whole builds, up to the driver's probe. The four file names once looked for
// are there and nothing names one: every guest is refused, and no output
// directory is made. With one named, its driver is probed with it.
func TestBuildLooksForNoInput(t *testing.T) {
	arch := runtime.GOARCH
	for name, guest := range map[string]string{"ctr": "container:linux/" + arch,
		"lin": "vm:linux/" + arch, "win": "vm:windows/" + arch, "mac": "vm:darwin/" + arch} {
		for _, command := range []string{"build", "shell"} {
			dir := inDriverDir(t, "")
			wardentest.PutTestDriver(t, dir, name, guest)
			wd, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			for f, body := range fourNames {
				wardentest.Write(t, wd, f, body)
			}
			_, err = runWarden(t, command, "--driver", name)
			if err == nil || err.Error() != "nothing names what to build in "+guest {
				t.Errorf("%s in %s: %v, want no input", command, guest, err)
			}
			if _, err := os.Stat(filepath.Join(wd, "warden-output")); !os.IsNotExist(err) {
				t.Errorf("%s in %s made the output directory: %v", command, guest, err)
			}
		}
	}
}

// A driver named by its path has the table of its own name.
func TestInputOfADriverNamedByPath(t *testing.T) {
	dir := inDriverDir(t, "[build.driver.other]\nscript = \"own.sh\"\n"+
		"[build]\nscript = \"build.sh\"\n")
	path := wardentest.PutTestDriver(t, dir, "other", "vm:linux/"+runtime.GOARCH)
	wardentest.Write(t, ".", "own.sh", "true\n")
	logged := wardentest.CaptureLog(t)
	t.Setenv("WARDEN_TEST_RUN", "failed")
	_, _ = runWarden(t, "build", "--driver", path)
	if want := "[warden] input: script own.sh ([build.driver.other]; not used: [build])\n"; !strings.Contains(
		logged.String(), want) {
		t.Errorf("printed\n%swant %q", logged, want)
	}
}
