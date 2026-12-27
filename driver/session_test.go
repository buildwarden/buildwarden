package driver

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/relay"
	"github.com/buildwarden/buildwarden/relaycfg"
)

// fakeRelay runs the real relay behind the real claim protocol, the way
// cmd/relay does, with its guest listeners on loopback.
func fakeRelay(t *testing.T, claimToken string) (claimAddr, guestHTTP string) {
	t.Helper()
	return fakeRelayWith(t, claimToken, nil)
}

// fakeRelayWith is fakeRelay with check run on each claim before the relay
// starts, as a relay mode's start step runs; its error refuses the claim.
func fakeRelayWith(t *testing.T, claimToken string,
	check func(relaycfg.Config) error) (claimAddr, guestHTTP string) {
	t.Helper()
	claimLn, _ := net.Listen("tcp", "127.0.0.1:0")
	httpLn, _ := net.Listen("tcp", "127.0.0.1:0")
	httpsLn, _ := net.Listen("tcp", "127.0.0.1:0")
	ctrlLn, _ := net.Listen("tcp", "127.0.0.1:0")
	dns, _ := net.ListenPacket("udp", "127.0.0.1:0")
	go func() {
		_ = relaycfg.Serve(claimLn, claimToken,
			func(c relaycfg.Config, rt http.RoundTripper) (relaycfg.Identity, error) {
				if check != nil {
					if err := check(c); err != nil {
						return relaycfg.Identity{}, err
					}
				}
				r, err := relay.Start(relay.Config{
					CollectorURL:       c.CollectorURL,
					CollectorToken:     c.CollectorToken,
					CollectorTransport: rt,
					CaptureMode:        c.CaptureMode,
					SelfIP:             net.ParseIP("127.0.0.1"),
					UpstreamDNS: []netip.Addr{
						netip.MustParseAddr("127.0.0.1"),
					},
					UpstreamDNSSource: relay.SourceClaim,
					DNSPacketConn:     dns,
					HTTPListener:      httpLn,
					HTTPSListener:     httpsLn,
					ControlListener:   ctrlLn,
				})
				if err != nil {
					return relaycfg.Identity{}, err
				}
				return relaycfg.Identity{
					CACert:          string(r.CACert()),
					LedgerPublicKey: r.LedgerPublicKeyHex(),
				}, nil
			})
	}()
	return claimLn.Addr().String(), httpLn.Addr().String()
}

func guestClient(addr string) *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		},
	}}
}

// RandomToken makes the claim token DRV-85 requires of the orchestrator: 64
// lowercase hex digits, fresh each time.
func TestRandomTokenForm(t *testing.T) {
	form := regexp.MustCompile(`^[0-9a-f]{64}$`)
	a, err := RandomToken()
	if err != nil {
		t.Fatal(err)
	}
	b, err := RandomToken()
	if err != nil {
		t.Fatal(err)
	}
	for _, tok := range []string{a, b} {
		if !form.MatchString(tok) {
			t.Errorf("RandomToken() = %q, not 64 lowercase hex digits", tok)
		}
	}
	if a == b {
		t.Errorf("RandomToken() returned %q twice", a)
	}
}

func TestSessionClaimAndWait(t *testing.T) {
	out := t.TempDir()
	s, err := StartSession(SessionConfig{OutputDir: out})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	claimAddr, guest := fakeRelay(t, "claim-secret")
	id, err := s.ClaimRelay(context.Background(), claimAddr, "claim-secret",
		&BuildRequest{UpstreamSystemCA: true}, nil, nil, "")
	if err != nil {
		t.Fatalf("ClaimRelay: %v", err)
	}
	caBytes, _ := os.ReadFile(filepath.Join(out, "ca.cert.pem"))
	if string(caBytes) != id.CACert || !strings.Contains(id.CACert, "CERTIFICATE") {
		t.Fatal("ca.cert.pem not written from the claim identity")
	}

	c := guestClient(guest)
	resp, err := c.Get("http://artifacts/exit?code=7")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = s.Wait(ctx)
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != 7 {
		t.Fatalf("Wait = %v, want *ExitError with code 7", err)
	}
	if _, err := os.Stat(filepath.Join(out, "ledger")); err != nil {
		t.Fatalf("ledger missing after completion: %v", err)
	}

	FinalizeOutput(out, true)
	for _, n := range []string{"ledger.zst", "ca.cert.pem.zst"} {
		if _, err := os.Stat(filepath.Join(out, n)); err != nil {
			t.Fatalf("%s missing after FinalizeOutput: %v", n, err)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "ledger")); err == nil {
		t.Fatal("uncompressed ledger left behind")
	}
}

