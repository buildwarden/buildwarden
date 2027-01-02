package main

import (
	"path/filepath"
	"testing"

	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// --config is a global flag. A command that reads no configuration accepts
// it and opens nothing, so a file that does not exist is not an error there.
func TestConfigFlagOnACommandThatReadsNoConfiguration(t *testing.T) {
	wardentest.InConfigFiles(t, wardentest.NotTOML)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	missing := filepath.Join(t.TempDir(), "missing.toml")
	if f := rootCmd.PersistentFlags().Lookup("config"); f == nil || f.Shorthand != "" {
		t.Fatalf("--config = %+v, want a global flag with no short form", f)
	}
	for _, args := range [][]string{
		{"--config", missing, "image", "list"},
		{"image", "list", "--config", missing},
		{"--config", missing, "--version"},
	} {
		t.Cleanup(func() {
			rootCmd.SetArgs(nil)
			_ = rootCmd.Flags().Set("version", "false")
		})
		if err := execute(args); err != nil {
			t.Errorf("warden %v: %v", args, err)
		}
	}
}
