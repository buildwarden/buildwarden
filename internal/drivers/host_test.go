package drivers

import (
	"slices"
	"testing"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// A doctor request to a driver that runs VMs carries [vm] dns, so that its doctor
// reports the resolvers a build would use.
func TestHostRequestCarriesVMDNS(t *testing.T) {
	wardentest.InConfigFiles(t, "")
	cfg := &config.Config{}
	cfg.VM.DNSAddrs = wardentest.AddrList("10.20.0.53")
	req, err := HostCall{Config: cfg, Driver: fakeSel(t, config.KindVM)}.request("doctor")
	if err != nil {
		t.Fatal(err)
	}
	vm, _ := req["vm"].(map[string]any)
	if dns, _ := vm["dns"].([]string); !slices.Equal(dns, []string{"10.20.0.53"}) {
		t.Errorf("the doctor request's vm is %v, want dns 10.20.0.53", vm)
	}
}
