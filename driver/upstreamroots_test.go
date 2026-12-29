package driver

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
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
	gone, _ := hostRoot(t, "host withdrawn\nroot")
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
			addr, end := fakeRelayWith(t, "", func(c relaycfg.Config) error {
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

			end(0)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := s.Wait(ctx); err != nil {
				t.Fatal(err)
			}
		})
	}
}
