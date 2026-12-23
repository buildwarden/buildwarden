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
	// Unparsed marks one that Go's parser refuses, so that nothing sends it.
	Unparsed bool
}

// The DER of what does not differ between the certificates.
var (
	version2   = unhex("a003020101")
	version3   = unhex("a003020102")
	serial     = unhex("020101")
	ecdsaSHA   = unhex("300a06082a8648ce3d040302")
	null       = unhex("0500")
	isCA       = unhex("30030101ff")
	extensions = byte(0xa3) // [3], the member that holds them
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
	v1Extensions := tlv(extensions, list(extension(basicConstraints, unhex("3000"))))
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
		{Name: "version 1 with extensions", DER: b.cert(b.tbs(nil, v1Extensions)),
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
			Reason: "after the value of its extension 2.5.29.19"},
		{Name: "data after the basic constraints",
			DER:    b.v3(list(extension(basicConstraints, isCA, null))),
			Reason: "2.5.29.19 is not one value"},
		{Name: "data after the extended key usages",
			DER: with(extension(extKeyUsage, unhex("300a06082b06010505070301"),
				null)),
			Reason: "2.5.29.37 is not one value"},
		{Name: "data after the alternative names",
			DER:    with(extension(subjectAltName, unhex("3003820161"), null)),
			Reason: "2.5.29.17 is not one value"},
		{Name: "data after the CRL distribution points",
			DER:    with(extension(crlDistribution, unhex("3000"), null)),
			Reason: "2.5.29.31 is not one value"},
		{Name: "SCTs that are no OCTET STRING",
			DER:    with(extension(certificateSCTs, null)),
			Reason: "1.3.6.1.4.1.11129.2.4.2 is not one value"},

		{Name: "junk", DER: []byte("junk"), Unparsed: true,
			Reason: "it does not parse: x509: "},
		{Name: "an extension twice", DER: with(ca), Unparsed: true,
			Reason: "it does not parse: x509: certificate contains duplicate " +
				"extension"},
		{Name: "data after the name constraints", Unparsed: true,
			DER: with(extension(nameConstraints, unhex("3007a0053003820161"),
				null)),
			Reason: "it does not parse: x509: invalid NameConstraints extension"},
		// The one of these that a relay takes. EC-ACC, a public root in old
		// lists, has such a serial number.
		{Name: "a negative serial number", Unparsed: true,
			DER:    bytes.Replace(with(), serial, unhex("0201ff"), 1),
			Reason: "it does not parse: x509: negative serial number"},
	}
}

// base is a certificate of Go's making, whose names, dates and key the others
// have.
type base struct{ issuer, validity, subject, key []byte }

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
	return base{c.RawIssuer, validity, c.RawSubject, c.RawSubjectPublicKeyInfo}
}

// tbs is the signed part, with what comes after its key.
func (b base) tbs(version []byte, tail ...[]byte) []byte {
	return tlv(0x30, slices.Concat([][]byte{version, serial, ecdsaSHA, b.issuer, b.validity,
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
