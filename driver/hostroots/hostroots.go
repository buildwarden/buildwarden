// Package hostroots reads the CA certificates the host trusts for TLS, which
// a build's claim gives its relay as upstream_ca_certs. It is a kit library
// and not part of the driver contract: warden and cmd/collector, which claim
// relays, read them; no driver does.
//
// A relay takes a root as it is given: it looks at no date, and a claim
// cannot tell it a condition or name a certificate to refuse. So only what
// the host trusts for TLS with no condition is given, and every other
// certificate is left out with its reason:
//
//   - on any host, one that has expired or does not parse, and one that says
//     itself that it is not for TLS servers or is not a CA (ownLimit);
//   - on macOS, a system root whose trust was removed, and a certificate of
//     the user's or the administrator's that is not trusted for TLS
//     (keychain.go);
//   - on Windows, one that Windows disallows, distrusts or limits for TLS
//     (winlist.go).
//
// Only roots are filtered. An intermediate the host blocks under a root it
// still trusts is not seen here, and neither is a condition that Apple or a
// browser applies inside its own verifier.
package hostroots

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Root is one certificate the host trusts for TLS.
type Root struct {
	Cert *x509.Certificate
	// From says where it was read, such as a bundle's path.
	From string
}

// LeftOut is a certificate of the host's that is not sent.
type LeftOut struct {
	// Cert is nil for one that does not parse, which Name then names.
	Cert   *x509.Certificate
	Name   string
	From   string
	Reason string
}

// Roots is what Read found.
type Roots struct {
	Sent    []Root
	LeftOut []LeftOut
	// Warnings are printed on every build: what could not be read although
	// the host is meant to have it.
	Warnings []string
	// Notes are printed by doctor and with --verbose.
	Notes []string
}

// errNone is Read's error when the host gives no certificate to send: a
// claim is never sent with an empty list where the host's roots were asked
// for.
var errNone = errors.New("none could be read that is trusted for TLS")

// Unchecked says what is done when Windows has no copy of a list its roots
// are held to. The other systems have no such list, so it decides nothing
// there.
type Unchecked string

const (
	// WarnUnchecked sends the roots all the same, with a warning.
	WarnUnchecked Unchecked = "warn"
	// StopUnchecked is an *UncheckedError instead.
	StopUnchecked Unchecked = "stop"
)

// ParseUnchecked reads a configured value; there is none but the two.
func ParseUnchecked(s string) (Unchecked, error) {
	switch u := Unchecked(s); u {
	case WarnUnchecked, StopUnchecked:
		return u, nil
	}
	return "", fmt.Errorf("%q is not %q or %q", s, WarnUnchecked, StopUnchecked)
}

// UncheckedError is Read's error when the host does not have a list that its
// roots are to be held to, and StopUnchecked was asked for.
type UncheckedError struct {
	Missing []string // the lists, as messages name them
}

func (e *UncheckedError) Error() string {
	return fmt.Sprintf("they cannot be checked against %s, which this host does not have",
		strings.Join(e.Missing, " and "))
}

// Read returns the host's CA certificates that are trusted for TLS, reading
// the host again each time it is called. cacheDir is warden's cache
// directory; on Windows the certificates of Windows' full list are kept
// there, and nothing on the other systems. unchecked is what to do where
// Windows has no list to check them against. A host that gives none is an
// error.
func Read(cacheDir string, unchecked Unchecked) (*Roots, error) {
	r, err := read(cacheDir, unchecked, time.Now())
	if err != nil {
		return nil, err
	}
	if len(r.Sent) == 0 {
		return nil, errNone
	}
	return r, nil
}

// PEM is the certificates to send, as one PEM bundle.
func (r *Roots) PEM() []byte {
	if r == nil {
		return nil
	}
	var b bytes.Buffer
	for _, c := range r.Sent {
		b.Write(encodePEM(c.Cert.Raw))
	}
	return b.Bytes()
}

func encodePEM(der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// Summary says how many certificates are sent, from where, and how many were
// left out.
func (r *Roots) Summary() string {
	var places []string
	count := map[string]int{}
	for _, c := range r.Sent {
		if count[c.From] == 0 {
			places = append(places, c.From)
		}
		count[c.From]++
	}
	for i, p := range places {
		places[i] = fmt.Sprintf("%d from %s", count[p], p)
	}
	return fmt.Sprintf("host CA certificates: %d to send (%s); %d left out",
		len(r.Sent), strings.Join(places, ", "), len(r.LeftOut))
}

// builder collects a host's certificates, each once.
type builder struct {
	Roots
	now  time.Time
	seen map[[sha256.Size]byte]bool
}

func newBuilder(now time.Time) *builder {
	return &builder{now: now, seen: map[[sha256.Size]byte]bool{}}
}

// add takes one certificate read from from, unless it was taken before. name
// names it when it does not parse. refuse gives the platform's own reason to
// leave it out, or "".
func (b *builder) add(der []byte, from, name string, refuse func(*x509.Certificate) string) {
	sum := sha256.Sum256(der)
	if b.seen[sum] {
		return
	}
	b.seen[sum] = true
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		b.LeftOut = append(b.LeftOut, LeftOut{Name: name, From: from,
			Reason: "it does not parse: " + err.Error()})
		return
	}
	reason := ""
	if b.now.After(cert.NotAfter) {
		reason = "it has expired"
	} else if refuse != nil {
		reason = refuse(cert)
	}
	if reason == "" {
		reason = ownLimit(cert)
	}
	if reason != "" {
		b.LeftOut = append(b.LeftOut, LeftOut{Cert: cert, From: from, Reason: reason})
		return
	}
	b.Sent = append(b.Sent, Root{Cert: cert, From: from})
}

// oidExtKeyUsage is the extended key usage extension.
var oidExtKeyUsage = asn1.ObjectIdentifier{2, 5, 29, 37}

// ownLimit says why a certificate is no root for TLS servers by what it says
// of itself, or "". The host holds a chain to that beside its own trust, and a
// relay does not: it takes any root it is given as able to sign for any site.
// One that does not say, as none of X.509 version 1 can, is not limited.
func ownLimit(cert *x509.Certificate) string {
	limited := slices.ContainsFunc(cert.Extensions, func(e pkix.Extension) bool {
		return e.Id.Equal(oidExtKeyUsage)
	})
	switch {
	case limited && !slices.Contains(cert.ExtKeyUsage, x509.ExtKeyUsageServerAuth) &&
		!slices.Contains(cert.ExtKeyUsage, x509.ExtKeyUsageAny):
		return "its own extended key usages leave out TLS server authentication"
	case cert.BasicConstraintsValid && !cert.IsCA:
		return "its own basic constraints say that it is not a CA"
	}
	return ""
}

// addPEM takes every certificate of a PEM bundle, by the rule of Go's
// x509.CertPool: a CERTIFICATE block with no headers.
func (b *builder) addPEM(data []byte, from string, refuse func(*x509.Certificate) string) {
	for i, der := range pemCertificates(data) {
		b.add(der, from, fmt.Sprintf("certificate %d there", i+1), refuse)
	}
}

func pemCertificates(data []byte) [][]byte {
	var ders [][]byte
	for {
		var block *pem.Block
		if block, data = pem.Decode(data); block == nil {
			return ders
		}
		if block.Type == "CERTIFICATE" && len(block.Headers) == 0 {
			ders = append(ders, block.Bytes)
		}
	}
}
