package hostroots

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver/internal/testcerts"
)

// Every kind that a relay refuses is malformed, with a reason that names it,
// whether Go reads it or not, and what differs from one as little and is taken is
// not. One that is taken and that Go does not read is said to be that.
// TestLiveRelayRefusesMalformed (driver/relaysource) asks the relay the same.
func TestParseRoot(t *testing.T) {
	for _, tc := range testcerts.All(t) {
		cert, malformed, unread := ParseRoot(tc.DER)
		if (cert == nil) != tc.Unparsed {
			t.Errorf("%s: parsed %v", tc.Name, cert != nil)
		}
		if (malformed == "") != (tc.Reason == "") || !strings.Contains(malformed, tc.Reason) {
			t.Errorf("%s: malformed %q, want %q", tc.Name, malformed, tc.Reason)
		}
		if (unread != "") != (tc.Unparsed && tc.Reason == "") {
			t.Errorf("%s: unread %q", tc.Name, unread)
		}
	}
}

// A certificate that a relay takes and Go does not read is left out of the
// host's with its reason, and stops no build and warns of nothing, whatever the
// setting is.
func TestUnreadStopsNothing(t *testing.T) {
	good := newRoot(t, "good")
	for _, how := range []Malformed{RefuseMalformed, SkipMalformed, AllowMalformed} {
		for _, tc := range testcerts.All(t) {
			if !tc.Unparsed || tc.Reason != "" {
				continue
			}
			r := readAsLinux(t, tc.DER, good)
			if err := r.settle(how); err != nil {
				t.Errorf("%s, %s: %v", how, tc.Name, err)
				continue
			}
			wantSent(t, r, "good")
			if len(r.Warnings) != 0 || len(r.LeftOut) != 1 ||
				!strings.HasPrefix(r.LeftOut[0].Reason, "warden cannot read it: x509: ") {
				t.Errorf("%s, %s: warned %q, left out%s", how, tc.Name, r.Warnings, leftOut(r))
			}
		}
	}
}

// A malformed certificate that Go does not read stops no build either where its
// dates or its basic constraints would keep a readable one out.
func TestMalformedLimits(t *testing.T) {
	for _, tc := range testcerts.Limited(t) {
		if cert, malformed, _ := ParseRoot(tc.DER); cert != nil || malformed == "" {
			t.Errorf("%s: parsed %v, malformed %q", tc.Name, cert != nil, malformed)
		}
		r := readAsLinux(t, tc.DER)
		err := r.settle(RefuseMalformed)
		if (err != nil) != (tc.Reason == "") {
			t.Errorf("%s: stops the build: %v", tc.Name, err)
		}
		if tc.Reason != "" && (len(r.LeftOut) != 1 ||
			!strings.Contains(r.LeftOut[0].Reason, tc.Reason)) {
			t.Errorf("%s: left out%s, want %q", tc.Name, leftOut(r), tc.Reason)
		}
	}
	// Go reads this one, and not what its extensions say.
	r := readAsLinux(t, namedCert(t, "version 1, no CA by its extensions"))
	if err := r.settle(RefuseMalformed); err != nil || len(r.LeftOut) != 1 {
		t.Errorf("version 1 that says it is no CA: %v, left out%s", err, leftOut(r))
	}
}

// Where nothing is left to send, the error says what was read and left out, so
// that a user who has just set "skip" is not told to install certificates alone.
func TestNoneSent(t *testing.T) {
	bad := namedCert(t, "version 1 with extensions")
	r := readAsLinux(t, bad)
	if err := r.settle(SkipMalformed); err != nil {
		t.Fatal(err)
	}
	if err := r.noneSent(); !errors.Is(err, errNone) ||
		!strings.Contains(err.Error(), "; left out: CN=a test's CA (SHA-256 ") ||
		!strings.HasSuffix(err.Error(), "which that version does not have") {
		t.Errorf("one left out: %v", err)
	}
	old := func(name string) []byte { return newCert(t, name, name, testNow.AddDate(0, 0, -1)) }
	err := readAsLinux(t, old("a"), old("b"), old("c"), old("d"), old("e")).noneSent()
	if !strings.Contains(err.Error(), "CN=c ") || strings.Contains(err.Error(), "CN=d ") ||
		!strings.HasSuffix(err.Error(), "; and 2 more") {
		t.Errorf("five left out: %v", err)
	}
	if err := (&Roots{}).noneSent(); err != errNone {
		t.Errorf("nothing read: %v", err)
	}
}

// A damaged CERTIFICATE block of a host's bundle has no certificate to judge: it
// is passed over with a warning that counts it, and stops nothing.
func TestDamagedPEM(t *testing.T) {
	good := string(encodePEM(newRoot(t, "good")))
	const begin, end = "-----BEGIN CERTIFICATE-----\n", "-----END CERTIFICATE-----\n"
	for name, tc := range map[string]struct {
		data    string
		damaged int
	}{
		"none":                      {"# -----BEGIN CERTIFICATE-----\n" + good + begin + "A: b\n\nAAAA\n" + end, 0},
		"a body that is not base64": {begin + "!!!!\n" + end + good, 1},
		"no END line":               {begin + "AAAA\n" + good + begin + "AAAA\n", 2},
	} {
		b := newBuilder(testNow)
		b.addPEM([]byte(tc.data), "roots.pem", nil)
		wantSent(t, &b.Roots, "good")
		var want []string
		if tc.damaged > 0 {
			want = []string{fmt.Sprintf("warning: CERTIFICATE blocks in roots.pem that are "+
				"damaged PEM and not read: %d", tc.damaged)}
		}
		if err := b.settle(RefuseMalformed); err != nil || !slices.Equal(b.Warnings, want) ||
			len(b.LeftOut) != tc.damaged {
			t.Errorf("%s: %v, warned %q, want %q, left out%s", name, err, b.Warnings, want,
				leftOut(&b.Roots))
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
// well formed, one that is malformed and one that is and that Go does not read:
// refuse names both, skip leaves both out with a warning, and allow sends the one
// that Go reads. A value that decides nothing says nothing.
func TestMalformedSetting(t *testing.T) {
	good, bad := newRoot(t, "good"), namedCert(t, "version 1 with extensions")
	unread := namedCert(t, "a known extension twice")
	const badReason = "it is of X.509 version 1 and has extensions or other data, which " +
		"that version does not have"
	const unreadReason = "it has the extension basicConstraints twice"

	var me *MalformedError
	if err := readAsLinux(t, bad, good, unread).settle(RefuseMalformed); !errors.As(err, &me) ||
		len(me.Certs) != 2 {
		t.Fatalf("refuse: %v", err)
	}
	for _, want := range []string{"CN=a test's CA (SHA-256 ", "roots.pem: " + badReason + "; ",
		// Named by its subject although Go does not read it.
		"), certificate 3 there, from ", "roots.pem: " + unreadReason} {
		if !strings.Contains(me.Error(), want) {
			t.Errorf("the error does not say %q: %v", want, me)
		}
	}
	if !me.CanAllow() || (&MalformedError{Certs: me.Certs[1:]}).CanAllow() {
		t.Error("allow is to send the first alone")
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
// does not trust, the last two also where Go does not read it.
func TestMalformedLeftOutBefore(t *testing.T) {
	bad, unread := namedCert(t, "version 1 with extensions"),
		namedCert(t, "a known extension twice")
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
		// Windows has a hash for a certificate that Go does not read, and the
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
