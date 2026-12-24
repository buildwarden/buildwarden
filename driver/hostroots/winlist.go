package hostroots

import (
	"encoding/asn1"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"time"

	"golang.org/x/crypto/cryptobyte"
	cbasn1 "golang.org/x/crypto/cryptobyte/asn1"
)

// Windows' lists of roots are certificate trust lists (CTLs), each a signed
// PKCS #7 message that names certificates by a hash and gives each the
// properties Windows sets on it. This file reads them and holds a
// certificate to them. Nothing in it needs Windows, so its rules are tested
// everywhere.

// The certificate properties that limit a root (wincrypt.h).
const (
	propSignatureHash    = 15  // CERT_SIGNATURE_HASH_PROP_ID
	propKeyMD5           = 25  // CERT_SUBJECT_PUBLIC_KEY_MD5_HASH_PROP_ID
	propUsages           = 9   // CERT_ENHKEY_USAGE_PROP_ID
	propDisallowedDate   = 104 // CERT_DISALLOWED_FILETIME_PROP_ID
	propDisallowedUsages = 122 // CERT_DISALLOWED_ENHKEY_USAGE_PROP_ID
	propNotBefore        = 126 // CERT_NOT_BEFORE_FILETIME_PROP_ID
	propNotBeforeUsages  = 127 // CERT_NOT_BEFORE_ENHKEY_USAGE_PROP_ID
	propDisallowedCADate = 128 // CERT_DISALLOWED_CA_FILETIME_PROP_ID
)

// limitProps are the properties the rule reads.
var limitProps = []int{propUsages, propDisallowedDate, propDisallowedUsages, propNotBefore,
	propNotBeforeUsages, propDisallowedCADate}

// props are a certificate's properties, each its raw value. One that is
// there with a value that cannot be read is there with none.
type props map[int][]byte

const (
	usageServerAuth = "1.3.6.1.5.5.7.3.1"
	usageAny        = "2.5.29.37.0"
)

// otherUsages are the extended key usages known not to be TLS server
// authentication. A mark for a usage that is neither here nor TLS's own
// cannot be read, and a root with one is not sent; Microsoft's and
// Netscape's server gated cryptography are left out on purpose, being uses
// of a TLS server.
var otherUsages = []string{
	"1.3.6.1.5.5.7.3.2",       // client authentication
	"1.3.6.1.5.5.7.3.3",       // code signing
	"1.3.6.1.5.5.7.3.4",       // email
	"1.3.6.1.5.5.7.3.5",       // IPsec end system
	"1.3.6.1.5.5.7.3.6",       // IPsec tunnel
	"1.3.6.1.5.5.7.3.7",       // IPsec user
	"1.3.6.1.5.5.7.3.8",       // time stamping
	"1.3.6.1.5.5.7.3.9",       // OCSP signing
	"1.3.6.1.5.5.8.2.2",       // IPsec IKE intermediate
	"1.3.6.1.4.1.311.10.3.4",  // encrypting file system
	"1.3.6.1.4.1.311.10.3.12", // document signing
	"1.3.6.1.4.1.311.20.2.2",  // smart card logon
}

// limit says why Windows does not trust a certificate with these properties
// for TLS without a condition, or "" when it does. Any mark that disallows,
// distrusts or limits it for TLS counts, and so does one that cannot be
// read.
func (p props) limit(now time.Time) string {
	for _, rule := range []func(time.Time) string{p.usageLimit, p.disallowed, p.notBefore} {
		if why := rule(now); why != "" {
			return why
		}
	}
	return ""
}

func (p props) usageLimit(time.Time) string {
	raw, ok := p[propUsages]
	if !ok {
		return ""
	}
	usages, err := parseUsages(raw)
	switch {
	case err != nil:
		return unreadable("usages", err)
	case !coversTLS(usages):
		return "Windows does not trust it for TLS"
	}
	return ""
}

func (p props) disallowed(now time.Time) string {
	usagesRaw, hasUsages := p[propDisallowedUsages]
	if hasUsages {
		covers, err := markCoversTLS(usagesRaw)
		if err != nil {
			return unreadable("disallowed usages", err)
		}
		if covers {
			return "Windows disallows it for TLS"
		}
	}
	if _, ok := p[propDisallowedCADate]; ok {
		// No entry of Windows' list has one so far. Whatever its date is, it
		// is a limit on a CA that a relay cannot be told.
		return "Windows disallows it as a CA from a date"
	}
	dateRaw, ok := p[propDisallowedDate]
	if !ok {
		return ""
	}
	date, err := parseFiletime(dateRaw)
	switch {
	case err != nil:
		return unreadable("disallowed date", err)
	case !hasUsages && !date.After(now):
		return "Windows disallows it since " + date.Format(time.DateOnly)
	}
	return ""
}

