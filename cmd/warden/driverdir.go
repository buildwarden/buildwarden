package main

import (
	"os"
	"os/user"
	"path/filepath"
	"runtime"

	"github.com/buildwarden/buildwarden/driver"
)

// The folder warden installs drivers in, one file for each name. It is the
// user's, or the one WARDEN_DRIVER_DIR names, and no config file sets it: with
// a relative path or a config file, a cloned repository could supply a driver.

const (
	envDriverDir  = "WARDEN_DRIVER_DIR"
	envRegistries = "WARDEN_REGISTRIES"
)

// folderHost is what the folder is formed from. Tests replace it.
type folderHost struct {
	goos   string
	getenv func(string) string
	euid   int
	// homeOf is the home directory of a user, by name.
	homeOf func(name string) (string, error)
}

var thisFolderHost = func() folderHost {
	return folderHost{goos: runtime.GOOS, getenv: os.Getenv, euid: os.Geteuid(),
		homeOf: func(name string) (string, error) {
			u, err := user.Lookup(name)
			if err != nil {
				return "", err
			}
			return u.HomeDir, nil
		}}
}

// driverFolder is the folder drivers are installed in.
type driverFolder struct {
	// dir is absolute, or empty when WARDEN_DRIVER_DIR is not set and no
	// default can be formed.
	dir string
	// sudo: it is the folder of the user who ran sudo, and warden is root.
	sudo bool
}

// hostDriverFolder is the folder of this process.
func hostDriverFolder() (driverFolder, error) { return thisFolderHost().folder() }

func (h folderHost) folder() (driverFolder, error) {
	dir := h.getenv(envDriverDir)
	if dir == "" {
		return h.defaultFolder(), nil
	}
	if !filepath.IsAbs(dir) {
		return driverFolder{}, driver.Fixable("give "+envDriverDir+" an absolute path",
			"%s: %q is not an absolute path", envDriverDir, dir)
	}
	return driverFolder{dir: filepath.Clean(dir)}, nil
}

// defaultFolder is the user's folder. Under sudo the user is the one who ran
// it, so that sudo warden setup runs the driver that user's builds run;
// XDG_DATA_HOME counts then only when HOME is still theirs, since it is
// otherwise root's.
func (h folderHost) defaultFolder() driverFolder {
	if h.goos == "windows" {
		return folderUnder(h.getenv("LOCALAPPDATA"), false)
	}
	home, data := h.getenv("HOME"), h.getenv("XDG_DATA_HOME")
	name := h.getenv("SUDO_USER")
	sudo := h.euid == 0 && name != "" && name != "root"
	if sudo {
		theirs, err := h.homeOf(name)
		if err != nil {
			return driverFolder{sudo: true}
		}
		if home != theirs {
			home, data = theirs, ""
		}
	}
	if h.goos == "darwin" {
		if home == "" {
			return driverFolder{sudo: sudo}
		}
		return folderUnder(filepath.Join(home, "Library", "Application Support"), sudo)
	}
	if data == "" && home != "" {
		data = filepath.Join(home, ".local", "share")
	}
	return folderUnder(data, sudo)
}

// folderUnder is warden's folder in the directory data, where programs keep a
// user's files, and none when that is not an absolute path.
func folderUnder(data string, sudo bool) driverFolder {
	if !filepath.IsAbs(data) {
		return driverFolder{sudo: sudo}
	}
	return driverFolder{dir: filepath.Join(data, "warden", "drivers"), sudo: sudo}
}

// checkDriverKeys refuses the two keys that would let a config file say which
// program runs on the host: where drivers come from, and where they are kept.
// Every command that looks up a driver by a config file calls it.
func checkDriverKeys(cfg *Config) error {
	refuse := func(key, what, variable string) error {
		return driver.Fixable("set "+variable+" in the environment, and remove the key",
			"[drivers] %s in %s: a config file does not say where drivers %s", key,
			driver.EscapeOutside(cfg.File), what)
	}
	if cfg.Drivers.Registries != nil {
		return refuse("registries", "come from", envRegistries)
	}
	if cfg.Drivers.Dir != nil {
		return refuse("dir", "are kept", envDriverDir)
	}
	return nil
}
