package build

import (
	"context"
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/wardentest"
	"github.com/buildwarden/buildwarden/relaycfg"
)

// A VM driver's request carries the list and the build prints it. The
// container driver ignores it, as it does the rest of [vm].
func TestBuildRequestUpstreamAllowForVMDriversOnly(t *testing.T) {
	proj := wardentest.InConfigFiles(t, wardentest.UpstreamAllowFile(`"10.20.0.80", "192.168.7.0/24"`))
	cfg, err := config.Load(wardentest.ConfigFlag())
	if err != nil {
		t.Fatal(err)
	}
	const line = "[warden] Builds may reach 10.20.0.80, 192.168.7.0/24 through the " +
		"relay ([vm] upstream_allow in warden.toml)\n"
	for _, kind := range guestKinds {
		stderr := wardentest.CaptureLog(t)
		req, err := unflagged().NewRequest(cfg, fakeSel(t, kind), scriptIn(proj))
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		var want []string
		printed := ""
		if kind == config.KindVM {
			want, printed = cfg.VM.UpstreamAllow, line
		}
		if !slices.Equal(req.UpstreamAllow, want) || stderr.String() != printed {
			t.Errorf("%s: request %v, printed %q", kind, req.UpstreamAllow, stderr)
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
