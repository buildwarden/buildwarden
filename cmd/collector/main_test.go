package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/hostroots"
	"github.com/buildwarden/buildwarden/relaycfg"
)

func TestParseBuildLink(t *testing.T) {
	tests := []struct {
		in   string
		want *relaycfg.BuildLink
		err  string
	}{
		{"", nil, ""},
		{"100.127.255.252/30", &relaycfg.BuildLink{Prefix: "100.127.255.252/30",
			Relay: "100.127.255.253", Guest: "100.127.255.254"}, ""},
		{"192.0.2.0/24", &relaycfg.BuildLink{Prefix: "192.0.2.0/24",
			Relay: "192.0.2.1", Guest: "192.0.2.2"}, ""},
		{"192.0.2.1/24", nil, "did you mean 192.0.2.0/24"},
		{"192.0.2.0/31", nil, "length"},
		{"127.0.0.0/30", nil, "loopback"},
		{"nonsense", nil, "netip.ParsePrefix"},
	}
	for _, tt := range tests {
		got, err := parseBuildLink(tt.in)
		if tt.err != "" {
			if err == nil || !strings.Contains(err.Error(), tt.err) {
				t.Errorf("%q: err = %v, want %q", tt.in, err, tt.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", tt.in, err)
			continue
		}
		if (got == nil) != (tt.want == nil) || got != nil && *got != *tt.want {
			t.Errorf("%q = %+v, want %+v", tt.in, got, tt.want)
		}
	}
}

// -upstream-allow is checked as the relay checks it, against -build-link too.
func TestParseUpstreamAllow(t *testing.T) {
	link, err := parseBuildLink("10.9.0.0/30")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ in, want, err string }{
		{"", "", ""},
		{"10.20.0.80,192.168.7.0/24", "10.20.0.80 192.168.7.0/24", ""},
		{"203.0.113.7", "", "is not a private or link-local address"},
		{"10.9.0.1", "", "is inside the build link 10.9.0.0/30"},
		{"10.20.0.80,", "", `"" is not an IPv4 address or network`},
	} {
		got, err := parseUpstreamAllow(tt.in, link)
		if strings.Join(got, " ") != tt.want || (err == nil) != (tt.err == "") ||
			err != nil && !strings.Contains(err.Error(), tt.err) {
			t.Errorf("%q = %v, %v", tt.in, got, err)
		}
	}
}

// --upstream-ca is read by warden's rule: only certificates are returned,
// the skips and each path's line are printed with the source --upstream-ca,
// and a path that gives nothing is the error.
func TestReadUpstreamCAs(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1),
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	dir := t.TempDir()
	good := filepath.Join(dir, "corp.pem")
	keyBlock := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("SECRET")})
	data := append(append([]byte{}, cert...), keyBlock...)
	if err := os.WriteFile(good, data, 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	req := &driver.BuildRequest{}
	err = readUpstreamCAs(&out, req, good, hostroots.RefuseMalformed)
	if err != nil || !bytes.Equal(req.UpstreamCACerts, cert) {
		t.Fatalf("got %q, %v", req.UpstreamCACerts, err)
	}
	want := "collector: warning: upstream CA " + good + ": block 2 is a PRIVATE KEY and " +
		"is not sent to the relay; a private key does not belong in a file of trust " +
		"roots\n" +
		"collector: upstream CA " + good + " (--upstream-ca): 1 certificate to send; 1 " +
		"block skipped\n"
	if out.String() != want {
		t.Errorf("printed:\n%s\nwant:\n%s", out.String(), want)
	}

	missing := filepath.Join(dir, "gone.pem")
	out.Reset()
	err = readUpstreamCAs(&out, req, good+","+missing, hostroots.RefuseMalformed)
	var fe *driver.FixableError
	if !errors.As(err, &fe) ||
		fe.Msg != "upstream CA path "+missing+" (from --upstream-ca) does not exist" {
		t.Errorf("error %v", err)
	}
	req = &driver.BuildRequest{}
	if err := readUpstreamCAs(&out, req, "", hostroots.RefuseMalformed); err != nil ||
		req.UpstreamCACerts != nil {
		t.Errorf("an empty list read something: %q, %v", req.UpstreamCACerts, err)
	}
}

