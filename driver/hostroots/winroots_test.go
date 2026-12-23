package hostroots

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/cryptobyte"
	cbasn1 "golang.org/x/crypto/cryptobyte/asn1"
)

const (
	usageClientAuth  = "1.3.6.1.5.5.7.3.2"
	usageCodeSigning = "1.3.6.1.5.5.7.3.3"
	usageEmail       = "1.3.6.1.5.5.7.3.4"
	usageOCSP        = "1.3.6.1.5.5.7.3.9"
	usageEFS         = "1.3.6.1.4.1.311.10.3.4"
	// usageUnnamed is in some of the disallowed usages of Windows' own list,
	// and nothing public names it.
	usageUnnamed = "1.3.6.1.4.1.311.94.1.2"
)

func mustOID(s string) asn1.ObjectIdentifier {
	var oid asn1.ObjectIdentifier
	for _, part := range strings.Split(s, ".") {
		n := 0
		for _, d := range part {
			n = n*10 + int(d-'0')
		}
		oid = append(oid, n)
	}
	return oid
}

// usages is a usage property's value.
func usages(oids ...string) []byte {
	var b cryptobyte.Builder
	b.AddASN1(cbasn1.SEQUENCE, func(b *cryptobyte.Builder) {
		for _, o := range oids {
			b.AddASN1ObjectIdentifier(mustOID(o))
		}
	})
	return b.BytesOrPanic()
}

// filetime is a date property's value.
func filetime(day string) []byte {
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		panic(err)
	}
	return binary.LittleEndian.AppendUint64(nil, uint64(d.Unix()+11644473600)*1e7)
}

// ctlEntry is one certificate of a made-up list.
type ctlEntry struct {
	id    []byte
	props props
}

func listed(der []byte, p props) ctlEntry {
	sum := sha1.Sum(der)
	return ctlEntry{sum[:], p}
}

// trustListDER builds a list as Windows stores one: a PKCS #7 message around
// a CTL.
func trustListDER(algorithm string, entries ...ctlEntry) []byte {
	seq, set := cbasn1.SEQUENCE, cbasn1.SET
	explicit0 := cbasn1.Tag(0).Constructed().ContextSpecific()
	type builder = cryptobyte.Builder
	ctl := func(b *builder) {
		b.AddASN1(seq, func(b *builder) { b.AddASN1ObjectIdentifier(mustOID("1.3.6.1.4.1.311.10.3.9")) })
		b.AddASN1OctetString([]byte("made up"))
		b.AddASN1Int64(7)
		b.AddASN1UTCTime(testNow)
		b.AddASN1(seq, func(b *builder) {
			b.AddASN1ObjectIdentifier(mustOID(algorithm))
			b.AddASN1NULL()
		})
		if len(entries) == 0 {
			return
		}
		b.AddASN1(seq, func(b *builder) {
			for _, e := range entries {
				b.AddASN1(seq, func(b *builder) {
					b.AddASN1OctetString(e.id)
					if len(e.props) == 0 {
						return
					}
					b.AddASN1(set, func(b *builder) {
						for n, v := range e.props {
							b.AddASN1(seq, func(b *builder) {
								b.AddASN1ObjectIdentifier(append(mustOID(
									strings.TrimSuffix(oidPropPrefix, ".")), n))
								b.AddASN1(set, func(b *builder) { b.AddASN1OctetString(v) })
							})
						}
					})
				})
			}
		})
	}
	var b builder
	b.AddASN1(seq, func(b *builder) {
		b.AddASN1ObjectIdentifier(mustOID(oidSignedData))
		b.AddASN1(explicit0, func(b *builder) {
			b.AddASN1(seq, func(b *builder) {
				b.AddASN1Int64(1)
				b.AddASN1(set, func(*builder) {})
				b.AddASN1(seq, func(b *builder) {
					b.AddASN1ObjectIdentifier(mustOID(oidCTL))
					b.AddASN1(explicit0, func(b *builder) { b.AddASN1(seq, ctl) })
				})
			})
		})
	})
	return b.BytesOrPanic()
}

// testHashes stand in for the two hashes Windows gives, of the signature and
// of the public key. read_windows_test.go holds the real ones to Windows' own
// list.
func testHashes(der []byte) ([][]byte, error) {
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	sig, key := sha256.Sum256(cert.RawTBSCertificate), md5.Sum(cert.RawSubjectPublicKeyInfo)
	return [][]byte{sig[:], key[:]}, nil
}

