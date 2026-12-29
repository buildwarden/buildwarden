package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
)

// The lookup's order: a path, PATH in order, warden's directory (DRV-6); the
// bundled copy by identity, listed once (DRV-10).
func TestDriverLookupOrder(t *testing.T) {
	d := newLookupDirs(t)
	inA, inB, inSelf := put(t, d.a, "nomad", 0o755), put(t, d.b, "nomad", 0o755),
		put(t, d.self, "nomad", 0o755)
	for _, tc := range []struct {
		name     string
		sel      selection
		env      lookupEnv
		path     string
		found    string
		shadowed []driverCopy
	}{
		{"first PATH entry wins", selection{value: "nomad"}, d.env(d.a, d.b), inA,
			foundPATH, []driverCopy{{inB, foundPATH}, {inSelf, foundBeside}}},
		{"a bundled name shadowed from an earlier entry", selection{value: "nomad"},
			d.env(d.a, d.self), inA, foundPATH, []driverCopy{{inSelf, foundBeside}}},
		{"not shadowed from a later entry", selection{value: "nomad"},
			d.env(d.self, d.a), inSelf, foundBeside, []driverCopy{{inA, foundPATH}}},
		{"warden's directory on PATH twice, listed once", selection{value: "nomad"},
			d.env(d.self, d.self), inSelf, foundBeside, nil},
		{"warden's directory when PATH has none", selection{value: "nomad"},
			d.env(d.c), inSelf, foundBeside, nil},
		{"a path is used as given", selection{value: inB, source: sourceFlag},
			d.env(d.a), inB, foundPath, []driverCopy{{inA, foundPATH},
				{inSelf, foundBeside}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fd, err := findDriver(tc.sel, tc.env)
			if err != nil {
				t.Fatal(err)
			}
			if fd.Path != tc.path || fd.Found != tc.found {
				t.Errorf("found %s (%s), want %s (%s)", fd.Path, fd.Found, tc.path,
					tc.found)
			}
			if len(fd.Shadowed) != len(tc.shadowed) {
				t.Fatalf("shadowed %v, want %v", fd.Shadowed, tc.shadowed)
			}
			for i := range tc.shadowed {
				if fd.Shadowed[i] != tc.shadowed[i] {
					t.Errorf("shadowed %v, want %v", fd.Shadowed, tc.shadowed)
				}
			}
		})
	}
}

// warden's directory reached through a symbolic link is still the bundled
// copy, and a path through a link is followed (DRV-7, DRV-10).
func TestDriverLookupSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need privileges on Windows")
	}
	d := newLookupDirs(t)
	inSelf := put(t, d.self, "nomad", 0o755)
	link := filepath.Join(filepath.Dir(d.self), "link")
	if err := os.Symlink(d.self, link); err != nil {
		t.Fatal(err)
	}
	fd, err := findDriver(selection{value: "nomad"}, d.env(link, d.self))
	if err != nil {
		t.Fatal(err)
	}
	if fd.Found != foundBeside || len(fd.Shadowed) != 0 {
		t.Errorf("found %+v, want the bundled copy once", fd)
	}
	file := filepath.Join(d.a, driverFileName("nomad", false))
	if err := os.Symlink(inSelf, file); err != nil {
		t.Fatal(err)
	}
	fd, err = findDriver(selection{value: file, source: sourceEnv}, d.env())
	if err != nil || fd.Path != file || fd.Found != foundPath {
		t.Errorf("a path through a link: %+v, %v", fd, err)
	}
}

