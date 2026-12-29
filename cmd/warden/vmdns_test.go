package main

import (
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
)

// inConfigFiles runs the test from a fresh working directory, with body as
// its warden.toml when body is not empty, and returns that directory. The
// home directory is a fresh one, so that no test meets the transitional
// error for a ~/.config/warden/config.toml of whoever runs the tests. The
// variables that name the config file, the build's input, the runtime, the relay
// image, the driver and the CA paths start unset, and --config and the flags a case sets for the runtime,
// the driver and --tmpdir are cleared when the test ends, so a case sees only
// the levels it sets. It enters the directory as a shell does, setting PWD,
// so the paths warden prints are the directory as t.TempDir named it, not
// the one the kernel gives with every symbolic link resolved (macOS's
// $TMPDIR is under /var, a link to /private/var).
func inConfigFiles(t *testing.T, body string) string {
	t.Helper()
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, name := range []string{configFromEnv, "WARDEN_CTR_CLI", envRelayImage,
		inputVars.dockerfile, inputVars.script, inputVars.image, "WARDEN_DRIVER", sourceGuestEnv, envDriverPrefer, "WARDEN_UPSTREAM_CA_CERTS"} {
		t.Setenv(name, "")
	}
	// No command line has been scanned: the driver's flags are none.
	driverFlags = newScan()
	t.Cleanup(func() {
		driverFlags = newScan()
		flagDriver, flagBuild.tempDir = "", ""
		flagConfig = ""
		rootCmd.PersistentFlags().Lookup("config").Changed = false
	})
	if body != "" {
		write(t, dir, projectConfig, body)
	}
	t.Chdir(dir)
	return dir
}

// loadConfig reads the config file as the commands do.
func loadConfig() (*Config, error) {
	return LoadConfig(rootFlagChanged("config"), flagConfig)
}

// giveConfigFlag passes --config on the command line, as cobra records a
// flag that was given; an empty path is given too.
func giveConfigFlag(t *testing.T, path string) {
	t.Helper()
	if err := rootCmd.PersistentFlags().Set("config", path); err != nil {
		t.Fatal(err)
	}
}

// configPath is the path a message gives the working directory's
// warden.toml: absolute, as the working directory names itself.
func configPath(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(wd, projectConfig)
}

func vmDNSFile(entries string) string { return "[vm]\ndns = [" + entries + "]\n" }

func addrList(ss ...string) []netip.Addr {
	out := make([]netip.Addr, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParseAddr(s)
	}
	return out
}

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
			cfg, err := loadConfig()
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
		_, err := loadConfig()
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
	_, err := loadConfig()
	var fe *driver.FixableError
	if !errors.As(err, &fe) ||
		!strings.Contains(fe.Fix, "to use the host's resolvers") {
		t.Errorf("dns = []: err = %#v", err)
	}
}

func TestBuildRequestDNSForVMDriversOnly(t *testing.T) {
	defer func() { flagDriver = "" }()
	proj := inConfigFiles(t, vmDNSFile(`"10.20.0.53", "10.20.0.54"`))
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string][]netip.Addr{
		kindVM: addrList("10.20.0.53", "10.20.0.54"), kindContainer: nil} {
		req, err := flagBuild.newRequest(cfg, fakeSel(t, kind), scriptIn(proj))
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if !slices.Equal(req.DNS, want) {
			t.Errorf("%s: BuildRequest.DNS = %v, want %v", kind, req.DNS, want)
		}
	}
}

// A doctor request to a driver that runs VMs carries [vm] dns, so that its doctor
// reports the resolvers a build would use.
func TestHostRequestCarriesVMDNS(t *testing.T) {
	inConfigFiles(t, "")
	cfg := &Config{}
	cfg.VM.DNSAddrs = addrList("10.20.0.53")
	req, err := hostCall{cfg: cfg, sd: fakeSel(t, kindVM)}.request("doctor")
	if err != nil {
		t.Fatal(err)
	}
	vm, _ := req["vm"].(map[string]any)
	if dns, _ := vm["dns"].([]string); !slices.Equal(dns, []string{"10.20.0.53"}) {
		t.Errorf("the doctor request's vm is %v, want dns 10.20.0.53", vm)
	}
}