// disallowing is a list of disallowed certificates that names der by the
// hash which: 0 for its signature's, 1 for its public key's.
func disallowing(t *testing.T, which int, der []byte) []byte {
	t.Helper()
	sums, err := testHashes(der)
	if err != nil {
		t.Fatal(err)
	}
	return trustListDER(oidDisallowedHash, ctlEntry{id: sums[which]})
}

// fakeWin is a Windows host whose lists are empty and whose certutil writes
// full, or fails with err, and is counted.
type fakeWin struct {
	winHost
	full  [][]byte
	calls int
	err   error
}

func newFakeWin() *fakeWin {
	f := &fakeWin{}
	f.authRoot = trustListDER(oidSHA1)
	f.disallowedList = trustListDER(oidDisallowedHash)
	f.disallowedHashes = testHashes
	f.fullList = func() ([][]byte, error) {
		f.calls++
		return f.full, f.err
	}
	return f
}

func (f *fakeWin) list(entries ...ctlEntry) { f.authRoot = trustListDER(oidSHA1, entries...) }

func (f *fakeWin) read(t *testing.T, cache string) *Roots {
	t.Helper()
	r, err := f.roots(cache, WarnUnchecked, testNow)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The marks measured in Windows' own list on 2026-12-23, and what is made of
// each: sent when the mark is for other uses alone, and left out when it is
// for TLS (decision: a root that Windows disallows, distrusts or limits for
// TLS is never sent).
func TestWindowsMeasuredMarks(t *testing.T) {
	const ipsec1, ipsec2, ipsec3 = "1.3.6.1.5.5.7.3.5", "1.3.6.1.5.5.7.3.6", "1.3.6.1.5.5.7.3.7"
	tls := usages(usageServerAuth, usageClientAuth, usageCodeSigning, usageEmail)
	for _, tc := range []struct {
		root   string
		props  props
		reason string // "" for sent
	}{
		{"DigiCert Global Root CA", props{propUsages: tls, propNotBefore: filetime("2021-08-01"),
			propNotBeforeUsages: usages(usageCodeSigning)}, ""},
		{"DigiCert Global Root G2", props{propUsages: tls, propNotBefore: filetime("2021-08-01"),
			propNotBeforeUsages: usages(usageCodeSigning)}, ""},
		{"Go Daddy Root G2", props{propUsages: tls, propNotBefore: filetime("2026-05-19"),
			propNotBeforeUsages: usages(usageCodeSigning, usageEmail)}, ""},
		{"GlobalSign Root CA", props{propUsages: tls, propDisallowedUsages: usages(usageOCSP),
			propNotBefore:       filetime("2019-10-01"),
			propNotBeforeUsages: usages(usageOCSP)}, ""},
		{"Entrust G2", props{propUsages: tls, propNotBefore: filetime("2025-04-16"),
			propNotBeforeUsages: usages(usageEFS, ipsec1, ipsec2, ipsec3, usageServerAuth)},
			"Windows trusts it for TLS only for certificates issued before a date"},
		{"VeriSign Universal", props{propUsages: tls, propNotBefore: filetime("2021-02-01"),
			propNotBeforeUsages: usages(usageCodeSigning, usageServerAuth)},
			"Windows trusts it for TLS only for certificates issued before a date"},
		{"Symantec Enterprise Mobile", props{propUsages: usages(usageCodeSigning),
			propDisallowedDate: filetime("2022-02-01"),
			propNotBefore:      filetime("2020-08-01")},
			"Windows does not trust it for TLS"},
	} {
		// The same from the full list and from the store, whose certificate
		// has no property of its own.
		for _, installed := range []bool{false, true} {
			f := newFakeWin()
			der := newRoot(t, tc.root)
			f.list(listed(der, tc.props))
			f.full = [][]byte{der}
			if installed {
				f.store = []winCert{{der: der}}
			}
			r := f.read(t, t.TempDir())
			if tc.reason == "" {
				wantSent(t, r, tc.root)
				continue
			}
			wantSent(t, r)
			wantLeftOut(t, r, tc.root, tc.reason)
		}
	}
}

// Each rule alone, against made-up entries: from the list, and as a property
// the store itself holds.
func TestWindowsRules(t *testing.T) {
	const tlsOnlyBefore = "Windows trusts it for TLS only for certificates issued before a date"
	unknown := usageUnnamed + " is not a usage warden knows"
	inList := func(what, why string) string {
		return "its " + what + " in Windows' list cannot be read: " + why
	}
	const notUsages = "it is not a list of usages"
	tls := usages(usageServerAuth)
	for _, tc := range []struct {
		name   string
		props  props
		reason string // "" for sent
	}{
		{"no mark", props{}, ""},
		{"usages with TLS", props{propUsages: tls}, ""},
		{"usages without TLS", props{propUsages: usages(usageEmail)},
			"Windows does not trust it for TLS"},
		{"no usage at all", props{propUsages: usages()}, "Windows does not trust it for TLS"},
		// An unknown use beside TLS's own takes nothing away.
		{"usages with TLS and an unknown one",
			props{propUsages: usages(usageUnnamed, usageServerAuth)}, ""},
		{"usages that are not a list", props{propUsages: []byte{1, 2}},
			inList("usages", notUsages)},
		{"empty usages", props{propUsages: nil}, inList("usages", notUsages)},

		{"disallowed for TLS", props{propDisallowedUsages: usages(usageEmail, usageServerAuth)},
			"Windows disallows it for TLS"},
		{"disallowed for any use", props{propDisallowedUsages: usages(usageAny)},
			"Windows disallows it for TLS"},
		{"disallowed for another use", props{propDisallowedUsages: usages(usageOCSP)}, ""},
		{"disallowed for an unknown use",
			props{propDisallowedUsages: usages(usageOCSP, usageUnnamed)},
			inList("disallowed usages", unknown)},
		{"disallowed for no use", props{propDisallowedUsages: usages()},
			inList("disallowed usages", "it names none")},
		{"empty disallowed usages", props{propDisallowedUsages: nil},
			inList("disallowed usages", notUsages)},

		{"disallowed since a date", props{propDisallowedDate: filetime("2022-02-01")},
			"Windows disallows it since 2022-02-01"},
		{"disallowed from a later date", props{propDisallowedDate: filetime("2027-02-01")}, ""},
		{"disallowed since a date for another use",
			props{propDisallowedDate: filetime("2022-02-01"),
				propDisallowedUsages: usages(usageOCSP)}, ""},
		{"empty disallowed date", props{propDisallowedDate: nil},
			inList("disallowed date", "it has 0 bytes, not a date's 8")},

		{"disallowed as a CA from a date", props{propDisallowedCADate: filetime("2027-02-01")},
			"Windows disallows it as a CA from a date"},

		{"a not-before date for every use", props{propNotBefore: filetime("2020-01-01")},
			tlsOnlyBefore},
		// Windows moves the one date when another use is cut off, so one that
		// is still to come says nothing.
		{"a not-before date to come", props{propNotBefore: filetime("2030-01-01")}, tlsOnlyBefore},
		{"a not-before date for TLS", props{propNotBefore: filetime("2020-01-01"),
			propNotBeforeUsages: tls}, tlsOnlyBefore},
		{"a not-before date for another use", props{propNotBefore: filetime("2020-01-01"),
			propNotBeforeUsages: usages(usageCodeSigning)}, ""},
		{"a not-before date for an unknown use", props{propNotBefore: filetime("2020-01-01"),
			propNotBeforeUsages: usages(usageUnnamed)},
			inList("usages with a not-before date", unknown)},
		{"a not-before date with empty usages", props{propNotBefore: filetime("2020-01-01"),
			propNotBeforeUsages: nil}, inList("usages with a not-before date", notUsages)},
		{"empty not-before date", props{propNotBefore: nil,
			propNotBeforeUsages: usages(usageCodeSigning)},
			inList("not-before date", "it has 0 bytes, not a date's 8")},
	} {
		for _, place := range []string{"list", "store"} {
			t.Run(tc.name+", "+place, func(t *testing.T) {
				f := newFakeWin()
				der := newRoot(t, "root")
				if place == "list" {
					f.list(listed(der, tc.props))
					f.full = [][]byte{der}
				} else {
					f.store = []winCert{{der: der, props: tc.props}}
				}
				r := f.read(t, t.TempDir())
				if tc.reason == "" {
					wantSent(t, r, "root")
				} else {
					wantSent(t, r)
					wantLeftOut(t, r, "root", tc.reason)
				}
			})
		}
	}
}

// The user's store is several stores seen as one, and gives a root once for
// each that holds it, each copy with properties of its own. A limit on any copy
// counts, whichever comes first.
func TestWindowsCopiesInTheStore(t *testing.T) {
	der, good := newRoot(t, "root"), newRoot(t, "good")
	plain := winCert{der: der}
	limited := winCert{der: der, props: props{propUsages: usages(usageEmail)}}
	for name, store := range map[string][]winCert{
		"the limited one first": {limited, plain, {der: good}},
		"the limited one last":  {plain, {der: good}, limited},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeWin()
			f.list(listed(der, nil), listed(good, nil))
			f.store, f.full = store, [][]byte{der, good}
			r := f.read(t, t.TempDir())
			wantSent(t, r, "good")
			wantLeftOut(t, r, "root", "Windows does not trust it for TLS")
		})
	}
}

