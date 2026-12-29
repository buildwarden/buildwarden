package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// A relative WARDEN_DRIVER_DIR stops every command that looks up a driver: it
// would be another folder in each directory, and so a repository's own.
func TestRelativeDriverDir(t *testing.T) {
	for _, args := range [][]string{{"build", "--driver", "qemu"}, {"build"},
		{"clean", "--driver", "qemu"}, {"driver", "list"}, {"driver", "which"},
		{"driver", "install", "qemu"}, {"driver", "uninstall", "qemu"},
		{"driver", "refresh"}, {"driver", "outdated"}, {"driver", "upgrade"},
		{"image", "list"}, {"image", "verify"}, {"image", "verify", "--driver", "qemu"}} {
		captureLog(t)
		inConfigFiles(t, "")
		t.Setenv(envDriverDir, "drivers")
		_, err := runWarden(t, args...)
		wantFixable(t, err, `WARDEN_DRIVER_DIR: "drivers" is not an absolute path`,
			"give WARDEN_DRIVER_DIR an absolute path")
	}
	if name, _, ok := extCommand([]string{"nomad", "x"}, isCommand); !ok || name != "nomad" {
		t.Error("warden nomad x is not looked up")
	} else {
		wantFixable(t, runExt(name, nil, ""), `WARDEN_DRIVER_DIR: "drivers" is not an absolute path`,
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
			captureLog(t)
			dir := inConfigFiles(t, tc.conf)
			_, err := runWarden(t, args...)
			msg = "[drivers] " + tc.key + " in " + filepath.Join(dir, projectConfig) +
				": a config file does not say where drivers " + tc.rest
			wantFixable(t, err, msg, tc.fix)
		}
		// driver list says it in a line, and lists.
		out, err := runWarden(t, "driver", "list")
		if err != nil || !strings.Contains(out, msg) || !strings.Contains(out, "qemu") {
			t.Errorf("driver list: %v\n%s", err, out)
		}
		if _, err := LoadConfig(configFlag()); err != nil {
			t.Errorf("the file cannot be read: %v", err)
		}
	}
}