// The claim has the host's certificates unless --system-ca-bundle is false,
// and a host that gives none is an error that says what to do. Read through
// SSL_CERT_FILE, so on Linux only: elsewhere it would read this host's own.
func TestReadRoots(t *testing.T) {
	req := &driver.BuildRequest{}
	if err := readRoots(io.Discard, req, "", "warn", "refuse"); err != nil || req.HostRoots != nil ||
		req.UpstreamCACerts != nil {
		t.Errorf("--system-ca-bundle=false: %+v, %v", req.HostRoots, err)
	}
	if runtime.GOOS != "linux" {
		return
	}
	file := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", file)
	t.Setenv("SSL_CERT_DIR", "")
	req.UpstreamSystemCA = true
	err := readRoots(io.Discard, req, "", "warn", "refuse")
	var fe *driver.FixableError
	if !errors.As(err, &fe) || !strings.Contains(fe.Fix, "--system-ca-bundle=false") {
		t.Errorf("a host with no certificate: %v", err)
	}
	srv := httptest.NewTLSServer(nil)
	defer srv.Close()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(file, cert, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := readRoots(io.Discard, req, "", "warn", "refuse"); err != nil ||
		!bytes.Equal(req.HostRoots.PEM(), cert) {
		t.Errorf("a host with one: %v, %q", err, req.HostRoots.PEM())
	}
}

// --system-ca-unchecked decides as [relay] system_ca_unchecked does in
// warden, on a host that lacks a list to check its roots against, and a value
// that is neither of the two is refused before the host is read.
func TestReadRootsUnchecked(t *testing.T) {
	t.Cleanup(func() { readHostRoots = hostroots.Read })
	reads := 0
	readHostRoots = func(_ string, u hostroots.Unchecked, _ hostroots.Malformed) (*hostroots.Roots, error) {
		reads++
		if u == hostroots.StopUnchecked {
			return nil, &hostroots.UncheckedError{Missing: []string{"the list"}}
		}
		return &hostroots.Roots{Warnings: []string{"warning: not checked"}}, nil
	}
	req := &driver.BuildRequest{UpstreamSystemCA: true}
	var out bytes.Buffer
	if err := readRoots(&out, req, "", "warn", "refuse"); err != nil ||
		out.String() != "collector: warning: not checked\n" {
		t.Errorf("warn: %v, printed %q", err, &out)
	}
	for value, want := range map[string]struct{ msg, fix string }{
		"stop": {"the host's CA certificates: they cannot be checked against the list, " +
			"which this host does not have", "--system-ca-unchecked=warn"},
		"":     {`--system-ca-unchecked: "" is not "warn" or "stop"`, "warn or stop"},
		"Warn": {`--system-ca-unchecked: "Warn" is not "warn" or "stop"`, "warn or stop"},
	} {
		err := readRoots(io.Discard, req, "", value, "refuse")
		var fe *driver.FixableError
		if !errors.As(err, &fe) || fe.Msg != want.msg || !strings.Contains(fe.Fix, want.fix) {
			t.Errorf("%q: %v", value, err)
		}
	}
	if reads != 2 {
		t.Errorf("the host was read %d times, want 2: not for a refused value", reads)
	}
}

// --malformed-ca-certs decides as [relay] malformed_ca_certs does in warden:
// for --upstream-ca's certificate here, one of version 2, and for the host's,
// which the reading is given it for. refuse names those of both in one error.
func TestReadRootsMalformed(t *testing.T) {
	t.Cleanup(func() { readHostRoots = hostroots.Read })
	srv := httptest.NewTLSServer(nil)
	defer srv.Close()
	// Nothing here looks at the signature, so the version can be changed.
	der := bytes.Replace(srv.Certificate().Raw, []byte{0xa0, 3, 2, 1, 2},
		[]byte{0xa0, 3, 2, 1, 1}, 1)
	file := filepath.Join(t.TempDir(), "old.pem")
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	good := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(file, append(good, cert...), 0o644); err != nil {
		t.Fatal(err)
	}
	for value, want := range map[string]struct {
		sent []byte
		errs []string
	}{
		"skip":  {good, nil},
		"allow": {append(bytes.Clone(good), cert...), nil},
		"refuse": {nil, []string{"it is of X.509 version 2", "; CN=x\\n, from the host: bad",
			"--malformed-ca-certs=skip"}},
		"": {nil, []string{`--malformed-ca-certs: "" is not "refuse", "skip" or "allow"`}},
	} {
		readHostRoots = func(_ string, _ hostroots.Unchecked,
			m hostroots.Malformed) (*hostroots.Roots, error) {
			if string(m) != value {
				t.Errorf("the host is read with %q, want %q", m, value)
			}
			if m == hostroots.RefuseMalformed {
				return nil, &hostroots.MalformedError{Certs: []hostroots.LeftOut{
					{Name: "CN=x\n", From: "the host", Reason: "bad"}}}
			}
			return &hostroots.Roots{}, nil
		}
		req := &driver.BuildRequest{UpstreamSystemCA: true}
		err := readRoots(io.Discard, req, file, "warn", value)
		if want.errs == nil {
			if err != nil || !bytes.Equal(req.UpstreamCACerts, want.sent) ||
				len(req.UpstreamCALeftOut) != 2-bytes.Count(want.sent, []byte("BEGIN")) {
				t.Errorf("%q: %v, sends %q", value, err, req.UpstreamCACerts)
			}
			continue
		}
		var fe *driver.FixableError
		if !errors.As(err, &fe) {
			t.Fatalf("%q: %v", value, err)
		}
		for _, w := range want.errs {
			if !strings.Contains(fe.Msg+fe.Fix, w) {
				t.Errorf("%q: %q does not say %q", value, fe.Msg+fe.Fix, w)
			}
		}
	}
}