// A certificate of the store with no entry in the list is sent, as a
// company's own root is; one of the full list without an entry is not.
func TestWindowsWithoutEntry(t *testing.T) {
	f := newFakeWin()
	f.store = []winCert{{der: newRoot(t, "company")}}
	f.full = [][]byte{newRoot(t, "stranger")}
	r := f.read(t, t.TempDir())
	wantSent(t, r, "company")
	wantLeftOut(t, r, "stranger", "Windows' list of roots has no entry for it")
	if want := "host CA certificates: 1 to send (1 from the user's ROOT store); 1 left out"; r.Summary() != want {
		t.Errorf("%q, want %q", r.Summary(), want)
	}
}

// A certificate is disallowed by the list of disallowed certificates, which
// names it by the hash of its signature or of its public key, and by the
// Disallowed store.
func TestWindowsDisallowed(t *testing.T) {
	byList, byStore, good := newRoot(t, "by list"), newRoot(t, "by store"), newRoot(t, "good")
	for which := range 2 {
		f := newFakeWin()
		f.list(listed(byList, nil), listed(byStore, nil), listed(good, nil))
		f.full = [][]byte{byList, byStore, good}
		f.store = []winCert{{der: byList}}
		f.disallowed = []winCert{{der: byStore}}
		f.disallowedList = disallowing(t, which, byList)
		r := f.read(t, t.TempDir())
		wantSent(t, r, "good")
		wantLeftOut(t, r, "by list", "Windows disallows it")
		wantLeftOut(t, r, "by store", "Windows disallows it")
	}
}

