package main

import (
	"net/netip"
	"slices"
	"testing"
)

func TestBuildRequestDNSForVMDriversOnly(t *testing.T) {
	defer func() { flagDriver = "" }()
	proj := inConfigFiles(t, vmDNSFile(`"10.20.0.53", "10.20.0.54"`))
	cfg, err := LoadConfig(configFlag())
	if err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string][]netip.Addr{
		kindVM: addrList("10.20.0.53", "10.20.0.54"), kindContainer: nil} {
		req, err := unflagged().newRequest(cfg, fakeSel(t, kind), scriptIn(proj))
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if !slices.Equal(req.DNS, want) {
			t.Errorf("%s: BuildRequest.DNS = %v, want %v", kind, req.DNS, want)
		}
	}
}
