package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/drivers"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// A malformed guest is refused at each of the three places, which the error
// names; an empty variable is not set, and an empty flag is an error.
func TestMalformedGuestNamesItsPlace(t *testing.T) {
	wardentest.InConfigFiles(t, "[runtime]\nguest = \"Linux\"\n")
	fake := wardentest.UseFake(t, config.KindContainer)
	for _, tc := range []struct {
		env, flag, want string
	}{
		{"", "", "[runtime] guest in " + wardentest.ConfigPath(t) + `: "Linux" is not a guest`},
		{"LINUX", "", `WARDEN_GUEST: "LINUX" is not a guest`},
		{"LINUX", "--guest=", `--guest: "" is not a guest`},
	} {
		t.Setenv(config.SourceGuestEnv, tc.env)
		for _, line := range [][]string{{"build"}, {"build", "--driver", fake},
			{"shell"}, {"driver", "which"}} {
			if tc.flag != "" {
				line = append(line, tc.flag)
			}
			if _, err := runWarden(t, line...); err == nil || err.Error() != tc.want {
				t.Errorf("%q: %v, want %q", line, err, tc.want)
			}
		}
	}
}

// A list under a name no guest's system can have would never be read, so it is
// refused, unless the variable replaces every list of the file.
func TestGuestTableOfNoSystemRefused(t *testing.T) {
	for _, system := range []string{"Windows", "linux/arm64"} {
		wardentest.InConfigFiles(t, fmt.Sprintf("[drivers.guest.%q]\nprefer = [\"one\"]\n", system))
		wardentest.UseTestDriver(t)
		t.Setenv("PATH", t.TempDir())
		wardentest.PutTestDriver(t, os.Getenv("PATH"), "one", "container:linux/"+runtime.GOARCH)
		_, err := runWarden(t, "driver", "which", "--guest", "container:linux")
		wardentest.WantFixable(t, err, fmt.Sprintf("[drivers.guest] in %s: %q is not a guest's system",
			wardentest.ConfigPath(t), system), "name the table by a guest's system alone, in lower case, "+
			"as [drivers.guest.windows]")
		t.Setenv(config.EnvDriverPrefer, "one")
		if _, err := runWarden(t, "driver", "which", "--guest", "container:linux"); err != nil {
			t.Errorf("%s with the variable set: %v", system, err)
		}
		t.Setenv(config.EnvDriverPrefer, "")
	}
}

// inDriverDir makes PATH one directory with nothing but what the test puts
// there, and the test binary act as the drivers in it.
func inDriverDir(t *testing.T, conf string) string {
	t.Helper()
	wardentest.InConfigFiles(t, conf)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	wardentest.UseTestDriver(t)
	return dir
}

// describedDrivers has the drivers say in a file that they were described,
// and returns a function that reads it, in order, and empties it.
func describedDrivers(t *testing.T) func() []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "described")
	t.Setenv("WARDEN_TEST_DESCRIBED", path)
	return func() []string {
		data, _ := os.ReadFile(path)
		_ = os.Remove(path)
		return strings.Fields(string(data))
	}
}

// Over drivers that are really there: each is described once, in order, and none
// after the selected one (DRV-38).
func TestSelectionOverInstalledDrivers(t *testing.T) {
	dir := inDriverDir(t, "")
	arch := config.PlatformArch(drivers.ThisHost().Platform)
	described := describedDrivers(t)
	wardentest.PutTestDriver(t, dir, "one", "vm:plan9/"+arch)
	two := wardentest.PutTestDriver(t, dir, "two", "vm:linux/"+arch+",vm:plan9/"+arch)
	wardentest.PutTestDriver(t, dir, "three", "vm:linux/"+arch)
	wardentest.PutTestDriver(t, dir, "lacks", "vm:linux/"+arch)
	t.Setenv("WARDEN_TEST_NEEDS_lacks", "qemu-img,qemu-system")
	t.Setenv(config.EnvDriverPrefer, "gone,one,lacks,two,three")

	out, err := runWarden(t, "driver", "which", "--guest", "linux")
	if err != nil {
		t.Fatal(err)
	}
	const system = "qemu-system"
	want := "driver: two for vm:linux/" + arch + " (driver: first that fits; guest: --guest)\n" +
		"  gone   not installed\n" +
		"  one    runs vm:plan9/" + arch + ", not vm:linux/" + arch + "\n" +
		"  lacks  qemu-img is not on PATH; " + system + " is not on PATH\n" +
		"  two    fits (" + two + ")\n" +
		"  three  not considered\n"
	if out != want {
		t.Errorf("got\n%swant\n%s", out, want)
	}
	if got := described(); !slices.Equal(got, []string{"one", "lacks", "two"}) {
		t.Errorf("described %v, want one, lacks and two", got)
	}
	// A build describes them once each as well: its scan's selection is used.
	stderr := wardentest.CaptureLog(t)
	_, err = runWarden(t, "build", "--guest", "linux", "--verbose", t.TempDir())
	if err == nil || !strings.HasPrefix(err.Error(), "nothing names what to build in ") {
		t.Fatalf("a build: %v, want it past the selection", err)
	}
	if got := described(); !slices.Equal(got, []string{"one", "lacks", "two"}) {
		t.Errorf("a build described %v, want one, lacks and two", got)
	}
	_, lines, _ := strings.Cut(stderr.String(), "\n") // after the config: line
	wantLines := "[warden] passed over gone: not installed\n" +
		"[warden] passed over one: runs vm:plan9/" + arch + ", not vm:linux/" + arch + "\n" +
		"[warden] passed over lacks: qemu-img is not on PATH; " + system + " is not on PATH\n" +
		"[warden] driver: two for vm:linux/" + arch + " (driver: first that fits; guest: --guest)\n"
	if lines != wantLines {
		t.Errorf("a build with --verbose printed\n%swant\n%s", lines, wantLines)
	}
	stderr.Reset()
	_, _ = runWarden(t, "build", "--guest", "linux", t.TempDir())
	if strings.Contains(stderr.String(), "passed over") {
		t.Errorf("a build without --verbose printed\n%s", stderr)
	}
}

