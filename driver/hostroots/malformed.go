package hostroots

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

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
	// AllowMalformed sends it as it is. One that Go does not read either is
	// left out all the same, since whether it is trusted cannot be told.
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

// CanAllow reports whether AllowMalformed would send any of them.
func (e *MalformedError) CanAllow() bool {
	return slices.ContainsFunc(e.Certs, func(c LeftOut) bool { return c.Cert != nil })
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

// ParseRoot looks at a certificate that is to be sent as a root. malformed says
// why a relay cannot take it, by its bytes alone, and unread why Go's parser
// cannot read one that is well formed: it does not support every key, name and
// extension there is. Both are "" for one to send. The certificate is nil when Go
// cannot read it, malformed or not.
func ParseRoot(der []byte) (cert *x509.Certificate, malformed, unread string) {
	malformed = refusedByRelay(der)
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		cert = nil
		if malformed == "" {
			unread = "warden cannot read it: " + err.Error()
		}
	}
	return cert, malformed, unread
}

// maxElement is the length from which the content of an element is more than
// the relay reads. All of a certificate is inside its outermost element.
const maxElement = 65535

var (
	tagVersion    = cbasn1.Tag(0).Constructed().ContextSpecific()
	tagIssuerID   = cbasn1.Tag(1).ContextSpecific()
	tagSubjectID  = cbasn1.Tag(2).ContextSpecific()
	tagExtensions = cbasn1.Tag(3).Constructed().ContextSpecific()
)

// refusedByRelay says why the Rust relay cannot take a certificate as a root, or
// "". It reads what that relay's parser reads (anchor_from_trusted_cert of
// rustls-webpki 0.103), in the same order and no more strictly: a certificate is
// taken only when every part is one it expects and no byte is left over, and
// what is inside the names, the dates, the key and an extension it has no use for
// is not looked at. It does not depend on Go's parser, which refuses some that the
// relay takes and takes some that it refuses. The live test
// TestLiveRelayRefusesMalformed holds the two to each other.
func refusedByRelay(der []byte) string {
	var cert, tbs, algorithm, signature cryptobyte.String
	in := cryptobyte.String(der)
	switch {
	case !in.ReadASN1(&cert, cbasn1.SEQUENCE):
		return "it is no certificate, or not a whole one"
	case !in.Empty():
		return "it has data after its end"
	case len(cert) >= maxElement:
		return "it is too long: its content has 65,535 bytes or more"
	case !cert.ReadASN1(&tbs, cbasn1.SEQUENCE):
		return "its signed part cannot be read"
	case !cert.ReadASN1(&algorithm, cbasn1.SEQUENCE):
		return "its signature's algorithm cannot be read"
	case !cert.ReadASN1(&signature, cbasn1.BIT_STRING):
		return "its signature cannot be read"
	case !cert.Empty():
		return "it has data after its signature"
	case len(signature) == 0 || signature[0] != 0:
		return "its signature is not a whole number of bytes"
	}
	return refusedContent(tbs, algorithm)
}

// The versions of X.509 as they are written, each one less than its name.
const (
	version1 = "\x02\x01\x00"
	version2 = "\x02\x01\x01"
	version3 = "\x02\x01\x02"
)

// tbsParts are the members of the signed part that every version has, in order,
// after the version.
var tbsParts = []struct {
	name string
	tag  cbasn1.Tag
}{
	{"serial number", cbasn1.INTEGER},
	{"signature algorithm", cbasn1.SEQUENCE},
	{"issuer", cbasn1.SEQUENCE},
	{"validity", cbasn1.SEQUENCE},
	{"subject", cbasn1.SEQUENCE},
	{"public key", cbasn1.SEQUENCE},
}

