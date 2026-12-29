package main

import (
	"strings"
	"testing"
)

// No configured path: nothing is printed, and the request carries no
// configured certificate, only the host's; with system_ca_bundle = false not
// those either, which --verbose says.
func TestNoUpstreamCAPath(t *testing.T) {
	inConfigFiles(t, "")
	stderr := captureLog(t)
	cfg, err := LoadConfig(configFlag())
	if err != nil {
		t.Fatal(err)
	}
	req, err := unflagged().newRequest(cfg, fakeSel(t, kindContainer), buildProject(t))
	if err != nil {
		t.Fatal(err)
	}
	if req.UpstreamCACerts != nil || req.HostRoots == nil || stderr.Len() != 0 {
		t.Errorf("request %q, %v, printed %q", req.UpstreamCACerts, req.HostRoots,
			stderr)
	}

	inConfigFiles(t, "[relay]\nsystem_ca_bundle = false\n")
	if cfg, err = LoadConfig(configFlag()); err != nil {
		t.Fatal(err)
	}
	cfg.Output.Verbose = true
	stderr.Reset()
	req, err = unflagged().newRequest(cfg, fakeSel(t, kindContainer), buildProject(t))
	if err != nil {
		t.Fatal(err)
	}
	if req.HostRoots != nil || req.UpstreamSystemCA || !strings.Contains(stderr.String(),
		"host CA certificates: not sent (system_ca_bundle = false)") {
		t.Errorf("system_ca_bundle = false: %+v, printed %q", req.HostRoots, stderr)
	}
}
