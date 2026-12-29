// TRANSITIONAL(one-config-file): removed with config_former.go.

package main

import (
	"testing"
)

// configCommands are the six commands that read configuration, each stopped
// by the first error of its configuration load.
var configCommands = map[string]func() error{
	"build":         func() error { return runBuild(buildCmd, nil) },
	"shell":         func() error { return runShell(shellCmd, nil) },
	"clean":         func() error { return runClean(cleanCmd, nil) },
	"doctor":        func() error { return doctorCmd.RunE(doctorCmd, nil) },
	"setup":         func() error { return setupCmd.RunE(setupCmd, nil) },
	"image prepare": func() error { return runImagePrepare(imagePrepareCmd, nil) },
}

// An existing ~/.config/warden/config.toml is an error on every command that
// reads configuration, whichever way the config file was chosen: its
// settings applied yesterday and apply to nothing now. The file is never
// opened.
func TestFormerUserConfigIsAnError(t *testing.T) {
	chosen := map[string]func(t *testing.T){
		"no config file": func(*testing.T) {},
		"./warden.toml":  func(t *testing.T) { write(t, ".", projectConfig, "") },
		"--config naming another file": func(t *testing.T) {
			giveConfigFlag(t, write(t, t.TempDir(), "ci.toml", ""))
		},
		"WARDEN_CONFIG naming another file": func(t *testing.T) {
			giveConfigEnv(t, write(t, t.TempDir(), "ci.toml", ""))
		},
	}
	for how, choose := range chosen {
		for name, run := range configCommands {
			t.Run(name+" with "+how, func(t *testing.T) {
				inConfigFiles(t, "")
				former := formerFile(t)
				choose(t)
				captureLog(t)
				wantFixable(t, run(), former+formerMsg, formerFix)
			})
		}
	}
}
