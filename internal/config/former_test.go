package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Naming that file as the config file is the message's second way out: it is
// then the config file, and nothing has stopped applying (a10).
func TestFormerUserConfigMayBeNamed(t *testing.T) {
	for name, give := range map[string]func(t *testing.T, path string){
		"--config":      giveConfigFlag,
		"WARDEN_CONFIG": giveConfigEnv,
	} {
		t.Run(name, func(t *testing.T) {
			inConfigFiles(t, notTOML)
			home, _ := os.UserHomeDir()
			dir := filepath.Join(home, ".config", "warden")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			former := write(t, dir, "config.toml", outputDirFile("former"))
			give(t, former)
			cfg, err := LoadConfig(configFlag())
			if err != nil || cfg.Build.OutputDir != "former" || cfg.File != former {
				t.Fatalf("LoadConfig = %+v, %v; want %s read as the config file",
					cfg, err, former)
			}
		})
	}
	t.Run("through a link to it", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("needs a symbolic link, which Windows restricts")
		}
		inConfigFiles(t, "")
		home, _ := os.UserHomeDir()
		dir := filepath.Join(home, ".config", "warden")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		former := write(t, dir, "config.toml", outputDirFile("former"))
		link := filepath.Join(t.TempDir(), "mine.toml")
		if err := os.Symlink(former, link); err != nil {
			t.Fatal(err)
		}
		giveConfigFlag(t, link)
		if _, err := LoadConfig(configFlag()); err != nil {
			t.Fatalf("LoadConfig: %v", err)
		}
	})
}

func TestFormerUserConfigEdges(t *testing.T) {
	t.Run("no home directory, nothing to look for", func(t *testing.T) {
		inConfigFiles(t, "")
		formerFile(t)
		t.Setenv("HOME", "")
		t.Setenv("USERPROFILE", "")
		if _, err := LoadConfig(configFlag()); err != nil {
			t.Fatalf("LoadConfig: %v", err)
		}
	})
	t.Run("no such file", func(t *testing.T) {
		inConfigFiles(t, "")
		if _, err := LoadConfig(configFlag()); err != nil {
			t.Fatalf("LoadConfig: %v", err)
		}
	})
	t.Run("a named file that does not exist is reported first", func(t *testing.T) {
		inConfigFiles(t, "")
		formerFile(t)
		missing := filepath.Join(t.TempDir(), "missing.toml")
		giveConfigFlag(t, missing)
		_, err := LoadConfig(configFlag())
		wantFixable(t, err, "config file "+missing+" (from --config) does not exist",
			"pass --config an existing file, or drop it to use WARDEN_CONFIG "+
				"or ./warden.toml")
	})
	t.Run("it is reported before the config file's syntax", func(t *testing.T) {
		inConfigFiles(t, notTOML)
		former := formerFile(t)
		_, err := LoadConfig(configFlag())
		wantFixable(t, err, former+formerMsg, formerFix)
	})
	t.Run("under sudo the fix says the variable is dropped", func(t *testing.T) {
		inConfigFiles(t, "")
		former := formerFile(t)
		t.Setenv("SUDO_USER", "you")
		_, err := LoadConfig(configFlag())
		wantFixable(t, err, former+formerMsg, formerSudoFix)
	})
	t.Run("without sudo it does not", func(t *testing.T) {
		inConfigFiles(t, "")
		former := formerFile(t)
		t.Setenv("SUDO_USER", "")
		_, err := LoadConfig(configFlag())
		wantFixable(t, err, former+formerMsg, formerFix)
	})
}

// The variable replaces the key. While this detection stands, both set is an
// error for the commands that use the CA paths (a5).
func TestFormerCAVariableAdded(t *testing.T) {
	const file = "/src/repo/warden.toml"
	cfg := &Config{File: file}
	if err := formerCAVariableAdded(cfg); err != nil {
		t.Errorf("the key unset: %v", err)
	}
	cfg.Relay.UpstreamCACerts = []string{"/etc/warden/corp.pem"}
	wantFixable(t, formerCAVariableAdded(cfg),
		"WARDEN_UPSTREAM_CA_CERTS and [relay] upstream_ca_certs in "+file+
			" are both set: the variable now replaces the key, and no longer "+
			"adds its paths to the key's",
		"put every path in one of the two, and unset the variable or remove the key")
}
