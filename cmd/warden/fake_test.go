package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/drivers"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// fakeSel is the fake, selected for a build of its first guest, of kind.
func fakeSel(t *testing.T, kind string) *drivers.Selected {
	t.Helper()
	var cfg config.Config
	cfg.Runtime.Driver, cfg.Runtime.DriverSource = wardentest.UseFake(t, kind), config.SourceFlag
	c, err := new(drivers.Chooser).SelectForBuild(&cfg, drivers.ReachInstalled)
	if err != nil {
		t.Fatal(err)
	}
	return c.Driver
}

// requestFor is the request of a build of the fake, for a guest of kind, with the
// flags of flagBuild.
func requestFor(t *testing.T, cfg *config.Config, kind string) (*driver.BuildRequest, error) {
	t.Helper()
	dir, sd := t.TempDir(), fakeSel(t, kind)
	nameInput(t, dir, kind)
	in, err := flagBuild.ResolveInput(cfg, sd, "build", []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	return flagBuild.NewRequest(cfg, sd, in)
}

// deadBuild leaves the files of a build of drv whose warden died: a record,
// a state file, a stage directory under tmp and a lock nobody holds.
func deadBuild(t *testing.T, drv, id, tmp string, linked bool) drivers.Record {
	t.Helper()
	rec := drivers.Record{Driver: drv, ID: id, Path: "/opt/warden-driver-" + drv,
		Linked: linked, Contract: drivers.ContractVersion, TempDir: tmp,
		StageDir:   drivers.StageDir(tmp, id),
		ConfigFile: filepath.Join(tmp, "warden.toml"), Args: []string{"--runtime=podman"}}
	if !linked {
		rec.SHA256 = "9f2c"
	}
	live, err := drivers.StartRecord(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(rec.StageDir, 0o700); err != nil {
		t.Fatal(err)
	}
	wardentest.Write(t, rec.StageDir, "build.sh", "true\n")
	state := []byte(`{"runtime":"podman"}`)
	if err := os.WriteFile(live.StatePath(), state, 0o600); err != nil {
		t.Fatal(err)
	}
	live.Keep()
	return rec
}

// folderFor is a drivers.FolderHost with these variables, in which ana's home is home.
func folderFor(goos, home string, euid int, env map[string]string) drivers.FolderHost {
	return drivers.FolderHost{GOOS: goos, Euid: euid, Getenv: func(k string) string { return env[k] },
		HomeOf: func(name string) (string, error) {
			if name != "ana" {
				return "", errors.New("no such user")
			}
			return home, nil
		}}
}