// refusedContent is refusedByRelay for the signed part. algorithm is the one
// beside the signature.
func refusedContent(tbs, algorithm cryptobyte.String) string {
	var version cryptobyte.String
	var written bool
	if !tbs.ReadOptionalASN1(&version, &written, tagVersion) {
		return "its version cannot be read"
	}
	switch {
	case !written || string(version) == version3: // version 1 or 3
	case string(version) == version1:
		return "it is of X.509 version 1 and has the version number 0 written out"
	case string(version) == version2:
		return "it is of X.509 version 2"
	default:
		return "its version is none that X.509 has"
	}
	for _, part := range tbsParts {
		var content cryptobyte.String
		if !tbs.ReadASN1(&content, part.tag) {
			return "its " + part.name + " cannot be read"
		}
		// The relay does not compare the two of a version 1 certificate.
		if part.name == "signature algorithm" && written &&
			!bytes.Equal(content, algorithm) {
			return "it names two different signature algorithms"
		}
	}
	switch {
	case written:
		return refusedExtensions(tbs)
	case !tbs.Empty():
		return "it is of X.509 version 1 and has extensions or other data, which that " +
			"version does not have"
	}
	return ""
}

// readExtensions are the extensions the relay reads, by the bytes of their
// identifier: each can be there once, and its value is one element of tag and
// nothing more. The relay takes any key usage.
var readExtensions = map[string]struct {
	name string
	tag  cbasn1.Tag // 0 for any value
}{
	"\x55\x1d\x0f":   {"keyUsage", 0},
	"\x55\x1d\x11":   {"subjectAltName", cbasn1.SEQUENCE},
	basicConstraints: {"basicConstraints", cbasn1.SEQUENCE},
	"\x55\x1d\x1e":   {"nameConstraints", cbasn1.SEQUENCE},
	"\x55\x1d\x1f":   {"cRLDistributionPoints", cbasn1.SEQUENCE},
	"\x55\x1d\x25":   {"extKeyUsage", cbasn1.SEQUENCE},
	// The certificate's SCTs, 1.3.6.1.4.1.11129.2.4.2.
	"\x2b\x06\x01\x04\x01\xd6\x79\x02\x04\x02": {"SCT list", cbasn1.OCTET_STRING},
}

const basicConstraints = "\x55\x1d\x13"

// refusedExtensions is refusedByRelay for what comes after the key in the
// signed part of a certificate of version 3.
func refusedExtensions(tail cryptobyte.String) string {
	if tail.PeekASN1Tag(tagIssuerID) || tail.PeekASN1Tag(tagSubjectID) {
		return "it has a unique ID of its issuer or subject"
	}
	var tagged, list cryptobyte.String
	var some bool
	switch {
	case !tail.ReadOptionalASN1(&tagged, &some, tagExtensions):
		return "its extensions cannot be read"
	case !tail.Empty():
		return "it has data after its extensions, or in their place"
	case !some:
		return ""
	case !tagged.ReadASN1(&list, cbasn1.SEQUENCE):
		return "its extensions cannot be read"
	case !tagged.Empty():
		return "it has data after the list of its extensions"
	}
	return refusedList(list)
}

// refusedList is refusedByRelay for the list of extensions.
func refusedList(list cryptobyte.String) string {
	seen := map[string]bool{}
	for n := 1; !list.Empty(); n++ {
		id, value, rest, ok := readExtension(&list)
		known, reads := readExtensions[id]
		switch {
		case !ok:
			return fmt.Sprintf("its extension %d cannot be read", n)
		case !rest.Empty():
			return fmt.Sprintf("it has data after the value of its extension %d", n)
		case !reads:
			continue
		case seen[id]:
			return fmt.Sprintf("it has the extension %s twice", known.name)
		case known.tag != 0 && (!value.SkipASN1(known.tag) || !value.Empty()):
			return fmt.Sprintf(
				"its extension %s is not one value of the type it should be",
				known.name)
		}
		seen[id] = true
	}
	return ""
}

// readExtension reads the next extension of list: its identifier, its value and
// what is left over after that.
func readExtension(list *cryptobyte.String) (id string, value, rest cryptobyte.String, ok bool) {
	var ext, oid cryptobyte.String
	if !list.ReadASN1(&ext, cbasn1.SEQUENCE) ||
		!ext.ReadASN1(&oid, cbasn1.OBJECT_IDENTIFIER) {
		return "", nil, nil, false
	}
	var critical bool // read for its form alone
	if ext.PeekASN1Tag(cbasn1.BOOLEAN) && !ext.ReadASN1Boolean(&critical) {
		return "", nil, nil, false
	}
	ok = ext.ReadASN1(&value, cbasn1.OCTET_STRING)
	return string(oid), value, ext, ok
}