// A list that is there and cannot be read stops the build, and so does one
// that names certificates by something else than what is compared. That holds
// for either value of system_ca_unchecked, which is for a list that is not
// there.
func TestWindowsUnreadableLists(t *testing.T) {
	good := trustListDER(oidSHA1, listed(newRoot(t, "x"), props{propUsages: usages(usageEmail)}))
	for name, list := range map[string][]byte{
		"not a list":        []byte("nonsense"),
		"empty":             {},
		"cut short":         good[:len(good)-3],
		"another algorithm": trustListDER("2.16.840.1.101.3.4.2.1"),
	} {
		for _, u := range []Unchecked{WarnUnchecked, StopUnchecked} {
			f := newFakeWin()
			f.authRoot = list
			if _, err := f.roots(t.TempDir(), u, testNow); err == nil ||
				!strings.Contains(err.Error(), "(EncodedCtl)") {
				t.Errorf("%s as the list of roots, %s: %v", name, u, err)
			}
			f = newFakeWin()
			f.disallowedList = list
			if _, err := f.roots(t.TempDir(), u, testNow); err == nil ||
				!strings.Contains(err.Error(), "(DisallowedCertEncodedCtl)") {
				t.Errorf("%s as the list of the disallowed, %s: %v", name, u, err)
			}
		}
	}
}

// The full list is downloaded once for each list Windows has, and a root
// that a newer list limits is gone from the next build, whether or not the
// certificates had to be downloaded again.
func TestWindowsListChangesBetweenBuilds(t *testing.T) {
	a, b := newRoot(t, "a"), newRoot(t, "b")
	cache := t.TempDir()
	f := newFakeWin()
	f.full = [][]byte{a, b}
	f.list(listed(a, nil), listed(b, nil))
	for range 2 {
		wantSent(t, f.read(t, cache), "a", "b")
	}
	if f.calls != 1 {
		t.Errorf("certutil ran %d times for one list", f.calls)
	}

	f.disallowedList = disallowing(t, 1, a)
	wantSent(t, f.read(t, cache), "b")
	if f.calls != 1 {
		t.Errorf("certutil ran again for a list that did not change")
	}

	f.list(listed(a, nil), listed(b, props{propDisallowedUsages: usages(usageServerAuth)}))
	f.disallowedList = trustListDER(oidDisallowedHash)
	wantSent(t, f.read(t, cache), "a")
	sum := sha256.Sum256(f.authRoot)
	files, _ := filepath.Glob(filepath.Join(cache, "windows-roots", "*"))
	want := filepath.Join(cache, "windows-roots", hex.EncodeToString(sum[:])+".pem")
	if f.calls != 2 || len(files) != 1 || files[0] != want {
		t.Errorf("certutil ran %d times and the cache holds %v, want %s", f.calls, files, want)
	}

	// A cached file that holds nothing is not used.
	if err := os.WriteFile(want, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	wantSent(t, f.read(t, cache), "a")
	if f.calls != 3 {
		t.Errorf("an empty cached list was used")
	}
}

// Without the full list the store is used, held to the same lists: with the
// policy that turns updating off that is a note, and after a failure a
// warning on each build.
func TestWindowsStoreAlone(t *testing.T) {
	bad, good := newRoot(t, "bad"), newRoot(t, "good")
	for _, tc := range []struct {
		name  string
		edit  func(*fakeWin)
		note  string
		calls int
	}{
		{"updates off", func(f *fakeWin) { f.updatesOff = true }, "DisableRootAutoUpdate", 0},
		{"certutil fails", func(f *fakeWin) { f.err = errors.New("no network") }, "no network", 2},
		{"certutil writes none", func(f *fakeWin) { f.full = nil }, "it came back empty", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeWin()
			f.list(listed(bad, props{propUsages: usages(usageEmail)}))
			f.store = []winCert{{der: bad}, {der: good}}
			f.full = [][]byte{newRoot(t, "never seen")}
			tc.edit(f)
			cache := t.TempDir()
			for range 2 {
				r := f.read(t, cache)
				wantSent(t, r, "good")
				lines := append(r.Notes, r.Warnings...)
				if len(lines) != 1 || !strings.Contains(lines[0], tc.note) ||
					!strings.Contains(lines[0], "only the installed CA certificates are sent") ||
					f.updatesOff != (len(r.Warnings) == 0) {
					t.Errorf("notes %q, warnings %q", r.Notes, r.Warnings)
				}
			}
			if f.calls != tc.calls {
				t.Errorf("certutil ran %d times, want %d", f.calls, tc.calls)
			}
		})
	}
}

