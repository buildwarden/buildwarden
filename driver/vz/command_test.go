package vz

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/buildlink"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
)

// describe reports what warden's linked row for vz reported, and the
// commands the driver serves: no setup, clean, attach or ext.
func TestCommandDescribes(t *testing.T) {
	d, err := Command().Description()
	if err != nil {
		t.Fatal(err)
	}
	wantCommands := []string{"run", "reap", "doctor", "image-prepare", "image-list",
		"image-verify"}
	if !slices.Equal(d.Commands, wantCommands) {
		t.Errorf("commands %v, want %v", d.Commands, wantCommands)
	}
	c := d.Capabilities
	if d.Name != "vz" || d.Vendor != "buildwarden" || d.Version != Version ||
		d.BugURL != BugURL || !c.VM || c.Shell || c.Keep != "stopped" || c.Exited ||
		c.Containerfile != "ignore" || !slices.Equal(c.GuestOS, []string{"darwin"}) ||
		!slices.Equal(c.ImageOS, []string{"macos"}) || c.DefaultImageOS != "macos" ||
		len(c.RelayShapes) != 0 {
		t.Errorf("describe reports %+v", d)
	}
}

func TestFormatImages(t *testing.T) {
	t0 := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	imgs := []Image{
		{Dir: "/c/macos-90a1", Prepared: t0,
			IPSW: "UniversalMac_27.0.1_26A100_Restore.ipsw"},
		{Dir: "/c/macos-0old", Prepared: t0.Add(-time.Hour)},
		{Dir: "/c/macos-a139", Prepared: t0.Add(-2 * time.Hour), Active: true,
			IPSW: "UniversalMac_27.2_26B123_Restore.ipsw"},
		{Dir: "/c/macos-f11e", Prepared: t0.Add(-3 * time.Hour),
			IPSW: "UniversalMac_27.2_26B123_Restore.ipsw"},
	}
	want := []string{
		"vz      macos    /c/macos-a139  active  UniversalMac_27.2_26B123_Restore.ipsw",
		"vz      macos    /c/macos-90a1  older   UniversalMac_27.0.1_26A100_Restore.ipsw",
		"vz      macos    /c/macos-0old  older",
		"vz      macos    /c/macos-f11e  older   UniversalMac_27.2_26B123_Restore.ipsw",
	}
	got := formatImages(imgs)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got := formatImages(nil); len(got) != 0 {
		t.Fatalf("no images: %q", got)
	}
}

// The shared VM settings are warden's: run reads them from start.vm.
func TestRequestOfReadsStartVM(t *testing.T) {
	req, err := requestOf(&driver.Start{Image: "/i/disk.img", BuildScript: "/s/build.sh",
		TempDir: "/t", Keep: true, VM: &driver.StartVM{CPUs: 2, MemoryMB: 2048,
			BuildLink: "10.9.0.4/30", DNS: []string{"10.20.0.53", "10.20.0.54"}}})
	if err != nil {
		t.Fatal(err)
	}
	link, _ := buildlink.Parse("10.9.0.4/30")
	if req.Image != "/i/disk.img" || req.BuildScript != "/s/build.sh" ||
		req.TempDir != "/t" || !req.KeepVMs || req.CPUs != 2 || req.MemoryMB != 2048 ||
		req.BuildLink != link || len(req.DNS) != 2 ||
		req.DNS[1].String() != "10.20.0.54" {
		t.Errorf("request %+v", req)
	}

	// No vm object, and an empty link: the default link, and no resolver.
	for _, vm := range []*driver.StartVM{nil, {DNS: []string{}}} {
		got, err := vmSettings(vm)
		if err != nil || !got.link.IsZero() || got.linkSource != "default" ||
			len(got.dns) != 0 {
			t.Errorf("vmSettings(%+v) = %+v, %v", vm, got, err)
		}
	}

	for _, vm := range []*driver.StartVM{{BuildLink: "10.9.0.4/24"},
		{DNS: []string{"not-an-address"}}} {
		_, err := vmSettings(vm)
		var e *drivercmd.Error
		if !errors.As(err, &e) || e.Code != drivercmd.CodeInvalidRequest {
			t.Errorf("vmSettings(%+v) = %v, want an invalid request", vm, err)
		}
	}
}

// image-prepare refuses a guest the driver has no image for before any
// other check, naming it.
func TestPrepareRefusesAnotherOS(t *testing.T) {
	_, err := prepare(context.Background(), &drivercmd.PrepareRequest{OS: "linux"})
	var fe *driver.FixableError
	if !errors.As(err, &fe) || fe.Msg != "the vz driver prepares no linux image" ||
		fe.Fix == "" {
		t.Errorf("prepare for linux = %v", err)
	}
}
