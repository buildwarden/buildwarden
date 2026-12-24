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
//   - on any host, one that has expired or is not valid yet, and one that by
//     its own content is no CA for TLS servers (ownLimit);
//   - on macOS, a system root whose trust was removed, and a certificate of
//     the user's or the administrator's that is not trusted for TLS
//     (keychain.go);
//   - on Windows, one that Windows disallows, distrusts or limits for TLS
//     (winlist.go).
//
// One that is left for none of these reasons and is malformed is refused, left
// out or sent, as configured (malformed.go). One that is well formed and that Go's
// parser does not support is left out: what it says cannot be held to any of this.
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

// LeftOut is a certificate, the host's or a configured one, that is not sent.
type LeftOut struct {
	// Cert is nil for one that Go does not read, or is a file that cannot be
	// read; Name then names it.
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
	// the host is meant to have it, what is damaged, and what was left out as
	// malformed. They can hold a certificate's own text, which whoever prints
	// them escapes.
	Warnings []string
	// Notes are printed by doctor and with --verbose.
	Notes []string
	// malformed are the certificates that would be sent but for being
	// malformed, until settle has done with them what is configured.
	malformed []LeftOut
}

// errNone is Read's error when the host gives no certificate to send: a
// claim is never sent with an empty list where the host's roots were asked
// for.
var errNone = errors.New("none could be read that is trusted for TLS")

