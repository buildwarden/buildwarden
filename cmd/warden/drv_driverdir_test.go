package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The folder: WARDEN_DRIVER_DIR, else each system's own place for a user's
// programs, and under sudo that of the user who ran it.
func TestDriverFolder(t *testing.T) {
	root := t.TempDir()
	at := func(parts ...string) string {
		return filepath.Join(append([]string{root}, parts...)...)
	}
	ana, other := at("ana"), at("root")
	inHome := func(home string) string {
		return filepath.Join(home, ".local", "share", "warden", "drivers")
	}
	for _, tc := range []struct {
		name, goos string
		euid       int
		env        map[string]string
		want       string
		sudo       bool
	}{
		{"Linux", "linux", 1000, map[string]string{"HOME": ana}, inHome(ana), false},
		{"XDG_DATA_HOME", "linux", 1000, map[string]string{"HOME": ana,
			"XDG_DATA_HOME": at("data")}, at("data", "warden", "drivers"), false},
		{"macOS", "darwin", 501, map[string]string{"HOME": ana, "XDG_DATA_HOME": at("data")},
			filepath.Join(ana, "Library", "Application Support", "warden", "drivers"), false},
		{"Windows", "windows", -1, map[string]string{"HOME": ana, "LOCALAPPDATA": at("local")},
			at("local", "warden", "drivers"), false},
		{"the variable", "linux", 1000, map[string]string{"HOME": ana,
			envDriverDir: at("x") + string(filepath.Separator)}, at("x"), false},
		{"no home", "linux", 1000, nil, "", false},
		{"no home on macOS", "darwin", 501, nil, "", false},
		{"no LOCALAPPDATA", "windows", -1, nil, "", false},
		{"a relative XDG_DATA_HOME", "linux", 1000, map[string]string{"HOME": ana,
			"XDG_DATA_HOME": "data"}, "", false},
		{"sudo, HOME root's", "linux", 0, map[string]string{"HOME": other, "SUDO_USER": "ana",
			"XDG_DATA_HOME": at("roots")}, inHome(ana), true},
		{"sudo, HOME the user's", "linux", 0, map[string]string{"HOME": ana,
			"SUDO_USER": "ana", "XDG_DATA_HOME": at("data")},
			at("data", "warden", "drivers"), true},
		{"sudo on macOS", "darwin", 0, map[string]string{"HOME": other, "SUDO_USER": "ana"},
			filepath.Join(ana, "Library", "Application Support", "warden", "drivers"), true},
		{"sudo with the variable", "linux", 0, map[string]string{"HOME": other,
			"SUDO_USER": "ana", envDriverDir: at("x")}, at("x"), false},
		{"sudo by a user with no home", "linux", 0, map[string]string{"HOME": other,
			"SUDO_USER": "eve"}, "", true},
		{"root logged in", "linux", 0, map[string]string{"HOME": other}, inHome(other), false},
		{"sudo by root", "linux", 0, map[string]string{"HOME": other, "SUDO_USER": "root"},
			inHome(other), false},
		{"SUDO_USER left over", "linux", 1000, map[string]string{"HOME": ana,
			"SUDO_USER": "eve"}, inHome(ana), false},
	} {
		got, err := folderFor(tc.goos, ana, tc.euid, tc.env).folder()
		if err != nil || got.dir != tc.want || got.sudo != tc.sudo {
			t.Errorf("%s: %+v, %v, want %s, sudo %v", tc.name, got, err, tc.want, tc.sudo)
		}
	}
}

// The three places of a lookup in order, each hiding the next, and the folder
// that is absent, not known, and warden's own or an entry of PATH (DRV-6,
// DRV-10).
func TestInstalledDriverLookup(t *testing.T) {
	d := newLookupDirs(t)
	folder := filepath.Join(filepath.Dir(d.a), "drivers")
	env := func(installDir string, path ...string) lookupEnv {
		e := d.env(path...)
		e.installDir = installDir
		return e
	}
	found := func(e lookupEnv) string {
		t.Helper()
		fd, err := findDriver(selection{value: "qemu"}, e)
		var none *notInstalledError
		if errors.As(err, &none) {
			return "none"
		}
		if err != nil {
			t.Fatal(err)
		}
		all := []string{fd.Found}
		for _, s := range fd.Shadowed {
			all = append(all, s.Found)
		}
		return strings.Join(all, " ")
	}
	if got := found(env(folder, d.a)); got != "none" { // it does not exist yet
		t.Errorf("with no folder: %s", got)
	}
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, d.self, "qemu", 0o755)
	if got := found(env(folder, d.a)); got != "beside-warden" {
		t.Errorf("with an empty folder: %s", got)
	}
	put(t, folder, "qemu", 0o755)
	if got := found(env(folder, d.a)); got != "installed beside-warden" {
		t.Errorf("installed: %s", got)
	}
	put(t, d.a, "qemu", 0o755)
	for _, tc := range []struct {
		env  lookupEnv
		want string
	}{
		{env(folder, d.a), "PATH installed beside-warden"},
		{env("", d.a), "PATH beside-warden"},
		// The folder on PATH is still the folder, and warden's own directory is
		// warden's own, whichever step met it.
		{env(folder, folder, d.a), "installed PATH beside-warden"},
		{env(d.self, d.a), "PATH beside-warden"},
	} {
		if got := found(tc.env); got != tc.want {
			t.Errorf("found %q, want %q", got, tc.want)
		}
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(filepath.Join(folder, "warden-driver-qemu"), 0o644); err != nil {
			t.Fatal(err)
		}
		fd, err := findDriver(selection{value: "qemu"}, env(folder, d.b))
		if err != nil || fd.Found != foundBeside || len(fd.Skipped) != 1 {
			t.Errorf("a file that cannot be run: %+v, %v", fd, err)
		}
	}
	// A name only the folder has is listed, and one it does not have names the
	// folder among the places searched, and how to install it.
	put(t, folder, "nomad", 0o755)
	if names := foundNames(env(folder, d.a)); !slices.Equal(names, []string{"nomad"}) {
		t.Errorf("names %v", names)
	}
	_, err := findDriver(selection{value: "vz"}, env(folder, d.a))
	file := driverFileName("vz", isWindows)
	wantFixable(t, err, `driver "vz" is not installed (searched PATH, then `+folder+
		", where warden installs drivers, then "+d.self+", where warden is installed)",
		"install it with `warden driver install vz`, put "+file+" on PATH or beside warden, "+
			"or name its file: --driver /path/to/"+file+". `warden driver list` shows the "+
			"drivers warden can find")
}

// folderFor is a folderHost with these variables, in which ana's home is home.
func folderFor(goos, home string, euid int, env map[string]string) folderHost {
	return folderHost{goos: goos, euid: euid, getenv: func(k string) string { return env[k] },
		homeOf: func(name string) (string, error) {
			if name != "ana" {
				return "", errors.New("no such user")
			}
			return home, nil
		}}
}
