package build

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/relaycfg"
)

// claimableRelay is a relay that takes one claim with token, says that it is
// ready and answers with certificate. It returns its claim address.
func claimableRelay(t *testing.T, token, certificate string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		_ = relaycfg.Serve(ln, token,
			func(c relaycfg.Config, tunnel http.RoundTripper) (relaycfg.Identity, error) {
				req, err := http.NewRequest(http.MethodPost, c.CollectorURL+"/v1/ready", nil)
				if err != nil {
					return relaycfg.Identity{}, err
				}
				req.Header.Set("Authorization", "Bearer "+c.CollectorToken)
				resp, err := tunnel.RoundTrip(req)
				if err != nil {
					return relaycfg.Identity{}, err
				}
				return relaycfg.Identity{CACert: certificate}, resp.Body.Close()
			})
	}()
	return ln.Addr().String()
}

// warden writes the relay's certificate to ca.cert.pem in the output directory
// before it sends claimed, in place of an earlier build's, and leaves it until the
// driver has torn down; when it cannot write it, the driver is never told that the
// relay was claimed (DRV-92). The session is the real one, and the driver a stub
// that reads the file at each point, as vz does at the second.
func TestCertificateIsThereBeforeClaimed(t *testing.T) {
	const token, relays = "claim-secret", "this build's certificate"
	for name, tc := range map[string]struct {
		// before puts what the output directory already has at path.
		before func(path string) error
		found  string // what the driver finds before the claim
		fails  bool
	}{
		"a new output directory": {before: func(string) error { return nil }},
		"one used before": {found: "an earlier build's, and a longer one than this",
			before: func(path string) error {
				return os.WriteFile(path,
					[]byte("an earlier build's, and a longer one than this"), 0o600)
			}},
		"one it cannot write to": {fails: true,
			before: func(path string) error { return os.Mkdir(path, 0o700) }},
	} {
		t.Run(name, func(t *testing.T) {
			out := t.TempDir()
			path := filepath.Join(out, "ca.cert.pem")
			if err := tc.before(path); err != nil {
				t.Fatal(err)
			}
			read := func() string { data, _ := os.ReadFile(path); return string(data) }
			addr := claimableRelay(t, token, relays)
			s := newSequenceTest(func(tr *trace, _ *driver.Start, h driver.Host) ([]string, error) {
				tr.add("found " + read())
				err := h.ClaimRelay(context.Background(), driver.RelayStarted{GuestOS: "linux",
					Claim: driver.ClaimEndpoint{Network: driver.ClaimTCP, Address: addr}})
				if err != nil {
					tr.add("not claimed")
					return nil, err
				}
				tr.add("claimed " + read())
				h.Wait(context.Background())
				tr.add("stopping " + read())
				return nil, nil
			}, 0)
			sess := &collectorSession{token: token, req: &driver.BuildRequest{OutputDir: out,
				ContextDir: t.TempDir(), Quiet: true}}
			s.seq.session = sess
			s.begin()
			if tc.fails {
				if o := s.end(t); o.err == nil || !strings.Contains(o.err.Error(), "ca.cert.pem") {
					t.Errorf("the build ended with %v, want an error that names the file", o.err)
				}
				wantTrace(t, s.tr.get(), "found ", "not claimed")
			} else {
				s.waitFor(t, "claimed "+relays)
				s.signals <- os.Interrupt
				if o := s.end(t); !errors.Is(o.err, context.Canceled) {
					t.Errorf("the build ended with %v", o.err)
				}
				wantTrace(t, s.tr.get(), "found "+tc.found, "claimed "+relays,
					"stopping "+relays)
			}
			sess.close()
		})
	}
}
