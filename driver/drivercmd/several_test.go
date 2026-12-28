package drivercmd

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
)

// severalNames are the drivers the "several" child is, as the container
// driver's file is.
var severalNames = []string{"finch", "podman", "docker"}

func severalDriver(name string) *Driver {
	return &Driver{
		Describe: Describe{Name: name, Version: "1.2.3",
			Guests:       []string{"container:linux/" + runtime.GOARCH},
			External:     &External{Executables: []string{name}},
			Capabilities: Capabilities{Keep: "none"}},
		Run: func(context.Context, *driver.Start, driver.Host) ([]string, error) {
			return nil, nil
		},
		Reap: func(context.Context, *ReapRequest) (int, error) { return 0, nil }}
}

// runAs runs the "several" child from the file path with args, an empty
// request on its input.
func runAs(path string, args ...string) (stdout, stderr string, code int, err error) {
	cmd := exec.Command(path, args...)
	cmd.Env = append(os.Environ(), testDriverEnv+"=several")
	cmd.Stdin = strings.NewReader("{}")
	var out, errs strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errs
	err = cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code, err = ee.ExitCode(), nil
	}
	return out.String(), errs.String(), code, err
}

// copyTestBinary puts the test binary in dir under file, with .exe on Windows.
func copyTestBinary(t *testing.T, dir, file string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		file += ".exe"
	}
	data, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, file)
	if err := os.WriteFile(path, data, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// One file is each driver it is named for: as a copy its describe states that
// name and what a release's statement of it does (DRV-3), and a link is the
// driver of the link's own name, not of the file's it leads to.
func TestMainOfIsTheDriverItIsNamedFor(t *testing.T) {
	dir := t.TempDir()
	describes := func(path, name string) {
		t.Helper()
		out, stderr, code, err := runAs(path, CmdDescribe)
		if err != nil || code != 0 {
			t.Fatalf("%s: exit %d, %v: %s", path, code, err, stderr)
		}
		var got Statement
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatal(err)
		}
		d := severalDriver(name)
		want, err := d.Describe.Statement(runtime.GOOS + "/" + runtime.GOARCH)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(&got, want) {
			t.Errorf("%s states %+v, want %+v", path, got, want)
		}
	}
	for _, name := range severalNames {
		describes(copyTestBinary(t, dir, "warden-driver-"+name), name)
	}
	if runtime.GOOS == "windows" {
		return // a link needs a privilege there
	}
	link := filepath.Join(t.TempDir(), "warden-driver-podman")
	if err := os.Symlink(filepath.Join(dir, "warden-driver-finch"), link); err != nil {
		t.Fatal(err)
	}
	describes(link, "podman")
}

// Under any other name every command is refused with exit 1 and nothing on
// standard output, describe too, and the refusal lists the names.
func TestMainOfRefusesAnotherName(t *testing.T) {
	path := copyTestBinary(t, t.TempDir(), "warden-driver-container")
	exe := strings.TrimPrefix(filepath.Base(path), "warden-driver-container")
	want := "[warden] driver: this file is the driver finch, podman or docker, by its " +
		"name, and it is named warden-driver-container" + exe + "\n" +
		"  To fix: name it warden-driver-finch" + exe + ", warden-driver-podman" + exe +
		" or warden-driver-docker" + exe + "\n"
	for _, command := range append([]string{"no-command"}, Commands...) {
		out, stderr, code, err := runAs(path, command)
		if err != nil || code != 1 || out != "" || stderr != want {
			t.Errorf("%s: exit %d, %v, printed %q and\n%s\nwant\n%s", command, code, err,
				out, stderr, want)
		}
	}
}

// The name is the file's alone, exactly: .exe is dropped on Windows and is
// part of the name elsewhere, and neither a longer name, another case nor a
// file without the prefix is one of them.
func TestNameOfFile(t *testing.T) {
	for _, tc := range []struct {
		path    string
		windows bool
		want    string
	}{
		{"/opt/warden-driver-finch/warden-driver-docker", false, "docker"},
		{"./warden-driver-podman", false, "podman"},
		{"warden-driver-podman.exe", true, "podman"},
		{"warden-driver-podman", true, "podman"},
		{"warden-driver-podman.exe", false, ""},
		{"warden-driver-podman2", false, ""},
		{"warden-driver-Podman", false, ""},
		{"warden-driver-", false, ""},
		{"podman", false, ""},
		{"", false, ""},
	} {
		got, err := nameOfFile(tc.path, severalNames, tc.windows)
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("%q, windows %v: %q, %v; want %q", tc.path, tc.windows, got, err,
				tc.want)
		}
	}
}
