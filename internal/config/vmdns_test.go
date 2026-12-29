package main

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
)

func TestVMDNSAtLoad(t *testing.T) {
	tests := []struct {
		name, file string
		named      string // the file's name when --config names it elsewhere
		want       []netip.Addr
		source     string
	}{
		{name: "unset"},
		{name: "the config file", file: vmDNSFile(`"10.20.0.53", "10.20.0.54"`),
			want: addrList("10.20.0.53", "10.20.0.54"), source: "warden.toml"},
		{name: "a file without the key", file: "[vm]\ncpus = 2\n"},
		{name: "a file --config names, under its own name",
			file: vmDNSFile(`"10.30.0.53"`), named: "ci.toml",
			want: addrList("10.30.0.53"), source: "ci.toml"},
		// Loopback is left to the drivers' rules: vz's relay runs on the host.
		{name: "loopback accepted at load", file: vmDNSFile(`"127.0.0.1"`),
			want: addrList("127.0.0.1"), source: "warden.toml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.named == "" {
				inConfigFiles(t, tt.file)
			} else {
				inConfigFiles(t, "")
				giveConfigFlag(t, write(t, t.TempDir(), tt.named, tt.file))
			}
			cfg, err := LoadConfig(configFlag())
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(cfg.VM.DNSAddrs, tt.want) ||
				cfg.VM.DNSSource != tt.source {
				t.Fatalf("[vm] dns = %v (%q), want %v (%q)", cfg.VM.DNSAddrs,
					cfg.VM.DNSSource, tt.want, tt.source)
			}
		})
	}
}

func TestBadVMDNSFailsAtLoad(t *testing.T) {
	for entries, want := range map[string]string{
		`"fd00::53"`:                  "not IPv4",
		`"0.0.0.0"`:                   "unspecified",
		`"224.0.0.251"`:               "multicast",
		`"255.255.255.255"`:           "broadcast",
		`"dns.example.com"`:           "not an IP address",
		`"10.20.0.53", "10.20.0.300"`: "entry 1",
		``:                            "is empty",
	} {
		inConfigFiles(t, vmDNSFile(entries))
		_, err := LoadConfig(configFlag())
		var fe *driver.FixableError
		if !errors.As(err, &fe) ||
			!strings.Contains(fe.Msg, "[vm] dns in "+configPath(t)) ||
			!strings.Contains(fe.Msg, want) ||
			!strings.Contains(fe.Fix, "remove [vm] dns") {
			t.Errorf("dns = [%s]: err = %#v, want it to say %q", entries, err, want)
		}
	}
	// The empty list's fix is the one way to get the default.
	inConfigFiles(t, vmDNSFile(""))
	_, err := LoadConfig(configFlag())
	var fe *driver.FixableError
	if !errors.As(err, &fe) ||
		!strings.Contains(fe.Fix, "to use the host's resolvers") {
		t.Errorf("dns = []: err = %#v", err)
	}
}
