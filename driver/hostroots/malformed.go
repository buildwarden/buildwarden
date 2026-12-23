package hostroots

import (
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/crypto/cryptobyte"
	cbasn1 "golang.org/x/crypto/cryptobyte/asn1"
)

// A relay refuses a whole claim for one certificate that it cannot take, and
// says only which entry of the claim it was in. So each is looked at before a
// build, and what is malformed is decided by configuration.

// Malformed says what is done with a CA certificate that is malformed, the
// host's and the configured alike.
type Malformed string

const (
	// RefuseMalformed is a *MalformedError.
	RefuseMalformed Malformed = "refuse"
	// SkipMalformed leaves the certificate out and says so.
	SkipMalformed Malformed = "skip"
	// AllowMalformed sends it as it is. One that does not parse is left out
	// all the same, since whether it is trusted cannot be told.
	AllowMalformed Malformed = "allow"
)

// ParseMalformed reads a configured value; there is none but the three.
func ParseMalformed(s string) (Malformed, error) {
	switch m := Malformed(s); m {
	case RefuseMalformed, SkipMalformed, AllowMalformed:
		return m, nil
	}
	return "", fmt.Errorf("%q is not %q, %q or %q", s, RefuseMalformed, SkipMalformed,
		AllowMalformed)
}

// MalformedError is what RefuseMalformed gives: every malformed certificate
// that would have been sent.
type MalformedError struct{ Certs []LeftOut }

func (e *MalformedError) Error() string {
	return "malformed CA certificates: " + describeAll(e.Certs)
}

// describeAll names each certificate, where it was read and what is wrong with it.
// The names are strangers' text, which the caller escapes.
func describeAll(certs []LeftOut) string {
	each := make([]string, len(certs))
	for i, c := range certs {
		name := c.Name
		if c.Cert != nil {
			name = fmt.Sprintf("%s (SHA-256 %X)", c.Cert.Subject,
				sha256.Sum256(c.Cert.Raw))
		}
		each[i] = fmt.Sprintf("%s, from %s: %s", name, c.From, c.Reason)
	}
	return strings.Join(each, "; ")
}

// JoinMalformed is the error of two readings, the configured certificates'
// and the host's: where both are a *MalformedError, one that names the
// certificates of both, and else the first.
func JoinMalformed(a, b error) error {
	var am, bm *MalformedError
	if errors.As(a, &am) && errors.As(b, &bm) {
		return &MalformedError{Certs: slices.Concat(am.Certs, bm.Certs)}
	}
	if a != nil {
		return a
	}
	return b
}

// settle does with the malformed certificates of the host's what how says.
func (r *Roots) settle(how Malformed) error {
	var bad []LeftOut
	for _, m := range r.malformed {
		if how == AllowMalformed && m.Cert != nil {
			r.Sent = append(r.Sent, Root{Cert: m.Cert, From: m.From})
		} else {
			bad = append(bad, m)
		}
	}
	r.malformed = nil
	if len(bad) == 0 {
		return nil
	}
	if how == RefuseMalformed {
		return &MalformedError{Certs: bad}
	}
	r.LeftOut = append(r.LeftOut, bad...)
	r.Warnings = append(r.Warnings, "warning: malformed CA certificates of the host are not "+
		"sent: "+describeAll(bad))
	return nil
}

// ParseRoot parses a certificate that is to be sent as a root and says why it
// is malformed, or "". The certificate is nil when it does not parse at all.
func ParseRoot(der []byte) (*x509.Certificate, string) {
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, "it does not parse: " + err.Error()
	}
	return cert, refusedByRelay(cert)
}

// maxElement is the length from which the content of an element is more than
// the relay reads. All of a certificate is inside its outermost element.
const maxElement = 65535

// refusedByRelay says why the Rust relay cannot take a certificate that Go
// parses, or "". Go passes over what it has no use for; that relay's parser
// (webpki) takes a certificate only when every part is one it expects and no
// byte is left over. It is also lenient, and this no stricter: what it takes,
// such as data after the key usage, is not malformed here. The live test
// TestLiveRelayRefusesMalformed holds the two to each other.
func refusedByRelay(cert *x509.Certificate) string {
	// Go has parsed all of this, so that nothing read here can fail.
	var tbs, algorithm, signature cryptobyte.String
	in := cryptobyte.String(cert.Raw)
	_ = in.ReadASN1(&in, cbasn1.SEQUENCE)
	tooLong := len(in) >= maxElement
	_ = in.ReadASN1(&tbs, cbasn1.SEQUENCE) && in.ReadASN1(&algorithm, cbasn1.SEQUENCE) &&
		in.ReadASN1(&signature, cbasn1.BIT_STRING)
	switch {
	case tooLong:
		return "it is too long: its content has 65,535 bytes or more"
	case !in.Empty():
		return "it has data after its signature"
	case len(signature) == 0 || signature[0] != 0:
		return "its signature is not a whole number of bytes"
	}
	return refusedContent(cert.Version, tbs)
}

