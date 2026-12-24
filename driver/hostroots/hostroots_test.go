package hostroots

import (
	"bytes"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"path/filepath"
	"testing"
)

// v1RootPEM is a self-signed certificate of X.509 version 1, made with openssl
// since Go makes only version 3, and valid from before testNow. That version has no extensions, so none says
// that it is a CA; some of the oldest roots are of it.
const v1RootPEM = `-----BEGIN CERTIFICATE-----
MIIBIzCBywIUCg9jexLWIk6qMVGvRJD3LKR+zjIwCgYIKoZIzj0EAwIwFDESMBAG
A1UEAwwJdmVyc2lvbiAxMCAXDTI1MDEwMTAwMDAwMFoYDzIxMjYxMTI5MjEyMzQ4
WjAUMRIwEAYDVQQDDAl2ZXJzaW9uIDEwWTATBgcqhkjOPQIBBggqhkjOPQMBBwNC
AASdstycD84Zhqm2UlW+7zc8/gTzNAqj0BaCesBs7G6/Lp0BTFlei8np98r51bwq
jWsNTbbWA2qeWxTAS7cQoFZqMAoGCCqGSM49BAMCA0cAMEQCIBIEa3igRRk+d+63
YiY2Qxgnw2VJojZUVyDGGEXCvnxMAiA2+r4WmSe/oz0O9d7/xPuNjdUjHjZNU6Fi
QOlTTpFZTA==
-----END CERTIFICATE-----
`

func v1Root(t *testing.T) []byte {
	t.Helper()
	ders, _ := pemCertificates([]byte(v1RootPEM))
	if len(ders) != 1 {
		t.Fatal("the version 1 root does not decode")
	}
	return ders[0]
}

// What a certificate says of itself is held to on every system, beside what
// the host says of it: a relay takes any root it is given as able to sign for
// any site, which the host would not where the certificate says otherwise.
func TestCertificatesOwnLimits(t *testing.T) {
	const noTLS = "its own extended key usages leave out TLS server authentication"
	const noCA = "its own basic constraints say that it is not a CA"
	const unsaid = "it does not say that it is a CA: it has no basic constraints"
	const noSign = "its own key usage leaves out signing certificates"
	unsay := func(c *x509.Certificate) { c.BasicConstraintsValid, c.IsCA = false, false }
	extension := func(id asn1.ObjectIdentifier, critical bool, value ...byte) func(*x509.Certificate) {
		return func(c *x509.Certificate) {
			c.ExtraExtensions = []pkix.Extension{{Id: id, Critical: critical, Value: value}}
		}
	}
	private := asn1.ObjectIdentifier{1, 2, 3, 4}
	// Nothing here looks at a certificate's signature, so one of a kind that
	// Go does not make is another with some bytes changed: the first name of
	// a certificate is its issuer's, and its version comes before all else.
	v1Issued := bytes.Replace(v1Root(t), []byte("version 1"), []byte("version 0"), 1)
	v2 := bytes.Replace(newRootWith(t, "version 2", unsay),
		[]byte{0xa0, 3, 2, 1, 2}, []byte{0xa0, 3, 2, 1, 1}, 1)
	usages := func(us ...x509.ExtKeyUsage) func(*x509.Certificate) {
		return func(c *x509.Certificate) { c.ExtKeyUsage = us }
	}
	for _, tc := range []struct {
		name   string
		edit   func(*x509.Certificate) // of a CA's certificate, or
		der    []byte                  // the certificate itself
		reason string                  // "" for sent
	}{
		{"no usages", func(*x509.Certificate) {}, nil, ""},
		{"version 1", nil, v1Root(t), ""},
		{"version 1, issued by another", nil, v1Issued, unsaid},
		{"version 2", nil, v2, unsaid},
		{"server authentication", usages(x509.ExtKeyUsageCodeSigning,
			x509.ExtKeyUsageServerAuth), nil, ""},
		{"any usage", usages(x509.ExtKeyUsageAny), nil, ""},
		{"code signing", usages(x509.ExtKeyUsageCodeSigning), nil, noTLS},
		{"client authentication", usages(x509.ExtKeyUsageClientAuth), nil, noTLS},
		{"a usage without a name", func(c *x509.Certificate) {
			c.UnknownExtKeyUsage = []asn1.ObjectIdentifier{{1, 2, 3}}
		}, nil, noTLS},
		// An extension that is there and lists nothing allows nothing.
		{"an empty list of usages", extension(oidExtKeyUsage, false, 0x30, 0), nil, noTLS},
		{"no CA", func(c *x509.Certificate) { c.IsCA = false }, nil, noCA},
		{"no word on being a CA", unsay, nil, unsaid},
		{"no word on being a CA, for signing certificates", func(c *x509.Certificate) {
			unsay(c)
			c.KeyUsage = x509.KeyUsageCertSign
		}, nil, unsaid},
		{"for signing certificates", func(c *x509.Certificate) {
			c.KeyUsage = x509.KeyUsageCertSign | x509.KeyUsageCRLSign
		}, nil, ""},
		{"a CA for signatures alone", func(c *x509.Certificate) {
			c.KeyUsage = x509.KeyUsageDigitalSignature
		}, nil, noSign},
		{"an empty key usage", extension(oidKeyUsage, true, 3, 1, 0), nil, noSign},
		{"an unknown critical extension", extension(private, true, 5, 0), nil,
			"it has a critical extension that warden does not fully read: 1.2.3.4"},
		{"an unknown extension", extension(private, false, 5, 0), nil, ""},
		// The relay holds a chain to the root's name constraints.
		{"name constraints", func(c *x509.Certificate) {
			c.PermittedDNSDomainsCritical = true
			c.PermittedDNSDomains = []string{"corp.example"}
		}, nil, ""},
		// Public roots have one, so it keeps none out.
		{"a path length", func(c *x509.Certificate) { c.MaxPathLen = 1 }, nil, ""},
	} {
		der := tc.der
		if der == nil {
			der = newRootWith(t, tc.name, tc.edit)
		}
		win := newFakeWin()
		win.store = []winCert{{der: der}}
		mac := &fakeKeychain{system: [][]byte{der}}
		// Trusted as a root, so that one not self-issued is trusted too.
		own := &fakeKeychain{own: [][]byte{der},
			user: settings(entry{der, constraint(nil, resultTrustAsRoot, "")})}
		bundle := writeFile(t, t.TempDir(), "roots.pem", encodePEM(der))
		for place, read := range map[string]func() (*Roots, error){
			"Windows": func() (*Roots, error) {
				return win.roots(t.TempDir(), WarnUnchecked, testNow)
			},
			"macOS's": func() (*Roots, error) { return readKeychains(mac.run, testNow) },
			"a Mac's": func() (*Roots, error) { return readKeychains(own.run, testNow) },
			"Linux": func() (*Roots, error) {
				return readBundles(func(string) string { return "" },
					[]string{filepath.Clean(bundle)}, testNow)
			},
		} {
			r, err := read()
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case tc.reason == "" && len(r.Sent) != 1:
				t.Errorf("%s, %s: left out%s", tc.name, place, leftOut(r))
			case tc.reason != "" && (len(r.Sent) != 0 || len(r.LeftOut) != 1 ||
				r.LeftOut[0].Reason != tc.reason):
				t.Errorf("%s, %s: sent %q, left out%s\nwant %s", tc.name, place,
					sentNames(r), leftOut(r), tc.reason)
			}
		}
	}
}
