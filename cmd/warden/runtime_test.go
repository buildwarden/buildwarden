package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
)

// tomlString writes v as a TOML basic string.
func tomlString(v string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range v {
		switch {
		case r == '"' || r == '\\':
			b.WriteRune('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func cliFile(v string) string { return "[runtime]\ncli = " + tomlString(v) + "\n" }

// writeScript writes an executable shell script.
func writeScript(t *testing.T, path, script string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// A driver that is not one of the three container drivers does not read
// [runtime] cli, so warden does not check it (UX-08): one warden.toml may hold the
// settings of several drivers, for runs that choose among them on the command line.
func TestUnusedRuntimeIsNotValidated(t *testing.T) {
	const unused = "nonsense"
	inConfigFiles(t, cliFile(unused))
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	flagDriver, flagBuild.tempDir = useFake(t, kindVM), t.TempDir()
	if _, err := resolveConfig(); err != nil {
		t.Fatalf("resolveConfig: %v", err)
	}
	if err := runClean(cleanCmd, nil); err != nil {
		t.Errorf("clean: %v", err)
	}
	out, err := runWarden(t, "doctor", "--driver", "fake")
	if err != nil {
		t.Errorf("doctor: %v", err)
	}
	for _, about := range []string{unused, "[runtime] cli"} {
		if strings.Contains(out, about) {
			t.Errorf("doctor mentions %q:\n%s", about, out)
		}
	}
}

// doctorChildEnv names the driver for TestDoctorChild, in the child process
// only; doctorChildRan is the line that child prints before it runs doctor.
const (
	doctorChildEnv = "WARDEN_TEST_DOCTOR_DRIVER"
	doctorChildRan = "doctor child: running"
)

// TestDoctorChild is the child process of TestUpstreamCALinesOfDoctor and does
// nothing on its own. doctor ends the process when something blocks a build, so
// it cannot be called in the test's process.
func TestDoctorChild(t *testing.T) {
	drv := os.Getenv(doctorChildEnv)
	if drv == "" {
		return
	}
	flagDriver = drv
	fmt.Println(doctorChildRan)
	if err := doctorCmd.RunE(doctorCmd, nil); err != nil {
		fmt.Printf("ERROR: %v\n", err)
		var fe *driver.FixableError
		if errors.As(err, &fe) {
			fmt.Printf("To fix: %s\n", fe.Fix)
		}
	}
}

// shipPrograms writes executables of the given names into dir; each creates
// marker when it is run. It returns the first one's path.
func shipPrograms(t *testing.T, dir, marker string, names ...string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell-script fakes need a POSIX shell")
	}
	script := fmt.Sprintf("#!/bin/sh\necho ran >> '%s'\n", marker)
	for _, name := range names {
		writeScript(t, filepath.Join(dir, name), script)
	}
	return filepath.Join(dir, names[0])
}

// wantNotRun checks that no shipped program ran, and that the command made
// no output directory in the project.
func wantNotRun(t *testing.T, marker string) {
	t.Helper()
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Errorf("a program the configuration named was run (marker: %v)", err)
	}
	if _, err := os.Stat("warden-output"); !os.IsNotExist(err) {
		t.Errorf("an output directory was made (%v)", err)
	}
}

// clean of a driver that is not one of the three container drivers runs no container
// runtime, so a program a project's warden.toml names as one is neither read nor run
// (Behaviour 5).
func TestCleanUnderAVMDriverRunsNoRuntime(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	project := inConfigFiles(t, "[runtime]\ncli = \"./rt\"\ndriver = \"fake\"\n")
	shipPrograms(t, project, marker, "rt", "pull", "container", "network", "image", "info",
		"version")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	useFake(t, kindVM)
	if _, err := runWarden(t, "clean"); err != nil {
		t.Errorf("err = %v, want none: no runtime is read", err)
	}
	wantNotRun(t, marker)
}
