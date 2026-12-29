package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/internal/drivers"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// installSandbox is an end-to-end sandbox in which the fake can only come from
// a registry, a directory that is named once it is whole: its files are where
// they were made first, so that the locations are shown to be relative. The
// environment keeps the fake beside warden off PATH.
func installSandbox(t *testing.T) (e *e2e, env []string, folder string) {
	t.Helper()
	b := &installBox{t: t, reg: filepath.Join(t.TempDir(), "made")}
	b.fakesListed("1.0.0", "1.1.0")
	e = newE2E(t)
	reg := filepath.Join(e.root, "a registry")
	if err := os.CopyFS(reg, os.DirFS(b.reg)); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(b.reg); err != nil {
		t.Fatal(err)
	}
	env = []string{"WARDEN_REGISTRIES" + "=" + reg, "PATH=" + t.TempDir()}
	// The default folder of each system, in the sandbox's own home.
	folder = filepath.Join(e.root, "home", ".local", "share", "warden", "drivers")
	switch runtime.GOOS {
	case "darwin":
		folder = filepath.Join(e.root, "home", "Library", "Application Support", "warden",
			"drivers")
	case "windows":
		folder = filepath.Join(e.root, "cache", "warden", "drivers")
	}
	return e, env, folder
}

// installFake installs the fake and puts the relay it starts beside it, which a
// real driver carries in its own file.
func (e *e2e) installFake(env []string, folder, what string) {
	e.t.Helper()
	_, stderr, code := e.run("", env, "driver", "install", what)
	wantExit(e.t, code, 0, stderr)
	if err := wardentest.CopyFile(filepath.Join(e.bin, wardentest.ExeName("stubrelay")),
		filepath.Join(folder, wardentest.ExeName("stubrelay")), 0o755); err != nil {
		e.t.Fatal(err)
	}
}

// A driver installed from a registry that was copied elsewhere whole runs the
// next build in place of the one beside warden, and driver.json says where it
// was found and its digest. Once it is removed, the one beside warden is back.
func TestE2EInstalledDriver(t *testing.T) {
	e, env, folder := installSandbox(t)
	file := filepath.Join(folder, drivers.FileName("fake", drivers.IsWindows))
	// warden resolves its own directory, and the temporary one is behind a link
	// on macOS and under a short name on some Windows machines.
	bin, err := filepath.EvalSymlinks(e.bin)
	if err != nil {
		t.Fatal(err)
	}
	beside := filepath.Join(bin, drivers.FileName("fake", drivers.IsWindows))
	built := func() (path, found, version, sum string) {
		t.Helper()
		_, stderr, code := e.run("", env, e.buildArgs()...)
		wantExit(t, code, 0, stderr)
		data, err := os.ReadFile(filepath.Join(e.out(), "driver.json"))
		if err != nil {
			t.Fatal(err)
		}
		var dj drivers.JSON
		if err := json.Unmarshal(data, &dj); err != nil {
			t.Fatal(err)
		}
		return dj.Path, dj.Found, dj.Version, dj.SHA256
	}
	e.installFake(env, folder, "fake@1.1.0")
	want, err := drivers.FileSHA256(fakeDriver(t, "1.1.0"))
	if err != nil {
		t.Fatal(err)
	}
	if p, found, v, sum := built(); p != file || found != "installed" || v != "1.1.0" ||
		sum != want {
		t.Errorf("the build ran %s, %s, %s, %s", p, found, v, sum)
	}
	out, stderr, code := e.run("", env, "driver", "which", "--driver", "fake", "--json")
	wantExit(t, code, 0, stderr)
	wantIn(t, "driver which", out, jsonOf(t, file))
	_, stderr, code = e.run("", env, "driver", "uninstall", "fake")
	wantExit(t, code, 0, stderr)
	wantIn(t, "uninstall", stderr, "builds now use "+beside+", which is beside warden")
	if p, found, _, _ := built(); p != beside || found != "beside-warden" {
		t.Errorf("the build after the uninstall ran %s, %s", p, found)
	}
	if strings.Contains(stderr, "ERROR") {
		t.Errorf("uninstall:\n%s", stderr)
	}
}
