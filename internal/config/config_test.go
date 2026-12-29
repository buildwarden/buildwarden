package config

import (
	"testing"

	"github.com/buildwarden/buildwarden/internal/wardentest"
)

func TestLoadConfig_ProjectFile(t *testing.T) {
	wardentest.InConfigFiles(t, `[runtime]
cli = "podman"

[output]
verbose = true
`)
	cfg, err := Load(wardentest.ConfigFlag())
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !cfg.Output.Verbose {
		t.Error("verbose = false, want true")
	}
}

func TestLoadConfig_EnvOverrides(t *testing.T) {
	wardentest.InConfigFiles(t, "")
	t.Setenv("NO_COLOR", "1")
	t.Setenv("WARDEN_VERBOSE", "1")

	cfg, err := Load(wardentest.ConfigFlag())
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Output.Color != "never" {
		t.Errorf("color = %q, want never", cfg.Output.Color)
	}
	if !cfg.Output.Verbose {
		t.Error("verbose = false, want true")
	}
}

func TestLoadConfig_UpstreamCACertsToml(t *testing.T) {
	wardentest.InConfigFiles(t, `[relay]
upstream_ca_certs = ["/my/corp-ca.pem"]
system_ca_bundle = false
`)
	cfg, err := Load(wardentest.ConfigFlag())
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(cfg.Relay.UpstreamCACerts) != 1 {
		t.Fatalf("got %d certs, want 1", len(cfg.Relay.UpstreamCACerts))
	}
	if cfg.Relay.UpstreamCACerts[0] != "/my/corp-ca.pem" {
		t.Errorf("cert[0] = %q, want /my/corp-ca.pem",
			cfg.Relay.UpstreamCACerts[0])
	}
	if cfg.Relay.SystemCABundle == nil || *cfg.Relay.SystemCABundle {
		t.Error("system_ca_bundle should be false")
	}
}
