package config

import (
	"bytes"
	"slices"
	"testing"

	"github.com/buildwarden/buildwarden/driver/buildlink"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

func TestUpstreamAllowFromTheFile(t *testing.T) {
	for _, tt := range []struct {
		name, file string
		want       []string
		source     string
	}{
		{"unset", "[vm]\ncpus = 2\n", nil, ""},
		// Unlike dns = [], which would leave a relay no resolver, an empty
		// list says what the default is.
		{"empty is no exceptions", wardentest.UpstreamAllowFile(""), nil, ""},
		{"set", wardentest.UpstreamAllowFile(`"10.20.0.80", "192.168.7.0/24"`),
			[]string{"10.20.0.80", "192.168.7.0/24"}, "warden.toml"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			wardentest.InConfigFiles(t, tt.file)
			cfg, err := Load(wardentest.ConfigFlag())
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(cfg.VM.UpstreamAllow, tt.want) ||
				cfg.VM.UpstreamAllowSource != tt.source {
				t.Errorf("got %v (%q), want %v (%q)", cfg.VM.UpstreamAllow,
					cfg.VM.UpstreamAllowSource, tt.want, tt.source)
			}
		})
	}
}

// Each reason, with the file and the fix. An entry inside the build link is
// TestUpstreamAllowInsideTheLink's.
func TestBadUpstreamAllow(t *testing.T) {
	for entry, reason := range map[string]string{
		"mirror.example": "is not an IPv4 address or network",
		"10.20.0.80/24":  "is not a network address (did you mean 10.20.0.0/24?)",
		"203.0.113.7": "is not a private or link-local address: a build reaches " +
			"public addresses without it, and never loopback",
	} {
		wardentest.InConfigFiles(t, wardentest.UpstreamAllowFile(`"10.20.0.80", "`+entry+`"`))
		cfg, err := Load(wardentest.ConfigFlag())
		if err != nil {
			t.Fatal(err)
		}
		_, err = ResolveUpstreamAllow(cfg, buildlink.Default(), func(line string) {
			t.Errorf("printed %q", line)
		})
		wardentest.WantUpstreamAllowError(t, err, "warden.toml", entry, reason)
	}
}

func TestDoctorUpstreamAllow(t *testing.T) {
	for file, want := range map[string]string{
		wardentest.UpstreamAllowFile(`"10.20.0.80"`): "Builds may reach 10.20.0.80 through the relay " +
			"([vm] upstream_allow in warden.toml)\n",
		"[vm]\ncpus = 2\n": "",
	} {
		wardentest.InConfigFiles(t, file)
		cfg, err := Load(wardentest.ConfigFlag())
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := DoctorUpstreamAllow(&out, cfg, ""); err != nil || out.String() != want {
			t.Errorf("%q: printed %q, %v", file, out.String(), err)
		}
	}
}