// The script a build runs is the one named, as given, or the Containerfile
// named, translated. It was also looked for in the context, with an empty script
// when there was none (TestStageBuildScriptPrecedence); what a user did not name
// is now an error, for every guest, whatever the context holds.
func TestStageBuildScriptForms(t *testing.T) {
	ctx := t.TempDir()
	_ = os.WriteFile(filepath.Join(ctx, "build.sh"), []byte("from-context"), 0o755)
	_ = os.WriteFile(filepath.Join(ctx, "build.ps1"), []byte("from-context-ps"), 0o644)
	own := filepath.Join(t.TempDir(), "x.sh")
	_ = os.WriteFile(own, []byte("own"), 0o755)
	df := filepath.Join(t.TempDir(), "Dockerfile")
	_ = os.WriteFile(df, []byte("FROM alpine\nRUN echo translated\n"), 0o644)
	for _, tc := range []struct {
		name string
		req  BuildRequest
		file string
		want string // part of the staged script; empty is a refusal
	}{
		{"a script", BuildRequest{Script: own}, "build.sh", "own"},
		{"a script for Windows", BuildRequest{Script: own, GuestOS: "windows"},
			"build.ps1", "own"},
		{"a Containerfile", BuildRequest{Containerfile: df}, "build.sh", "translated"},
		{"neither", BuildRequest{}, "", ""},
		{"neither for Windows", BuildRequest{GuestOS: "windows"}, "", ""},
	} {
		work := t.TempDir()
		tc.req.ContextDir = ctx
		p, err := StageBuildScript(&tc.req, work)
		if tc.want == "" {
			if left, _ := os.ReadDir(work); err == nil || len(left) != 0 {
				t.Errorf("%s: staged %v, %v; want a refusal", tc.name, left, err)
			}
			continue
		}
		got, _ := os.ReadFile(p)
		if err != nil || filepath.Base(p) != tc.file || !strings.Contains(string(got), tc.want) {
			t.Errorf("%s: %s holds %q, %v; want %s with %q", tc.name, p, got, err,
				tc.file, tc.want)
		}
	}
}

func TestRecordInputsOnlyWhenTranslated(t *testing.T) {
	ctx := t.TempDir()
	explicit := filepath.Join(t.TempDir(), "x.sh")
	_ = os.WriteFile(explicit, []byte("explicit"), 0o755)
	df := filepath.Join(t.TempDir(), "Dockerfile")
	submitted := "FROM alpine\nRUN echo translated\n"
	_ = os.WriteFile(df, []byte(submitted), 0o644)

	for _, tc := range []struct {
		name     string
		req      BuildRequest
		recorded bool
	}{
		{"translated", BuildRequest{ContextDir: ctx, Containerfile: df}, true},
		{"a script", BuildRequest{Script: explicit, ContextDir: ctx}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := t.TempDir()
			script, err := StageBuildScript(&tc.req, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := RecordInputs(out, &tc.req, script); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(out, "inputs", "Containerfile"))
			if !tc.recorded {
				if _, err := os.Stat(filepath.Join(out, "inputs")); err == nil {
					t.Fatal("inputs/ written for an input run as given")
				}
				return
			}
			if err != nil || string(got) != submitted {
				t.Fatalf("inputs/Containerfile = %q, %v; want the submitted file",
					got, err)
			}
			stale := filepath.Join(out, "inputs", "Dockerfile")
			if _, err := os.Stat(stale); err == nil {
				t.Fatal("inputs/Dockerfile written; want inputs/Containerfile")
			}
			ran, _ := os.ReadFile(script)
			rec, err := os.ReadFile(filepath.Join(out, "inputs", "build.sh"))
			if err != nil || string(rec) != string(ran) ||
				!strings.Contains(string(rec), "translated") {
				t.Fatalf("inputs/build.sh = %q, %v; want the translation %q",
					rec, err, ran)
			}
		})
	}
}
