package hostroots

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"path/filepath"
	"testing"
)

// v1RootPEM is a self-signed certificate of X.509 version 1, made with openssl
// since Go makes only version 3. That version has no extensions, so none says
// that it is a CA; some of the oldest roots are of it.
const v1RootPEM = `-----BEGIN CERTIFICATE-----
MIIBIzCBywIUCg9jexLWIk6qMVGvRJD3LKR+zjIwCgYIKoZIzj0EAwIwFDESMBAG
A1UEAwwJdmVyc2lvbiAxMCAXDTI2MTIyMzIxMjM0OFoYDzIxMjYxMTI5MjEyMzQ4
WjAUMRIwEAYDVQQDDAl2ZXJzaW9uIDEwWTATBgcqhkjOPQIBBggqhkjOPQMBBwNC
AAQ7G8KbM/AUfbqt9CJi5iLcCO2GbH5lt/2QAscR/kFRK3C5qknyT9jjbdB30BD/
am6FuNY3YCUn31kww6kpbKveMAoGCCqGSM49BAMCA0cAMEQCIHYAwPRowkNI+bMG
opra0babsuIqmTrFRN2SzHeRM1tCAiBnseM3BKf4CP5eqULMsHL58tn1TFkRR71A
lAU+UmgUyw==
-----END CERTIFICATE-----
`

func v1Root(t *testing.T) []byte {
	t.Helper()
	ders := pemCertificates([]byte(v1RootPEM))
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
	usages := func(us ...x509.ExtKeyUsage) func(*x509.Certificate) {
		return func(c *x509.Certificate) { c.ExtKeyUsage = us }
	}
	for _, tc := range []struct {
		name   string
		edit   func(*x509.Certificate) // nil for the version 1 root
		reason string                  // "" for sent
	}{
		{"no usages", func(*x509.Certificate) {}, ""},
		{"a CA", func(c *x509.Certificate) { c.BasicConstraintsValid, c.IsCA = true, true }, ""},
		{"version 1", nil, ""},
		{"server authentication", usages(x509.ExtKeyUsageCodeSigning,
			x509.ExtKeyUsageServerAuth), ""},
		{"any usage", usages(x509.ExtKeyUsageAny), ""},
		{"code signing", usages(x509.ExtKeyUsageCodeSigning), noTLS},
		{"client authentication", usages(x509.ExtKeyUsageClientAuth), noTLS},
		{"a usage without a name", func(c *x509.Certificate) {
			c.UnknownExtKeyUsage = []asn1.ObjectIdentifier{{1, 2, 3}}
		}, noTLS},
		// An extension that is there and lists nothing allows nothing.
		{"an empty list of usages", func(c *x509.Certificate) {
			c.ExtraExtensions = []pkix.Extension{{Id: oidExtKeyUsage, Value: []byte{0x30, 0}}}
		}, noTLS},
		{"no CA", func(c *x509.Certificate) { c.BasicConstraintsValid = true }, noCA},
	} {
		der := []byte(nil)
		if tc.edit == nil {
			der = v1Root(t)
		} else {
			der = newRootWith(t, tc.name, tc.edit)
		}
		win := newFakeWin()
		win.store = []winCert{{der: der}}
		mac := &fakeKeychain{system: [][]byte{der}}
		own := &fakeKeychain{own: [][]byte{der}, user: settings(entry{der, ""})}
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
