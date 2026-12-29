package config

import (
	"errors"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/buildlink"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

func TestResolveBuildLinkPrecedence(t *testing.T) {
	tests := []struct {
		name, file, flag string
		named            string // the file's name when --config names it elsewhere
		want, source     string
	}{
		{name: "default with no config file", want: buildlink.DefaultCIDR,
			source: "default"},
		{name: "the config file", file: "100.126.0.0/30", want: "100.126.0.0/30",
			source: "warden.toml"},
		{name: "flag over the file", file: "100.125.0.0/30", flag: "100.124.0.4/30",
			want: "100.124.0.4/30", source: "--build-link"},
		{name: "a file --config names, under its own name", file: "100.125.0.0/30",
			named: "ci.toml", want: "100.125.0.0/30", source: "ci.toml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.named == "" {
				wardentest.InConfigFiles(t, buildLinkFile(tt.file))
			} else {
				wardentest.InConfigFiles(t, "")
				wardentest.GiveConfigFlag(t,
					wardentest.Write(t, t.TempDir(), tt.named, buildLinkFile(tt.file)))
			}
			cfg, err := Load(wardentest.ConfigFlag())
			if err != nil {
				t.Fatal(err)
			}
			link, source, err := ResolveBuildLink(cfg, tt.flag)
			if err != nil {
				t.Fatal(err)
			}
			if link.String() != tt.want || source != tt.source {
				t.Fatalf("resolved %s (%s), want %s (%s)", link, source, tt.want,
					tt.source)
			}
		})
	}
}

func TestBadBuildLinkFailsAtLoad(t *testing.T) {
	for _, bad := range []string{"100.126.0.1/30", "100.126.0.0/29", "10.0.2.0/30",
		"127.0.0.0/30", "nonsense"} {
		wardentest.InConfigFiles(t, buildLinkFile(bad))
		_, err := Load(wardentest.ConfigFlag())
		var fe *driver.FixableError
		if !errors.As(err, &fe) || !strings.Contains(fe.Msg,
			"[vm] build_link in "+wardentest.ConfigPath(t)) ||
			!strings.Contains(fe.Fix, exampleBuildLink) {
			t.Errorf("%s: err = %#v", bad, err)
		}
	}
}

// TestBuildLinkInHyperVNATLoads: the Hyper-V NAT is read back from the host
// and checked by the hyperv driver, so config load does not refuse a link
// in its default prefix (native F3: that refusal named the default while the
// host's NAT was elsewhere).
func TestBuildLinkInHyperVNATLoads(t *testing.T) {
	for _, link := range []string{"192.168.250.4/30", "192.168.240.252/30"} {
		wardentest.InConfigFiles(t, buildLinkFile(link))
		cfg, err := Load(wardentest.ConfigFlag())
		if err != nil || cfg.VM.BuildLink != link {
			t.Errorf("%s: cfg %+v, err = %v", link, cfg.VM, err)
		}
	}
}

func TestBuildLinkFlagChecked(t *testing.T) {
	wardentest.InConfigFiles(t, "")
	cfg, err := Load(wardentest.ConfigFlag())
	if err != nil {
		t.Fatal(err)
	}
	for flag, want := range map[string]string{
		"100.64.87.8/30": "the container driver's network",
		"100.64.90.0/30": "the firecracker driver's upstream range",
		"10.0.2.0/30":    "qemu's user-mode network",
		"100.126.0.2/30": "did you mean 100.126.0.0/30",
	} {
		_, _, err := ResolveBuildLink(cfg, flag)
		var fe *driver.FixableError
		if !errors.As(err, &fe) || !strings.Contains(fe.Msg, "--build-link") ||
			!strings.Contains(fe.Msg, want) {
			t.Errorf("%s: err = %v, want it to name %q", flag, err, want)
		}
	}
}

func buildLinkFile(link string) string {
	if link == "" {
		return ""
	}
	return "[vm]\nbuild_link = \"" + link + "\"\n"
}
