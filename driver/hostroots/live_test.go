package hostroots

import (
	"os"
	"testing"
	"time"
)

// needLive skips a test that reads this host's own certificates, and on
// Windows downloads the full list, unless WARDEN_LIVE_TESTS=1: the ci
// workflow's live steps and, on macOS, the host macos-any
// (docs/development/testing.md, "macOS"), and never make test.
func needLive(t *testing.T) {
	t.Helper()
	if os.Getenv("WARDEN_LIVE_TESTS") != "1" {
		t.Skip("set WARDEN_LIVE_TESTS=1 to read this host's own CA certificates")
	}
}

// This host's own certificates are read, twice, the second time from the
// cache where the platform has one. With WARDEN_LIVE_ROOTS_OUT set they are
// written there, for a relay to be claimed with on another machine.
func TestLiveRead(t *testing.T) {
	needLive(t)
	cache := t.TempDir()
	var first *Roots
	for _, run := range []string{"first", "second"} {
		start := time.Now()
		r, err := Read(cache, WarnUnchecked, RefuseMalformed)
		if err != nil {
			// A malformed root of this host's is named here, and stops the
			// builds of a host like it unless it is configured not to.
			t.Fatal(err)
		}
		t.Logf("%s read, %v: %s", run, time.Since(start).Round(time.Millisecond), r.Summary())
		for _, l := range append(r.Warnings, r.Notes...) {
			t.Log(l)
		}
		if first == nil {
			first = r
		} else if len(r.Sent) != len(first.Sent) {
			t.Errorf("%d certificates the first time and %d the second", len(first.Sent),
				len(r.Sent))
		}
	}
	if len(first.Warnings) != 0 {
		t.Error("something of this host could not be read")
	}
	reasons := map[string]int{}
	for _, l := range first.LeftOut {
		reasons[l.Reason]++
	}
	for why, n := range reasons {
		t.Logf("left out, %d: %s", n, why)
	}
	// By name: a widely used root among these would mean a wrong rule.
	for _, l := range first.LeftOut {
		if l.Cert != nil && time.Now().Before(l.Cert.NotAfter) && ownLimit(l.Cert) != "" {
			t.Logf("left out by its own content: %s: %s", l.Cert.Subject, ownLimit(l.Cert))
		}
	}
	// Every public list of roots has more than this; fewer means that a
	// part of it was not read.
	if len(first.Sent) < 50 {
		t.Errorf("only %d certificates to send", len(first.Sent))
	}
	if out := os.Getenv("WARDEN_LIVE_ROOTS_OUT"); out != "" {
		if err := os.WriteFile(out, first.PEM(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
