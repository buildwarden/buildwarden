package main

import (
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver/buildlink"
)

func TestBuildLinkFlagNeedsAVMDriver(t *testing.T) {
	defer func() { flagBuild.buildLink, flagDriver = "", "" }()
	inConfigFiles(t, "")
	flagBuild.buildLink = buildlink.DefaultCIDR
	if err := flagBuild.checkFor(false); err == nil ||
		!strings.Contains(err.Error(), "--build-link") {
		t.Errorf("build/shell with a driver that runs containers: err = %v", err)
	}
	flagDriver = useFake(t, kindContainer)
	if err := doctorCmd.RunE(doctorCmd, nil); err == nil ||
		!strings.Contains(err.Error(), "--build-link") {
		t.Errorf("doctor with a driver that runs containers: err = %v", err)
	}
	if err := flagBuild.checkFor(true); err != nil {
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