// A candidate that is there and broken stops the selection, and no later one
// is tried; one that speaks another contract version is passed over.
func TestBrokenCandidateStopsTheSelection(t *testing.T) {
	arch := config.PlatformArch(drivers.ThisHost().Platform)
	for _, variant := range []string{"wrong-name", "no-reap", "old-fields"} {
		t.Run(variant, func(t *testing.T) {
			dir := inDriverDir(t, "")
			wardentest.PutTestDriver(t, dir, "bad", "vm:linux/"+arch)
			wardentest.PutTestDriver(t, dir, "good", "vm:linux/"+arch)
			t.Setenv("WARDEN_TEST_DESCRIBE_bad", variant)
			t.Setenv(config.EnvDriverPrefer, "bad,good")
			described := describedDrivers(t)
			out, err := runWarden(t, "driver", "which", "--guest", "linux")
			var de *drivers.Error
			if !errors.As(err, &de) || !de.Bug {
				t.Errorf("got %v, want a defect of the driver", err)
			}
			if got := described(); !slices.Equal(got, []string{"bad"}) {
				t.Errorf("described %v, want the broken one alone", got)
			}
			if !strings.HasPrefix(out, "driver: none for ") ||
				!strings.Contains(out, "  good  not considered") {
				t.Errorf("driver which printed\n%s", out)
			}
		})
	}
	t.Run("a relative PATH entry", func(t *testing.T) {
		dir := inDriverDir(t, "")
		wardentest.PutTestDriver(t, dir, "bad", "vm:linux/"+arch)
		t.Chdir(filepath.Dir(dir))
		t.Setenv("PATH", filepath.Base(dir))
		t.Setenv(config.EnvDriverPrefer, "bad,good")
		_, err := runWarden(t, "driver", "which", "--guest", "container:linux")
		if err == nil || !strings.Contains(err.Error(), "relative PATH entry") {
			t.Errorf("got %v, want the entry refused", err)
		}
	})
	t.Run("another contract version", func(t *testing.T) {
		dir := inDriverDir(t, "")
		wardentest.PutTestDriver(t, dir, "old", "vm:linux/"+arch)
		wardentest.PutTestDriver(t, dir, "good", "vm:linux/"+arch)
		t.Setenv("WARDEN_TEST_DESCRIBE_old", "contract-9")
		t.Setenv(config.EnvDriverPrefer, "old,good")
		out, err := runWarden(t, "driver", "which", "--guest", "linux")
		if err != nil || !strings.HasPrefix(out, "driver: good for ") ||
			!strings.Contains(out, "speaks driver contract 9, and warden speaks 1") {
			t.Errorf("%v\n%s", err, out)
		}
	})
}

// A list that cannot be used is an error that names its place, when it is
// used: a named driver, or a list for another system, does not read it
// (UX-08).
func TestPreferenceListRefused(t *testing.T) {
	for _, tc := range []struct {
		list, env, want string // list is the array of [drivers.guest.linux]
	}{
		{"[]", "", "%s is empty"},
		{`["/x/warden-driver-qemu"]`, "", `%s: "/x/warden-driver-qemu" is not a driver's name`},
		{`["build"]`, "", `%s: "build" is not a driver's name`},
		{`["qemu", "vz", "qemu"]`, "", `%s: "qemu" is given twice`},
		{"[]", "qemu, vz", `WARDEN_DRIVER_PREFER: " vz" is not a driver's name`},
		{"[]", ",", `WARDEN_DRIVER_PREFER: "" is not a driver's name`},
	} {
		wardentest.InConfigFiles(t, "[drivers.guest.linux]\nprefer = "+tc.list+"\n")
		t.Setenv(config.EnvDriverPrefer, tc.env)
		want, fix := tc.want, "WARDEN_DRIVER_PREFER=qemu,podman"
		if tc.env == "" {
			want = fmt.Sprintf(tc.want, "[drivers.guest.linux] prefer in "+wardentest.ConfigPath(t))
			fix = `prefer = ["qemu", "podman"]`
		}
		fake := wardentest.UseFake(t, config.KindContainer)
		_, err := runWarden(t, "driver", "which", "--guest", "linux")
		wardentest.WantFixable(t, err, want, "name drivers in the order to try them, as "+fix)
		if _, err := runWarden(t, "driver", "which", "--driver", fake); err != nil {
			t.Errorf("%s with a driver named: %v", tc.list, err)
		}
	}
}
