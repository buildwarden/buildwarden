package config

import (
	"path/filepath"
	"testing"

	"github.com/buildwarden/buildwarden/internal/wardentest"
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
			wardentest.InConfigFiles(t, "")
			path := wardentest.Write(t, t.TempDir(), "ci.toml", "")
			wardentest.GiveConfigFlag(t, path)
			return "config: " + path + " (--config)"
		}},
		{"WARDEN_CONFIG", func(t *testing.T) string {
			wardentest.InConfigFiles(t, "")
			path := wardentest.Write(t, t.TempDir(), "ci.toml", "")
			t.Setenv("WARDEN_CONFIG", path)
			return "config: " + path + " (WARDEN_CONFIG)"
		}},
		{"a relative --config is printed absolute", func(t *testing.T) string {
			wd := wardentest.InConfigFiles(t, "")
			wardentest.Write(t, wd, "ci.toml", "")
			wardentest.GiveConfigFlag(t, "ci.toml")
			return "config: " + filepath.Join(filepath.Dir(wardentest.ConfigPath(t)), "ci.toml") +
				" (--config)"
		}},
		{"./warden.toml", func(t *testing.T) string {
			wardentest.InConfigFiles(t, "[output]\nverbose = false\n")
			return "config: " + wardentest.ConfigPath(t) + " (found in the working directory)"
		}},
		{"none", func(t *testing.T) string {
			wardentest.InConfigFiles(t, "")
			return none
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := tc.setup(t)
			cfg, err := Load(wardentest.ConfigFlag())
			if err != nil {
				t.Fatalf("LoadConfig: %v", err)
			}
			if got := FileLine(cfg); got != want {
				t.Errorf("got  %q\nwant %q", got, want)
			}
		})
	}
}