// Where Windows has no copy of one of its lists, or of either, what is
// installed is sent, and one line on every build names what it was not held
// to, whatever else is turned off. The list that is there is still held to.
// With "stop" nothing is sent or downloaded, and the error names the same.
func TestWindowsMissingLists(t *testing.T) {
	bad, good := newRoot(t, "bad"), newRoot(t, "good")
	const roots, disallowed = "(EncodedCtl)", "(DisallowedCertEncodedCtl)"
	for _, updatesOff := range []bool{false, true} {
		for _, tc := range []struct {
			name    string
			edit    func(*fakeWin)
			missing []string
			sent    []string
		}{
			{"both", func(f *fakeWin) { f.authRoot, f.disallowedList = nil, nil },
				[]string{roots, disallowed}, []string{"bad", "good"}},
			{"the roots", func(f *fakeWin) {
				f.authRoot, f.disallowedList = nil, disallowing(t, 0, bad)
			}, []string{roots}, []string{"good"}},
			{"the disallowed", func(f *fakeWin) {
				f.list(listed(bad, props{propUsages: usages(usageEmail)}))
				f.disallowedList = nil
			}, []string{disallowed}, []string{"good"}},
		} {
			t.Run(fmt.Sprintf("%s, updates off %v", tc.name, updatesOff), func(t *testing.T) {
				f := newFakeWin()
				f.updatesOff = updatesOff
				f.store = []winCert{{der: bad}, {der: good}}
				f.full = [][]byte{good}
				tc.edit(f)
				names := func(line string) {
					t.Helper()
					for _, list := range []string{roots, disallowed} {
						if strings.Contains(line, list) != slices.Contains(tc.missing, list) {
							t.Errorf("%q, want it to name %v", line, tc.missing)
						}
					}
				}
				cache := t.TempDir()
				r, err := f.roots(cache, StopUnchecked, testNow)
				var ue *UncheckedError
				if r != nil || !errors.As(err, &ue) || f.calls != 0 {
					t.Fatalf("stop: %v, %v, certutil ran %d times", r, err, f.calls)
				}
				names(err.Error())
				for range 2 {
					r := f.read(t, cache)
					wantSent(t, r, tc.sent...)
					if f.authRoot == nil && f.calls != 0 {
						t.Error("certutil ran for a list that is not there")
					}
					if len(r.Warnings) != 1 {
						t.Fatalf("warnings %q, want one line", r.Warnings)
					}
					line := r.Warnings[0]
					if !strings.Contains(line, "could not be checked") {
						t.Errorf("the warning is %q", line)
					}
					names(line)
				}
			})
		}
	}
}

// "stop" is about a list that is not there: with both there the roots are
// sent as ever.
func TestWindowsStopWithBothLists(t *testing.T) {
	f := newFakeWin()
	f.store = []winCert{{der: newRoot(t, "good")}}
	r, err := f.roots(t.TempDir(), StopUnchecked, testNow)
	if err != nil {
		t.Fatal(err)
	}
	wantSent(t, r, "good")
}
