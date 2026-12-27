package registry

import (
	"slices"
	"testing"

	"github.com/buildwarden/buildwarden/driver/drivercmd"
)

func TestValidVersion(t *testing.T) {
	for v, want := range map[string]bool{"1.0.0": true, "1.0.0-dev.1": true, "0.0.0": true,
		"10.20.30-rc.1.x-y": true, "1.0": false, "1": false, "v1.0.0": false, "": false,
		"dev": false, "1.0.0+meta": false, "01.0.0": false, "1.0.0-01": false,
		"1.0.0-": false, " 1.0.0": false} {
		if got := ValidVersion(v); got != want {
			t.Errorf("ValidVersion(%q) is %v", v, got)
		}
	}
}

// The order Semantic Versioning's own section 11 gives, and numbers as numbers.
func TestCompareVersions(t *testing.T) {
	ordered := []string{"1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta",
		"1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1", "1.0.0", "1.2.0", "1.10.0", "2.0.0"}
	shuffled := slices.Clone(ordered)
	slices.Reverse(shuffled)
	slices.SortFunc(shuffled, CompareVersions)
	if !slices.Equal(shuffled, ordered) {
		t.Errorf("sorted as %v", shuffled)
	}
}

// A released client counts no pre-release; a pre-release and a build from
// source do (REG-32).
func TestCountsPreReleases(t *testing.T) {
	for v, want := range map[string]bool{"1.0.0": false, "1.0.0-dev.1": true, "dev": true} {
		if got := CountsPreReleases(v); got != want {
			t.Errorf("CountsPreReleases(%q) is %v", v, got)
		}
	}
}

func TestNewest(t *testing.T) {
	const host = "linux/amd64"
	e := func(version, host string, contract int, yanked string) Entry {
		return Entry{Statement: drivercmd.Statement{Version: version, Host: host,
			SpecVersion: []int{contract}}, Yanked: yanked}
	}
	f := &File{Entries: []Entry{e("1.2.0", host, 1, ""), e("1.10.0", host, 1, ""),
		e("1.11.0", host, 1, "broken"), e("1.12.0", "linux/arm64", 1, ""),
		e("1.13.0", host, 2, ""), e("1.14.0-dev.1", host, 1, "")}}
	for _, tc := range []struct {
		host     string
		contract []int
		pre      bool
		want     string
	}{
		{host, []int{1}, false, "1.10.0"},
		{host, []int{1}, true, "1.14.0-dev.1"},
		{host, []int{1, 2}, false, "1.13.0"},
		{"linux/arm64", []int{1}, false, "1.12.0"},
		{"windows/amd64", []int{1}, true, ""},
		{host, []int{3}, true, ""},
	} {
		got, ok := f.Newest(tc.host, tc.contract, tc.pre)
		if got.Version != tc.want || ok != (tc.want != "") {
			t.Errorf("Newest(%v) is %q, %v", tc, got.Version, ok)
		}
	}
	// By its number any of them is found, whatever rules it out above (REG-33).
	if got, ok := f.Version("1.11.0", host); !ok || got.Yanked != "broken" {
		t.Errorf("the withdrawn version: %+v, %v", got, ok)
	}
	if _, ok := f.Version("1.12.0", host); ok {
		t.Error("another host's entry was taken")
	}
}
