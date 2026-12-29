package drivers

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// The lookup's order: a path, PATH in order, warden's directory (DRV-6); the
// copy there by identity, listed once (DRV-10).
func TestDriverLookupOrder(t *testing.T) {
	d := wardentest.NewLookupDirs(t)
	inA, inB, inSelf := wardentest.Put(t, d.A, "nomad", 0o755), wardentest.Put(t, d.B, "nomad", 0o755),
		wardentest.Put(t, d.Self, "nomad", 0o755)
	for _, tc := range []struct {
		name     string
		sel      Selection
		env      LookupEnv
		path     string
		found    string
		shadowed []Copy
	}{
		{"first PATH entry wins", Selection{Value: "nomad"}, lookupIn(d, d.A, d.B), inA,
			FoundOnPath, []Copy{{inB, FoundOnPath}, {inSelf, FoundBeside}}},
		{"the copy beside warden shadowed from an earlier entry", Selection{Value: "nomad"},
			lookupIn(d, d.A, d.Self), inA, FoundOnPath, []Copy{{inSelf, FoundBeside}}},
		{"not shadowed from a later entry", Selection{Value: "nomad"},
			lookupIn(d, d.Self, d.A), inSelf, FoundBeside, []Copy{{inA, FoundOnPath}}},
		{"warden's directory on PATH twice, listed once", Selection{Value: "nomad"},
			lookupIn(d, d.Self, d.Self), inSelf, FoundBeside, nil},
		{"warden's directory when PATH has none", Selection{Value: "nomad"},
			lookupIn(d, d.C), inSelf, FoundBeside, nil},
		{"a path is used as given", Selection{Value: inB, Source: config.SourceFlag},
			lookupIn(d, d.A), inB, FoundByPath, []Copy{{inA, FoundOnPath},
				{inSelf, FoundBeside}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fd, err := Find(tc.sel, tc.env)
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

// warden's directory reached through a symbolic link is still
// warden's directory, and a path through a link is followed (DRV-7, DRV-10).
func TestDriverLookupSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need privileges on Windows")
	}
	d := wardentest.NewLookupDirs(t)
	inSelf := wardentest.Put(t, d.Self, "nomad", 0o755)
	link := filepath.Join(filepath.Dir(d.Self), "link")
	if err := os.Symlink(d.Self, link); err != nil {
		t.Fatal(err)
	}
	fd, err := Find(Selection{Value: "nomad"}, lookupIn(d, link, d.Self))
	if err != nil {
		t.Fatal(err)
	}
	if fd.Found != FoundBeside || len(fd.Shadowed) != 0 {
		t.Errorf("found %+v, want the copy beside warden once", fd)
	}
	file := filepath.Join(d.A, FileName("nomad", false))
	if err := os.Symlink(inSelf, file); err != nil {
		t.Fatal(err)
	}
	fd, err = Find(Selection{Value: file, Source: config.SourceEnv}, lookupIn(d))
	if err != nil || fd.Path != file || fd.Found != FoundByPath {
		t.Errorf("a path through a link: %+v, %v", fd, err)
	}
}

// A directory, and a file that cannot be executed, are passed over, listed
// as skipped and named in the not-found error (DRV-8).
func TestDriverLookupSkips(t *testing.T) {
	d := wardentest.NewLookupDirs(t)
	dirNamed := filepath.Join(d.A, FileName("nomad", IsWindows))
	if err := os.Mkdir(dirNamed, 0o755); err != nil {
		t.Fatal(err)
	}
	want := 1
	inC := wardentest.Put(t, d.C, "nomad", 0o755)
	if !IsWindows {
		wardentest.Put(t, d.B, "nomad", 0o644)
		want = 2
	}
	fd, err := Find(Selection{Value: "nomad"}, lookupIn(d, d.A, d.B, d.C))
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
	_, err = Find(Selection{Value: "nomad"}, lookupIn(d, d.A, d.B, d.C))
	if err == nil || !strings.Contains(err.Error(), "passed over") ||
		!strings.Contains(err.Error(), "is a directory") {
		t.Errorf("not found: %v, want the skipped files named", err)
	}
}

// A candidate through a relative PATH entry, or an empty one on Unix, stops
// the lookup with the entry named (DRV-9).
func TestDriverLookupRelativeEntry(t *testing.T) {
	d := wardentest.NewLookupDirs(t)
	wardentest.Put(t, d.A, "nomad", 0o755)
	wardentest.Put(t, d.B, "nomad", 0o755)
	t.Chdir(filepath.Dir(d.A))
	_, err := Find(Selection{Value: "nomad"}, lookupIn(d, "a", d.B))
	if err == nil || !strings.Contains(err.Error(), "relative PATH entry a") {
		t.Errorf("relative entry: %v, want it refused and named", err)
	}
	if IsWindows {
		return
	}
	t.Chdir(d.A)
	_, err = Find(Selection{Value: "nomad"}, lookupIn(d, "", d.B))
	if err == nil || !strings.Contains(err.Error(), "empty entry") {
		t.Errorf("empty entry: %v, want it refused", err)
	}
}

// No config file names a driver by path, whichever way the file was found
// (DRV-4); a path from the flag or the variable must be a driver's file that
// can be run (DRV-7).
func TestDriverLookupPaths(t *testing.T) {
	d := wardentest.NewLookupDirs(t)
	inA := wardentest.Put(t, d.A, "nomad", 0o755)
	for _, file := range []string{"/project/warden.toml", "/elsewhere/named.toml"} {
		_, err := Find(Selection{Value: inA, Source: config.SourceFile, file: file},
			lookupIn(d))
		var fe *driver.FixableError
		if !errors.As(err, &fe) ||
			!strings.Contains(err.Error(), "names a driver, not a file") ||
			!strings.Contains(fe.Fix, "--driver or WARDEN_DRIVER") {
			t.Errorf("a path in %s: %v, want it refused", file, err)
		}
	}
	other := filepath.Join(d.A, "nomad")
	if err := os.WriteFile(other, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		other: "is not a driver's file",
		filepath.Join(d.B, FileName("gone", IsWindows)): "does not exist",
	} {
		_, err := Find(Selection{Value: path, Source: config.SourceFlag}, lookupIn(d))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", path, err, want)
		}
	}
	if IsWindows {
		bat := filepath.Join(d.A, "warden-driver-nomad.bat")
		if err := os.WriteFile(bat, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := Find(Selection{Value: bat, Source: config.SourceFlag}, lookupIn(d))
		if err == nil {
			t.Error("a batch file was taken for a driver (DRV-2)")
		}
	}
	if _, err := Find(Selection{Value: "Nomad"}, lookupIn(d)); err == nil {
		t.Error("a name with a capital letter was looked up")
	}
}

// driverCmd's lookup environment is this process's: PATH, the folder drivers
// are installed in, and warden's own directory with links resolved.
func TestHostLookupEnv(t *testing.T) {
	env, err := HostLookupEnv()
	if err != nil {
		t.Fatal(err)
	}
	if env.SelfDir == "" || env.InstallDir != os.Getenv(EnvDir) {
		t.Errorf("host lookup environment %+v", env)
	}
}

// lookupIn is the environment of a lookup in d, with path as PATH.
func lookupIn(d wardentest.LookupDirs, path ...string) LookupEnv {
	return LookupEnv{path: strings.Join(path, string(os.PathListSeparator)),
		SelfDir: d.Self, Windows: IsWindows}
}
