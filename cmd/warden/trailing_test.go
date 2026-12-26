package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/relaycfg"
)

func trailingFile(value string) string {
	return "[relay]\ntrailing_download_timeout_seconds = " + value + "\n"
}

func TestTrailingDownloadTimeoutFromTheFile(t *testing.T) {
	const fix = "set it to 0 (no wait, the default), a number of seconds such as 30, " +
		"or -1 to wait until every download has ended"
	for _, tt := range []struct {
		value, reason string // no reason is a value that is taken
		want          int64
	}{
		{value: "0"},
		{value: "30", want: 30},
		{value: "-1", want: -1},
		{value: "9223372036854775807", want: 9223372036854775807},
		{value: "-5", reason: "-5 is not 0, -1 or a positive number of seconds"},
		{value: `"30s"`, reason: `"30s" is not a whole number of seconds`},
		{value: "1.5", reason: "1.5 is not a whole number of seconds"},
		{value: "true", reason: "true is not a whole number of seconds"},
	} {
		t.Run(tt.value, func(t *testing.T) {
			inConfigFiles(t, trailingFile(tt.value))
			cfg, err := LoadConfig()
			if tt.reason == "" {
				if err != nil || cfg.Relay.TrailingDownloadTimeout != tt.want {
					t.Fatalf("got %+v, %v; want %d", cfg, err, tt.want)
				}
				return
			}
			var fe *driver.FixableError
			if !errors.As(err, &fe) || fe.Fix != fix ||
				!strings.HasPrefix(fe.Msg, "[relay] trailing_download_timeout_seconds in ") ||
				!strings.HasSuffix(fe.Msg, "warden.toml: "+tt.reason) {
				t.Errorf("err = %#v", err)
			}
		})
	}
}

// The line a build and doctor print, and the request that carries the value,
// with every driver: the wait is the relay's, whatever runs it.
func TestTrailingDownloadTimeoutLineAndRequest(t *testing.T) {
	const source = "([relay] trailing_download_timeout_seconds in warden.toml)\n"
	for value, want := range map[string]struct {
		seconds int64
		line    string
	}{
		"0": {0, ""},
		"30": {30, "At completion the relay waits up to 30s for downloads in progress " +
			source},
		"-1": {-1, "At completion the relay waits for every download in progress to end, " +
			"bounded only by --timeout " + source},
	} {
		proj := inConfigFiles(t, trailingFile(value))
		write(t, proj, "Dockerfile", "FROM alpine")
		write(t, proj, "build.ps1", "exit 0") // hyperv's guest is Windows
		cfg, err := LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if doctorTrailing(&out, cfg); out.String() != want.line {
			t.Errorf("%s: doctor printed %q, want %q", value, &out, want.line)
		}
		printed := want.line
		if printed != "" {
			printed = "[warden] " + printed
		}
		for _, d := range []string{"qemu", "vz", "hyperv", "firecracker", "container", ""} {
			cfg.Runtime.Driver = d
			stderr := captureLog(t)
			req, err := newRequest(cfg, linkedSel(cfg), []string{proj})
			if err != nil {
				t.Fatalf("%q: %v", d, err)
			}
			if req.TrailingDownloadTimeout != want.seconds || stderr.String() != printed {
				t.Errorf("%s, %q: request %d, printed %q", value, d,
					req.TrailingDownloadTimeout, stderr)
			}
		}
	}
}

// The relay the bundled drivers run does not know the field: the claim fails
// with the setting's own fix, not the driver's old-relay one.
func TestRelayThatDoesNotTakeTrailingDownloadTimeout(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		_ = relaycfg.Serve(ln, "tok", func(relaycfg.Config,
			http.RoundTripper) (relaycfg.Identity, error) {
			t.Error("the relay was claimed without the setting")
			return relaycfg.Identity{}, errors.New("claimed")
		})
	}()
	c := &collectorSession{token: "tok", trailingSource: "ci.toml",
		req: &driver.BuildRequest{OutputDir: t.TempDir(), Quiet: true,
			TrailingDownloadTimeout: 30}}
	defer c.close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = c.claim(ctx, driver.RelayStarted{GuestOS: "linux", OldRelayFix: "reinstall warden",
		Claim: driver.ClaimEndpoint{Network: driver.ClaimTCP, Address: ln.Addr().String()}})
	var fe *driver.FixableError
	if !errors.As(err, &fe) ||
		!strings.HasPrefix(fe.Msg, "this driver's relay does not take [relay] "+
			"trailing_download_timeout_seconds (") ||
		!strings.Contains(fe.Msg, `unknown field "trailing_download_timeout_seconds"`) ||
		fe.Fix != "remove [relay] trailing_download_timeout_seconds from ci.toml, or set "+
			"it to 0, for builds with this driver" {
		t.Errorf("err = %#v", err)
	}
}
