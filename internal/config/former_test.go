package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// Naming that file as the config file is the message's second way out: it is
// then the config file, and nothing has stopped applying (a10).
func TestFormerUserConfigMayBeNamed(t *testing.T) {
	for name, give := range map[string]func(t *testing.T, path string){
		"--config":      wardentest.GiveConfigFlag,
		"WARDEN_CONFIG": wardentest.GiveConfigEnv,
	} {
		t.Run(name, func(t *testing.T) {
			wardentest.InConfigFiles(t, wardentest.NotTOML)
			home, _ := os.UserHomeDir()
			dir := filepath.Join(home, ".config", "warden")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			former := wardentest.Write(t, dir, "config.toml", wardentest.OutputDirFile("former"))
			give(t, former)
			cfg, err := Load(wardentest.ConfigFlag())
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
		wardentest.InConfigFiles(t, "")
		home, _ := os.UserHomeDir()
		dir := filepath.Join(home, ".config", "warden")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		former := wardentest.Write(t, dir, "config.toml", wardentest.OutputDirFile("former"))
		link := filepath.Join(t.TempDir(), "mine.toml")
		if err := os.Symlink(former, link); err != nil {
			t.Fatal(err)
		}
		wardentest.GiveConfigFlag(t, link)
		if _, err := Load(wardentest.ConfigFlag()); err != nil {
			t.Fatalf("LoadConfig: %v", err)
		}
	})
}

func TestFormerUserConfigEdges(t *testing.T) {
	t.Run("no home directory, nothing to look for", func(t *testing.T) {
		wardentest.InConfigFiles(t, "")
		wardentest.FormerFile(t)
		t.Setenv("HOME", "")
		t.Setenv("USERPROFILE", "")
		if _, err := Load(wardentest.ConfigFlag()); err != nil {
			t.Fatalf("LoadConfig: %v", err)
		}
	})
	t.Run("no such file", func(t *testing.T) {
		wardentest.InConfigFiles(t, "")
		if _, err := Load(wardentest.ConfigFlag()); err != nil {
			t.Fatalf("LoadConfig: %v", err)
		}
	})
	t.Run("a named file that does not exist is reported first", func(t *testing.T) {
		wardentest.InConfigFiles(t, "")
		wardentest.FormerFile(t)
		missing := filepath.Join(t.TempDir(), "missing.toml")
		wardentest.GiveConfigFlag(t, missing)
		_, err := Load(wardentest.ConfigFlag())
		wardentest.WantFixable(t, err, "config file "+missing+" (from --config) does not exist",
			"pass --config an existing file, or drop it to use WARDEN_CONFIG "+
				"or ./warden.toml")
	})
	t.Run("it is reported before the config file's syntax", func(t *testing.T) {
		wardentest.InConfigFiles(t, wardentest.NotTOML)
		former := wardentest.FormerFile(t)
		_, err := Load(wardentest.ConfigFlag())
		wardentest.WantFixable(t, err, former+wardentest.FormerMsg, wardentest.FormerFix)
	})
	t.Run("under sudo the fix says the variable is dropped", func(t *testing.T) {
		wardentest.InConfigFiles(t, "")
		former := wardentest.FormerFile(t)
		t.Setenv("SUDO_USER", "you")
		_, err := Load(wardentest.ConfigFlag())
		wardentest.WantFixable(t, err, former+wardentest.FormerMsg, wardentest.FormerSudoFix)
	})
	t.Run("without sudo it does not", func(t *testing.T) {
		wardentest.InConfigFiles(t, "")
		former := wardentest.FormerFile(t)
		t.Setenv("SUDO_USER", "")
		_, err := Load(wardentest.ConfigFlag())
		wardentest.WantFixable(t, err, former+wardentest.FormerMsg, wardentest.FormerFix)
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
	wardentest.WantFixable(t, formerCAVariableAdded(cfg),
		"WARDEN_UPSTREAM_CA_CERTS and [relay] upstream_ca_certs in "+file+
			" are both set: the variable now replaces the key, and no longer "+
			"adds its paths to the key's",
		"put every path in one of the two, and unset the variable or remove the key")
}
