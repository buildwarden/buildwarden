package drivers

import (
	"os"
	"os/user"
	"path/filepath"
	"runtime"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/config"
)

// The folder warden installs drivers in, one file for each name. It is the
// user's, or the one WARDEN_DRIVER_DIR names, and no config file sets it: with
// a relative path or a config file, a cloned repository could supply a driver.

// The variables for the folder of the installed drivers and for the registries.
const (
	EnvDir        = "WARDEN_DRIVER_DIR"
	envRegistries = "WARDEN_REGISTRIES"
)

// FolderHost is what the folder is formed from. Tests replace it.
type FolderHost struct {
	GOOS   string
	Getenv func(string) string
	Euid   int
	// HomeOf is the home directory of a user, by name.
	HomeOf func(name string) (string, error)
}

// ThisFolderHost is what this process forms the folder from. Tests replace it.
var ThisFolderHost = func() FolderHost {
	return FolderHost{GOOS: runtime.GOOS, Getenv: os.Getenv, Euid: os.Geteuid(),
		HomeOf: func(name string) (string, error) {
			u, err := user.Lookup(name)
			if err != nil {
				return "", err
			}
			return u.HomeDir, nil
		}}
}

// Folder is the folder drivers are installed in.
type Folder struct {
	// Dir is absolute, or empty when WARDEN_DRIVER_DIR is not set and no
	// default can be formed.
	Dir string
	// Sudo: it is the folder of the user who ran sudo, and warden is root.
	Sudo bool
}

// HostFolder is the folder of this process.
func HostFolder() (Folder, error) { return ThisFolderHost().Folder() }

// Folder is WARDEN_DRIVER_DIR's folder, else the user's.
func (h FolderHost) Folder() (Folder, error) {
	dir := h.Getenv(EnvDir)
	if dir == "" {
		return h.DefaultFolder(), nil
	}
	if !filepath.IsAbs(dir) {
		return Folder{}, driver.Fixable("give "+EnvDir+" an absolute path",
			"%s: %q is not an absolute path", EnvDir, dir)
	}
	return Folder{Dir: filepath.Clean(dir)}, nil
}

// DefaultFolder is the user's folder. Under sudo the user is the one who ran
// it, so that sudo warden setup runs the driver that user's builds run;
// XDG_DATA_HOME counts then only when HOME is still theirs, since it is
// otherwise root's.
func (h FolderHost) DefaultFolder() Folder {
	if h.GOOS == "windows" {
		return folderUnder(h.Getenv("LOCALAPPDATA"), false)
	}
	home, data := h.Getenv("HOME"), h.Getenv("XDG_DATA_HOME")
	name := h.Getenv("SUDO_USER")
	sudo := h.Euid == 0 && name != "" && name != "root"
	if sudo {
		theirs, err := h.HomeOf(name)
		if err != nil {
			return Folder{Sudo: true}
		}
		if home != theirs {
			home, data = theirs, ""
		}
	}
	if h.GOOS == "darwin" {
		if home == "" {
			return Folder{Sudo: sudo}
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
func folderUnder(data string, sudo bool) Folder {
	if !filepath.IsAbs(data) {
		return Folder{Sudo: sudo}
	}
	return Folder{Dir: filepath.Join(data, "warden", "drivers"), Sudo: sudo}
}

// CheckKeys refuses the two keys that would let a config file say which
// program runs on the host: where drivers come from, and where they are kept.
// Every command that looks up a driver by a config file calls it.
func CheckKeys(cfg *config.Config) error {
	refuse := func(key, what, variable string) error {
		return driver.Fixable("set "+variable+" in the environment, and remove the key",
			"[drivers] %s in %s: a config file does not say where drivers %s", key,
			driver.EscapeOutside(cfg.File), what)
	}
	if cfg.Drivers.Registries != nil {
		return refuse("registries", "come from", envRegistries)
	}
	if cfg.Drivers.Dir != nil {
		return refuse("dir", "are kept", EnvDir)
	}
	return nil
}
