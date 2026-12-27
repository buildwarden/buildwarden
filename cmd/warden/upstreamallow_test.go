package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/buildlink"
	"github.com/buildwarden/buildwarden/relaycfg"
)

func upstreamAllowFile(entries string) string {
	return "[vm]\nupstream_allow = [" + entries + "]\n"
}

func TestUpstreamAllowFromTheFile(t *testing.T) {
	for _, tt := range []struct {
		name, file string
		want       []string
		source     string
	}{
		{"unset", "[vm]\ncpus = 2\n", nil, ""},
		// Unlike dns = [], which would leave a relay no resolver, an empty
		// list says what the default is.
		{"empty is no exceptions", upstreamAllowFile(""), nil, ""},
		{"set", upstreamAllowFile(`"10.20.0.80", "192.168.7.0/24"`),
			[]string{"10.20.0.80", "192.168.7.0/24"}, "warden.toml"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			inConfigFiles(t, tt.file)
			cfg, err := LoadConfig()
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
		inConfigFiles(t, upstreamAllowFile(`"10.20.0.80", "`+entry+`"`))
		cfg, err := LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		_, err = resolveUpstreamAllow(cfg, buildlink.Default(), func(line string) {
			t.Errorf("printed %q", line)
		})
		wantUpstreamAllowError(t, err, "warden.toml", entry, reason)
	}
}

func wantUpstreamAllowError(t *testing.T, err error, file, entry, reason string) {
	t.Helper()
	msg := fmt.Sprintf("[vm] upstream_allow in %s: %q %s", file, entry, reason)
	const fix = "list private IPv4 addresses or networks, e.g. " +
		`upstream_allow = ["10.20.0.80"], or remove it`
	var fe *driver.FixableError
	if !errors.As(err, &fe) || fe.Msg != msg || fe.Fix != fix {
		t.Errorf("err = %#v\nwant %q\nfix %q", err, msg, fix)
	}
}

// A VM driver's request carries the list and the build prints it. The
// container driver ignores it, as it does the rest of [vm].
func TestBuildRequestUpstreamAllowForVMDriversOnly(t *testing.T) {
	proj := inConfigFiles(t, upstreamAllowFile(`"10.20.0.80", "192.168.7.0/24"`))
	write(t, proj, "Dockerfile", "FROM alpine")
	write(t, proj, "build.ps1", "exit 0") // hyperv's guest is Windows
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	const line = "[warden] Builds may reach 10.20.0.80, 192.168.7.0/24 through the " +
		"relay ([vm] upstream_allow in warden.toml)\n"
	for d, vm := range map[string]bool{"qemu": true, "vz": true, "hyperv": true,
		"firecracker": true, "container": false, "": false} {
		cfg.Runtime.Driver = d
		stderr := captureLog(t)
		req, err := newRequest(cfg, linkedSel(cfg), []string{proj})
		if err != nil {
			t.Fatalf("%q: %v", d, err)
		}
		var want []string
		printed := ""
		if vm {
			want, printed = cfg.VM.UpstreamAllow, line
		}
		if !slices.Equal(req.UpstreamAllow, want) || stderr.String() != printed {
			t.Errorf("%q: request %v, printed %q", d, req.UpstreamAllow, stderr)
		}
	}
}

// The link in effect, the flag's here, is checked before anything is made, by
// a build and by doctor alike.
func TestUpstreamAllowInsideTheLink(t *testing.T) {
	defer func() { flagBuildLink = "" }()
	proj := inConfigFiles(t, upstreamAllowFile(`"10.9.0.1"`))
	write(t, proj, "Dockerfile", "FROM alpine")
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Runtime.Driver = "qemu"
	flagBuildLink = "10.9.0.0/30"
	stderr := captureLog(t)
	_, err = newRequest(cfg, linkedSel(cfg), []string{proj})
	const reason = "is inside the build link 10.9.0.0/30"
	wantUpstreamAllowError(t, err, "warden.toml", "10.9.0.1", reason)
	if stderr.Len() != 0 {
		t.Errorf("printed %q", stderr)
	}

	flagDriver = "qemu"
	var out bytes.Buffer
	doctorCmd.SetOut(&out)
	defer doctorCmd.SetOut(nil)
	wantUpstreamAllowError(t, doctorCmd.RunE(doctorCmd, nil), "warden.toml", "10.9.0.1",
		reason)
}

func TestDoctorUpstreamAllow(t *testing.T) {
	for file, want := range map[string]string{
		upstreamAllowFile(`"10.20.0.80"`): "Builds may reach 10.20.0.80 through the relay " +
			"([vm] upstream_allow in warden.toml)\n",
		"[vm]\ncpus = 2\n": "",
	} {
		inConfigFiles(t, file)
		cfg, err := LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := doctorUpstreamAllow(&out, cfg); err != nil || out.String() != want {
			t.Errorf("%q: printed %q, %v", file, out.String(), err)
		}
	}
}

// The relay every VM driver has today does not know the field: the claim
// fails with the setting's own fix, not the driver's old-relay one.
func TestRelayThatDoesNotTakeUpstreamAllow(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		_ = relaycfg.Serve(ln, "tok", func(relaycfg.Config,
			http.RoundTripper) (relaycfg.Identity, error) {
			t.Error("the relay was claimed without the list")
			return relaycfg.Identity{}, errors.New("claimed")
		})
	}()
	c := &collectorSession{token: "tok", upstreamAllowSource: "ci.toml",
		req: &driver.BuildRequest{OutputDir: t.TempDir(), Quiet: true,
			UpstreamAllow: []string{"10.20.0.80"}}}
	defer c.close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = c.claim(ctx, driver.RelayStarted{GuestOS: "linux", OldRelayFix: "reinstall warden",
		Claim: driver.ClaimEndpoint{Network: driver.ClaimTCP, Address: ln.Addr().String()}})
	var fe *driver.FixableError
	if !errors.As(err, &fe) ||
		!strings.HasPrefix(fe.Msg, "this driver's relay does not take [vm] upstream_allow (") ||
		!strings.Contains(fe.Msg, `unknown field "upstream_allow"`) ||
		fe.Fix != "remove [vm] upstream_allow from ci.toml for builds with this driver" {
		t.Errorf("err = %#v", err)
	}
}
