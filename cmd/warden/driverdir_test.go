package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/drivers"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// A relative WARDEN_DRIVER_DIR stops every command that looks up a driver: it
// would be another folder in each directory, and so a repository's own.
func TestRelativeDriverDir(t *testing.T) {
	for _, args := range [][]string{{"build", "--driver", "qemu"}, {"build"},
		{"clean", "--driver", "qemu"}, {"driver", "list"}, {"driver", "which"},
		{"driver", "install", "qemu"}, {"driver", "uninstall", "qemu"},
		{"driver", "refresh"}, {"driver", "outdated"}, {"driver", "upgrade"},
		{"image", "list"}, {"image", "verify"}, {"image", "verify", "--driver", "qemu"}} {
		wardentest.CaptureLog(t)
		wardentest.InConfigFiles(t, "")
		t.Setenv(drivers.EnvDir, "drivers")
		_, err := runWarden(t, args...)
		wardentest.WantFixable(t, err, `WARDEN_DRIVER_DIR: "drivers" is not an absolute path`,
			"give WARDEN_DRIVER_DIR an absolute path")
	}
	if name, _, ok := drivers.ExtCommand([]string{"nomad", "x"}, isCommand); !ok || name != "nomad" {
		t.Error("warden nomad x is not looked up")
	} else {
		wardentest.WantFixable(t, drivers.RunExt(name, nil, ""), `WARDEN_DRIVER_DIR: "drivers" is not an absolute path`,
			"give WARDEN_DRIVER_DIR an absolute path")
	}
}

// No config file says where drivers come from or are kept, whatever the type
// of its value. A command that looks up no driver is not stopped by the keys.
func TestDriverConfigKeys(t *testing.T) {
	for _, tc := range []struct{ conf, key, rest, fix string }{
		{"[drivers]\nregistries = [\"https://a.example\"]\n", "registries", "come from",
			"set WARDEN_REGISTRIES in the environment, and remove the key"},
		{"[drivers]\nregistries = \"\"\n", "registries", "come from",
			"set WARDEN_REGISTRIES in the environment, and remove the key"},
		{"[drivers]\ndir = \"bin\"\n", "dir", "are kept",
			"set WARDEN_DRIVER_DIR in the environment, and remove the key"},
	} {
		msg := ""
		for _, args := range [][]string{{"build", "--driver", "qemu"}, {"build"},
			{"clean"}, {"doctor"}, {"driver", "which"}, {"driver", "install", "qemu"},
			{"driver", "uninstall", "qemu"}, {"driver", "refresh"}, {"driver", "outdated"},
			{"driver", "upgrade"}} {
			wardentest.CaptureLog(t)
			dir := wardentest.InConfigFiles(t, tc.conf)
			_, err := runWarden(t, args...)
			msg = "[drivers] " + tc.key + " in " + filepath.Join(dir, config.ProjectFile) +
				": a config file does not say where drivers " + tc.rest
			wardentest.WantFixable(t, err, msg, tc.fix)
		}
		// driver list says it in a line, and lists.
		out, err := runWarden(t, "driver", "list")
		if err != nil || !strings.Contains(out, msg) || !strings.Contains(out, "qemu") {
			t.Errorf("driver list: %v\n%s", err, out)
		}
		if _, err := config.Load(wardentest.ConfigFlag()); err != nil {
			t.Errorf("the file cannot be read: %v", err)
		}
	}
}
