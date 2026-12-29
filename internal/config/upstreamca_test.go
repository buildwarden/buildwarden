package main

import (
	"os"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
)

// The variable replaces the key, split on the operating system's path-list
// separator; LoadConfig no longer adds it to the key. (This was
// TestLoadConfig_UpstreamCACertsEnv, which asserted the variable's paths
// appended to LoadConfig's result.)
func TestUpstreamCAPaths(t *testing.T) {
	sep := string(os.PathListSeparator)
	t.Run("the variable alone", func(t *testing.T) {
		inConfigFiles(t, "")
		t.Setenv(driver.CAFromEnv, "/path/to/ca.pem"+sep+"/other/ca.crt")
		cfg, err := LoadConfig(configFlag())
		if err != nil {
			t.Fatal(err)
		}
		if len(cfg.Relay.UpstreamCACerts) != 0 {
			t.Errorf("LoadConfig put the variable in the key: "+
				"%q", cfg.Relay.UpstreamCACerts)
		}
		paths, source, err := upstreamCAPaths(cfg)
		if err != nil || source != driver.CAFromEnv ||
			strings.Join(paths, "|") != "/path/to/ca.pem|/other/ca.crt" {
			t.Errorf("got %q from %s, %v", paths, source, err)
		}
	})
	t.Run("the key alone", func(t *testing.T) {
		inConfigFiles(t, caKeyFile("/my/corp-ca.pem"))
		cfg, err := LoadConfig(configFlag())
		if err != nil {
			t.Fatal(err)
		}
		paths, source, err := upstreamCAPaths(cfg)
		if err != nil || source != driver.CAFromConfig ||
			strings.Join(paths, "|") != "/my/corp-ca.pem" {
			t.Errorf("got %q from %s, %v", paths, source, err)
		}
	})
	t.Run("an empty variable is not set", func(t *testing.T) {
		inConfigFiles(t, caKeyFile("/my/corp-ca.pem"))
		cfg, _ := LoadConfig(configFlag())
		_, source, err := upstreamCAPaths(cfg)
		if err != nil || source != driver.CAFromConfig {
			t.Errorf("source %s, %v", source, err)
		}
	})
}
