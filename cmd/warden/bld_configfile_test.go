package main

import "testing"

// The default is the working directory's file, not the build context's: a
// [directory] argument naming a directory that holds a warden.toml does not make
// that file the one read.
func TestBuildContextConfigIsNotRead(t *testing.T) {
	inConfigFiles(t, "")
	context := t.TempDir()
	write(t, context, "warden.toml", outputDirFile("from-context"))
	cfg, err := LoadConfig(configFlag())
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	req, err := unflagged().newRequest(cfg, fakeSel(t, kindContainer), scriptIn(context))
	if err != nil {
		t.Fatalf("newRequest: %v", err)
	}
	if cfg.File != "" || req.OutputDir != "warden-output" {
		t.Errorf("config file %q, output directory %q; want none and the default",
			cfg.File, req.OutputDir)
	}
}