// A directory, and a file that cannot be executed, are passed over, listed
// as skipped and named in the not-found error (DRV-8).
func TestDriverLookupSkips(t *testing.T) {
	d := newLookupDirs(t)
	dirNamed := filepath.Join(d.a, driverFileName("nomad", isWindows))
	if err := os.Mkdir(dirNamed, 0o755); err != nil {
		t.Fatal(err)
	}
	want := 1
	inC := put(t, d.c, "nomad", 0o755)
	if !isWindows {
		put(t, d.b, "nomad", 0o644)
		want = 2
	}
	fd, err := findDriver(selection{value: "nomad"}, d.env(d.a, d.b, d.c))
	if err != nil {
		t.Fatal(err)
	}
	if fd.Path != inC || len(fd.Skipped) != want {
		t.Errorf("found %s, skipped %v; want %s and %d skipped", fd.Path, fd.Skipped,
			inC, want)
	}
	if err := os.Remove(inC); err != nil {
		t.Fatal(err)
	}
	_, err = findDriver(selection{value: "nomad"}, d.env(d.a, d.b, d.c))
	if err == nil || !strings.Contains(err.Error(), "passed over") ||
		!strings.Contains(err.Error(), "is a directory") {
		t.Errorf("not found: %v, want the skipped files named", err)
	}
}

// A candidate through a relative PATH entry, or an empty one on Unix, stops
// the lookup with the entry named (DRV-9).
func TestDriverLookupRelativeEntry(t *testing.T) {
	d := newLookupDirs(t)
	put(t, d.a, "nomad", 0o755)
	put(t, d.b, "nomad", 0o755)
	t.Chdir(filepath.Dir(d.a))
	_, err := findDriver(selection{value: "nomad"}, d.env("a", d.b))
	if err == nil || !strings.Contains(err.Error(), "relative PATH entry a") {
		t.Errorf("relative entry: %v, want it refused and named", err)
	}
	if isWindows {
		return
	}
	t.Chdir(d.a)
	_, err = findDriver(selection{value: "nomad"}, d.env("", d.b))
	if err == nil || !strings.Contains(err.Error(), "empty entry") {
		t.Errorf("empty entry: %v, want it refused", err)
	}
}

// No config file names a driver by path, whichever way the file was found
// (DRV-4); a path from the flag or the variable must be a driver's file that
// can be run (DRV-7).
func TestDriverLookupPaths(t *testing.T) {
	d := newLookupDirs(t)
	inA := put(t, d.a, "nomad", 0o755)
	for _, file := range []string{"/project/warden.toml", "/elsewhere/named.toml"} {
		_, err := findDriver(selection{value: inA, source: sourceConfig, file: file},
			d.env())
		var fe *driver.FixableError
		if !errors.As(err, &fe) ||
			!strings.Contains(err.Error(), "names a driver, not a file") ||
			!strings.Contains(fe.Fix, "--driver or WARDEN_DRIVER") {
			t.Errorf("a path in %s: %v, want it refused", file, err)
		}
	}
	other := filepath.Join(d.a, "nomad")
	if err := os.WriteFile(other, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		other: "is not a driver's file",
		filepath.Join(d.b, driverFileName("gone", isWindows)): "does not exist",
	} {
		_, err := findDriver(selection{value: path, source: sourceFlag}, d.env())
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", path, err, want)
		}
	}
	if isWindows {
		bat := filepath.Join(d.a, "warden-driver-nomad.bat")
		if err := os.WriteFile(bat, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := findDriver(selection{value: bat, source: sourceFlag}, d.env())
		if err == nil {
			t.Error("a batch file was taken for a driver (DRV-2)")
		}
	}
	if _, err := findDriver(selection{value: "Nomad"}, d.env()); err == nil {
		t.Error("a name with a capital letter was looked up")
	}
}

// driverCmd's lookup environment is this process's: PATH, the folder drivers
// are installed in, and warden's own directory with links resolved.
func TestHostLookupEnv(t *testing.T) {
	env, err := hostLookupEnv()
	if err != nil {
		t.Fatal(err)
	}
	if env.selfDir == "" || env.installDir != os.Getenv(envDriverDir) {
		t.Errorf("host lookup environment %+v", env)
	}
}

func (d lookupDirs) env(path ...string) lookupEnv {
	return lookupEnv{path: strings.Join(path, string(os.PathListSeparator)),
		selfDir: d.self, windows: isWindows}
}
