package vz

import (
	"context"
	"fmt"
	"io"
	"net/netip"
	"os"
	"sort"
	"strings"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/buildlink"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
)

// Version is the driver's version: dev unless set at link time. describe
// reports it, and cmd/warden-driver-vz gives it to the kit for the layer
// stamp (driver.PreparedBy).
var Version = "dev"

// BugURL is where the driver's defects are reported.
const BugURL = "https://github.com/buildwarden/buildwarden/issues/new"

// imageOS is the one guest the driver prepares an image for.
const imageOS = "macos"

// Command is the vz driver as the kit runs it
// (specs/driver-contract/v1.md): cmd/warden-driver-vz's main is
// drivercmd.Main(vz.Command()). It lists no setup and no clean: vz needs no
// host setup, and what a dead build left is reap's to remove.
func Command() *drivercmd.Driver {
	return &drivercmd.Driver{
		Describe: drivercmd.Describe{Name: "vz", Version: Version,
			Vendor: "buildwarden", BugURL: BugURL,
			Guests: []string{"vm:darwin/arm64"},
			Capabilities: drivercmd.Capabilities{Keep: "stopped",
				Containerfile: "ignore", ImageOS: []string{imageOS},
				DefaultImageOS: imageOS},
			Settings: Settings},
		Preflight: preflight,
		Run:       run,
		Reap:      reap,
		Doctor:    doctor,
		Prepare:   prepare,
		List:      list,
		Verify:    verify,
	}
}

// preflight is the probe of run (Driver.Preflight).
func preflight(_ context.Context, start *driver.Start) error {
	req, err := requestOf(start)
	if err != nil {
		return err
	}
	return New().Preflight(req)
}

// run is the build (Driver.Run), with start.verbose echoing the relay's log.
func run(ctx context.Context, start *driver.Start, host driver.Host) ([]string, error) {
	req, err := requestOf(start)
	if err != nil {
		return nil, err
	}
	d := New()
	d.Verbose = start.Verbose
	return d.Run(ctx, req, start, host)
}

// requestOf is what the driver's code reads of a start message: the image,
// the staged script, where work directories are made, whether to keep, and
// the shared VM settings of start.vm, which are warden's.
func requestOf(start *driver.Start) (*driver.BuildRequest, error) {
	req := &driver.BuildRequest{Image: start.Image, BuildScript: start.BuildScript,
		TempDir: start.TempDir, KeepVMs: start.Keep}
	vm, err := vmSettings(start.VM)
	if err != nil {
		return nil, err
	}
	req.CPUs, req.MemoryMB, req.BuildLink, req.DNS = vm.cpus, vm.memoryMB, vm.link, vm.dns
	return req, nil
}

// sharedVM is a request's vm object, parsed.
type sharedVM struct {
	cpus, memoryMB int
	// link is the zero value for the default link, and linkSource where it
	// was set.
	link       buildlink.Link
	linkSource string
	dns        []netip.Addr
}

// vmSettings parses a request's vm object, which may be absent. A build link
// or resolver that is not one is an invalid request: warden checked them.
func vmSettings(vm *driver.StartVM) (sharedVM, error) {
	out := sharedVM{linkSource: "default"}
	if vm == nil {
		return out, nil
	}
	out.cpus, out.memoryMB = vm.CPUs, vm.MemoryMB
	if vm.BuildLinkSource != "" {
		out.linkSource = vm.BuildLinkSource
	}
	if vm.BuildLink != "" {
		link, err := buildlink.Parse(vm.BuildLink)
		if err != nil {
			return out, &drivercmd.Error{Code: drivercmd.CodeInvalidRequest,
				Msg: fmt.Sprintf("vm.build_link %q: %v", vm.BuildLink, err)}
		}
		out.link = link
	}
	for _, s := range vm.DNS {
		a, err := netip.ParseAddr(s)
		if err != nil {
			return out, &drivercmd.Error{Code: drivercmd.CodeInvalidRequest,
				Msg: fmt.Sprintf("vm.dns entry %q: %v", s, err)}
		}
		out.dns = append(out.dns, a)
	}
	return out, nil
}

// doctor reports the build link and its source, whether a host interface
// overlaps it and the prepared image's launcher stamp; then checks the
// platform, whose refusal is the command's error; then reports the relay's
// resolvers (DRV-25). warden prints ok after it when nothing blocks.
func doctor(_ context.Context, req *drivercmd.DoctorRequest) (bool, error) {
	vm, err := vmSettings(req.VM)
	if err != nil {
		return false, err
	}
	out := stdoutOf(req.Streams)
	link := vm.link.OrDefault()
	blocked := driver.ReportBuildLink(out, link, vm.linkSource, LauncherStamps())
	if err := checkPlatform(); err != nil {
		return false, err
	}
	if driver.ReportResolvers(out, Resolvers, link, vm.dns) {
		blocked = true
	}
	return blocked, nil
}

// prepare is image-prepare: it restores or refreshes a macOS base image in
// the invoking user's cache and makes it the active image
// (ImageCache.Prepare). Every path writes root-owned files into the image,
// and restoring needs the virtualization entitlement: both are checked
// before anything is downloaded.
func prepare(_ context.Context, req *drivercmd.PrepareRequest) (string, error) {
	if req.OS != imageOS {
		return "", driver.Fixable("ask for the os "+imageOS,
			"the vz driver prepares no %s image", req.OS)
	}
	if err := checkPlatform(); err != nil {
		return "", err
	}
	if err := RequireRoot(); err != nil {
		return "", err
	}
	update, _ := req.Settings.Bool("update")
	cache := &ImageCache{CacheDir: DefaultCacheDir(), log: stderrOf(req.Streams)}
	return cache.Prepare(req.Source, update)
}

// list is image-list: one line per prepared image, the active one first.
func list(_ context.Context, req *drivercmd.ListRequest) (int, error) {
	cache := &ImageCache{CacheDir: DefaultCacheDir()}
	lines := formatImages(cache.Images())
	for _, line := range lines {
		fmt.Fprintln(stdoutOf(req.Streams), line)
	}
	return len(lines), nil
}

// formatImages renders image-list's lines: the active image first, then the
// others newest prepared first, each with the IPSW it was restored from
// when that was recorded.
func formatImages(imgs []Image) []string {
	sorted := append([]Image(nil), imgs...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.Active != b.Active {
			return a.Active
		}
		if !a.Prepared.Equal(b.Prepared) {
			return a.Prepared.After(b.Prepared)
		}
		return a.Dir < b.Dir
	})
	lines := make([]string, 0, len(sorted))
	for _, img := range sorted {
		state := "older"
		if img.Active {
			state = "active"
		}
		line := fmt.Sprintf("vz      macos    %s  %-6s  %s", img.Dir, state, img.IPSW)
		lines = append(lines, strings.TrimRight(line, " "))
	}
	return lines
}

// verify is image-verify: it re-hashes the layer cache of the image cache.
func verify(_ context.Context, req *drivercmd.VerifyRequest) (int, int, error) {
	cache := &ImageCache{CacheDir: DefaultCacheDir()}
	return cache.LayerCache().Report(stdoutOf(req.Streams), "vz")
}

// The streams of a command that inherits the terminal; nil is the
// process's own.
func stdoutOf(s drivercmd.Streams) io.Writer {
	if s.Stdout == nil {
		return os.Stdout
	}
	return s.Stdout
}

func stderrOf(s drivercmd.Streams) io.Writer {
	if s.Stderr == nil {
		return os.Stderr
	}
	return s.Stderr
}