// notBefore refuses a root trusted only for what was issued before a date,
// which a relay cannot be told. The date is not compared with anything:
// Windows keeps one for each root and moves it when a further use is cut
// off, so it can be later than TLS's own.
func (p props) notBefore(time.Time) string {
	covers := true // no usages: every use
	if raw, ok := p[propNotBeforeUsages]; ok {
		var err error
		if covers, err = markCoversTLS(raw); err != nil {
			return unreadable("usages with a not-before date", err)
		}
	}
	raw, ok := p[propNotBefore]
	if !ok {
		return ""
	}
	if _, err := parseFiletime(raw); err != nil {
		return unreadable("not-before date", err)
	}
	if covers {
		return "Windows trusts it for TLS only for certificates issued before a date"
	}
	return ""
}

func unreadable(what string, err error) string {
	return fmt.Sprintf("its %s in Windows' list cannot be read: %v", what, err)
}

// markCoversTLS reads the usages of a mark against a root and reports
// whether TLS is among them. An empty list and a usage that is not known
// are errors.
func markCoversTLS(raw []byte) (bool, error) {
	usages, err := parseUsages(raw)
	if err != nil {
		return false, err
	}
	if len(usages) == 0 {
		return false, errors.New("it names none")
	}
	if coversTLS(usages) {
		return true, nil
	}
	for _, u := range usages {
		if !slices.Contains(otherUsages, u) {
			return false, fmt.Errorf("%s is not a usage warden knows", u)
		}
	}
	return false, nil
}

func coversTLS(usages []string) bool {
	return slices.Contains(usages, usageServerAuth) || slices.Contains(usages, usageAny)
}

// parseUsages reads a list of extended key usages, a DER sequence of object
// identifiers.
func parseUsages(raw []byte) ([]string, error) {
	in := cryptobyte.String(raw)
	var seq cryptobyte.String
	if !in.ReadASN1(&seq, cbasn1.SEQUENCE) || !in.Empty() {
		return nil, errors.New("it is not a list of usages")
	}
	usages := []string{}
	for !seq.Empty() {
		var oid asn1.ObjectIdentifier
		if !seq.ReadASN1ObjectIdentifier(&oid) {
			return nil, errors.New("it is not a list of usages")
		}
		usages = append(usages, oid.String())
	}
	return usages, nil
}

// parseFiletime reads a FILETIME: 100 ns intervals since 1601, little
// endian.
func parseFiletime(raw []byte) (time.Time, error) {
	if len(raw) != 8 {
		return time.Time{}, fmt.Errorf("it has %d bytes, not a date's 8", len(raw))
	}
	const toUnix = 11644473600 // seconds from 1601 to 1970
	t := binary.LittleEndian.Uint64(raw)
	return time.Unix(int64(t/1e7)-toUnix, int64(t%1e7)*100).UTC(), nil
}

// trustList is a CTL: how it identifies a certificate, and the properties it
// gives each, by that identifier in lowercase hexadecimal.
type trustList struct {
	algorithm string
	entries   map[string]props
}

const (
	oidSignedData = "1.2.840.113549.1.7.2"
	oidCTL        = "1.3.6.1.4.1.311.10.1"
	oidSHA1       = "1.3.14.3.2.26"
	// oidPropPrefix starts a property's object identifier; its number
	// follows (szOID_CERT_PROP_ID_PREFIX).
	oidPropPrefix = "1.3.6.1.4.1.311.10.11."
)

// disallowedProps are the two hashes a list of disallowed certificates names
// them by: "The CERT_SIGNATURE_HASH_PROP_ID and
// CERT_SUBJECT_PUBLIC_KEY_MD5_HASH_PROP_ID properties are used for disallowed
// hashes" (wincrypt.h). The list states one algorithm for both,
// oidDisallowedHash, and in Windows' own list most are of the public key.
var disallowedProps = []int{propSignatureHash, propKeyMD5}

// oidDisallowedHash says that a list names certificates by those
// (szOID_DISALLOWED_HASH).
var oidDisallowedHash = fmt.Sprint(oidPropPrefix, propSignatureHash)

