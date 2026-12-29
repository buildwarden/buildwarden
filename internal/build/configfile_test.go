package build

import (
	"testing"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// The default is the working directory's file, not the build context's: a
// [directory] argument naming a directory that holds a warden.toml does not make
// that file the one read.
func TestBuildContextConfigIsNotRead(t *testing.T) {
	wardentest.InConfigFiles(t, "")
	context := t.TempDir()
	wardentest.Write(t, context, "warden.toml", wardentest.OutputDirFile("from-context"))
	cfg, err := config.Load(wardentest.ConfigFlag())
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	req, err := unflagged().NewRequest(cfg, fakeSel(t, config.KindContainer), scriptIn(context))
	if err != nil {
		t.Fatalf("newRequest: %v", err)
	}
	if cfg.File != "" || req.OutputDir != "warden-output" {
		t.Errorf("config file %q, output directory %q; want none and the default",
			cfg.File, req.OutputDir)
	}
}
