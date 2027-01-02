package build

import (
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// No configured path: nothing is printed, and the request carries no
// configured certificate, only the host's; with system_ca_bundle = false not
// those either, which --verbose says.
func TestNoUpstreamCAPath(t *testing.T) {
	wardentest.InConfigFiles(t, "")
	stderr := wardentest.CaptureLog(t)
	cfg, err := config.Load(wardentest.ConfigFlag())
	if err != nil {
		t.Fatal(err)
	}
	req, err := unflagged().NewRequest(cfg, fakeSel(t, config.KindContainer), buildProject(t))
	if err != nil {
		t.Fatal(err)
	}
	if req.UpstreamCACerts != nil || req.HostRoots == nil || stderr.Len() != 0 {
		t.Errorf("request %q, %v, printed %q", req.UpstreamCACerts, req.HostRoots,
			stderr)
	}

	wardentest.InConfigFiles(t, "[relay]\nsystem_ca_bundle = false\n")
	if cfg, err = config.Load(wardentest.ConfigFlag()); err != nil {
		t.Fatal(err)
	}
	cfg.Output.Verbose = true
	stderr.Reset()
	req, err = unflagged().NewRequest(cfg, fakeSel(t, config.KindContainer), buildProject(t))
	if err != nil {
		t.Fatal(err)
	}
	if req.HostRoots != nil || req.UpstreamSystemCA || !strings.Contains(stderr.String(),
		"host CA certificates: not sent (system_ca_bundle = false)") {
		t.Errorf("system_ca_bundle = false: %+v, printed %q", req.HostRoots, stderr)
	}
}
