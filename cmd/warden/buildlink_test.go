package main

import (
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver/buildlink"
	"github.com/buildwarden/buildwarden/internal/config"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

func TestBuildLinkFlagNeedsAVMDriver(t *testing.T) {
	defer func() { flagBuild.BuildLink, flagDriver = "", "" }()
	wardentest.InConfigFiles(t, "")
	flagBuild.BuildLink = buildlink.DefaultCIDR
	if err := flagBuild.CheckFor(false); err == nil ||
		!strings.Contains(err.Error(), "--build-link") {
		t.Errorf("build/shell with a driver that runs containers: err = %v", err)
	}
	flagDriver = wardentest.UseFake(t, config.KindContainer)
	if err := doctorCmd.RunE(doctorCmd, nil); err == nil ||
		!strings.Contains(err.Error(), "--build-link") {
		t.Errorf("doctor with a driver that runs containers: err = %v", err)
	}
	if err := flagBuild.CheckFor(true); err != nil {
		t.Errorf("--build-link refused by a driver that runs VMs: %v", err)
	}
}

func TestBuildLinkFlagOnlyWhereItApplies(t *testing.T) {
	for _, c := range []struct {
		name string
		has  bool
		ok   bool
	}{
		{"build", buildCmd.Flags().Lookup("build-link") != nil, true},
		{"shell", shellCmd.Flags().Lookup("build-link") != nil, true},
		{"doctor", doctorCmd.Flags().Lookup("build-link") != nil, true},
		{"setup", setupCmd.Flags().Lookup("build-link") != nil, false},
		{"image prepare", imagePrepareCmd.Flags().Lookup("build-link") != nil, false},
	} {
		if c.has != c.ok {
			t.Errorf("%s: has --build-link = %v, want %v", c.name, c.has, c.ok)
		}
	}
}
