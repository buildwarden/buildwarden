// Package testcerts makes CA certificates that are malformed, one of each kind
// that a relay may refuse, and well-formed ones beside them that differ as
// little. It is for tests alone: driver/hostroots' hold its check to them, and
// driver/relaysource's live test holds a published relay to them, so that the
// check and the relay are known to agree.
package testcerts

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/hex"
	"math/big"
	"slices"
	"testing"
	"time"

	"golang.org/x/crypto/cryptobyte"
	cbasn1 "golang.org/x/crypto/cryptobyte/asn1"
)

// Cert is one certificate, whose signature signs nothing: a root's is not
// looked at.
type Cert struct {
	Name string
	DER  []byte
	// Reason is in what the check says is wrong with it; "" when it is well
	// formed and a relay takes it.
	Reason string
	// Unparsed marks one that Go's parser refuses, so that nothing sends it,
	// malformed or not.
	Unparsed bool
}

// The DER of what does not differ between the certificates.
var (
	version2    = unhex("a003020101")
	version3    = unhex("a003020102")
	serial      = unhex("020101")
	ecdsaSHA    = unhex("300a06082a8648ce3d040302")
	ecdsaSHA384 = unhex("300a06082a8648ce3d040303")
	null        = unhex("0500")
	isCA        = unhex("30030101ff")
	extensions  = byte(0xa3) // [3], the member that holds them
)

// The object identifiers of extensions.
const (
	keyUsage           = "551d0f"
	subjectAltName     = "551d11"
	basicConstraints   = "551d13"
	crlDistribution    = "551d1f"
	extKeyUsage        = "551d25"
	nameConstraints    = "551d1e"
	certificateSCTs    = "2b06010401d679020402"
	unknownToEverybody = "2a0304"
)

// maxElement is the length of an element's content that a relay no longer
// takes.
const maxElement = 65535

