package hostroots

import (
	"crypto/sha256"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver/internal/testcerts"
)

// Every kind that a relay refuses is malformed, with a reason that names it,
// and what differs from one as little and is taken is not.
// TestLiveRelayRefusesMalformed (driver/relaysource) asks the relay the same.
func TestParseRoot(t *testing.T) {
	for _, tc := range testcerts.All(t) {
		cert, why := ParseRoot(tc.DER)
		if (cert == nil) != tc.Unparsed {
			t.Errorf("%s: parsed %v", tc.Name, cert != nil)
		}
		if (why == "") != (tc.Reason == "") || !strings.Contains(why, tc.Reason) {
			t.Errorf("%s: %q, want %q", tc.Name, why, tc.Reason)
		}
	}
}

// readAsLinux reads a bundle of ders as a Linux host's.
func readAsLinux(t *testing.T, ders ...[]byte) *Roots {
	t.Helper()
	var bundle []byte
	for _, der := range ders {
		bundle = append(bundle, encodePEM(der)...)
	}
	r, err := readBundles(func(string) string { return "" },
		[]string{writeFile(t, t.TempDir(), "roots.pem", bundle)}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// namedCert is one of testcerts' certificates.
func namedCert(t *testing.T, name string) []byte {
	t.Helper()
	for _, c := range testcerts.All(t) {
		if c.Name == name {
			return c.DER
		}
	}
	t.Fatalf("there is no certificate %q", name)
	return nil
}

// Each value of malformed_ca_certs on a host with one certificate that is
// well formed, one that is malformed and one that does not parse: refuse names
// both, skip leaves both out with a warning, and allow sends the one that
// parses. A value that decides nothing says nothing.
func TestMalformedSetting(t *testing.T) {
	good, bad := newRoot(t, "good"), namedCert(t, "version 1 with extensions")
	unread := namedCert(t, "a negative serial number")
	const badReason = "it is of X.509 version 1 and has extensions or other data, which " +
		"that version does not have"
	const unreadReason = "it does not parse: x509: negative serial number"

	var me *MalformedError
	if err := readAsLinux(t, bad, good, unread).settle(RefuseMalformed); !errors.As(err, &me) ||
		len(me.Certs) != 2 {
		t.Fatalf("refuse: %v", err)
	}
	for _, want := range []string{"CN=a test's CA (SHA-256 ", "roots.pem: " + badReason + "; ",
		// Named by its subject although it does not parse.
		"), certificate 3 there, from ", "roots.pem: " + unreadReason} {
		if !strings.Contains(me.Error(), want) {
			t.Errorf("the error does not say %q: %v", want, me)
		}
	}
	if n := strings.Count(me.Error(), "CN=a test's CA (SHA-256 "); n != 2 {
		t.Errorf("%d of 2 are named by their subject: %v", n, me)
	}

	r := readAsLinux(t, bad, good, unread)
	if err := r.settle(SkipMalformed); err != nil {
		t.Fatal(err)
	}
	wantSent(t, r, "good")
	wantLeftOut(t, r, "a test's CA", badReason)
	if len(r.LeftOut) != 2 || len(r.Warnings) != 1 ||
		!strings.Contains(r.Warnings[0], badReason) ||
		!strings.Contains(r.Warnings[0], unreadReason) {
		t.Errorf("skip: warned %q, left out%s", r.Warnings, leftOut(r))
	}

	r = readAsLinux(t, bad, good, unread)
	if err := r.settle(AllowMalformed); err != nil {
		t.Fatal(err)
	}
	wantSent(t, r, "good", "a test's CA")
	if !slices.Equal(r.Sent[1].Cert.Raw, bad) {
		t.Error("allow does not send it as it is")
	}
	if len(r.LeftOut) != 1 || r.LeftOut[0].Cert != nil || len(r.Warnings) != 1 ||
		strings.Contains(r.Warnings[0], badReason) {
		t.Errorf("allow: warned %q, left out%s", r.Warnings, leftOut(r))
	}

	for _, m := range []Malformed{RefuseMalformed, SkipMalformed, AllowMalformed} {
		if got, err := ParseMalformed(string(m)); err != nil || got != m {
			t.Errorf("%s: %q, %v", m, got, err)
		}
		r := readAsLinux(t, good)
		if err := r.settle(m); err != nil || len(r.Warnings) != 0 || len(r.LeftOut) != 0 {
			t.Errorf("%s with none malformed: %v, %+v", m, err, r)
		}
	}
	for _, s := range []string{"", "Refuse", "warn"} {
		if _, err := ParseMalformed(s); err == nil ||
			!strings.Contains(err.Error(), `is not "refuse", "skip" or "allow"`) {
			t.Errorf("%q: %v", s, err)
		}
	}
}

// A malformed certificate that is left out for another reason stops no build:
// one that has expired, that may not sign, or that Windows or the keychain
// does not trust, the last two also where it does not parse.
func TestMalformedLeftOutBefore(t *testing.T) {
	bad, unread := namedCert(t, "version 1 with extensions"),
		namedCert(t, "a negative serial number")
	stops := func(name string, r *Roots, want bool) {
		t.Helper()
		if got := r.settle(RefuseMalformed) != nil; got != want {
			t.Errorf("%s: stops the build: %v; left out%s", name, got, leftOut(r))
		}
	}
	stops("version 2, which says nothing of being a CA",
		readAsLinux(t, namedCert(t, "version 2 with extensions")), false)
	b := newBuilder(testNow.AddDate(100, 0, 0))
	b.add(bad, "here", "", nil)
	stops("expired", &b.Roots, false)

	for name, der := range map[string][]byte{"malformed": bad, "unparsed": unread} {
		win := newFakeWin()
		// Windows has a hash for a certificate that Go does not parse, and the
		// fake's own hashes need it parsed.
		win.disallowedHashes = func(der []byte) ([][]byte, error) {
			sum := sha256.Sum256(der)
			return [][]byte{sum[:]}, nil
		}
		win.store = []winCert{{der: der}}
		stops(name+", Windows trusts it", mustRead(t)(win.roots(t.TempDir(), WarnUnchecked,
			testNow)), true)
		win.disallowed = win.store
		stops(name+", Windows disallows it", mustRead(t)(win.roots(t.TempDir(), WarnUnchecked,
			testNow)), false)

		mac := &fakeKeychain{system: [][]byte{der}}
		stops(name+", macOS trusts it", mustRead(t)(readKeychains(mac.run, testNow)), true)
		mac.user = settings(entry{der, constraint(nil, resultDeny, "")})
		stops(name+", never to be trusted", mustRead(t)(readKeychains(mac.run, testNow)), false)
	}
}

func mustRead(t *testing.T) func(*Roots, error) *Roots {
	return func(r *Roots, err error) *Roots {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
}
