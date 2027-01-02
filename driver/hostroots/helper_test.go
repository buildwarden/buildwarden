package hostroots

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var testNow = time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)

// newRoot is a self-signed certificate that has ten years left at testNow.
func newRoot(t *testing.T, name string) []byte {
	return newCert(t, name, name, testNow.AddDate(10, 0, 0))
}

// newCert is a CA's certificate for name whose issuer is another name when that
// differs. Who signed it is not looked at by anything here.
func newCert(t *testing.T, name, issuer string, until time.Time) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1),
		Subject:   pkix.Name{CommonName: name},
		NotBefore: testNow.AddDate(-1, 0, 0), NotAfter: until,
		BasicConstraintsValid: true, IsCA: true}
	parent := &x509.Certificate{Subject: pkix.Name{CommonName: issuer}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// newRootWith is newRoot with the template changed by edit.
func newRootWith(t *testing.T, name string, edit func(*x509.Certificate)) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1),
		Subject:   pkix.Name{CommonName: name},
		NotBefore: testNow.AddDate(-1, 0, 0), NotAfter: testNow.AddDate(10, 0, 0),
		BasicConstraintsValid: true, IsCA: true}
	edit(tmpl)
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// sentNames are the common names of the certificates to send, in order.
func sentNames(r *Roots) []string {
	var names []string
	for _, c := range r.Sent {
		names = append(names, c.Cert.Subject.CommonName)
	}
	return names
}

func wantSent(t *testing.T, r *Roots, names ...string) {
	t.Helper()
	if got := sentNames(r); !slices.Equal(got, names) {
		t.Errorf("sent %q, want %q; left out %s", got, names, leftOut(r))
	}
}

// leftOut is every certificate left out with its reason, a line each.
func leftOut(r *Roots) string {
	var b strings.Builder
	for _, l := range r.LeftOut {
		name := l.Name
		if l.Cert != nil {
			name = l.Cert.Subject.CommonName
		}
		b.WriteString("\n" + name + ": " + l.Reason)
	}
	return b.String()
}

func wantLeftOut(t *testing.T, r *Roots, name, reason string) {
	t.Helper()
	if !strings.Contains(leftOut(r)+"\n", "\n"+name+": "+reason+"\n") {
		t.Errorf("left out:%s\nwant %s: %s", leftOut(r), name, reason)
	}
}

func writeFile(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}