// All are the certificates, valid from 2020 to 2090. The well-formed ones that
// say they are a CA, as a host's root must, are named "a CA: ...".
func All(t *testing.T) []Cert {
	t.Helper()
	b := newBase(t)
	ca := extension(basicConstraints, isCA)
	caList := tlv(extensions, list(ca))
	with := func(more ...[]byte) []byte { return b.v3(list(append([][]byte{ca}, more...)...)) }
	withKey := func(key []byte) []byte { b := b; b.key = key; return b.v3(list(ca)) }
	named := func(name []byte) []byte {
		b := b
		b.issuer, b.subject = name, name
		return b.v3(list(ca))
	}
	numbered := func(serial string) []byte {
		b := b
		b.serial = unhex(serial)
		return b.v3(list(ca))
	}
	return []Cert{
		{Name: "a CA: version 3", DER: with()},
		{Name: "a CA: version 1", DER: b.cert(b.tbs(nil))},
		{Name: "a CA: not critical, written out",
			DER: b.v3(list(tlv(0x30, tlv(6, unhex(basicConstraints)), unhex("010100"),
				tlv(4, isCA))))},
		{Name: "a CA: an extension nobody knows, that holds junk",
			DER: with(extension(unknownToEverybody, unhex("ffff")))},
		{Name: "a CA: SCTs", DER: with(extension(certificateSCTs, unhex("04020000")))},
		{Name: "a CA: data after the key usage",
			DER: with(extension(keyUsage, unhex("030201060500")))},
		{Name: "a CA: data inside the basic constraints",
			DER: b.v3(list(extension(basicConstraints, unhex("30050101ff0500"))))},
		{Name: "a CA: as long as can be", DER: b.sized(ca, maxElement-1)},
		{Name: "version 3 without extensions", DER: b.cert(b.tbs(version3))},

		{Name: "one byte too long", DER: b.sized(ca, maxElement),
			Reason: "65,535 bytes or more"},
		{Name: "version 1 with extensions", DER: b.cert(b.tbs(nil, caList)),
			Reason: "version 1 and has extensions"},
		{Name: "version 1 with a unique ID", DER: b.cert(b.tbs(nil, unhex("81020001"))),
			Reason: "version 1 and has extensions or other data"},
		{Name: "version 1 written out", DER: b.cert(b.tbs(unhex("a003020100"))),
			Reason: "version number 0 written out"},
		{Name: "version 1, a signature with unused bits",
			DER:    tlv(0x30, b.tbs(nil), ecdsaSHA, unhex("03020380")),
			Reason: "whole number of bytes"},
		{Name: "version 2", DER: b.cert(b.tbs(version2)), Reason: "X.509 version 2"},
		{Name: "version 2 with extensions",
			DER:    b.cert(b.tbs(version2, caList)),
			Reason: "X.509 version 2"},
		{Name: "issuerUniqueID",
			DER:    b.cert(b.tbs(version3, unhex("81020001"), caList)),
			Reason: "unique ID"},
		{Name: "subjectUniqueID",
			DER:    b.cert(b.tbs(version3, unhex("82020001"), caList)),
			Reason: "unique ID"},
		{Name: "data after the extensions",
			DER:    b.cert(b.tbs(version3, caList, null)),
			Reason: "after its extensions"},
		{Name: "data where the extensions are", DER: b.cert(b.tbs(version3, null)),
			Reason: "after its extensions"},
		{Name: "data after the list of extensions", DER: b.v3(list(ca), null),
			Reason: "after the list of its extensions"},
		{Name: "data after the signature",
			DER:    tlv(0x30, b.tbs(version3, caList), ecdsaSHA, signature, null),
			Reason: "after its signature"},
		{Name: "a signature with unused bits",
			DER: tlv(0x30, b.tbs(version3, caList), ecdsaSHA,
				unhex("03020380")),
			Reason: "whole number of bytes"},
		{Name: "data after an extension's value",
			DER: b.v3(list(tlv(0x30, tlv(6, unhex(basicConstraints)), tlv(4, isCA),
				null))),
			Reason: "after the value of its extension 1"},
		{Name: "data after the basic constraints",
			DER:    b.v3(list(extension(basicConstraints, isCA, null))),
			Reason: "basicConstraints is not one value"},
		{Name: "data after the extended key usages",
			DER: with(extension(extKeyUsage, unhex("300a06082b06010505070301"),
				null)),
			Reason: "extKeyUsage is not one value"},
		{Name: "data after the alternative names",
			DER:    with(extension(subjectAltName, unhex("3003820161"), null)),
			Reason: "subjectAltName is not one value"},
		{Name: "data after the CRL distribution points",
			DER:    with(extension(crlDistribution, unhex("3000"), null)),
			Reason: "cRLDistributionPoints is not one value"},
		{Name: "SCTs that are no OCTET STRING",
			DER:    with(extension(certificateSCTs, null)),
			Reason: "SCT list is not one value"},

		{Name: "version 1, no CA by its extensions",
			DER: b.cert(b.tbs(nil, tlv(extensions,
				list(extension(basicConstraints, unhex("3000")))))),
			Reason: "version 1 and has extensions"},

		// Malformed, and Go refuses them too, each for a reason of its own.
		{Name: "junk", DER: []byte("junk"), Unparsed: true,
			Reason: "it is no certificate"},
		{Name: "a certificate cut short", DER: with()[:200], Unparsed: true,
			Reason: "not a whole one"},
		{Name: "data after the certificate", DER: append(with(), null...),
			Unparsed: true, Reason: "after its end"},
		{Name: "a length not in its shortest form", Unparsed: true,
			DER:    b.v3(unhex("3081053003820161")),
			Reason: "its extensions cannot be read"},
		{Name: "no signature", DER: tlv(0x30, b.tbs(version3, caList), ecdsaSHA),
			Unparsed: true, Reason: "its signature cannot be read"},
		{Name: "a serial number that is no INTEGER", Unparsed: true,
			DER: numbered("040101"), Reason: "its serial number cannot be read"},
		{Name: "a name that is no SEQUENCE", DER: named(unhex("3100")), Unparsed: true,
			Reason: "its issuer cannot be read"},
		{Name: "a key that is no SEQUENCE", DER: withKey(null), Unparsed: true,
			Reason: "its public key cannot be read"},
		{Name: "two signature algorithms", Unparsed: true,
			DER:    tlv(0x30, b.tbs(version3, caList), ecdsaSHA384, signature),
			Reason: "two different signature algorithms"},
		{Name: "version 4", Unparsed: true,
			DER:    b.cert(b.tbs(unhex("a003020103"), caList)),
			Reason: "none that X.509 has"},
		{Name: "a known extension twice", DER: with(ca), Unparsed: true,
			Reason: "the extension basicConstraints twice"},
		{Name: "an extension critical by another byte", Unparsed: true,
			DER: b.v3(list(ca, tlv(0x30, tlv(6, unhex(unknownToEverybody)),
				unhex("010101"), tlv(4, null)))),
			Reason: "its extension 2 cannot be read"},
		{Name: "data after the name constraints", Unparsed: true,
			DER: with(extension(nameConstraints, unhex("3007a0053003820161"),
				null)),
			Reason: "nameConstraints is not one value"},

		// Well formed, and a relay takes them, but Go does not support them.
		// EC-ACC, a public root in old lists, has a negative serial number.
		{Name: "a negative serial number", DER: numbered("0201ff"), Unparsed: true},
		{Name: "an empty serial number", DER: numbered("0200"), Unparsed: true},
		{Name: "a key on secp256k1", DER: withKey(ecKey("2b8104000a")), Unparsed: true},
		{Name: "a key on brainpoolP256r1", DER: withKey(ecKey("2b2403030208010107")),
			Unparsed: true},
		{Name: "a name with a character its type does not have", Unparsed: true,
			DER: named(tlv(0x30, tlv(0x31, tlv(0x30, unhex("0603550403"),
				tlv(0x13, []byte("ca@home"))))))},
		{Name: "a critical subject key identifier", Unparsed: true,
			DER: with(critical("551d0e", unhex("0401aa")))},
		{Name: "a critical authority key identifier", Unparsed: true,
			DER: with(critical("551d23", unhex("30038001aa")))},
		{Name: "an alternative name that is no address", Unparsed: true,
			DER: with(extension(subjectAltName, unhex("300487020102")))},
		{Name: "junk for where its issuer's certificate is", Unparsed: true,
			DER: with(extension("2b06010505070101", null))},
		{Name: "an extension nobody knows, twice", Unparsed: true,
			DER: with(extension(unknownToEverybody, null),
				extension(unknownToEverybody, null))},
		{Name: "junk for a key usage", Unparsed: true,
			DER: with(extension(keyUsage, unhex("ffff")))},
		{Name: "dates that are none", Unparsed: true,
			DER: b.dated(unhex("3000")).v3(list(ca))},
		{Name: "version 1, two signature algorithms", Unparsed: true,
			DER: tlv(0x30, b.tbs(nil), ecdsaSHA384, signature)},
	}
}

