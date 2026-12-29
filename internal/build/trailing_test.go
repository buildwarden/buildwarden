package build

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
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/wardentest"
	"github.com/buildwarden/buildwarden/relaycfg"
)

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
		proj := wardentest.InConfigFiles(t, wardentest.TrailingFile(value))
		cfg, err := config.Load(wardentest.ConfigFlag())
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if config.DoctorTrailing(&out, cfg); out.String() != want.line {
			t.Errorf("%s: doctor printed %q, want %q", value, &out, want.line)
		}
		printed := want.line
		if printed != "" {
			printed = "[warden] " + printed
		}
		for _, kind := range guestKinds {
			stderr := wardentest.CaptureLog(t)
			req, err := unflagged().NewRequest(cfg, fakeSel(t, kind), scriptIn(proj))
			if err != nil {
				t.Fatalf("%s: %v", kind, err)
			}
			if req.TrailingDownloadTimeout != want.seconds || stderr.String() != printed {
				t.Errorf("%s, %s: request %d, printed %q", value, kind,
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
