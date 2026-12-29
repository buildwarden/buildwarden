package build

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

func TestBuildRequestDNSForVMDriversOnly(t *testing.T) {
	proj := wardentest.InConfigFiles(t, wardentest.VMDNSFile(`"10.20.0.53", "10.20.0.54"`))
	cfg, err := config.Load(wardentest.ConfigFlag())
	if err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string][]netip.Addr{
		config.KindVM: wardentest.AddrList("10.20.0.53", "10.20.0.54"), config.KindContainer: nil} {
		req, err := unflagged().NewRequest(cfg, fakeSel(t, kind), scriptIn(proj))
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if !slices.Equal(req.DNS, want) {
			t.Errorf("%s: BuildRequest.DNS = %v, want %v", kind, req.DNS, want)
		}
	}
}
