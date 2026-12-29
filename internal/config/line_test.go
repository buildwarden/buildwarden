package main

import (
	"path/filepath"
	"testing"
)

// The config: line has four forms, the path absolute.
func TestConfigLineForms(t *testing.T) {
	const none = "config: none (no --config, no WARDEN_CONFIG, no ./warden.toml): " +
		"defaults apply"
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T) (want string)
	}{
		{"--config", func(t *testing.T) string {
			inConfigFiles(t, "")
			path := write(t, t.TempDir(), "ci.toml", "")
			giveConfigFlag(t, path)
			return "config: " + path + " (--config)"
		}},
		{"WARDEN_CONFIG", func(t *testing.T) string {
			inConfigFiles(t, "")
			path := write(t, t.TempDir(), "ci.toml", "")
			t.Setenv("WARDEN_CONFIG", path)
			return "config: " + path + " (WARDEN_CONFIG)"
		}},
		{"a relative --config is printed absolute", func(t *testing.T) string {
			wd := inConfigFiles(t, "")
			write(t, wd, "ci.toml", "")
			giveConfigFlag(t, "ci.toml")
			return "config: " + filepath.Join(filepath.Dir(configPath(t)), "ci.toml") +
				" (--config)"
		}},
		{"./warden.toml", func(t *testing.T) string {
			inConfigFiles(t, "[output]\nverbose = false\n")
			return "config: " + configPath(t) + " (found in the working directory)"
		}},
		{"none", func(t *testing.T) string {
			inConfigFiles(t, "")
			return none
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := tc.setup(t)
			cfg, err := LoadConfig(configFlag())
			if err != nil {
				t.Fatalf("LoadConfig: %v", err)
			}
			if got := configLine(cfg); got != want {
				t.Errorf("got  %q\nwant %q", got, want)
			}
		})
	}
}