// noneSent is errNone with what was read and left out, of which there can be a
// whole bundle: the first few, and how many more.
func (r *Roots) noneSent() error {
	const few = 3
	if len(r.LeftOut) == 0 {
		return errNone
	}
	more := ""
	if n := len(r.LeftOut) - few; n > 0 {
		more = fmt.Sprintf("; and %d more", n)
	}
	return fmt.Errorf("%w; left out: %s%s", errNone,
		describeAll(r.LeftOut[:min(few, len(r.LeftOut))]), more)
}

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
// Windows has no list to check them against, and malformed what to do with one
// that is malformed. A host that gives none is an error. An error can hold a
// certificate's own text, which whoever prints it escapes.
func Read(cacheDir string, unchecked Unchecked, malformed Malformed) (*Roots, error) {
	r, err := read(cacheDir, unchecked, time.Now())
	if err != nil {
		return nil, err
	}
	if err := r.settle(malformed); err != nil {
		return nil, err
	}
	if len(r.Sent) == 0 {
		return nil, r.noneSent()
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

// refusal gives the platform's own reason to leave a certificate out, or "".
// cert is nil for one that Go does not read: the platform can still have a word
// on it, by its bytes alone.
type refusal func(der []byte, cert *x509.Certificate) string

// add takes one certificate read from from, unless it was taken before. place
// says where it is there. Whether it is malformed comes last: one that is not
// sent for another reason stops no build.
func (b *builder) add(der []byte, from, place string, refuse refusal) {
	sum := sha256.Sum256(der)
	if b.seen[sum] {
		return
	}
	b.seen[sum] = true
	cert, malformed, unread := ParseRoot(der)
	reason := ""
	if cert != nil {
		reason = outOfDate(cert.NotBefore, cert.NotAfter, b.now)
	}
	if reason == "" && refuse != nil {
		reason = refuse(der, cert)
	}
	if reason == "" && cert != nil {
		reason = ownLimit(cert)
	}
	if reason == "" && malformed != "" {
		reason = limitByBytes(der, b.now)
	}
	if reason == "" {
		reason = unread
	}
	out := LeftOut{Cert: cert, From: from, Reason: reason}
	if cert == nil {
		out.Name = UnparsedName(der, place)
	}
	switch {
	case reason != "":
		b.LeftOut = append(b.LeftOut, out)
	case malformed != "":
		out.Reason = malformed
		b.malformed = append(b.malformed, out)
	default:
		b.Sent = append(b.Sent, Root{Cert: cert, From: from})
	}
}

// outOfDate says why a certificate is not valid now, or "".
func outOfDate(from, until, now time.Time) string {
	switch {
	case now.After(until):
		return "it has expired"
	case now.Before(from):
		return "it is not valid yet"
	}
	return ""
}

// The reasons of one that is no CA by its basic constraints.
const (
	notCA         = "its own basic constraints say that it is not a CA"
	noConstraints = "it does not say that it is a CA: it has no basic constraints"
)

// The extensions whose presence is told apart from what they list, which
// x509.Certificate does not do: one that lists nothing allows nothing.
var (
	oidKeyUsage    = asn1.ObjectIdentifier{2, 5, 29, 15}
	oidExtKeyUsage = asn1.ObjectIdentifier{2, 5, 29, 37}
)

func hasExtension(cert *x509.Certificate, id asn1.ObjectIdentifier) bool {
	return slices.ContainsFunc(cert.Extensions, func(e pkix.Extension) bool {
		return e.Id.Equal(id)
	})
}

// ownLimit says why a certificate is no root for TLS servers by what it says
// of itself, or "". The host's verifier holds a root to that beside its own
// trust, and a relay does not: of a root it keeps the name, the key and the
// name constraints, and takes it as able to sign for any site within those.
//
// More that a verifier can refuse a chain for does not keep a root out:
//
//   - name constraints, which the relay holds a chain to itself;
//   - a path length, which the relay does not look at. Public roots have one,
//     and it limits only how long a chain below the root's own signature is;
//   - a weak key: the Rust relay's TLS refuses one, and the Go relay takes an
//     RSA key of 1024 bits, as Go does. No verifier looks at a root's own
//     signature;
//   - Microsoft's application policies (1.3.6.1.4.1.311.21.10), which Windows
//     reads as it does extended key usages. No root is known that has them
//     without those.
//
// A critical extension that Go does not handle keeps a root out, although some
// verifiers take it: openssl does a critical subjectAltName that holds only a
// directory's name. Name constraints on such a name are one too, and the Rust
// relay would refuse every chain under them.
func ownLimit(cert *x509.Certificate) string {
	switch {
	case hasExtension(cert, oidExtKeyUsage) &&
		!slices.Contains(cert.ExtKeyUsage, x509.ExtKeyUsageServerAuth) &&
		!slices.Contains(cert.ExtKeyUsage, x509.ExtKeyUsageAny):
		return "its own extended key usages leave out TLS server authentication"
	case cert.BasicConstraintsValid && !cert.IsCA:
		return notCA
	case !cert.BasicConstraintsValid && !isVersion1Root(cert):
		return noConstraints
	case hasExtension(cert, oidKeyUsage) && cert.KeyUsage&x509.KeyUsageCertSign == 0:
		return "its own key usage leaves out signing certificates"
	case len(cert.UnhandledCriticalExtensions) > 0:
		// Critical means: refuse the certificate if this is not understood.
		return fmt.Sprintf("it has a critical extension that warden does not fully "+
			"read: %s", cert.UnhandledCriticalExtensions[0])
	}
	return ""
}

// isVersion1Root reports whether cert is a root of X.509 version 1. That
// version has no place for extensions, so its roots cannot say that they are
// one; verifiers take one that is self-issued. One that has extensions all the
// same is malformed (refusedByRelay), and Go does not read what they say
// (limitByBytes does).
func isVersion1Root(cert *x509.Certificate) bool {
	return cert.Version == 1 && bytes.Equal(cert.RawIssuer, cert.RawSubject)
}

// addPEM takes every certificate of a PEM bundle, by the rule of Go's
// x509.CertPool: a CERTIFICATE block with no headers. That passes over a damaged
// block without a word, so what is missing is counted and warned of.
func (b *builder) addPEM(data []byte, from string, refuse refusal) {
	ders, damaged := pemCertificates(data)
	for i, der := range ders {
		b.add(der, from, fmt.Sprintf("certificate %d there", i+1), refuse)
	}
	for range damaged {
		b.LeftOut = append(b.LeftOut, LeftOut{Name: "a CERTIFICATE block there",
			From: from, Reason: "it is damaged PEM"})
	}
	if damaged > 0 {
		b.Warnings = append(b.Warnings, fmt.Sprintf("warning: CERTIFICATE blocks in %s "+
			"that are damaged PEM and not read: %d", from, damaged))
	}
}

// pemCertificates are the certificates of a PEM bundle, and how many of its
// CERTIFICATE blocks do not decode.
func pemCertificates(data []byte) (ders [][]byte, damaged int) {
	damaged = strings.Count("\n"+string(data), "\n-----BEGIN CERTIFICATE-----")
	for {
		var block *pem.Block
		if block, data = pem.Decode(data); block == nil {
			return ders, damaged
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		damaged--
		if len(block.Headers) == 0 {
			ders = append(ders, block.Bytes)
		}
	}
}
