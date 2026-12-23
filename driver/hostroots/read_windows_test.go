package hostroots

import (
	"encoding/hex"
	"slices"
	"testing"
	"time"
)

// What this Windows really holds is what the rules were written for: its two
// lists parse and name certificates the way each is matched, and the
// signature hash Windows gives is of a length its list has. The time of
// certutil's first run is printed.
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
	bad, err := parseTrustList(h.disallowedList, oidSignatureHash)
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
	hits, comparable := 0, 0
	for _, der := range ders {
		sum, err := h.signatureHash(der)
		if err != nil {
			t.Fatal(err)
		}
		if lengths[len(sum)] > 0 {
			comparable++
		}
		if _, ok := bad.entries[hex.EncodeToString(sum)]; ok {
			hits++
		}
	}
	t.Logf("%d certificates here: %d have a signature hash as long as some entry's, and %d "+
		"are on the list of the disallowed", len(ders), comparable, hits)
	if comparable == 0 {
		t.Error("the list names certificates by another hash than the one compared")
	}
}
