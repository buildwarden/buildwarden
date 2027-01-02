package hostroots

import (
	"encoding/hex"
	"slices"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// What this Windows really holds is what the rules were written for: its two
// lists parse, and the two hashes Windows gives of a certificate are of the
// lengths its list of the disallowed has. The time of certutil's first run
// is printed.
func TestLiveWindowsLists(t *testing.T) {
	needLive(t)
	h, err := readWinHost()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("store %d, Disallowed store %d, EncodedCtl %d bytes, "+
		"DisallowedCertEncodedCtl %d bytes, updates off %v", len(h.store), len(h.disallowed),
		len(h.authRoot), len(h.disallowedList), h.updatesOff)
	start := time.Now()
	full, err := h.fullList()
	t.Logf("certutil -generateSSTFromWU: %d certificates in %v, %v", len(full),
		time.Since(start).Round(time.Millisecond), err)
	if err != nil {
		t.Fatal(err)
	}
	// certutil or an earlier TLS connection may have had Windows fetch its
	// lists only now.
	if h, err = readWinHost(); err != nil {
		t.Fatal(err)
	}
	if h.authRoot == nil {
		t.Fatal("Windows has no list of roots")
	}
	known, err := parseTrustList(h.authRoot, oidSHA1)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("the list of roots has %d entries", len(known.entries))
	if h.disallowedList == nil {
		t.Log("Windows has no list of disallowed certificates")
		return
	}
	bad, err := parseTrustList(h.disallowedList, oidDisallowedHash)
	if err != nil {
		t.Fatal(err)
	}
	lengths := map[int]int{}
	for id := range bad.entries {
		lengths[len(id)/2]++
	}
	t.Logf("the list of disallowed certificates has %d entries, by length of their "+
		"hash: %v", len(bad.entries), lengths)
	ders := slices.Clone(full)
	for _, c := range append(h.store, h.disallowed...) {
		ders = append(ders, c.der)
	}
	hits := 0
	comparable := make([]int, len(disallowedProps))
	for _, der := range ders {
		sums, err := h.disallowedHashes(der)
		if err != nil {
			t.Fatal(err)
		}
		for i, sum := range sums {
			if lengths[len(sum)] > 0 {
				comparable[i]++
			}
			if _, ok := bad.entries[hex.EncodeToString(sum)]; ok {
				hits++
			}
		}
	}
	t.Logf("%d certificates here: with a hash as long as some entry's, %v for the "+
		"properties %v; %d are on the list of the disallowed", len(ders), comparable,
		disallowedProps, hits)
	for i, n := range comparable {
		if n == 0 {
			t.Errorf("no entry is as long as property %d", disallowedProps[i])
		}
	}
}

// Windows' own verdict on each certificate that is sent, for a TLS server:
// it neither distrusts one nor finds one not valid for that use. This holds
// the rules, and what the lists were read as, to Windows itself. GitHub's
// runners turn Windows' own updating off and have the whole list installed,
// so the full list is also read alone, as a host with neither reads it.
func TestLiveWindowsAgrees(t *testing.T) {
	needLive(t)
	h, err := readWinHost()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("as this host is", func(t *testing.T) { windowsAgrees(t, h) })
	h.store, h.updatesOff = nil, false
	t.Run("the full list alone", func(t *testing.T) { windowsAgrees(t, h) })
}

func windowsAgrees(t *testing.T, h *winHost) {
	t.Helper()
	cache := t.TempDir()
	var r *Roots
	for range 2 { // the second from the cache
		start := time.Now()
		var err error
		if r, err = h.roots(cache, StopUnchecked, time.Now()); err != nil {
			t.Fatal(err)
		}
		// As a build with the default does; the error names what stops it.
		if err := r.settle(RefuseMalformed); err != nil {
			t.Fatal(err)
		}
		t.Logf("%v: %s; warnings %q", time.Since(start).Round(time.Millisecond),
			r.Summary(), r.Warnings)
	}
	if len(r.Sent) == 0 || len(r.Warnings) != 0 {
		t.Error("the certificates could not be read")
	}
	const refused = windows.CERT_TRUST_IS_EXPLICIT_DISTRUST |
		windows.CERT_TRUST_IS_NOT_VALID_FOR_USAGE
	for _, c := range r.Sent {
		if status := tlsVerdict(t, c.Cert.Raw); status&refused != 0 {
			t.Errorf("%s is sent, and Windows says %#x", c.Cert.Subject, status)
		}
	}
	agree, unexpired := 0, 0
	for _, l := range r.LeftOut {
		if l.Cert == nil || time.Now().After(l.Cert.NotAfter) {
			continue
		}
		unexpired++
		if tlsVerdict(t, l.Cert.Raw)&refused != 0 {
			agree++
		}
	}
	// The rest are the ones Windows trusts under a condition, or whose marks
	// cannot be read.
	t.Logf("%d sent, none of which Windows refuses; of %d unexpired left out it refuses %d",
		len(r.Sent), unexpired, agree)
}

// tlsVerdict is the trust status Windows gives der as a chain of its own for
// a TLS server, from what it has: nothing is downloaded.
func tlsVerdict(t *testing.T, der []byte) uint32 {
	t.Helper()
	const cacheOnly = 0x4 // CERT_CHAIN_CACHE_ONLY_URL_RETRIEVAL
	c, err := windows.CertCreateCertificateContext(windows.X509_ASN_ENCODING, &der[0],
		uint32(len(der)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CertFreeCertificateContext(c) }()
	usage, err := windows.BytePtrFromString(usageServerAuth)
	if err != nil {
		t.Fatal(err)
	}
	para := &windows.CertChainPara{RequestedUsage: windows.CertUsageMatch{
		Type:  windows.USAGE_MATCH_TYPE_AND,
		Usage: windows.CertEnhKeyUsage{Length: 1, UsageIdentifiers: &usage}}}
	para.Size = uint32(unsafe.Sizeof(*para))
	var chain *windows.CertChainContext
	if err := windows.CertGetCertificateChain(0, c, nil, 0, para,
		cacheOnly, 0, &chain); err != nil {
		t.Fatal(err)
	}
	defer windows.CertFreeCertificateChain(chain)
	return chain.TrustStatus.ErrorStatus
}