// parseTrustList reads a CTL that identifies certificates by algorithm. Its
// signature is not checked: it is read from a part of the registry that only
// an administrator writes, and Windows checked it before it stored it.
func parseTrustList(der []byte, algorithm string) (*trustList, error) {
	ctl, ok := trustListContent(der)
	if !ok {
		return nil, errNotTrustList
	}
	list := &trustList{entries: map[string]props{}}
	var alg, subjects cryptobyte.String
	var algOID asn1.ObjectIdentifier
	if !skipTrustListHeader(&ctl) || !ctl.ReadASN1(&alg, cbasn1.SEQUENCE) ||
		!alg.ReadASN1ObjectIdentifier(&algOID) {
		return nil, errNotTrustList
	}
	if list.algorithm = algOID.String(); list.algorithm != algorithm {
		return nil, fmt.Errorf("it identifies certificates by %s, not by %s",
			list.algorithm, algorithm)
	}
	var some bool
	if !ctl.ReadOptionalASN1(&subjects, &some, cbasn1.SEQUENCE) {
		return nil, errNotTrustList
	}
	for !subjects.Empty() {
		if err := list.readSubject(&subjects); err != nil {
			return nil, err
		}
	}
	return list, nil
}

var errNotTrustList = errors.New("it is not a certificate trust list")

// trustListContent is the CTL inside a signed PKCS #7 message.
func trustListContent(der []byte) (ctl cryptobyte.String, ok bool) {
	in := cryptobyte.String(der)
	var msg, wrapped, signed, info, content cryptobyte.String
	var kind, inner asn1.ObjectIdentifier
	explicit0 := cbasn1.Tag(0).Constructed().ContextSpecific()
	ok = in.ReadASN1(&msg, cbasn1.SEQUENCE) && msg.ReadASN1ObjectIdentifier(&kind) &&
		kind.String() == oidSignedData && msg.ReadASN1(&wrapped, explicit0) &&
		wrapped.ReadASN1(&signed, cbasn1.SEQUENCE) &&
		signed.SkipASN1(cbasn1.INTEGER) && signed.SkipASN1(cbasn1.SET) &&
		signed.ReadASN1(&info, cbasn1.SEQUENCE) &&
		info.ReadASN1ObjectIdentifier(&inner) && inner.String() == oidCTL &&
		info.ReadASN1(&content, explicit0) && content.ReadASN1(&ctl, cbasn1.SEQUENCE)
	return ctl, ok
}

// skipTrustListHeader passes over what a CTL says before the algorithm it
// identifies certificates by.
func skipTrustListHeader(ctl *cryptobyte.String) bool {
	return ctl.SkipOptionalASN1(cbasn1.INTEGER) && // version
		ctl.SkipASN1(cbasn1.SEQUENCE) && // what the list is for
		ctl.SkipOptionalASN1(cbasn1.OCTET_STRING) && // its identifier
		ctl.SkipOptionalASN1(cbasn1.INTEGER) && // its number
		skipTimes(ctl)
}

// skipTimes passes over a CTL's one or two times, each in either form.
func skipTimes(s *cryptobyte.String) bool {
	n := 0
	for s.PeekASN1Tag(cbasn1.UTCTime) || s.PeekASN1Tag(cbasn1.GeneralizedTime) {
		var any cryptobyte.String
		var tag cbasn1.Tag
		if !s.ReadAnyASN1(&any, &tag) {
			return false
		}
		n++
	}
	return n > 0
}

// readSubject reads one certificate's entry. A property given twice, or not
// as one value, cannot be read.
func (l *trustList) readSubject(subjects *cryptobyte.String) error {
	bad := errors.New("an entry of the certificate trust list cannot be read")
	var subject, id, attrs cryptobyte.String
	var some bool
	if !subjects.ReadASN1(&subject, cbasn1.SEQUENCE) ||
		!subject.ReadASN1(&id, cbasn1.OCTET_STRING) ||
		!subject.ReadOptionalASN1(&attrs, &some, cbasn1.SET) {
		return bad
	}
	key := hex.EncodeToString(id)
	entry := l.entries[key]
	if entry == nil {
		entry = props{}
		l.entries[key] = entry
	}
	for !attrs.Empty() {
		var attr, values, value cryptobyte.String
		var oid asn1.ObjectIdentifier
		if !attrs.ReadASN1(&attr, cbasn1.SEQUENCE) ||
			!attr.ReadASN1ObjectIdentifier(&oid) ||
			!attr.ReadASN1(&values, cbasn1.SET) {
			return bad
		}
		n := limitProp(oid.String())
		if n == 0 {
			continue
		}
		_, twice := entry[n]
		if !values.ReadASN1(&value, cbasn1.OCTET_STRING) || !values.Empty() || twice {
			value = nil
		}
		entry[n] = value
	}
	return nil
}

// limitProp is the property oid names when the rule reads it, else 0.
func limitProp(oid string) int {
	for _, n := range limitProps {
		if oid == fmt.Sprint(oidPropPrefix, n) {
			return n
		}
	}
	return 0
}