// Limited are malformed certificates that Go does not read, each of which says
// what keeps it out of a host's roots all the same: Reason is in that. They are
// malformed by data after the signature, and have a key on a curve Go lacks. The
// last says nothing of the kind.
func Limited(t *testing.T) []Cert {
	t.Helper()
	b := newBase(t)
	b.key = ecKey("2b2403030208010107")
	broken := func(tbs []byte) []byte { return tlv(0x30, tbs, ecdsaSHA, signature, null) }
	isRoot := tlv(extensions, list(extension(basicConstraints, isCA)))
	isNone := tlv(extensions, list(extension(keyUsage, unhex("03020106")),
		extension(basicConstraints, unhex("3000"))))
	const (
		expired = "it has expired"
		early   = "it is not valid yet"
		noCA    = "say that it is not a CA"
		silent  = "it has no basic constraints"
	)
	utc := unhex("301e170d3130303130313030303030305a170d3135303130313030303030305a")
	later := tlv(0x30, tlv(0x18, []byte("20800101000000Z")),
		tlv(0x18, []byte("20900101000000Z")))
	return []Cert{
		{Name: "expired", Reason: expired,
			DER: broken(b.dated(utc).tbs(version3, isRoot))},
		{Name: "expired, version 1", DER: broken(b.dated(utc).tbs(nil)), Reason: expired},
		{Name: "not valid yet", Reason: early,
			DER: broken(b.dated(later).tbs(version3, isRoot))},
		{Name: "no CA", DER: broken(b.tbs(version3, isNone)), Reason: noCA},
		{Name: "no CA, version 1", DER: broken(b.tbs(nil, isNone)), Reason: noCA},
		{Name: "no CA, with a unique ID",
			DER: broken(b.tbs(version3, unhex("81020001"), isNone)), Reason: noCA},
		{Name: "no basic constraints", DER: broken(b.tbs(version3)), Reason: silent},
		{Name: "a CA", DER: broken(b.tbs(version3, isRoot))},
		{Name: "a CA, version 1", DER: broken(b.tbs(nil))},
	}
}

