package driver

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver/hostroots"
	"github.com/buildwarden/buildwarden/relaycfg"
)

// hostRoot is a certificate of the host's, as hostroots reads it.
func hostRoot(t *testing.T, name string) (*x509.Certificate, testCert) {
	t.Helper()
	c := newTestCert(t, name)
	cert, err := x509.ParseCertificate(c.der)
	if err != nil {
		t.Fatal(err)
	}
	return cert, c
}

// pemDERs are the certificates of PEM text, in order.
func pemDERs(text []byte) [][]byte {
	var ders [][]byte
	for {
		var b *pem.Block
		if b, text = pem.Decode(text); b == nil {
			return ders
		}
		ders = append(ders, b.Bytes)
	}
}

// upstream-roots.pem holds exactly the certificates of the claim, in its
// order: the host's, the configured, both, or none. The claim has one entry
// for each kind, or null; the one left out is in the file as a comment.
// Nothing of them is in the ledger the relay writes.
func TestUpstreamRootsFile(t *testing.T) {
	a, aPEM := hostRoot(t, "host a")
	b, bPEM := hostRoot(t, "host b")
	gone, goneCert := hostRoot(t, "host withdrawn\nroot")
	mine := newTestCert(t, "mine")
	host := &hostroots.Roots{
		Sent: []hostroots.Root{{Cert: a, From: "the bundle"}, {Cert: b, From: "the bundle"}},
		LeftOut: []hostroots.LeftOut{
			{Cert: gone, From: "the store", Reason: "Windows disallows it"},
			{Name: "certificate 4 there", From: "the store", Reason: "it does not parse"},
		},
		Warnings: []string{"warning: a list is not there"},
	}
	hostPEM := string(join(aPEM.pem, bPEM.pem))
	for _, tc := range []struct {
		name  string
		req   BuildRequest
		claim []string
	}{
		{"the host's", BuildRequest{UpstreamSystemCA: true, HostRoots: host}, []string{hostPEM}},
		{"both", BuildRequest{UpstreamSystemCA: true, HostRoots: host,
			UpstreamCACerts: mine.pem, UpstreamCASource: CAFromConfig,
			UpstreamCALeftOut: []hostroots.LeftOut{{Name: "block 2 there",
				From: "/corp.pem", Reason: "it is malformed"}}},
			[]string{hostPEM, string(mine.pem)}},
		{"the configured", BuildRequest{UpstreamCACerts: mine.pem, UpstreamCASource: CAFromEnv},
			[]string{string(mine.pem)}},
		{"none", BuildRequest{}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := make(chan relaycfg.Config, 1)
			addr, guest := fakeRelayWith(t, "", func(c relaycfg.Config) error {
				got <- c
				return nil
			})
			s := newSession(t)
			if _, err := s.ClaimRelay(context.Background(), addr, "", &tc.req, nil, nil,
				""); err != nil {
				t.Fatal(err)
			}
			claim := (<-got).UpstreamCACerts
			if !slices.Equal(claim, tc.claim) {
				t.Errorf("claimed %q, want %q", claim, tc.claim)
			}
			text, err := os.ReadFile(filepath.Join(s.outputDir, UpstreamRootsFile))
			if err != nil {
				t.Fatal(err)
			}
			sent := pemDERs([]byte(strings.Join(claim, "")))
			if !slices.EqualFunc(pemDERs(text), sent, bytes.Equal) {
				t.Errorf("the file does not hold the claim's certificates:\n%s", text)
			}
			// Without its comments the file is the claim's PEM text, byte for
			// byte.
			var plain strings.Builder
			for line := range strings.Lines(string(text)) {
				if line != "\n" && !strings.HasPrefix(line, "#") {
					plain.WriteString(line)
				}
			}
			if plain.String() != strings.Join(claim, "") {
				t.Errorf("the file's PEM text is\n%s", &plain)
			}
			for line, want := range map[string]bool{
				"# None: the relay was given no CA certificate.\n":      len(claim) == 0,
				"#\n# warning: a list is not there\n":                   tc.req.HostRoots != nil,
				"# From: the bundle\n":                                  tc.req.HostRoots != nil,
				"# From: " + tc.req.UpstreamCASource + "\n":             tc.req.UpstreamCASource != "",
				"# 2 of the host's CA certificates were not sent:\n":    tc.req.HostRoots != nil,
				"# Subject: CN=host withdrawn\\nroot\n":                 tc.req.HostRoots != nil,
				"# From: the store\n# Left out: Windows disallows it\n": tc.req.HostRoots != nil,
				"# 1 of the configured CA certificates were not sent:\n#\n" +
					"# Certificate: block 2 there\n# From: /corp.pem\n" +
					"# Left out: it is malformed\n": tc.req.UpstreamCALeftOut != nil,
				"# Certificate: certificate 4 there\n# From: the store\n# Left out: it does not parse\n": tc.req.HostRoots != nil,
			} {
				if strings.Contains(string(text), line) != want {
					t.Errorf("%q in the file is %v, want %v:\n%s", line, !want, want, text)
				}
			}

			resp, err := guestClient(guest).Get("http://artifacts/exit?code=0")
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := s.Wait(ctx); err != nil {
				t.Fatal(err)
			}
			led, err := os.ReadFile(filepath.Join(s.outputDir, "ledger"))
			if err != nil || len(led) == 0 {
				t.Fatalf("no ledger: %v", err)
			}
			for _, c := range []testCert{aPEM, bPEM, goneCert, mine} {
				if bytes.Contains(led, c.der) ||
					bytes.Contains(led, []byte(base64.StdEncoding.EncodeToString(c.der)[:64])) {
					t.Error("a CA certificate is in the ledger")
				}
			}
			if bytes.Contains(led, []byte(UpstreamRootsFile)) {
				t.Error("the ledger names " + UpstreamRootsFile)
			}
		})
	}
}