// glimpse is what can be read of a certificate that Go does not read, or not in
// full: each member is its element, or nil from the first that cannot be read.
type glimpse struct {
	validity, subject cryptobyte.String
	tail              cryptobyte.String // what follows the key
	version1          bool
}

func glance(der []byte) (g glimpse) {
	var tbs, version cryptobyte.String
	var written bool
	in := cryptobyte.String(der)
	if !in.ReadASN1(&in, cbasn1.SEQUENCE) || !in.ReadASN1(&tbs, cbasn1.SEQUENCE) ||
		!tbs.ReadOptionalASN1(&version, &written, tagVersion) {
		return g
	}
	g.version1 = !written || string(version) == version1
	for _, part := range tbsParts {
		var element cryptobyte.String
		if !tbs.ReadASN1Element(&element, part.tag) {
			return g
		}
		switch part.name {
		case "validity":
			g.validity = element
		case "subject":
			g.subject = element
		}
	}
	g.tail = tbs
	return g
}

// limitByBytes is what keeps a malformed certificate of the host's out whatever
// is configured, where Go does not say it: it has expired, is not valid yet, or is
// no CA by its basic constraints. It says "" where that cannot be read, and does
// not look at the usages the certificate limits itself to.
func limitByBytes(der []byte, now time.Time) string {
	g := glance(der)
	var from, until time.Time
	if dates := g.validity; dates.ReadASN1(&dates, cbasn1.SEQUENCE) &&
		readTime(&dates, &from) && readTime(&dates, &until) {
		if reason := outOfDate(from, until, now); reason != "" {
			return reason
		}
	}
	// A version 1 certificate has no place for basic constraints. One that has
	// them all the same means what they say.
	if ca, found, read := saysCA(g.tail); found && !ca {
		return notCA
	} else if read && !found && !g.version1 {
		return noConstraints
	}
	return ""
}

func readTime(in *cryptobyte.String, t *time.Time) bool {
	if in.PeekASN1Tag(cbasn1.UTCTime) {
		return in.ReadASN1UTCTime(t)
	}
	return in.ReadASN1GeneralizedTime(t)
}

// saysCA reads the basic constraints in what follows a certificate's key: found
// is whether they are there, ca what they say, and read whether it could be told.
// A nil tail is one that was not reached.
func saysCA(tail cryptobyte.String) (ca, found, read bool) {
	if tail.Empty() {
		return false, false, tail != nil
	}
	var list cryptobyte.String
	if !tail.SkipOptionalASN1(tagIssuerID) || !tail.SkipOptionalASN1(tagSubjectID) ||
		!tail.ReadASN1(&list, tagExtensions) || !list.ReadASN1(&list, cbasn1.SEQUENCE) {
		return false, false, false
	}
	for !list.Empty() {
		id, value, _, ok := readExtension(&list)
		if !ok {
			return false, false, false
		}
		if id != basicConstraints {
			continue
		}
		if !value.ReadASN1(&value, cbasn1.SEQUENCE) {
			return false, false, false
		}
		// No CA is what is meant where nothing is written.
		if value.PeekASN1Tag(cbasn1.BOOLEAN) && !value.ReadASN1Boolean(&ca) {
			return false, false, false
		}
		return ca, true, true
	}
	return false, false, true
}

// UnparsedName names a certificate that Go does not read: by its subject, where
// that can be read all the same, and its fingerprint, with place, which says
// where in its source it is.
func UnparsedName(der []byte, place string) string {
	var rdns pkix.RDNSequence
	if _, err := asn1.Unmarshal(glance(der).subject, &rdns); err == nil {
		return fmt.Sprintf("%s (SHA-256 %X), %s", rdns, sha256.Sum256(der), place)
	}
	return place
}