// base is a certificate of Go's making, whose names, dates and key the others
// have.
type base struct{ serial, issuer, validity, subject, key []byte }

func (b base) dated(validity []byte) base { b.validity = validity; return b }

func newBase(t *testing.T) base {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1),
		IsCA: true, BasicConstraintsValid: true,
		Subject:   pkix.Name{CommonName: "a test's CA"},
		NotBefore: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:  time.Date(2090, 1, 1, 0, 0, 0, 0, time.UTC)}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if c, err = x509.ParseCertificate(der); err != nil {
		t.Fatal(err)
	}
	validity, err := asn1.Marshal([]time.Time{c.NotBefore, c.NotAfter})
	if err != nil {
		t.Fatal(err)
	}
	return base{serial, c.RawIssuer, validity, c.RawSubject, c.RawSubjectPublicKeyInfo}
}

// tbs is the signed part, with what comes after its key.
func (b base) tbs(version []byte, tail ...[]byte) []byte {
	return tlv(0x30, slices.Concat([][]byte{version, b.serial, ecdsaSHA, b.issuer, b.validity,
		b.subject, b.key}, tail)...)
}

var signature = tlv(3, []byte{0}, bytes.Repeat([]byte{0x80}, 8))

func (b base) cert(tbs []byte) []byte { return tlv(0x30, tbs, ecdsaSHA, signature) }

func (b base) v3(inExtensions ...[]byte) []byte {
	return b.cert(b.tbs(version3, tlv(extensions, inExtensions...)))
}

// sized is a certificate whose content, after its own tag and length, has n
// bytes, padded in an extension nobody knows.
func (b base) sized(ca []byte, n int) []byte {
	const header = 4 // of an element of this size
	pad := n
	for {
		der := b.v3(list(ca, extension(unknownToEverybody, make([]byte, pad))))
		over := len(der) - header - n
		if over == 0 {
			return der
		}
		pad -= over
	}
}

func list(extensions ...[]byte) []byte { return tlv(0x30, extensions...) }

func extension(id string, value ...[]byte) []byte {
	return tlv(0x30, tlv(6, unhex(id)), tlv(4, value...))
}

func critical(id string, value ...[]byte) []byte {
	return tlv(0x30, tlv(6, unhex(id)), unhex("0101ff"), tlv(4, value...))
}

// ecKey is a key on the curve that has the identifier; it is no point of it.
func ecKey(curve string) []byte {
	return tlv(0x30, tlv(0x30, unhex("06072a8648ce3d0201"), tlv(6, unhex(curve))),
		tlv(3, []byte{0, 4}, bytes.Repeat([]byte{7}, 64)))
}

// tlv is one DER element.
func tlv(tag byte, content ...[]byte) []byte {
	var b cryptobyte.Builder
	b.AddASN1(cbasn1.Tag(tag), func(b *cryptobyte.Builder) {
		b.AddBytes(bytes.Join(content, nil))
	})
	return b.BytesOrPanic()
}

// unhex reads a constant of this file; a wrong one gives another certificate
// than its name says, which TestParseRoot finds.
func unhex(s string) []byte {
	b, _ := hex.DecodeString(s)
	return b
}