// rawClaim is a claim as its JSON members, for a relay that refuses some.
type rawClaim struct {
	take func(map[string]json.RawMessage) error
}

func (r *rawClaim) UnmarshalJSON(b []byte) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	return r.take(m)
}

// The claim always has upstream_ca_certs, null for none (relay-claim,
// CLAIM-26), and has upstream_system_ca only for system_ca_bundle = false. A
// relay that has no roots of its own refuses that field: the claim is made
// once more without it, the rest unchanged, and for no other refusal.
func TestClaimRelayUpstreamSystemCA(t *testing.T) {
	const field = "upstream_system_ca"
	mine := newTestCert(t, "mine")
	for _, tc := range []struct {
		name    string
		req     BuildRequest
		unknown []string // the members the relay does not know
		claims  int
	}{
		{"trusting the host's", BuildRequest{UpstreamSystemCA: true}, []string{field}, 1},
		{"a relay that knows it", BuildRequest{UpstreamCACerts: mine.pem}, nil, 1},
		{"a relay that does not", BuildRequest{UpstreamCACerts: mine.pem}, []string{field}, 2},
		{"with no roots at all", BuildRequest{}, []string{field}, 2},
		{"with private addresses to allow", BuildRequest{UpstreamAllow: []string{"10.20.0.80"}},
			[]string{field}, 2},
		{"another unknown field", BuildRequest{}, []string{"collector_url"}, 1},
		{"another one the second time", BuildRequest{}, []string{field, "collector_url"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var claims []map[string]json.RawMessage
			addr := oldRelayDecoding(t, func() any {
				return &rawClaim{func(m map[string]json.RawMessage) error {
					claims = append(claims, m)
					for _, f := range tc.unknown {
						if _, ok := m[f]; ok {
							return fmt.Errorf("json: unknown field %q", f)
						}
					}
					return nil
				}}
			})
			s := newSession(t)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, err := s.ClaimRelay(ctx, addr, "", &tc.req, nil, nil, "refresh")
			if err == nil {
				t.Fatal("the test's relay refuses every claim")
			}
			var fe *FixableError
			if slices.Contains(tc.unknown, "collector_url") != errors.As(err, &fe) {
				t.Errorf("the error is %v", err)
			}
			if len(claims) != tc.claims {
				t.Fatalf("claimed %d times, want %d", len(claims), tc.claims)
			}
			if _, ok := claims[0][field]; ok == tc.req.UpstreamSystemCA {
				t.Errorf("%s in the first claim: %v", field, ok)
			}
			delete(claims[0], field)
			for _, c := range claims {
				if _, ok := c[field]; ok {
					t.Errorf("the second claim still has %s", field)
				}
				if v := string(c["upstream_ca_certs"]); (v == "null") !=
					(tc.req.UpstreamCACerts == nil) || v == "" {
					t.Errorf("upstream_ca_certs is %.40q", v)
				}
				for k, v := range claims[0] {
					if !bytes.Equal(v, c[k]) {
						t.Errorf("the second claim changed %s", k)
					}
				}
			}
		})
	}
}

// Asking for no roots at all is HTTP only, which the Go relay cannot do: it
// takes the claim and keeps its own, and the build warns each time. A build
// with some configured does what it asks, and does not.
func TestClaimRelayWarnsThatTheGoRelayKeepsRoots(t *testing.T) {
	mine := newTestCert(t, "mine")
	for _, tc := range []struct {
		req  BuildRequest
		want []string
	}{
		{BuildRequest{}, []string{goRelayKeepsRoots}},
		{BuildRequest{UpstreamCACerts: mine.pem}, nil},
		{BuildRequest{UpstreamSystemCA: true}, nil},
	} {
		var got []string
		s, err := StartSession(SessionConfig{OutputDir: t.TempDir(),
			Warn: func(l string) { got = append(got, l) }})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		addr, _ := fakeRelay(t, "")
		if _, err := s.ClaimRelay(context.Background(), addr, "", &tc.req, nil, nil,
			""); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%+v warned %q, want %q", tc.req, got, tc.want)
		}
	}
}