// refusedContent is refusedByRelay for the signed part.
func refusedContent(version int, tbs cryptobyte.String) string {
	versionWritten := tbs.PeekASN1Tag(tagVersion)
	_ = skipToNames(&tbs)
	for range 4 { // the issuer, the dates, the subject and the key
		_ = tbs.SkipASN1(cbasn1.SEQUENCE)
	}
	switch {
	case version == 1 && versionWritten:
		return "it is of X.509 version 1 and has the version number 0 written out"
	case version == 1 && !tbs.Empty():
		return "it is of X.509 version 1 and has extensions or other data, which that " +
			"version does not have"
	case version == 1:
		return ""
	case version == 2:
		return "it is of X.509 version 2"
	}
	return refusedExtensions(tbs)
}

var (
	tagVersion    = cbasn1.Tag(0).Constructed().ContextSpecific()
	tagIssuerID   = cbasn1.Tag(1).ContextSpecific()
	tagSubjectID  = cbasn1.Tag(2).ContextSpecific()
	tagExtensions = cbasn1.Tag(3).Constructed().ContextSpecific()
)

// skipToNames passes over the signed part's version, serial number and
// signature algorithm, to its issuer.
func skipToNames(tbs *cryptobyte.String) bool {
	return tbs.SkipOptionalASN1(tagVersion) && tbs.SkipASN1(cbasn1.INTEGER) &&
		tbs.SkipASN1(cbasn1.SEQUENCE)
}

// readExtensions are the extensions the relay reads the outside of, and the
// type each one's value is. It also reads the key usage, of which it takes any,
// and the name constraints, which Go is as strict with.
var readExtensions = map[string]cbasn1.Tag{
	"2.5.29.17":               cbasn1.SEQUENCE,     // subjectAltName
	"2.5.29.19":               cbasn1.SEQUENCE,     // basicConstraints
	"2.5.29.31":               cbasn1.SEQUENCE,     // cRLDistributionPoints
	"2.5.29.37":               cbasn1.SEQUENCE,     // extKeyUsage
	"1.3.6.1.4.1.11129.2.4.2": cbasn1.OCTET_STRING, // the certificate's SCTs
}

// refusedExtensions is refusedByRelay for what comes after the key in the
// signed part of a certificate of version 3.
func refusedExtensions(tail cryptobyte.String) string {
	if tail.PeekASN1Tag(tagIssuerID) || tail.PeekASN1Tag(tagSubjectID) {
		return "it has a unique ID of its issuer or subject"
	}
	var tagged, list cryptobyte.String
	var some bool
	_ = tail.ReadOptionalASN1(&tagged, &some, tagExtensions)
	if !tail.Empty() {
		return "it has data after its extensions, or in their place"
	}
	if !some {
		return ""
	}
	if _ = tagged.ReadASN1(&list, cbasn1.SEQUENCE); !tagged.Empty() {
		return "it has data after the list of its extensions"
	}
	for !list.Empty() {
		var ext, value cryptobyte.String
		var id asn1.ObjectIdentifier
		if !list.ReadASN1(&ext, cbasn1.SEQUENCE) || !ext.ReadASN1ObjectIdentifier(&id) ||
			!ext.SkipOptionalASN1(cbasn1.BOOLEAN) ||
			!ext.ReadASN1(&value, cbasn1.OCTET_STRING) {
			return "its extensions cannot be read"
		}
		if !ext.Empty() {
			return fmt.Sprintf("it has data after the value of its extension %s", id)
		}
		tag, reads := readExtensions[id.String()]
		if reads && (!value.SkipASN1(tag) || !value.Empty()) {
			return fmt.Sprintf(
				"its extension %s is not one value of the type it should be", id)
		}
	}
	return ""
}

// UnparsedName names a certificate that does not parse: by its subject, where
// that can be read all the same, and its fingerprint, with place, which says
// where in its source it is.
func UnparsedName(der []byte, place string) string {
	var tbs, subject cryptobyte.String
	in := cryptobyte.String(der)
	var rdns pkix.RDNSequence
	if in.ReadASN1(&in, cbasn1.SEQUENCE) && in.ReadASN1(&tbs, cbasn1.SEQUENCE) &&
		skipToNames(&tbs) && tbs.SkipASN1(cbasn1.SEQUENCE) &&
		tbs.SkipASN1(cbasn1.SEQUENCE) && tbs.ReadASN1Element(&subject, cbasn1.SEQUENCE) {
		if _, err := asn1.Unmarshal(subject, &rdns); err == nil {
			return fmt.Sprintf("%s (SHA-256 %X), %s", rdns, sha256.Sum256(der), place)
		}
	}
	return place
}
